package bridge

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"raftlab/harness"
)

// Faults added from the page (docs/design/P2-browser.md, "Clicked faults").
// Every edit turns the run into an explicit schedule, changes a copy of it,
// and reopens; the rules below keep everything before the cursor as it was.
//
//  1. A new fault starts at Now()+1ns, after every event at the cursor's time.
//  2. The schedule stays sorted by time (a new fault goes after equal times),
//     and the recorded "stop" entry stays.
//  3. No new faults once virtual time reaches Options.Duration: the settle
//     period stays quiet, as the Progress check needs.
//  4. Ending a fault sets Dur = Now()+1ns - At. Fault timers are scheduled
//     when the fault fires, so this only moves an event after the cursor.
//  5. Network faults do not stack (Network.Heal clears every blocked link);
//     the page draws links from Sim.Blocked, never from the schedule.
//  6. Removing a fault that already fired changes history: the run is
//     re-executed to the same virtual time, and HistoryFrom says from when.
//  7. At most MaxFaults faults in a run, the seed's own included (Validate).
//
// Only a fault whose effect is still on can be ended (live, below): at
// Options.Duration the harness heals everything, a partition's heal lifts
// every cut link, and a later pause or slow spike overwrites an earlier one.

func (b *Bridge) fault(r Request) Response {
	s := b.s
	now := s.Now()
	o := s.Options()
	plan := b.plan.Clone()
	historyFrom := time.Duration(-1)
	switch r.Action {
	case "add":
		if r.Fault == nil {
			return Response{Error: "fault add: no fault"}
		}
		if s.Done() {
			return Response{Error: "the run has ended; go back to add a fault"}
		}
		if now >= o.Duration {
			return Response{Error: fmt.Sprintf("faults stop at t = %.3f s: the rest of the run is the quiet settle period, which the Progress check needs", o.Duration.Seconds())}
		}
		f, err := faultIn(*r.Fault, o.Nodes)
		if err != nil {
			return Response{Error: "fault add: " + err.Error()}
		}
		if f.Kind == harness.FaultCrash || f.Kind == harness.FaultPause {
			// A crash of a node that is down would do nothing (and leave no
			// restart to end), so it is refused, as is pausing a down node.
			for _, n := range s.Sim().Nodes() {
				if n.ID == f.Node && !n.Up {
					return Response{Error: fmt.Sprintf("fault add: n%d is down", f.Node)}
				}
			}
		}
		f.At = now + 1
		if f.Dur <= 0 {
			f.Dur = o.Duration - now // until ended, or until faults stop
		}
		i := len(plan.Faults)
		for i > 0 && (plan.Faults[i-1].At > f.At || plan.Faults[i-1].Kind == harness.FaultStop) {
			i-- // after equal times, but always before the stop entry
		}
		plan.Faults = slices.Insert(plan.Faults, i, f)
	case "end":
		i, f, err := planEntry(plan, r.Index)
		if err != nil {
			return Response{Error: "fault end: " + err.Error()}
		}
		if !slices.Contains(live(plan, o.Duration, s.Sim()), i) {
			return Response{Error: "fault end: that fault has no effect at the cursor"}
		}
		plan.Faults[i].Dur = now + 1 - f.At
	case "remove":
		i, f, err := planEntry(plan, r.Index)
		if err != nil {
			return Response{Error: "fault remove: " + err.Error()}
		}
		if f.At <= now {
			historyFrom = f.At
		}
		plan.Faults = slices.Delete(plan.Faults, i, i+1)
	default:
		return Response{Error: fmt.Sprintf("fault: action %q, want add, end or remove", r.Action)}
	}
	o.Schedule = plan
	if err := Validate(o); err != nil {
		return Response{Error: "fault: " + err.Error()}
	}
	step, linkEngine := s.Step(), b.run.LinkEngine
	b.load(o, b.manual, false)
	b.run.LinkEngine = linkEngine // the prefix still came from that engine's link
	resp := Response{Run: b.run}
	if historyFrom >= 0 {
		b.s.RunUntil(now)
		h := int64(historyFrom)
		resp.HistoryFrom = &h
	} else {
		b.s.Goto(step)
	}
	resp.Snapshot = b.snapshot()
	// The link comes with the edit, so the page's URL and run change together.
	resp.Link = b.link().Link
	return resp
}

func planEntry(plan *harness.Schedule, index *int) (int, harness.Fault, error) {
	if index == nil {
		return 0, harness.Fault{}, fmt.Errorf("no index")
	}
	i := *index
	if i < 0 || i >= len(plan.Faults) {
		return 0, harness.Fault{}, fmt.Errorf("index %d: the run has %d schedule entries", i, len(plan.Faults))
	}
	f := plan.Faults[i]
	if f.Kind == harness.FaultNone || f.Kind == harness.FaultStop {
		return 0, harness.Fault{}, fmt.Errorf("entry %d (%s) is not a fault", i, f.Kind)
	}
	return i, f, nil
}

