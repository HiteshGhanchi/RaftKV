package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"raftlab/mutate"
)

func write(t *testing.T, name string, v any) string {
	t.Helper()
	b, _ := json.Marshal(v)
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// readFailure takes the lowest failing seed and its property name, even when
// the violation text is a multi-line panic trace.
func TestReadFailure(t *testing.T) {
	path := write(t, "chaos.json", map[string]any{"Failures": []map[string]any{
		{"Seed": 40, "Violation": "LeaderCompleteness: new leader lacks entry", "Linearizability": "not checked"},
		{"Seed": 12, "Violation": "Panic: node 2: runtime error: index out of range\ngoroutine 1 [running]:\npanic({...})", "Linearizability": "not checked"},
		{"Seed": 90, "Violation": "", "Linearizability": "NOT linearizable"},
	}})
	prop, seed, ok := readFailure(path)
	if !ok || prop != "Panic" || seed != 12 {
		t.Fatalf("readFailure = %q %d %v, want Panic 12 true", prop, seed, ok)
	}
	lin := write(t, "lin.json", map[string]any{"Failures": []map[string]any{{"Seed": 3, "Violation": "", "Linearizability": "NOT linearizable"}}})
	if prop, seed, ok := readFailure(lin); !ok || prop != "Linearizability" || seed != 3 {
		t.Fatalf("readFailure = %q %d %v, want Linearizability 3 true", prop, seed, ok)
	}
	if _, _, ok := readFailure(filepath.Join(t.TempDir(), "missing")); ok {
		t.Fatal("missing report read as a failure")
	}
}

// A baseline kill counts only if this run's seed budget reaches the seed
// where it happened, for kills, timeouts and crashes alike; mutants are
// matched on id and description.
func TestRegressionsRespectTheSeedBudget(t *testing.T) {
	m := func(id string) mutate.Mutant { return mutate.Mutant{ID: id, Desc: "d" + id} }
	base := []result{
		{Mutant: m("a"), Compiles: true, Unit: "killed", Harness: "survived"},
		{Mutant: m("b"), Compiles: true, Unit: "survived", Harness: "killed", FirstSeed: 1200, KillSeedBound: 1200},
		{Mutant: m("c"), Compiles: true, Unit: "survived", Harness: "killed", FirstSeed: 40, KillSeedBound: 40},
		{Mutant: m("d"), Compiles: true, Unit: "survived", Harness: "timeout", KillSeedBound: 10000},
		{Mutant: m("e"), Compiles: true, Unit: "survived", Harness: "crash", KillSeedBound: 500},
	}
	path := write(t, "base.json", map[string]any{"mutants": base})
	survived := func(id string) result {
		return result{Mutant: m(id), Compiles: true, Unit: "survived", Harness: "survived"}
	}
	moved := survived("a")
	moved.Desc = "something else" // same id, different change: not the same mutant
	now := []result{survived("a"), survived("b"), survived("c"), survived("d"), survived("e"), moved}
	lost, unmatched := regressions(path, now, 500)
	want := []string{"a", "c", "e"}
	if len(lost) != len(want) || lost[0] != "a" || lost[1] != "c" || lost[2] != "e" {
		t.Fatalf("regressions = %v, want %v", lost, want)
	}
	if unmatched != 1 {
		t.Fatalf("unmatched = %d, want 1", unmatched)
	}
}

func TestLoadProgress(t *testing.T) {
	cfg := config{Pkg: "raft", Units: "./raft", K: 2000, K2: 10000, MemMB: 4096}
	path := filepath.Join(t.TempDir(), "p.jsonl")
	head, _ := json.Marshal(map[string]config{"config": cfg})
	a, _ := json.Marshal(result{Mutant: mutate.Mutant{ID: "a", Desc: "x"}, Compiles: true, Unit: "killed"})
	bt, _ := json.Marshal(result{Mutant: mutate.Mutant{ID: "b", Desc: "y"}, BuildTimeout: true})
	data := string(head) + "\n" + string(a) + "\n" + string(bt) + "\n" + `{"id":"c","comp`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	got := loadProgress(path, cfg)
	if len(got) != 1 || got["a|x"].Unit != "killed" {
		t.Fatalf("loadProgress = %v; want only a (b timed out building, c was cut short)", got)
	}
	if len(loadProgress(filepath.Join(t.TempDir(), "missing"), cfg)) != 0 {
		t.Fatal("missing file should mean nothing done")
	}
}

func TestPickShardCoversEveryMutantOnce(t *testing.T) {
	var ms []mutate.Mutant
	for i := range 10 {
		ms = append(ms, mutate.Mutant{ID: string(rune('a' + i))})
	}
	seen := map[string]int{}
	for i := 1; i <= 3; i++ {
		part, err := pickShard(ms, string(rune('0'+i))+"/3")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range part {
			seen[m.ID]++
		}
	}
	if len(seen) != 10 {
		t.Fatalf("shards covered %d of 10 mutants", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("%s in %d shards", id, n)
		}
	}
	for _, bad := range []string{"0/3", "4/3", "x", "1/0"} {
		if _, err := pickShard(ms, bad); err == nil {
			t.Errorf("pickShard(%q) accepted", bad)
		}
	}
}

// A command that outlives its time limit is killed together with its
// children (go test starts the test binary as a child process).
func TestRunKillsTheWholeProcessGroup(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "still-running")
	_, timedOut, _ := run(300*1e6, "sh", "-c", "(sleep 2; touch "+marker+") & sleep 5")
	if !timedOut {
		t.Fatal("expected a timeout")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("marker exists before the child could have run")
	}
	// Give an orphaned child time to act if it survived.
	_, _, _ = run(3*1e9, "sleep", "2.5")
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a child of the timed-out command kept running")
	}
}
