package bridge

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"raftlab/check"
	"raftlab/sim"
)

// MaxHistoryOps caps one history response; a long run with many clients has
// thousands of operations.
const MaxHistoryOps = 2000

// MaxVizBytes caps the Porcupine page sent to the browser.
const MaxVizBytes = 4 << 20

// MaxVizOps refuses the view before any work for histories that would be
// slow to check verbosely and too large to draw: seed 7's 215 operations
// make a 75 KB page, so 3,000 make roughly 1 MB.
const MaxVizOps = 3000

// opSteps links client operations to steps. A client runs one operation at a
// time, and each one starts with a client-call event and, if it gets an
// answer, ends with a client-ok event (harness/clients.go). So the k-th
// operation of a client in the history is its k-th call, and its answer is
// its k-th client-ok unless the operation never got one.
type opSteps struct {
	calls, oks map[int64][]uint64 // client -> steps
}

func (o *opSteps) see(e sim.Event) {
	if e.Kind != "client-call" && e.Kind != "client-ok" {
		return
	}
	cl := int64(-1)
	for _, a := range e.Attrs {
		if a.K == "client" {
			cl = a.V
		}
	}
	if e.Kind == "client-call" {
		o.calls[cl] = append(o.calls[cl], e.Step)
	} else {
		o.oks[cl] = append(o.oks[cl], e.Step)
	}
}

// history lists the shadow run's client operations, in call order, with the
// steps where each was called and answered.
func (b *Bridge) history() Response {
	h := b.shadow.History
	if h == nil {
		return Response{Error: "history: no run open"}
	}
	seen := map[int]int{} // client -> operations so far
	answered := map[int]int{}
	out := make([]ClientOp, 0, min(h.Len(), MaxHistoryOps))
	for _, op := range h.Ops() {
		k := seen[op.Client]
		seen[op.Client]++
		c := ClientOp{Client: op.Client, Op: op.Input.String(), Unknown: op.Output.Unknown, Call: int64(op.Call), Return: int64(op.Return)}
		if calls := b.opSteps.calls[int64(op.Client)]; k < len(calls) {
			c.CallStep = calls[k]
		}
		if !op.Output.Unknown {
			j := answered[op.Client]
			answered[op.Client]++
			if oks := b.opSteps.oks[int64(op.Client)]; j < len(oks) {
				c.ReturnStep = oks[j]
			}
			if op.Input.Kind == check.Get {
				c.Result = strconv.Quote(op.Output.Value)
			} else {
				c.Result = "ok"
			}
		}
		out = append(out, c)
	}
	// The history is in the order operations finished; show them by call.
	sortOps(out)
	total, unknown := len(out), 0
	for _, op := range out {
		if op.Unknown {
			unknown++
		}
	}
	if total > MaxHistoryOps {
		out = out[:MaxHistoryOps]
	}
	return Response{History: &HistoryInfo{Ops: out, Total: total, Unknown: unknown, Linearizability: string(b.shadow.Linearizability)}}
}

func sortOps(ops []ClientOp) {
	// Stable, so operations called at the same instant keep a fixed order.
	slices.SortStableFunc(ops, func(a, b ClientOp) int {
		if c := cmp.Compare(a.Call, b.Call); c != 0 {
			return c
		}
		return cmp.Compare(a.Client, b.Client)
	})
}

// viz is Porcupine's own view of the shadow run's history (W9), for a
// sandboxed iframe on the page.
func (b *Bridge) viz() Response {
	h := b.shadow.History
	if h == nil {
		return Response{Error: "viz: no run open"}
	}
	if h.Len() > MaxVizOps {
		return Response{Error: fmt.Sprintf("viz: %d operations are too many to draw here (at most %d); use raftlab-chaos -viz", h.Len(), MaxVizOps)}
	}
	var sb strings.Builder
	if err := h.VisualizeTo(&sb, b.s.Options().CheckTimeout); err != nil {
		return Response{Error: "viz: " + err.Error()}
	}
	if sb.Len() > MaxVizBytes {
		return Response{Error: "viz: the history view is too large to show here; use raftlab-chaos -viz"}
	}
	return Response{Viz: sb.String()}
}
