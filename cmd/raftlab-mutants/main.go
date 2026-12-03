// Command raftlab-mutants runs automatic mutation testing (docs/design/P8.1).
//
// For every mutant of the target package it builds the code with the mutant
// applied through Go's -overlay flag (no file is modified), runs the unit
// tests, and runs the chaos harness for K seeds. Mutants the harness does not
// kill are re-run on more seeds before they count as survivors.
//
//	raftlab-mutants -list                                  # print the mutants
//	raftlab-mutants -out results/mutants.json              # full run over raft/
//	raftlab-mutants -sample 20 -k 500 -k2 0                # quick CI sample
//	raftlab-mutants -id raft/log.go:82:56:boundary         # one mutant
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"raftlab/mutate"
)

type result struct {
	mutate.Mutant
	Compiles        bool    `json:"compiles"`
	CompileError    string  `json:"compileError,omitempty"`
	Unit            string  `json:"unit"`    // killed, survived, timeout
	Harness         string  `json:"harness"` // killed, survived, timeout, crash
	HarnessProperty string  `json:"harnessProperty,omitempty"`
	FirstSeed       uint64  `json:"firstSeed,omitempty"`
	HarnessSeeds    int     `json:"harnessSeeds"`
	Seconds         float64 `json:"seconds"`
}

func (r result) killedUnit() bool    { return r.Unit == "killed" || r.Unit == "timeout" }
func (r result) killedHarness() bool { return r.Harness != "survived" && r.Harness != "" }

func main() {
	var (
		pkg      = flag.String("pkg", "raft", "package directory to mutate")
		units    = flag.String("unit", "./raft ./peer ./storage ./kv", "packages whose unit tests may kill a mutant")
		k        = flag.Int("k", 2000, "harness seeds per mutant (stop at the first failure)")
		k2       = flag.Int("k2", 10000, "total seeds for a mutant that survives k seeds (0: no re-run)")
		sample   = flag.Int("sample", 0, "run only this many mutants, chosen deterministically by id hash")
		id       = flag.String("id", "", "run only the mutant with this id")
		list     = flag.Bool("list", false, "list the mutants and exit")
		out      = flag.String("out", "", "write the full report as JSON here")
		tUnit    = flag.Duration("unit-timeout", 60*time.Second, "time limit for one mutant's unit tests")
		tHarness = flag.Duration("harness-timeout", 300*time.Second, "time limit for one mutant's harness run")
		baseline = flag.String("baseline", "", "a previous report: exit 1 if a mutant it lists as killed now survives")
		memMB    = flag.Int("mem", 4096, "virtual memory cap in MiB for each test and harness process")
		progress = flag.String("progress", "", "append each finished mutant to this JSON Lines file, and skip mutants already in it (resume after an interruption)")
	)
	flag.Parse()
	memLimitKB = *memMB << 10

	ms, err := mutate.Enumerate(*pkg)
	if err != nil {
		fail(err)
	}
	if *list {
		for _, m := range ms {
			fmt.Printf("%-45s %-22s %s\n", m.ID, m.Func, m.Desc)
		}
		fmt.Printf("%d mutants\n", len(ms))
		return
	}
	switch {
	case *id != "":
		m, ok := mutate.ByID(ms, *id)
		if !ok {
			fail(fmt.Errorf("no mutant %s", *id))
		}
		ms = []mutate.Mutant{m}
	case *sample > 0 && *sample < len(ms):
		ms = pickSample(ms, *sample)
	}

	work, err := os.MkdirTemp("", "raftlab-mutants-")
	if err != nil {
		fail(err)
	}
	defer os.RemoveAll(work)

	t0 := time.Now()
	done := map[string]result{}
	var plog *os.File
	if *progress != "" {
		done = loadProgress(*progress)
		if plog, err = os.OpenFile(*progress, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err != nil {
			fail(err)
		}
		defer plog.Close()
		if len(done) > 0 {
			fmt.Printf("resuming: %d mutants already done in %s\n", len(done), *progress)
		}
	}
	var results []result
	for i, m := range ms {
		r, ok := done[m.ID]
		if !ok {
			r = runOne(m, work, strings.Fields(*units), *k, *k2, *tUnit, *tHarness)
			if plog != nil {
				line, _ := json.Marshal(r)
				if _, err := plog.Write(append(line, '\n')); err != nil {
					fail(err)
				}
				plog.Sync()
			}
		}
		results = append(results, r)
		fmt.Printf("[%d/%d] %-45s unit=%-8s harness=%-8s %-20s %s\n", i+1, len(ms), r.ID, r.Unit, r.Harness, r.HarnessProperty, r.Desc)
	}
	sum := summarise(results)
	sum.Seconds = time.Since(t0).Seconds()
	sum.Package, sum.K, sum.K2 = *pkg, *k, *k2
	sum.GoVersion, sum.CPUs = runtime.Version(), runtime.NumCPU()
	fmt.Println(sum.text())
	if *out != "" {
		b, _ := json.MarshalIndent(map[string]any{"summary": sum, "mutants": results}, "", "  ")
		if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
			fail(err)
		}
	}
	if *baseline != "" {
		if lost := regressions(*baseline, results, *k); len(lost) > 0 {
			for _, id := range lost {
				fmt.Printf("REGRESSION: %s was killed in %s and now survives\n", id, *baseline)
			}
			os.Exit(1)
		}
		fmt.Printf("no regressions against %s\n", *baseline)
	}
}

