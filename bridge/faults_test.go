package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"raftlab/harness"
	"raftlab/sim"
)

// do runs a request built from a Request value and fails the test on error.
func do(t *testing.T, b *Bridge, r Request) Response {
	t.Helper()
	resp := b.Do(r)
	if resp.Error != "" {
		js, _ := json.Marshal(r)
		t.Fatalf("%s: %s", js, resp.Error)
	}
	return resp
}

// prefix copies the events up to the cursor, for comparing two executions.
func prefix(b *Bridge) []sim.Event {
	return append([]sim.Event(nil), b.s.Events()...)
}

func samePrefix(t *testing.T, what string, before []sim.Event, b *Bridge) {
	t.Helper()
	samePrefixExcept(t, what, before, b, nil)
}

// samePrefixExcept allows one known difference: ok(before, after) true.
func samePrefixExcept(t *testing.T, what string, before []sim.Event, b *Bridge, ok func(a, b sim.Event) bool) {
	t.Helper()
	after := b.s.Events()
	if len(after) < len(before) {
		t.Fatalf("%s: %d events after the edit, %d before", what, len(after), len(before))
	}
	for i := range before {
		if !reflect.DeepEqual(before[i], after[i]) && (ok == nil || !ok(before[i], after[i])) {
			t.Fatalf("%s: event %d changed:\n before %+v\n after  %+v", what, i, before[i], after[i])
		}
	}
}

// testFault picks a fault of each kind, by n.
func testFault(n, nodes int) Fault {
	node := uint64(n%nodes + 1)
	switch n % 5 {
	case 0:
		return Fault{Kind: "crash", Node: node}
	case 1:
		return Fault{Kind: "pause", Node: node, Dur: int64(200 * time.Millisecond)}
	case 2:
		var other []uint64
		for id := 1; id <= nodes; id++ {
			if uint64(id) != node {
				other = append(other, uint64(id))
			}
		}
		return Fault{Kind: "partition", Side: []uint64{node}, Other: other}
	case 3:
		return Fault{Kind: "oneway", Node: node, Peer: uint64((n+1)%nodes + 1)}
	default:
		return Fault{Kind: "slow"}
	}
}

func corpus(t *testing.T) []string {
	t.Helper()
	files, _ := filepath.Glob("../harness/testdata/schedules/*.json")
	if len(files) == 0 {
		t.Fatal("no corpus repros")
	}
	var texts []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(b))
	}
	return texts
}

// Design test 3: a fault added at the cursor leaves every event up to the
// cursor as it was, for seeds in both modes and for the corpus repros.
func TestBridge_FaultAddKeepsPrefix(t *testing.T) {
	seeds := 300
	if testing.Short() {
		seeds = 30
	}
	type open struct {
		name string
		req  Request
	}
	var runs []open
	for s := 1; s <= seeds; s++ {
		mode := "seed"
		if s%3 == 0 {
			mode = "manual"
		}
		runs = append(runs, open{fmt.Sprintf("seed %d %s", s, mode), Request{Op: "open", Seed: fmt.Sprint(s), Faults: mode}})
	}
	for i, text := range corpus(t) {
		runs = append(runs, open{fmt.Sprintf("corpus %d", i), Request{Op: "open", Repro: text}})
	}
	tested := 0
	for n, r := range runs {
		b := New()
		run := do(t, b, r.req).Run
		at := run.Duration * int64(n%9+1) / 10
		do(t, b, Request{Op: "gotoTime", T: at})
		if b.s.Done() || b.s.Now() >= time.Duration(run.Duration) {
			continue // the run ended (a violation) before that time
		}
		before, step := prefix(b), b.s.Step()
		f := testFault(n, run.Nodes)
		if (f.Kind == "crash" || f.Kind == "pause") && !b.snapshot().Nodes[f.Node-1].Up {
			f = Fault{Kind: "slow"} // a down node cannot crash or pause again
		}
		resp := do(t, b, Request{Op: "fault", Action: "add", Fault: &f})
		if resp.Snapshot.Step != step || resp.HistoryFrom != nil {
			t.Fatalf("%s: cursor moved from step %d to %d", r.name, step, resp.Snapshot.Step)
		}
		samePrefix(t, r.name+" add "+f.Kind, before, b)
		if !resp.Run.Edited {
			t.Fatalf("%s: an edited run is not marked edited", r.name)
		}
		tested++
	}
	if tested < len(runs)/2 {
		t.Fatalf("only %d of %d runs reached a cursor before their end", tested, len(runs))
	}
}

// Design test 4: the seed's own faults as an explicit schedule (stop entry
// kept) replay the seed exactly.
func TestBridge_ConvertedScheduleReplaysSeed(t *testing.T) {
	for s := uint64(1); s <= 100; s++ {
		b := New()
		run := do(t, b, Request{Op: "open", Seed: fmt.Sprint(s)}).Run
		o := harness.DefaultOptions(s)
		o.Schedule = b.plan.Clone()
		if got := harness.Run(o); fmt.Sprint(got.TraceHash) != run.Result.TraceHash {
			t.Fatalf("seed %d: explicit schedule hash %d, seed hash %s", s, got.TraceHash, run.Result.TraceHash)
		}
		if len(run.Plan) != len(b.plan.Faults) {
			t.Fatalf("seed %d: plan has %d entries, the bridge %d", s, len(run.Plan), len(b.plan.Faults))
		}
	}
}

