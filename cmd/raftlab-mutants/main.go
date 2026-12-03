// Command raftlab-mutants runs automatic mutation testing (docs/design/P8.1).
//
// For every mutant of the target package it builds the code with the mutant
// applied through Go's -overlay flag (no file is modified), runs the unit
// tests, and runs the chaos harness for K seeds. Mutants the harness does not
// kill are re-run on more seeds before they count as survivors.
//
//	raftlab-mutants -list                                  # print the mutants
//	raftlab-mutants -progress data/p.jsonl -out results/mutants.json   # full run, resumable
//	raftlab-mutants -sample 20 -k 500 -k2 0 -baseline results/mutants.json   # CI sample
//	raftlab-mutants -shard 2/4 -out part2.json             # one quarter of the mutants
//	raftlab-mutants -id raft/log.go:82:75:boundary         # one mutant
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
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"raftlab/mutate"
)

type result struct {
	mutate.Mutant
	Compiles        bool   `json:"compiles"`
	BuildTimeout    bool   `json:"buildTimeout,omitempty"` // the build hit its time limit: unknown, run again
	CompileError    string `json:"compileError,omitempty"`
	Unit            string `json:"unit"`    // killed, survived, timeout
	Harness         string `json:"harness"` // killed, survived, timeout, crash
	HarnessProperty string `json:"harnessProperty,omitempty"`
	FirstSeed       uint64 `json:"firstSeed,omitempty"` // first failing seed, for "killed"
	// KillSeedBound is the highest seed number that may have run when the
	// harness killed the mutant: the failing seed for "killed", the end of
	// the seed span for "timeout" and "crash". A baseline kill only counts
	// for a run whose seed budget reaches this bound.
	KillSeedBound uint64  `json:"killSeedBound,omitempty"`
	HarnessSeeds  int     `json:"harnessSeeds"` // seeds run (up to the failing one)
	Seconds       float64 `json:"seconds"`
}

func (r result) killedUnit() bool    { return r.Unit == "killed" || r.Unit == "timeout" }
func (r result) killedHarness() bool { return r.Harness != "survived" && r.Harness != "" }

// key matches a mutant across runs: the id alone shifts when lines move, so
// the description of the change is part of it.
func key(m mutate.Mutant) string { return m.ID + "|" + m.Desc }

// config is what makes two runs comparable; a progress file records it.
type config struct {
	Pkg   string `json:"pkg"`
	Units string `json:"units"`
	K     int    `json:"k"`
	K2    int    `json:"k2"`
	MemMB int    `json:"memMB"`
}

var workDir string // removed on exit, including on fail and Ctrl-C

