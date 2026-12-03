package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"raftlab/mutate"
)

func TestParseFailure(t *testing.T) {
	cases := []struct {
		out, prop string
		seed      uint64
	}{
		{"seed=16 FAIL mutations=none violation=Progress: no client operation completed history=not checked\n", "Progress", 16},
		{"seed=3 FAIL mutations=none violation=none history=NOT linearizable ops=1\n", "Linearizability", 3},
		{"x\nseed=9 FAIL mutations=none violation=LeaderCompleteness: new leader history=not checked\n", "LeaderCompleteness", 9},
		{"panic: runtime error: index out of range\n", "panic: runtime error: index out of range", 0},
	}
	for _, c := range cases {
		prop, seed := parseFailure(c.out)
		if prop != c.prop || seed != c.seed {
			t.Errorf("parseFailure(%q) = %q, %d; want %q, %d", c.out, prop, seed, c.prop, c.seed)
		}
	}
}

func TestRegressionsRespectTheSeedBudget(t *testing.T) {
	m := func(id string) mutate.Mutant { return mutate.Mutant{ID: id} }
	base := []result{
		{Mutant: m("a"), Compiles: true, Unit: "killed", Harness: "survived"},
		{Mutant: m("b"), Compiles: true, Unit: "survived", Harness: "killed", FirstSeed: 1200},
		{Mutant: m("c"), Compiles: true, Unit: "survived", Harness: "killed", FirstSeed: 40},
	}
	b, _ := json.Marshal(map[string]any{"mutants": base})
	path := filepath.Join(t.TempDir(), "base.json")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	now := []result{
		{Mutant: m("a"), Compiles: true, Unit: "survived", Harness: "survived"}, // lost a unit kill
		{Mutant: m("b"), Compiles: true, Unit: "survived", Harness: "survived"}, // killed only at seed 1200 before
		{Mutant: m("c"), Compiles: true, Unit: "survived", Harness: "survived"}, // lost a kill at seed 40
	}
	got := regressions(path, now, 500)
	if len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("regressions = %v, want [a c]", got)
	}
}

func TestLoadProgressSkipsCutLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.jsonl")
	a, _ := json.Marshal(result{Mutant: mutate.Mutant{ID: "a"}, Compiles: true, Unit: "killed"})
	if err := os.WriteFile(path, append(a, []byte("\n{\"id\":\"b\",\"comp")...), 0o644); err != nil {
		t.Fatal(err)
	}
	got := loadProgress(path)
	if len(got) != 1 || got["a"].Unit != "killed" {
		t.Fatalf("loadProgress = %v", got)
	}
	if len(loadProgress(filepath.Join(t.TempDir(), "missing"))) != 0 {
		t.Fatal("missing file should mean nothing done")
	}
}
