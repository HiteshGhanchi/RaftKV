package bridge

import (
	"strings"
	"testing"

	"raftlab/harness"
	"raftlab/sim"
)

// Each operation's steps point at its own client-call and client-ok events:
// same client, same virtual time as the history records.
func TestBridge_HistorySteps(t *testing.T) {
	for _, req := range []Request{
		{Op: "open", Seed: "151", Mutation: "commit-prev-term"}, // stops at a violation
		{Op: "open", Seed: "7"},                                 // runs to the end
		{Op: "open", Seed: "9"},                                 // ends with an unanswered operation
	} {
		b := New()
		do(t, b, req)
		h := do(t, b, Request{Op: "history"}).History
		if h == nil || len(h.Ops) == 0 || h.Total != len(h.Ops) {
			t.Fatalf("seed %s: history %+v", req.Seed, h)
		}
		type key struct {
			step uint64
			kind string
		}
		at := map[key]sim.Event{}
		o := b.s.Options()
		o.Schedule = b.plan.Clone()
		o.Sink = func(e sim.Event) {
			if e.Kind == "client-call" || e.Kind == "client-ok" {
				at[key{e.Step, e.Kind}] = e
			}
		}
		harness.Run(o)
		client := func(e sim.Event) int64 {
			for _, a := range e.Attrs {
				if a.K == "client" {
					return a.V
				}
			}
			return -1
		}
		unknown := 0
		for i, op := range h.Ops {
			if i > 0 && op.Call < h.Ops[i-1].Call {
				t.Fatalf("seed %s: operations not in call order at %d", req.Seed, i)
			}
			c, ok := at[key{op.CallStep, "client-call"}]
			if !ok || int64(c.At) != op.Call || client(c) != int64(op.Client) {
				t.Fatalf("seed %s: op %d %+v: call step points at %+v", req.Seed, i, op, c)
			}
			if op.Unknown {
				unknown++
				if op.ReturnStep != 0 || op.Result != "" {
					t.Fatalf("unknown op with an answer: %+v", op)
				}
				continue
			}
			r, ok := at[key{op.ReturnStep, "client-ok"}]
			if !ok || int64(r.At) != op.Return || client(r) != int64(op.Client) || !strings.HasPrefix(r.Detail, op.Op) {
				t.Fatalf("seed %s: op %d %+v: return step points at %+v", req.Seed, i, op, r)
			}
		}
		if req.Seed == "9" && unknown == 0 {
			t.Fatal("seed 9 no longer has an unanswered operation; pick another seed so this case stays tested")
		}
		if unknown != b.shadow.Unknown || h.Unknown != unknown {
			t.Fatalf("seed %s: %d unknown ops, the run counted %d", req.Seed, unknown, b.shadow.Unknown)
		}
	}
}

// The view is Porcupine's whole page, self-contained.
func TestBridge_Viz(t *testing.T) {
	b := New()
	do(t, b, Request{Op: "open", Seed: "7"})
	v := do(t, b, Request{Op: "viz"}).Viz
	if !strings.HasPrefix(v, "<!doctype html>") || !strings.Contains(v, "render(data)") || strings.Contains(v, "<script src") {
		t.Fatalf("viz is not a self-contained page: %.200s", v)
	}
	if r := New().Do(Request{Op: "viz"}); r.Error == "" {
		t.Fatal("viz with no run open")
	}
}