func main() {
	var (
		pkg      = flag.String("pkg", "raft", "package directory to mutate")
		units    = flag.String("unit", "./raft ./peer ./storage ./kv", "packages whose unit tests may kill a mutant")
		k        = flag.Int("k", 2000, "harness seeds per mutant (stop at the first failure)")
		k2       = flag.Int("k2", 10000, "total seeds for a mutant that survives k seeds (0: no re-run)")
		sample   = flag.Int("sample", 0, "run only this many mutants, chosen deterministically by id hash")
		shard    = flag.String("shard", "", "run only shard i of n (\"i/n\", 1-based), for splitting a run across machines")
		id       = flag.String("id", "", "run only the mutant with this id")
		list     = flag.Bool("list", false, "list the mutants and exit")
		out      = flag.String("out", "", "write the full report as JSON here")
		tUnit    = flag.Duration("unit-timeout", 60*time.Second, "time limit for one mutant's unit tests")
		tHarness = flag.Duration("harness-timeout", 300*time.Second, "time limit per 2000 harness seeds (scaled with the span)")
		baseline = flag.String("baseline", "", "a previous report: exit 1 if a mutant it lists as killed now survives")
		memMB    = flag.Int("mem", 4096, "virtual memory cap in MiB for each test and harness process")
		progress = flag.String("progress", "", "append each finished mutant to this JSON Lines file, and skip mutants already in it (resume after an interruption)")
		noBase   = flag.Bool("skip-base-check", false, "do not check first that the unmutated code passes")
	)
	flag.Parse()
	memLimitKB = *memMB << 10
	cfg := config{Pkg: *pkg, Units: *units, K: *k, K2: *k2, MemMB: *memMB}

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
	if *shard != "" {
		if ms, err = pickShard(ms, *shard); err != nil {
			fail(err)
		}
	}

	if workDir, err = os.MkdirTemp("", "raftlab-mutants-"); err != nil {
		fail(err)
	}
	defer os.RemoveAll(workDir)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		os.RemoveAll(workDir)
		os.Exit(130)
	}()

	unitList := strings.Fields(*units)
	if !*noBase {
		if err := checkBase(unitList, *k, *tUnit, *tHarness); err != nil {
			fail(fmt.Errorf("the unmutated code does not pass under the runner's conditions, so no mutant result would mean anything: %w", err))
		}
	}

	t0 := time.Now()
	done := map[string]result{}
	var plog *os.File
	if *progress != "" {
		done = loadProgress(*progress, cfg)
		if plog, err = os.OpenFile(*progress, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err != nil {
			fail(err)
		}
		defer plog.Close()
		if fi, _ := plog.Stat(); fi.Size() == 0 {
			line, _ := json.Marshal(map[string]config{"config": cfg})
			plog.Write(append(line, '\n'))
		}
		if len(done) > 0 {
			fmt.Printf("resuming: %d mutants already done in %s\n", len(done), *progress)
		}
	}
	var results []result
	for i, m := range ms {
		r, ok := done[key(m)]
		if !ok {
			r = runOne(m, unitList, *k, *k2, *tUnit, *tHarness)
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
	if len(results) > 0 && sum.Compiled == 0 {
		fail(errors.New("no mutant compiled: the build environment is broken (see compileError in the report)"))
	}
	if *baseline != "" {
		lost, unmatched := regressions(*baseline, results, *k)
		if unmatched > 0 {
			fmt.Printf("note: %d mutants of this run have no match in %s (the code changed since it was made)\n", unmatched, *baseline)
		}
		if len(lost) > 0 {
			for _, id := range lost {
				fmt.Printf("REGRESSION: %s was killed in %s and now survives\n", id, *baseline)
			}
			os.RemoveAll(workDir)
			os.Exit(1)
		}
		fmt.Printf("no regressions against %s\n", *baseline)
	}
}

// regressions lists mutants that the baseline report shows as killed and
// that survive both checks now, and counts this run's mutants that have no
// match in the baseline. A harness kill only counts if it happened within
// the k seeds this run used, so a smaller CI budget is compared fairly.
func regressions(path string, now []result, k int) (lost []string, unmatched int) {
	b, err := os.ReadFile(path)
	if err != nil {
		fail(err)
	}
	var base struct{ Mutants []result }
	if err := json.Unmarshal(b, &base); err != nil {
		fail(err)
	}
	killed, known := map[string]bool{}, map[string]bool{}
	for _, r := range base.Mutants {
		known[key(r.Mutant)] = true
		harnessWithinK := r.killedHarness() && r.KillSeedBound > 0 && r.KillSeedBound <= uint64(k)
		if r.Compiles && (r.killedUnit() || harnessWithinK) {
			killed[key(r.Mutant)] = true
		}
	}
	for _, r := range now {
		if !known[key(r.Mutant)] {
			unmatched++
		}
		if r.Compiles && killed[key(r.Mutant)] && !r.killedUnit() && !r.killedHarness() {
			lost = append(lost, r.ID)
		}
	}
	return lost, unmatched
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

// pickShard keeps every n-th mutant starting at i ("i/n", 1-based).
func pickShard(ms []mutate.Mutant, spec string) ([]mutate.Mutant, error) {
	a, b, ok := strings.Cut(spec, "/")
	i, err1 := strconv.Atoi(a)
	n, err2 := strconv.Atoi(b)
	if !ok || err1 != nil || err2 != nil || n < 1 || i < 1 || i > n {
		return nil, fmt.Errorf("bad -shard %q, want i/n with 1 <= i <= n", spec)
	}
	var out []mutate.Mutant
	for j, m := range ms {
		if j%n == i-1 {
			out = append(out, m)
		}
	}
	return out, nil
}

// overlayFor writes an overlay file replacing the given files and returns
// its path.
func overlayFor(dir string, replace map[string]string) string {
	path := filepath.Join(dir, "overlay.json")
	b, _ := json.Marshal(map[string]map[string]string{"Replace": replace})
	if err := os.WriteFile(path, b, 0o644); err != nil {
		fail(err)
	}
	return path
}

// checkBase runs the unmutated code through the same steps as a mutant. If
// the base fails (a slow machine, a memory cap that is too low, a broken
// build), every mutant would look killed or uncompilable.
func checkBase(units []string, k int, tUnit, tHarness time.Duration) error {
	dir, err := os.MkdirTemp(workDir, "base")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ov := overlayFor(dir, map[string]string{})
	chaos := filepath.Join(dir, "chaos")
	if out, _, err := run(2*time.Minute, "go", "build", "-overlay", ov, "-o", chaos, "./cmd/raftlab-chaos"); err != nil {
		return fmt.Errorf("build: %v: %s", err, firstLine(out))
	}
	if out, timedOut, err := run(tUnit, "go", append([]string{"test", "-count=1", "-short", "-timeout", tUnit.String(), "-overlay", ov}, units...)...); err != nil || timedOut {
		return fmt.Errorf("unit tests (timed out: %v): %v: %s", timedOut, err, firstLine(out))
	}
	if k > 0 {
		v := harnessRun(dir, chaos, 1, k, tHarness)
		if v.verdict != "survived" {
			return fmt.Errorf("harness over %d seeds: %s %s", k, v.verdict, v.property)
		}
	}
	return nil
}

func runOne(m mutate.Mutant, units []string, k, k2 int, tUnit, tHarness time.Duration) (r result) {
	start := time.Now()
	r = result{Mutant: m}
	defer func() { r.Seconds = time.Since(start).Seconds() }()

	src, err := mutate.Apply(m)
	if err != nil {
		r.CompileError = err.Error()
		return r
	}
	dir, err := os.MkdirTemp(workDir, "m")
	if err != nil {
		fail(err)
	}
	defer os.RemoveAll(dir)
	abs, _ := filepath.Abs(m.File)
	mutated := filepath.Join(dir, filepath.Base(m.File))
	if err := os.WriteFile(mutated, src, 0o644); err != nil {
		fail(err)
	}
	ov := overlayFor(dir, map[string]string{abs: mutated})

	chaos := filepath.Join(dir, "chaos")
	if out, timedOut, err := run(2*time.Minute, "go", "build", "-overlay", ov, "-o", chaos, "./cmd/raftlab-chaos"); err != nil {
		r.BuildTimeout = timedOut
		r.CompileError = firstLine(out)
		if timedOut {
			r.CompileError = "build timed out"
		}
		return r
	}
	r.Compiles = true

	args := append([]string{"test", "-count=1", "-short", "-timeout", tUnit.String(), "-overlay", ov}, units...)
	switch _, timedOut, err := run(tUnit+15*time.Second, "go", args...); {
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
		limit := tHarness * time.Duration(max(1, span[1]/2000))
		v := harnessRun(dir, chaos, span[0], span[1], limit)
		if v.verdict == "survived" {
			r.HarnessSeeds += span[1]
			continue
		}
		r.Harness, r.HarnessProperty = v.verdict, v.property
		end := uint64(span[0] + span[1] - 1)
		r.KillSeedBound = end
		r.HarnessSeeds += span[1]
		if v.verdict == "killed" && v.seed > 0 {
			r.FirstSeed, r.KillSeedBound = v.seed, v.seed
			r.HarnessSeeds = int(v.seed)
		}
		return r
	}
	return r
}

type harnessVerdict struct {
	verdict  string // survived, killed, timeout, crash
	property string
	seed     uint64
}

// harnessRun runs the chaos binary over seeds [start, start+n) and reads its
// JSON summary (not its text output, whose violation lines can hold a
// multi-line panic trace).
func harnessRun(dir, chaos string, start, n int, limit time.Duration) harnessVerdict {
	report := filepath.Join(dir, fmt.Sprintf("chaos-%d.json", start))
	out, timedOut, err := run(limit, chaos, "-start", strconv.Itoa(start), "-seeds", strconv.Itoa(n), "-stop", "-out", report)
	if timedOut {
		return harnessVerdict{verdict: "timeout"}
	}
	if err == nil {
		return harnessVerdict{verdict: "survived"}
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		if prop, seed, ok := readFailure(report); ok {
			return harnessVerdict{verdict: "killed", property: prop, seed: seed}
		}
	}
	return harnessVerdict{verdict: "crash", property: firstLine(out)}
}

// readFailure returns the property and seed of the lowest failing seed in a
// raftlab-chaos -out summary.
func readFailure(path string) (string, uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", 0, false
	}
	var s struct {
		Failures []struct {
			Seed            uint64
			Violation       string
			Linearizability string
		}
	}
	if json.Unmarshal(b, &s) != nil || len(s.Failures) == 0 {
		return "", 0, false
	}
	f := s.Failures[0]
	for _, g := range s.Failures[1:] {
		if g.Seed < f.Seed {
			f = g
		}
	}
	if f.Violation != "" {
		name, _, _ := strings.Cut(f.Violation, ":")
		return name, f.Seed, true
	}
	return "Linearizability", f.Seed, true
}

// memLimitKB caps the virtual memory of every command the runner starts. A
// mutant can make the simulator grow without bound (for example by
// rewriting the whole log on every step); without a cap that exhausts the
// machine's memory. With it, the mutant's process fails on its own and is
// counted as killed (crash).
var memLimitKB = 4 << 20 // 4 GiB

// run executes a command with a time limit and a memory cap and returns its
// combined output. The command gets its own process group, and on timeout
// the whole group is killed: "go test" starts the test binary as a child,
// which would otherwise keep running after go itself is killed.
func run(limit time.Duration, name string, args ...string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	shArgs := append([]string{"-c", fmt.Sprintf(`ulimit -v %d && exec "$@"`, memLimitKB), "sh", name}, args...)
	cmd := exec.CommandContext(ctx, "sh", shArgs...)
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 10 * time.Second
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	if cmd.Process != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // anything left in the group
	}
	return buf.String(), ctx.Err() == context.DeadlineExceeded, err
}

type summary struct {
	Package       string
	K, K2         int
	Mutants       int
	Compiled      int
	BuildTimeouts int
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
		if r.BuildTimeout {
			s.BuildTimeouts++
		}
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
	t := fmt.Sprintf("%d mutants, %d compile. Killed by unit tests %d (%.1f%%), by the harness %d (%.1f%%), by both %d, by either %d (%.1f%%). %d survived. %.0fs.",
		s.Mutants, s.Compiled, s.KilledUnit, 100*s.UnitScore, s.KilledHarness, 100*s.HarnessScore, s.KilledBoth,
		s.KilledEither, 100*s.CombinedScore, s.Survived, s.Seconds)
	if s.BuildTimeouts > 0 {
		t += fmt.Sprintf(" %d builds timed out (not counted; run again).", s.BuildTimeouts)
	}
	return t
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
	if workDir != "" {
		os.RemoveAll(workDir)
	}
	os.Exit(2)
}

// loadProgress reads the results already recorded in a progress file. The
// file starts with the run configuration; resuming with a different one is
// refused. A line cut short by an interruption is ignored, and so is a build
// that timed out, so those mutants run again.
func loadProgress(path string, want config) map[string]result {
	done := map[string]result{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return done
	}
	if err != nil {
		fail(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		var head struct {
			Config *config `json:"config"`
		}
		if json.Unmarshal([]byte(line), &head) == nil && head.Config != nil {
			if *head.Config != want {
				fail(fmt.Errorf("%s was made with %+v, this run uses %+v; use a new progress file", path, *head.Config, want))
			}
			continue
		}
		var r result
		if json.Unmarshal([]byte(line), &r) == nil && r.ID != "" && !r.BuildTimeout {
			done[key(r.Mutant)] = r
		}
	}
	return done
}