// regressions lists mutants that the baseline report shows as killed and
// that survive both checks now. A harness kill only counts if it happened
// within the k seeds this run used, so a smaller CI budget is compared fairly.
func regressions(path string, now []result, k int) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		fail(err)
	}
	var base struct{ Mutants []result }
	if err := json.Unmarshal(b, &base); err != nil {
		fail(err)
	}
	killed := map[string]bool{}
	for _, r := range base.Mutants {
		harnessWithinK := r.Harness == "timeout" || r.Harness == "crash" ||
			(r.Harness == "killed" && r.FirstSeed > 0 && r.FirstSeed <= uint64(k))
		if r.Compiles && (r.killedUnit() || harnessWithinK) {
			killed[r.ID] = true
		}
	}
	var lost []string
	for _, r := range now {
		if r.Compiles && killed[r.ID] && !r.killedUnit() && !r.killedHarness() {
			lost = append(lost, r.ID)
		}
	}
	return lost
}

func pickSample(ms []mutate.Mutant, n int) []mutate.Mutant {
	type h struct {
		v uint64
		m mutate.Mutant
	}
	hs := make([]h, len(ms))
	for i, m := range ms {
		f := fnv.New64a()
		f.Write([]byte(m.ID))
		hs[i] = h{f.Sum64(), m}
	}
	sort.Slice(hs, func(i, j int) bool { return hs[i].v < hs[j].v })
	out := make([]mutate.Mutant, n)
	for i := range out {
		out[i] = hs[i].m
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func runOne(m mutate.Mutant, work string, units []string, k, k2 int, tUnit, tHarness time.Duration) result {
	start := time.Now()
	r := result{Mutant: m}
	defer func() { r.Seconds = time.Since(start).Seconds() }()

	src, err := mutate.Apply(m)
	if err != nil {
		r.CompileError = err.Error()
		return r
	}
	dir, err := os.MkdirTemp(work, "m")
	if err != nil {
		fail(err)
	}
	defer os.RemoveAll(dir)
	abs, _ := filepath.Abs(m.File)
	mutated := filepath.Join(dir, filepath.Base(m.File))
	overlay := filepath.Join(dir, "overlay.json")
	b, _ := json.Marshal(map[string]map[string]string{"Replace": {abs: mutated}})
	if err := os.WriteFile(mutated, src, 0o644); err != nil {
		fail(err)
	}
	if err := os.WriteFile(overlay, b, 0o644); err != nil {
		fail(err)
	}

	chaos := filepath.Join(dir, "chaos")
	if out, _, err := run(2*time.Minute, "go", "build", "-overlay", overlay, "-o", chaos, "./cmd/raftlab-chaos"); err != nil {
		r.CompileError = firstLine(out)
		return r
	}
	r.Compiles = true

	args := append([]string{"test", "-count=1", "-short", "-overlay", overlay}, units...)
	switch _, timedOut, err := run(tUnit, "go", args...); {
	case timedOut:
		r.Unit = "timeout"
	case err != nil:
		r.Unit = "killed"
	default:
		r.Unit = "survived"
	}

	r.Harness = "survived"
	for _, span := range [][2]int{{1, k}, {k + 1, k2 - k}} {
		if span[1] <= 0 {
			break
		}
		r.HarnessSeeds += span[1]
		out, timedOut, err := run(tHarness, chaos, "-start", strconv.Itoa(span[0]), "-seeds", strconv.Itoa(span[1]), "-stop")
		if timedOut {
			r.Harness = "timeout"
			return r
		}
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) && ee.ExitCode() == 1 {
				r.Harness = "killed"
				r.HarnessProperty, r.FirstSeed = parseFailure(out)
			} else {
				r.Harness = "crash"
				r.HarnessProperty = firstLine(out)
			}
			return r
		}
	}
	return r
}