// live returns the indexes of the plan's faults whose effect is on at the
// simulator's current time, in plan order.
func live(plan *harness.Schedule, duration time.Duration, sm *harness.Sim) []int {
	out := []int{}
	now := sm.Now()
	if plan == nil || now >= duration {
		return out // healAll at Duration ended everything
	}
	down, pausedUntil := map[uint64]bool{}, map[uint64]time.Duration{}
	for _, n := range sm.Nodes() {
		down[n.ID], pausedUntil[n.ID] = !n.Up, n.PausedUntil
	}
	fs := plan.Faults
	// changed reports whether some other entry of a kind in kinds started
	// (start) or ended in (from, now].
	changed := func(i int, from time.Duration, start bool, match func(harness.Fault) bool) bool {
		for j, g := range fs {
			if j == i || !match(g) {
				continue
			}
			if start && g.At > from && g.At <= now {
				return true
			}
			if e := g.At + g.Dur; e > from && e <= now {
				return true
			}
		}
		return false
	}
	isPartition := func(g harness.Fault) bool { return g.Kind == harness.FaultPartition }
	newestCrash := map[uint64]int{}
	for i, f := range fs {
		if f.At > now || f.At+f.Dur <= now {
			continue
		}
		switch f.Kind {
		case harness.FaultCrash:
			if down[f.Node] {
				newestCrash[f.Node] = i
			}
		case harness.FaultPause:
			if pausedUntil[f.Node] == f.At+f.Dur {
				out = append(out, i)
			}
		case harness.FaultPartition:
			if !changed(i, f.At, true, isPartition) {
				out = append(out, i)
			}
		case harness.FaultOneWay:
			samePair := func(g harness.Fault) bool {
				return g.Kind == harness.FaultOneWay && g.Node == f.Node && g.Peer == f.Peer
			}
			if !changed(i, f.At, true, isPartition) && !changed(i, f.At, false, samePair) {
				out = append(out, i)
			}
		case harness.FaultSlow:
			isSlow := func(g harness.Fault) bool { return g.Kind == harness.FaultSlow }
			if sm.Slow() && !changed(i, f.At, false, isSlow) {
				out = append(out, i)
			}
		}
	}
	for _, i := range newestCrash {
		out = append(out, i)
	}
	slices.Sort(out)
	return out
}

// faultIn checks a fault from the page. At is set by the caller; Dur <= 0
// means open-ended.
func faultIn(f Fault, nodes int) (harness.Fault, error) {
	ok := func(id uint64) bool { return id >= 1 && id <= uint64(nodes) }
	out := harness.Fault{Kind: f.Kind, Dur: time.Duration(f.Dur)}
	switch f.Kind {
	case harness.FaultCrash, harness.FaultPause:
		if !ok(f.Node) {
			return out, fmt.Errorf("node %d out of range", f.Node)
		}
		out.Node = f.Node
	case harness.FaultOneWay:
		if !ok(f.Node) || !ok(f.Peer) || f.Node == f.Peer {
			return out, fmt.Errorf("link n%d -> n%d: want two different nodes", f.Node, f.Peer)
		}
		out.Node, out.Peer = f.Node, f.Peer
	case harness.FaultPartition:
		seen := map[uint64]bool{}
		for _, id := range append(slices.Clone(f.Side), f.Other...) {
			if !ok(id) || seen[id] {
				return out, fmt.Errorf("partition: node %d out of range or on both sides", id)
			}
			seen[id] = true
		}
		if len(f.Side) == 0 || len(f.Other) == 0 {
			return out, fmt.Errorf("partition: both sides need a node")
		}
		out.Side, out.Other = slices.Clone(f.Side), slices.Clone(f.Other)
		slices.Sort(out.Side)
		slices.Sort(out.Other)
	case harness.FaultSlow:
	default:
		return out, fmt.Errorf("kind %q, want crash, pause, partition, oneway or slow", f.Kind)
	}
	if out.Dur > MaxRunTime {
		return out, fmt.Errorf("duration %v: at most %v", out.Dur, MaxRunTime)
	}
	return out, nil
}

func faultsOut(fs []harness.Fault) []Fault {
	out := make([]Fault, 0, len(fs))
	for _, f := range fs {
		out = append(out, Fault{At: int64(f.At), Kind: f.Kind, Node: f.Node, Peer: f.Peer,
			Side: f.Side, Other: f.Other, Dur: int64(f.Dur)})
	}
	return out
}

// link returns the share link of the run at the cursor.
func (b *Bridge) link() Response {
	o, step := b.s.Options(), b.s.Step()
	var frag string
	if b.readable {
		frag = readableLink(o, b.manual, step)
	} else {
		enc, err := EncodeLink(o, b.run.Result.Property, b.manual)
		if err != nil {
			return Response{Error: "link: " + err.Error()}
		}
		frag = withStep(enc, step)
	}
	return Response{Link: &LinkInfo{Fragment: frag, Chars: len(frag), Step: step}}
}

// repro returns the run as a repro file, for raftlab-debug -repro.
func (b *Bridge) repro() Response {
	o := b.s.Options()
	if o.Schedule == nil {
		o.Schedule = b.plan.Clone() // the seed's own faults, explicit
	}
	o.Sink, o.TraceLog = nil, false
	rp := harness.Repro{Version: harness.ReproVersion, Expect: b.run.Result.Property,
		Note: "saved from the raftlab site (engine " + Engine + ")", Opts: o}
	js, err := json.MarshalIndent(rp, "", "  ")
	if err != nil {
		return Response{Error: "repro: " + err.Error()}
	}
	return Response{Repro: string(js) + "\n"}
}
