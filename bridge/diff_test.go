package bridge

import (
	"strings"
	"testing"
)

// The diff op compares the run on screen (its trace hash must match the open
// run's) with correct code on the same fault schedule.
func TestBridge_Diff(t *testing.T) {
	for _, faults := range []string{"seed", "manual"} {
		b := New()
		open := do(t, b, Request{Op: "open", Seed: "151", Mutation: "commit-prev-term", Faults: faults})
		d := do(t, b, Request{Op: "diff"}).Diff
		if d == nil {
			t.Fatal("no diff")
		}
		if d.MutatedResult.TraceHash != open.Run.Result.TraceHash {
			t.Fatalf("%s: diff ran another run: hash %s, open run %s", faults, d.MutatedResult.TraceHash, open.Run.Result.TraceHash)
		}
		// With no faults this bug never fires: the runs are identical.
		if d.Same != (faults == "manual") {
			t.Fatalf("%s: same = %v", faults, d.Same)
		}
		if d.Same {
			if d.MutatedEvents != d.CorrectEvents || d.MutatedResult.TraceHash != d.CorrectResult.TraceHash {
				t.Fatalf("identical runs with different ends: %+v", d)
			}
			continue
		}
		if len(d.Mutated) == 0 || d.Mutated[0].Step != d.Step || len(d.Common) == 0 || d.Common[len(d.Common)-1].Step > d.Step {
			t.Fatalf("%s: malformed diff %+v", faults, d)
		}
		if d.Index > d.MutatedEvents || d.Index > d.CorrectEvents {
			t.Fatalf("%s: index %d past the ends (%d, %d)", faults, d.Index, d.MutatedEvents, d.CorrectEvents)
		}
	}
	b := New()
	do(t, b, Request{Op: "open", Seed: "151"})
	if r := b.Do(Request{Op: "diff"}); !strings.Contains(r.Error, "no mutation") {
		t.Fatalf("diff of correct code: %+v", r)
	}
}