// Design test 5: ending a fault now keeps the prefix, for each kind, both for
// faults added on the page and for the seed's own faults.
func TestBridge_EndFaultKeepsPrefix(t *testing.T) {
	for n := 0; n < 40; n++ {
		b := New()
		run := do(t, b, Request{Op: "open", Seed: fmt.Sprint(n + 1), Faults: "manual"}).Run
		do(t, b, Request{Op: "gotoTime", T: run.Duration / 5})
		f := testFault(n, run.Nodes)
		f.Dur = 0 // open-ended
		do(t, b, Request{Op: "fault", Action: "add", Fault: &f})
		resp := do(t, b, Request{Op: "gotoTime", T: run.Duration / 2})
		if resp.Snapshot.State != "running" {
			continue
		}
		before := prefix(b)
		idx := -1
		for i, p := range b.run.Plan {
			if p.Kind == f.Kind {
				idx = i
			}
		}
		do(t, b, Request{Op: "fault", Action: "end", Index: &idx})
		samePrefixExcept(t, fmt.Sprintf("end %s (n=%d)", f.Kind, n), before, b, pauseUntil(b, idx))
		if d := time.Duration(b.run.Plan[idx].Dur); time.Duration(b.run.Plan[idx].At)+d != b.s.Now()+1 {
			t.Fatalf("end %s: fault now ends at %v, want %v", f.Kind, time.Duration(b.run.Plan[idx].At)+d, b.s.Now()+1)
		}
	}
	// The seed's own faults: end whatever is in effect at the cursor.
	ended := map[string]bool{}
	for s := 1; s <= 60 && len(ended) < 5; s++ {
		b := New()
		run := do(t, b, Request{Op: "open", Seed: fmt.Sprint(s)}).Run
		for _, at := range []int64{run.Duration / 4, run.Duration / 2, run.Duration * 3 / 4} {
			if resp := do(t, b, Request{Op: "gotoTime", T: at}); resp.Snapshot.State != "running" {
				break
			}
			for _, i := range b.snapshot().Live {
				p := b.run.Plan[i]
				if ended[p.Kind] {
					continue
				}
				before := prefix(b)
				do(t, b, Request{Op: "fault", Action: "end", Index: &i})
				samePrefixExcept(t, fmt.Sprintf("seed %d end %s", s, p.Kind), before, b, pauseUntil(b, i))
				ended[p.Kind] = true
				break
			}
		}
	}
	if len(ended) < 5 {
		t.Fatalf("ended seed faults of kinds %v, want all five", ended)
	}
}

// pauseUntil allows the one recorded difference ending a pause makes: the
// pause event carries the planned end ("until"), which is what was edited.
// The pause only acts through comparisons with the clock and deliveries
// deferred to its end, which are scheduled after the cursor, so nothing the
// nodes did before the cursor changes.
func pauseUntil(b *Bridge, idx int) func(x, y sim.Event) bool {
	f := b.run.Plan[idx]
	return func(x, y sim.Event) bool {
		if x.Kind != "pause" || x.Node != f.Node || x.At != time.Duration(f.At) || len(x.Attrs) != 1 || len(y.Attrs) != 1 {
			return false
		}
		x.Attrs, y.Attrs = nil, nil
		return reflect.DeepEqual(x, y) && f.At+f.Dur == int64(b.s.Now())+1
	}
}

// Removing a fault that already fired re-executes to the same time.
func TestBridge_RemovePastFaultReportsHistory(t *testing.T) {
	b := New()
	run := do(t, b, Request{Op: "open", Seed: "3"}).Run
	do(t, b, Request{Op: "gotoTime", T: run.Duration / 2})
	now := b.s.Now()
	idx := -1
	for i, p := range run.Plan {
		if p.Kind != "none" && p.Kind != "stop" && time.Duration(p.At) < now {
			idx = i
			break
		}
	}
	resp := do(t, b, Request{Op: "fault", Action: "remove", Index: &idx})
	if resp.HistoryFrom == nil || *resp.HistoryFrom != run.Plan[idx].At {
		t.Fatalf("historyFrom %v, want %d", resp.HistoryFrom, run.Plan[idx].At)
	}
	if b.s.Now() > now || len(resp.Run.Plan) != len(run.Plan)-1 {
		t.Fatalf("now %v (was %v), plan %d entries (was %d)", b.s.Now(), now, len(resp.Run.Plan), len(run.Plan))
	}
}