var (
	failLine  = regexp.MustCompile(`(?m)^seed=(\d+) FAIL .*?violation=(\S+?)[:\s].*?history=(\S+)`)
	panicLine = regexp.MustCompile(`(?m)^panic: (.*)$`)
)

// parseFailure extracts the property and seed from raftlab-chaos output.
func parseFailure(out string) (string, uint64) {
	m := failLine.FindStringSubmatch(out)
	if m == nil {
		if p := panicLine.FindStringSubmatch(out); p != nil {
			return "panic: " + p[1], 0
		}
		return "unknown", 0
	}
	seed, _ := strconv.ParseUint(m[1], 10, 64)
	prop := m[2]
	if prop == "none" {
		prop = "Linearizability"
	}
	return prop, seed
}

// memLimitKB caps the virtual memory of every command the runner starts. A
// mutant can make the simulator grow without bound (for example by
// rewriting the whole log on every step); without a cap that exhausts the
// machine's memory. With it, the mutant's process fails on its own and is
// counted as killed (crash).
var memLimitKB = 4 << 20 // 4 GiB

// run executes a command with a time limit and a memory cap and returns its
// combined output.
func run(limit time.Duration, name string, args ...string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	shArgs := append([]string{"-c", fmt.Sprintf(`ulimit -v %d && exec "$@"`, memLimitKB), "sh", name}, args...)
	cmd := exec.CommandContext(ctx, "sh", shArgs...)
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	return buf.String(), ctx.Err() == context.DeadlineExceeded, err
}

type summary struct {
	Package       string
	K, K2         int
	Mutants       int
	Compiled      int
	KilledUnit    int
	KilledHarness int
	KilledBoth    int
	KilledEither  int
	Survived      int
	UnitScore     float64           // killed by unit tests / compiled
	HarnessScore  float64           // killed by the harness / compiled
	CombinedScore float64           // killed by either / compiled
	ByOperator    map[string][3]int // compiled, killed by either, survived
	ByProperty    map[string]int    // harness kills by property
	Seconds       float64
	GoVersion     string
	CPUs          int
}

func summarise(rs []result) summary {
	s := summary{Mutants: len(rs), ByOperator: map[string][3]int{}, ByProperty: map[string]int{}}
	for _, r := range rs {
		if !r.Compiles {
			continue
		}
		s.Compiled++
		u, h := r.killedUnit(), r.killedHarness()
		op := s.ByOperator[r.Op]
		op[0]++
		if u {
			s.KilledUnit++
		}
		if h {
			s.KilledHarness++
			prop := r.HarnessProperty
			if r.Harness != "killed" {
				prop = r.Harness
			}
			s.ByProperty[prop]++
		}
		if u && h {
			s.KilledBoth++
		}
		if u || h {
			s.KilledEither++
			op[1]++
		} else {
			s.Survived++
			op[2]++
		}
		s.ByOperator[r.Op] = op
	}
	if s.Compiled > 0 {
		c := float64(s.Compiled)
		s.UnitScore, s.HarnessScore, s.CombinedScore = float64(s.KilledUnit)/c, float64(s.KilledHarness)/c, float64(s.KilledEither)/c
	}
	return s
}

func (s summary) text() string {
	return fmt.Sprintf("%d mutants, %d compile. Killed by unit tests %d (%.1f%%), by the harness %d (%.1f%%), by both %d, by either %d (%.1f%%). %d survived. %.0fs.",
		s.Mutants, s.Compiled, s.KilledUnit, 100*s.UnitScore, s.KilledHarness, 100*s.HarnessScore, s.KilledBoth,
		s.KilledEither, 100*s.CombinedScore, s.Survived, s.Seconds)
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			return l
		}
	}
	return strings.TrimSpace(s)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}

// loadProgress reads the results already recorded in a progress file. A
// line cut short by an interruption is ignored, so that mutant runs again.
func loadProgress(path string) map[string]result {
	done := map[string]result{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return done
	}
	if err != nil {
		fail(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		var r result
		if json.Unmarshal([]byte(line), &r) == nil && r.ID != "" {
			done[r.ID] = r
		}
	}
	return done
}
