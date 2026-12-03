package mutate

import (
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

const sample = "testdata/sample/sample.go"

func TestEnumerateFindsEveryOperatorOnce(t *testing.T) {
	ms, err := EnumerateFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	ops := map[string]int{}
	ids := map[string]bool{}
	for _, m := range ms {
		ops[m.Op]++
		if ids[m.ID] {
			t.Fatalf("duplicate id %s", m.ID)
		}
		ids[m.ID] = true
		if m.Func == "T.String" {
			t.Fatalf("String methods must be skipped: %s", m.ID)
		}
		if m.Desc == "if t.mut.Has(1) -> if true" || m.Desc == "if t.mut.Has(1) -> if false" || strings.Contains(m.Desc, "t.n = -1") {
			t.Fatalf("a pure bug-zoo switch was mutated: %s %s", m.ID, m.Desc)
		}
	}
	// Step has: if a<b&&b!=0 (if-true, if-false), < (boundary), && (logical),
	// != (negate), t.n++ (remove), t.n = a+1 (remove, off-by-one), a >= b
	// (boundary), t.n -= 2 (remove). Has has f&x != 0 (negate).
	// Commit adds: if term != cur && !mut.Has (if-true, if-false, != negate,
	// && logical) and t.n++ in the else branch of a pure switch (remove). The
	// pure switch's own body (t.n = 0) is skipped.
	want := map[string]int{OpIfTrue: 2, OpIfFalse: 2, OpBoundary: 2, OpLogical: 2, OpNegate: 3, OpRemove: 4, OpOffByOne: 1}
	for op, n := range want {
		if ops[op] != n {
			t.Errorf("%s: %d sites, want %d (all: %v)", op, ops[op], n, ops)
		}
	}
	if len(ms) != 16 {
		t.Errorf("%d mutants, want 16", len(ms))
	}
	for _, m := range ms {
		if m.Func == "Commit" && strings.Contains(m.Desc, "t.n = 0") {
			t.Fatalf("the body of a pure bug-zoo switch was mutated: %s", m.ID)
		}
	}
}

func TestEnumerationIsDeterministic(t *testing.T) {
	a, err := Enumerate("../raft")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Enumerate("../raft")
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("%d and %d mutants", len(a), len(b))
	}
	for i := range a {
		if a[i].ID != b[i].ID {
			t.Fatalf("order differs at %d: %s vs %s", i, a[i].ID, b[i].ID)
		}
	}
}

// Every mutant applies to source that still parses, differs from the
// original, and leaves the file on disk untouched.
func TestApplyProducesParsableChangedSource(t *testing.T) {
	orig, _ := os.ReadFile(sample)
	ms, _ := EnumerateFile(sample)
	seen := map[string]bool{}
	for _, m := range ms {
		out, err := Apply(m)
		if err != nil {
			t.Fatalf("%s: %v", m.ID, err)
		}
		if _, err := parser.ParseFile(token.NewFileSet(), "x.go", out, 0); err != nil {
			t.Fatalf("%s: mutated source does not parse: %v", m.ID, err)
		}
		if string(out) == string(orig) {
			t.Fatalf("%s: Apply returned the original source", m.ID)
		}
		if seen[string(out)] {
			t.Fatalf("%s: same output as another mutant", m.ID)
		}
		seen[string(out)] = true
	}
	now, _ := os.ReadFile(sample)
	if string(now) != string(orig) {
		t.Fatal("Apply modified the file on disk")
	}
}

func TestApplyBoundaryInIsUpToDate(t *testing.T) {
	ms, err := EnumerateFile("../raft/log.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.Func == "raftLog.isUpToDate" && m.Op == OpBoundary && strings.Contains(m.Desc, "lastIndex >= l.lastIndex()") {
			out, err := Apply(m)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(out), "lastIndex > l.lastIndex()") {
				t.Fatalf("mutant %s did not flip >= to >", m.ID)
			}
			return
		}
	}
	t.Fatal("isUpToDate boundary mutant not found")
}

// The description shows the operator that Apply actually changes, also in a
// chain like a && b && c.
func TestDescriptionMatchesTheAppliedChange(t *testing.T) {
	ms, _ := EnumerateFile(sample)
	for _, m := range ms {
		if m.Op != OpLogical || m.Func != "Step" {
			continue
		}
		out, err := Apply(m)
		if err != nil {
			t.Fatal(err)
		}
		_, after, ok := strings.Cut(m.Desc, " -> ")
		if !ok || !strings.Contains(strings.Join(strings.Fields(string(out)), " "), after) {
			t.Fatalf("%s: description %q not found in the mutated source", m.ID, m.Desc)
		}
	}
}
