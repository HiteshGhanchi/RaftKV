package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"raftlab/check"
	"raftlab/harness"
)

func loadChallenges(t *testing.T) []Challenge {
	t.Helper()
	files, _ := filepath.Glob("../web/challenges/*.json")
	var cs []Challenge
	for _, f := range files {
		if filepath.Base(f) == "index.json" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var c Challenge
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		cs = append(cs, c)
	}
	if len(cs) != 8 {
		t.Fatalf("%d challenges, want 8", len(cs))
	}
	return cs
}

// withSchedule opens the challenge's start with a schedule in place.
func withSchedule(t *testing.T, c Challenge, faults []Fault) string {
	t.Helper()
	var rp harness.Repro
	if err := json.Unmarshal([]byte(c.Start), &rp); err != nil {
		t.Fatal(err)
	}
	s := &harness.Schedule{}
	for _, f := range faults {
		s.Faults = append(s.Faults, harness.Fault{At: timeNS(f.At), Kind: f.Kind, Node: f.Node, Peer: f.Peer,
			Side: f.Side, Other: f.Other, Dur: timeNS(f.Dur)})
	}
	rp.Opts.Schedule = s
	b, _ := json.Marshal(rp)
	return string(b)
}

// Design test 8: the start passes with the mutation (through the check op,
// as the page uses it), and the reference solves it through the same op.
func TestChallenges_WellFormed(t *testing.T) {
	for _, c := range loadChallenges(t) {
		b := New()
		r := do(t, b, Request{Op: "open", Repro: c.Start})
		if !r.Run.Manual || len(r.Run.Plan) != 0 {
			t.Fatalf("%s: the start is not an empty Manual run", c.Name)
		}
		if v := do(t, b, Request{Op: "check", Repro: c.Start}).Verdict; v.Solved || v.Mutated.Property != "" {
			t.Fatalf("%s: solved with no faults: %+v", c.Name, v)
		}
		do(t, b, Request{Op: "open", Repro: withSchedule(t, c, c.Reference)})
		v := do(t, b, Request{Op: "check", Repro: c.Start}).Verdict
		if !v.Solved || v.Mutated.Property != c.ReferenceProperty || v.Mutated.Property == "Progress" {
			t.Fatalf("%s: the reference does not solve it: %s", c.Name, v.Why)
		}
	}
}

// The committed files are exactly what the generator writes, so they cannot
// drift from the corpus, the bug zoo or the engine.
func TestChallenges_GeneratorMatchesFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("regenerates all challenges")
	}
	zoo, err := ReadZoo("../results/bugzoo.json")
	if err != nil {
		t.Fatal(err)
	}
	cs, err := GenerateChallenges("../harness/testdata/schedules", zoo)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := WriteChallenges(dir, cs); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	committed, _ := filepath.Glob("../web/challenges/*.json")
	if len(files) != 9 || len(committed) != len(files) {
		t.Fatalf("generator wrote %d files, web/challenges holds %d (a stale or orphaned file?)", len(files), len(committed))
	}
	for _, f := range files {
		got, _ := os.ReadFile(f)
		want, err := os.ReadFile(filepath.Join("../web/challenges", filepath.Base(f)))
		if err != nil || string(got) != string(want) {
			t.Errorf("web/challenges/%s is stale: run go run ./cmd/raftlab-site -gen-challenges", filepath.Base(f))
		}
	}
}

func TestJudge(t *testing.T) {
	pass := harness.Result{Linearizability: check.Linearizable}
	broken := harness.Result{Violation: "LeaderCompleteness: x"}
	stalled := harness.Result{Violation: "Progress: x"}
	cases := []struct {
		name             string
		mutated, correct harness.Result
		solved           bool
	}{
		{"nothing broke", pass, pass, false},
		{"progress only", stalled, pass, false},
		{"faults alone", broken, broken, false},
		{"inconclusive check", broken, harness.Result{Linearizability: check.Inconclusive}, false},
		{"solved", broken, pass, true},
		{"not linearizable", harness.Result{Linearizability: check.NotLinearizable}, pass, true},
		{"mutated inconclusive", harness.Result{Linearizability: check.Inconclusive}, pass, false},
		{"correct stalls", broken, stalled, false},
	}
	for _, c := range cases {
		if got, why := Judge(c.mutated, c.correct); got != c.solved {
			t.Errorf("%s: solved=%v (%s)", c.name, got, why)
		}
	}
}

func timeNS(ns int64) time.Duration { return time.Duration(ns) }

// The check op judges only the challenge it names: another run, or the same
// configuration with the seed's own faults, is refused.
func TestChallenges_CheckRefusesOtherRuns(t *testing.T) {
	cs := loadChallenges(t)
	c, other := cs[0], cs[1]
	b := New()
	do(t, b, Request{Op: "open", Repro: other.Start})
	if r := b.Do(Request{Op: "check", Repro: c.Start}); !strings.Contains(r.Error, "not this challenge") {
		t.Fatalf("judged %s as %s: %+v", other.Name, c.Name, r)
	}
	var rp harness.Repro
	_ = json.Unmarshal([]byte(c.Start), &rp)
	do(t, b, Request{Op: "open", Seed: fmt.Sprint(rp.Opts.Seed), Mutation: c.Name})
	if r := b.Do(Request{Op: "check", Repro: c.Start}); r.Error == "" {
		t.Fatal("judged an Explore run with the seed's own faults")
	}
}