// Design test 6: no faults once faults stop, at most MaxFaults, and bad faults.
func TestBridge_FaultRejected(t *testing.T) {
	b := New()
	run := do(t, b, Request{Op: "open", Seed: "1", Faults: "manual"}).Run
	do(t, b, Request{Op: "gotoTime", T: run.Duration + 1})
	r := b.Do(Request{Op: "fault", Action: "add", Fault: &Fault{Kind: "slow"}})
	if !strings.Contains(r.Error, "settle") {
		t.Fatalf("after faults stop: %q", r.Error)
	}
	do(t, b, Request{Op: "goto", Step: 10})
	for _, f := range []Fault{{Kind: "crash", Node: 9}, {Kind: "oneway", Node: 1, Peer: 1}, {Kind: "partition", Side: []uint64{1}, Other: []uint64{1, 2}}, {Kind: "stop"}} {
		if r := b.Do(Request{Op: "fault", Action: "add", Fault: &f}); r.Error == "" {
			t.Fatalf("accepted %+v", f)
		}
	}
	zero := 0
	if r := b.Do(Request{Op: "fault", Action: "end", Index: &zero}); r.Error == "" {
		t.Fatal("ended a fault in an empty schedule")
	}
	if r := b.Do(Request{Op: "fault", Action: "remove"}); !strings.Contains(r.Error, "no index") {
		t.Fatalf("remove without an index: %q", r.Error)
	}
	for i := 0; i < MaxFaults; i++ {
		do(t, b, Request{Op: "fault", Action: "add", Fault: &Fault{Kind: "slow", Dur: 1}})
	}
	if r := b.Do(Request{Op: "fault", Action: "add", Fault: &Fault{Kind: "slow", Dur: 1}}); !strings.Contains(r.Error, "at most") {
		t.Fatalf("fault %d: %q", MaxFaults+1, r.Error)
	}
}

// Breakpoints survive a fault edit.
func TestBridge_FaultEditKeepsBreaks(t *testing.T) {
	b := New()
	do(t, b, Request{Op: "open", Seed: "1", Faults: "manual"})
	do(t, b, Request{Op: "breaks", Set: []string{"violation", "term > 3"}})
	do(t, b, Request{Op: "goto", Step: 100})
	do(t, b, Request{Op: "fault", Action: "add", Fault: &Fault{Kind: "crash", Node: 1}})
	if got := breakExprs(b.s); !reflect.DeepEqual(got, []string{"violation", "term > 3"}) {
		t.Fatalf("breaks after the edit: %v", got)
	}
}

// Live follows what the simulator does, not the schedule's time windows:
// a partition replaced by a later one, or anything after Duration, is over.
func TestBridge_LiveFollowsTheSimulator(t *testing.T) {
	for seed := 1; seed <= 40; seed++ {
		b := New()
		run := do(t, b, Request{Op: "open", Seed: fmt.Sprint(seed)}).Run
		for k := 1; k <= 10; k++ {
			snap := do(t, b, Request{Op: "gotoTime", T: run.Duration * int64(k) / 10}).Snapshot
			if snap.State != "running" {
				break
			}
			if k == 10 && len(snap.Live) != 0 {
				t.Fatalf("seed %d: %d faults live at Duration", seed, len(snap.Live))
			}
			parts, slow := 0, false
			for _, i := range snap.Live {
				switch f := run.Plan[i]; f.Kind {
				case "partition":
					parts++
				case "slow":
					slow = true
				case "crash":
					if snap.Nodes[f.Node-1].Up {
						t.Fatalf("seed %d: live crash of n%d, which is up", seed, f.Node)
					}
				}
			}
			if parts > 1 || (slow && !snap.Links.Slow) {
				t.Fatalf("seed %d t=%d: %d live partitions, slow live %v vs network %v", seed, snap.T, parts, slow, snap.Links.Slow)
			}
			if parts == 1 && len(snap.Links.Blocked) == 0 {
				t.Fatalf("seed %d: a live partition with no cut links", seed)
			}
			for _, n := range snap.Nodes {
				if !n.Up && snap.T < run.Duration {
					found := false
					for _, i := range snap.Live {
						found = found || run.Plan[i].Kind == "crash" && run.Plan[i].Node == n.ID
					}
					if !found {
						t.Fatalf("seed %d: n%d is down with no live crash to end", seed, n.ID)
					}
				}
			}
		}
	}
}

// A crash of a node that is already down is refused; a new fault never
// lands after the stop entry.
func TestBridge_AddRules(t *testing.T) {
	b := New()
	run := do(t, b, Request{Op: "open", Seed: "2", Faults: "manual"}).Run
	do(t, b, Request{Op: "gotoTime", T: run.Duration / 4})
	do(t, b, Request{Op: "fault", Action: "add", Fault: &Fault{Kind: "crash", Node: 1}})
	do(t, b, Request{Op: "forward", N: 1})
	if r := b.Do(Request{Op: "fault", Action: "add", Fault: &Fault{Kind: "crash", Node: 1}}); !strings.Contains(r.Error, "down") {
		t.Fatalf("second crash of a down node: %q", r.Error)
	}
	b.plan = &harness.Schedule{Faults: []harness.Fault{{At: b.s.Now() + 1, Kind: "stop"}}}
	do(t, b, Request{Op: "fault", Action: "add", Fault: &Fault{Kind: "slow"}})
	if k := b.run.Plan[len(b.run.Plan)-1].Kind; k != "stop" {
		t.Fatalf("last entry is %q, want stop", k)
	}
}
