// Package bridge drives a debug.Session through JSON requests and responses.
// It is the engine behind the browser build (cmd/raftlab-wasm), but it is
// plain Go with no platform code, so the whole API is tested natively and the
// native driver produces the reference output for the native/wasm parity check.
//
// Like the simulator it must stay deterministic: no wall clock, no goroutines,
// no global randomness, sorted output. All timing happens on the JavaScript side.
package bridge

import (
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"raftlab/debug"
	"raftlab/harness"
	"raftlab/mutation"
	"raftlab/sim"
)

// Bridge holds at most one open session.
type Bridge struct {
	s   *debug.Session
	run *Run
	// plan is the run's whole fault schedule, explicit: the recorded schedule
	// of the shadow run for a seed's own faults, or the options' schedule.
	// Fault edits change a copy of it and reopen.
	plan     *harness.Schedule
	shadow   harness.Result // the shadow run of the open options
	opSteps  opSteps        // steps of each client's calls and answers in the shadow run
	manual   bool           // opened in Manual mode (no faults of its own)
	readable bool           // opened from a seed with default options and never edited
}

// New returns a bridge with no session open.
func New() *Bridge { return &Bridge{} }

// Handle runs one JSON request and returns the JSON response. It never panics
// on bad input: errors are reported in Response.Error.
func (b *Bridge) Handle(req []byte) []byte {
	var r Request
	var resp Response
	if err := json.Unmarshal(req, &r); err != nil {
		resp = Response{Error: "bad request: " + err.Error()}
	} else {
		resp = b.Do(r)
	}
	resp.API = API
	out, err := json.Marshal(resp)
	if err != nil {
		out, _ = json.Marshal(Response{API: API, Error: "encoding response: " + err.Error()})
	}
	return out
}

// Do runs one request.
func (b *Bridge) Do(r Request) (resp Response) {
	defer func() {
		// A request must never take the page down with it; report the panic.
		if p := recover(); p != nil {
			// The session may have stopped halfway through a step; drop it so
			// nothing runs on an inconsistent state. The page has to reopen.
			b.s, b.run = nil, nil
			resp = Response{Error: fmt.Sprintf("internal error in %q (run closed, reopen it): %v", r.Op, p)}
		}
	}()
	if r.Op == "version" {
		v := &Version{API: API, Engine: Engine, Go: runtime.Version()}
		for _, m := range mutation.All {
			v.Mutations = append(v.Mutations, Mutation{Name: m.Name, Rule: m.Rule})
		}
		return Response{Version: v}
	}
	if r.Op == "open" {
		return b.open(r)
	}
	if r.Op == "link" && r.Link != "" {
		// Parse only, for checking a link without opening it.
		l, err := ParseLink(r.Link)
		if err != nil {
			return Response{Error: err.Error()}
		}
		return Response{Link: &LinkInfo{Fragment: r.Link, Step: l.Step, Engine: l.Engine, Chars: len(r.Link)}}
	}
	if r.Op == "parity" {
		lines, err := Parity(r)
		if err != nil {
			return Response{Error: err.Error()}
		}
		return Response{Parity: lines}
	}
	if b.s == nil {
		return Response{Error: fmt.Sprintf("%q needs an open run", r.Op)}
	}
	s := b.s
	switch r.Op {
	case "forward":
		s.Forward(max(r.N, 1))
	case "back":
		s.Back(max(r.N, 1))
	case "goto":
		s.Goto(r.Step)
	case "until":
		s.RunUntil(time.Duration(r.T))
	case "gotoTime":
		if time.Duration(r.T) < s.Now() {
			s.Goto(0)
		}
		s.RunUntil(time.Duration(r.T))
	case "continue":
		hit := s.Continue()
		return Response{Snapshot: b.snapshot(), Hit: hit}
	case "breaks":
		s.ClearBreaks()
		var errs []string
		for _, e := range r.Set {
			if err := s.AddBreak(e); err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", e, err))
			}
		}
		return Response{Breaks: breakExprs(s), Errors: errs}
	case "holds":
	case "snapshot":
	case "node":
		return b.node(r.ID)
	case "events":
		return Response{Events: events(s.Events(), r.From, r.Limit, r.Kinds, r.Skip)}
	case "result":
		res := b.run.Result
		return Response{Result: &res}
	case "fault":
		return b.fault(r)
	case "link":
		return b.link()
	case "repro":
		return b.repro()
	case "check":
		return b.check(r)
	case "diff":
		return b.diff()
	case "history":
		return b.history()
	case "viz":
		return b.viz()
	default:
		return Response{Error: fmt.Sprintf("unknown op %q", r.Op)}
	}
	out := Response{Snapshot: b.snapshot()}
	// With expr, the answer also says whether it holds at the new step, so
	// the step and the verdict always describe the same moment.
	if r.Expr != "" {
		p, err := debug.Parse(r.Expr)
		if err != nil {
			return Response{Error: fmt.Sprintf("expr: %v", err)}
		}
		h := p(s)
		out.Holds = &h
	}
	return out
}

// Options turns an open request into harness options and checks them.
func Options(r Request) (harness.Options, error) {
	if r.Repro != "" {
		return ParseRepro(r.Repro)
	}
	seed, err := strconv.ParseUint(r.Seed, 10, 64)
	if err != nil {
		return harness.Options{}, fmt.Errorf("seed %q: want a decimal number", r.Seed)
	}
	o := harness.DefaultOptions(seed)
	if r.Swarm {
		o = harness.SwarmOptions(seed)
	}
	if r.Mutation != "" {
		m, err := mutation.Parse(r.Mutation)
		if err != nil {
			return harness.Options{}, err
		}
		o.Mutations = m
	}
	switch r.Faults {
	case "", "seed":
	case "manual":
		o.Schedule = &harness.Schedule{} // no faults at all; the page adds them
	default:
		return harness.Options{}, fmt.Errorf("faults %q: want \"seed\" or \"manual\"", r.Faults)
	}
	return o, nil
}

// ParseRepro reads the text of a repro file. Repros come from shared links
// and downloads, so they are untrusted: Validate bounds the work they can ask for.
func ParseRepro(text string) (harness.Options, error) {
	var rp harness.Repro
	if err := json.Unmarshal([]byte(text), &rp); err != nil {
		return harness.Options{}, fmt.Errorf("repro: %w", err)
	}
	if rp.Version != harness.ReproVersion {
		return harness.Options{}, fmt.Errorf("repro_version %d, want %d", rp.Version, harness.ReproVersion)
	}
	o := rp.Options()
	o.Sink, o.TraceLog = nil, false
	if err := Validate(o); err != nil {
		return harness.Options{}, fmt.Errorf("repro: %w", err)
	}
	return o, nil
}

// Limits on options from untrusted repros. They are far above anything the
// seeds use (DefaultOptions: 3 or 5 nodes, 4 clients, 6 s) and keep one run
// to seconds, so a bad link cannot hang the page.
const (
	MaxNodes   = 7
	MaxClients = 16
	MaxKeys    = 64
	MaxRunTime = 60 * time.Second
	MinTick    = time.Millisecond
	MaxFaults  = 200 // faults that do something, the seed's own included
	// MaxScheduleEntries bounds a schedule with its no-op ("none") entries.
	MaxScheduleEntries = 2*MaxFaults + 1
	MaxCheckTime       = 30 * time.Second
	MaxParity          = 10000
)

// Validate rejects options that would run for too long or that the harness
// does not support.
func Validate(o harness.Options) error {
	switch {
	case o.Nodes < 1 || o.Nodes > MaxNodes:
		return fmt.Errorf("nodes %d: want 1..%d", o.Nodes, MaxNodes)
	case o.Clients < 0 || o.Clients > MaxClients:
		return fmt.Errorf("clients %d: want 0..%d", o.Clients, MaxClients)
	case o.Keys < 1 || o.Keys > MaxKeys:
		return fmt.Errorf("keys %d: want 1..%d", o.Keys, MaxKeys)
	case o.Duration < 0 || o.Settle < 0 || o.Duration+o.Settle > MaxRunTime:
		return fmt.Errorf("duration %v + settle %v: want at most %v in total", o.Duration, o.Settle, MaxRunTime)
	case o.Tick < MinTick:
		return fmt.Errorf("tick %v: want at least %v", o.Tick, MinTick)
	case o.ElectionTick < 1 || o.ElectionTick > 1000:
		return fmt.Errorf("election tick %d: want 1..1000", o.ElectionTick)
	case o.MaxEntriesPerMsg < 0:
		return fmt.Errorf("max entries per message %d: want >= 0", o.MaxEntriesPerMsg)
	case o.ClientTimeout < 0 || o.CheckTimeout < 0 || o.CheckTimeout > MaxCheckTime:
		return fmt.Errorf("timeouts: client %v, check %v (at most %v)", o.ClientTimeout, o.CheckTimeout, MaxCheckTime)
	case o.Net.MinDelay < 0 || o.Net.MaxDelay < o.Net.MinDelay || o.Net.MaxDelay > time.Second:
		return fmt.Errorf("network delays %v..%v: want 0 <= min <= max <= 1s", o.Net.MinDelay, o.Net.MaxDelay)
	case !unit(o.Net.DropRate) || !unit(o.Net.DupRate) || !unit(o.Faults.LeaderBias) || !unit(o.Faults.ClockSkew):
		return fmt.Errorf("rates and probabilities must be in [0, 1]")
	case o.Faults.Interval != 0 && o.Faults.Interval < MinTick:
		return fmt.Errorf("fault interval %v: want 0 or at least %v", o.Faults.Interval, MinTick)
	}
	if o.Schedule != nil {
		if n := o.Schedule.Effective(); n > MaxFaults {
			return fmt.Errorf("%d faults: a run holds at most %d", n, MaxFaults)
		}
		if len(o.Schedule.Faults) > MaxScheduleEntries {
			return fmt.Errorf("%d schedule entries: want at most %d", len(o.Schedule.Faults), MaxScheduleEntries)
		}
		valid := func(id uint64) bool { return id >= 1 && id <= uint64(o.Nodes) }
		var last time.Duration
		for i, f := range o.Schedule.Faults {
			if f.At < last || f.At > MaxRunTime || f.Dur < 0 || f.Dur > MaxRunTime {
				return fmt.Errorf("fault %d: times out of order or out of range", i)
			}
			last = f.At
			if f.Kind == harness.FaultStop && i != len(o.Schedule.Faults)-1 {
				return fmt.Errorf("fault %d: the stop entry must be the last", i)
			}
			if f.Kind != harness.FaultPartition && len(f.Side)+len(f.Other) > 0 {
				return fmt.Errorf("fault %d: only a partition has sides", i)
			}
			if f.Kind == harness.FaultPartition {
				// Network.Partition blocks every pair across, so sides must be
				// sets of this cluster's nodes, or a link could ask for 10^10 blocks.
				seen := map[uint64]bool{}
				for _, id := range append(slices.Clone(f.Side), f.Other...) {
					if seen[id] {
						return fmt.Errorf("fault %d: node %d named twice in a partition", i, id)
					}
					seen[id] = true
				}
			}
			ids := append(append([]uint64{}, f.Side...), f.Other...)
			switch f.Kind {
			case harness.FaultCrash, harness.FaultPause:
				ids = append(ids, f.Node)
			case harness.FaultOneWay:
				ids = append(ids, f.Node, f.Peer)
			case harness.FaultPartition, harness.FaultSlow, harness.FaultNone, harness.FaultStop:
			default:
				return fmt.Errorf("fault %d: unknown kind %q", i, f.Kind)
			}
			for _, id := range ids {
				if !valid(id) {
					return fmt.Errorf("fault %d: node %d out of range", i, id)
				}
			}
		}
	}
	return nil
}

func unit(x float64) bool { return x >= 0 && x <= 1 }

func (b *Bridge) open(r Request) Response {
	var o harness.Options
	var err error
	manual, readable, engine := r.Faults == "manual", r.Repro == "" && !r.Swarm, ""
	if r.Link != "" {
		var l Link
		if l, err = ParseLink(r.Link); err == nil {
			o, manual, engine = l.Opts, l.Manual, l.Engine
			readable = engine == ""
		}
	} else {
		o, err = Options(r)
		if err == nil && r.Repro != "" {
			manual = o.Schedule != nil && o.Schedule.Effective() == 0
		}
	}
	if err != nil {
		return Response{Error: err.Error()}
	}
	b.load(o, manual, readable)
	if engine != "" && engine != Engine {
		b.run.LinkEngine = engine
	}
	return Response{Run: b.run, Snapshot: b.snapshot()}
}

// load opens a session for o and makes its shadow run. Breakpoints of the
// previous session carry over.
func (b *Bridge) load(o harness.Options, manual, readable bool) {
	// The shadow run goes to the end once, so the page knows the outcome up
	// front and can mark the timeline. Watching its events does not change it.
	var markers []Marker
	activity := make([]int, ActivityBuckets)
	end := o.Duration + o.Settle
	steps := opSteps{calls: map[int64][]uint64{}, oks: map[int64][]uint64{}}
	shadow := o
	shadow.Sink = func(e sim.Event) {
		steps.see(e)
		if m, ok := marker(e); ok {
			markers = append(markers, m)
		}
		if e.Kind == "deliver" && end > 0 {
			activity[min(ActivityBuckets-1, int(int64(e.At)*ActivityBuckets/int64(end)))]++
		}
	}
	res := harness.Run(shadow)
	plan := o.Schedule.Clone()
	if plan == nil {
		plan = res.Schedule.Clone() // the seed's own faults, as drawn
	}
	if plan == nil {
		plan = &harness.Schedule{}
	}
	run := &Run{
		Seed:      strconv.FormatUint(o.Seed, 10),
		Mutations: o.Mutations.String(),
		Manual:    manual,
		Edited:    !readable,
		Nodes:     o.Nodes,
		Clients:   o.Clients,
		Duration:  int64(o.Duration),
		Settle:    int64(o.Settle),
		End:       int64(o.Duration + o.Settle),
		Result:    result(res),
		Markers:   thin(markers, MaxMarkers),
		Activity:  activity,
	}
	if run.Markers == nil {
		run.Markers = []Marker{}
	}
	run.Plan = faultsOut(plan.Faults)
	var breaks []string
	if b.s != nil {
		breaks = breakExprs(b.s)
	}
	b.s, b.run, b.plan, b.manual, b.readable, b.shadow, b.opSteps = debug.Open(o), run, plan, manual, readable, res, steps
	for _, e := range breaks {
		_ = b.s.AddBreak(e) // they parsed before, so they parse again
	}
}

// marker picks the events the timeline shows.
func marker(e sim.Event) (Marker, bool) {
	m := Marker{Step: e.Step, T: int64(e.At), Node: e.Node, Detail: e.Detail}
	switch {
	case e.Kind == "role" && e.Detail == "Leader":
		m.Kind, m.Detail = "leader", ""
	case e.Kind == "crash" || e.Kind == "partition" || e.Kind == "block" || e.Kind == "slow" || e.Kind == "pause":
		// The events that apply a fault (harness/schedule.go apply), not the
		// scheduler's timer, which also fires for "none" and "stop".
		m.Kind, m.Detail = "fault", e.Kind
	case e.Kind == "violation":
		m.Kind = "violation"
	default:
		return Marker{}, false
	}
	return m, true
}

// thin keeps at most max markers spread evenly over the run, so a long run
// still shows its end. The violation is the last event of a failing run
// (the run stops there), so it is always kept.
func thin(ms []Marker, max int) []Marker {
	if len(ms) <= max {
		return ms
	}
	out := make([]Marker, 0, max)
	for i := 0; i < max-1; i++ {
		out = append(out, ms[i*(len(ms)-1)/(max-1)])
	}
	return append(out, ms[len(ms)-1])
}

func result(r harness.Result) Result {
	out := Result{
		Property:        harness.Property(r),
		Violation:       r.Violation,
		Linearizability: string(r.Linearizability),
		Steps:           r.Steps,
		TraceHash:       strconv.FormatUint(r.TraceHash, 10),
		Ops:             r.Ops,
		Completed:       r.Completed,
		Leaders:         r.Leaders,
	}
	if r.Schedule != nil {
		out.Faults = r.Schedule.Effective()
	}
	if r.Violation != "" {
		out.ViolationAt = int64(r.ViolationAt)
		// A safety violation stops the run, so the last step is where it
		// happened. Progress is only checked when the run finishes, after the
		// last step, so it has no step to mark.
		if out.Property != "Progress" {
			out.ViolationStep = r.Steps
		}
	}
	return out
}

func (b *Bridge) snapshot() *Snapshot {
	s := b.s
	sm := s.Sim()
	snap := &Snapshot{Step: s.Step(), T: int64(s.Now()), State: "running",
		Nodes: []Node{}, InFlight: []Message{}, Last: []Event{}}
	if v := sm.Violation(); v != "" {
		snap.State, snap.Violation = "violation", v
	} else if s.Done() {
		snap.State = "done"
	}
	for _, ns := range sm.Nodes() {
		n := Node{ID: ns.ID, Up: ns.Up, PausedUntil: int64(ns.PausedUntil), LogLen: len(ns.Log), LogTail: []LogEntry{}}
		if ns.Up {
			st := ns.Status
			n.Role, n.Term, n.Vote, n.Lead = st.State.String(), st.Term, st.Vote, st.Lead
			n.Commit, n.Applied, n.Last, n.Snap = st.Commit, st.Applied, st.LastIndex, st.SnapIndex
		}
		for _, e := range ns.Log[max(0, len(ns.Log)-TailLen):] {
			n.LogTail = append(n.LogTail, LogEntry{I: e.Index, T: e.Term, Noop: e.Noop, Size: e.Size})
		}
		snap.Nodes = append(snap.Nodes, n)
	}
	for _, m := range sm.InFlight() {
		snap.InFlight = append(snap.InFlight, Message{ID: m.ID, From: m.From, To: m.To,
			Sent: int64(m.SentAt), Arrive: int64(m.ArriveAt), Desc: m.Desc})
	}
	sort.Slice(snap.InFlight, func(i, j int) bool { return snap.InFlight[i].ID < snap.InFlight[j].ID })
	for _, e := range s.LastEvents() {
		snap.Last = append(snap.Last, event(e))
	}
	snap.Links = Links{Blocked: [][2]uint64{}, Slow: sm.Slow()}
	for _, l := range sm.Blocked() {
		snap.Links.Blocked = append(snap.Links.Blocked, [2]uint64{l[0], l[1]})
	}
	sched := sm.Schedule()
	snap.Faults = FaultsState{Schedule: faultsOut(sched)}
	snap.Live = live(b.plan, s.Options().Duration, sm)
	for _, f := range sched {
		if f.Kind != harness.FaultNone && f.Kind != harness.FaultStop {
			snap.Faults.Injected++
		}
	}
	return snap
}

func (b *Bridge) node(id uint64) Response {
	for _, ns := range b.s.Sim().Nodes() {
		if ns.ID == id {
			out := &NodeLog{ID: id, Log: []LogEntry{}}
			for _, e := range ns.Log {
				out.Log = append(out.Log, LogEntry{I: e.Index, T: e.Term, Noop: e.Noop, Size: e.Size})
			}
			return Response{Node: out}
		}
	}
	return Response{Error: fmt.Sprintf("no node %d", id)}
}

func event(e sim.Event) Event {
	out := Event{Step: e.Step, T: int64(e.At), Kind: e.Kind, Node: e.Node, Peer: e.Peer, Detail: e.Detail}
	if len(e.Attrs) > 0 {
		out.Attrs = make(map[string]int64, len(e.Attrs))
		for _, a := range e.Attrs {
			out.Attrs[a.K] = a.V
		}
	}
	return out
}

// MaxEventsPage caps one events response; the full stream is megabytes.
const MaxEventsPage = 1000

func events(all []sim.Event, from, limit int, kinds, skip []string) *Events {
	if limit <= 0 || limit > MaxEventsPage {
		limit = MaxEventsPage
	}
	want, drop := map[string]bool{}, map[string]bool{}
	for _, k := range kinds {
		want[k] = true
	}
	for _, k := range skip {
		drop[k] = true
	}
	keep := func(e sim.Event) bool { return (len(want) == 0 || want[e.Kind]) && !drop[e.Kind] }
	out := &Events{Total: len(all), Events: []Event{}}
	if from < 0 {
		// The last -from matching events, oldest first.
		n := min(-from, limit)
		i := len(all) - 1
		for ; i >= 0 && len(out.Events) < n; i-- {
			if keep(all[i]) {
				out.Events = append(out.Events, event(all[i]))
			}
		}
		out.From = i + 1
		for a, b := 0, len(out.Events)-1; a < b; a, b = a+1, b-1 {
			out.Events[a], out.Events[b] = out.Events[b], out.Events[a]
		}
		return out
	}
	out.From = from
	for i := from; i < len(all) && len(out.Events) < limit; i++ {
		if keep(all[i]) {
			out.Events = append(out.Events, event(all[i]))
		}
	}
	return out
}

func breakExprs(s *debug.Session) []string {
	out := []string{}
	for _, b := range s.Breaks() {
		out = append(out, b.Expr)
	}
	return out
}

// Parity runs seeds and repros to the end and returns one line per run:
// "<name> <trace hash> <steps> <property or ok> <linearizability>". The native
// and the WebAssembly builds must print identical lines. The linearizability
// verdict is the one part that depends on a wall-clock timeout (Porcupine's);
// a timeout shows as "inconclusive_(checker_timed_out)", not as a divergence.
func Parity(r Request) ([]string, error) {
	start := uint64(1)
	if r.Start != "" {
		v, err := strconv.ParseUint(r.Start, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("start %q: want a decimal number", r.Start)
		}
		start = v
	}
	line := func(name string, res harness.Result) string {
		prop := harness.Property(res)
		if prop == "" {
			prop = "ok"
		}
		return strings.Join([]string{name, strconv.FormatUint(res.TraceHash, 10),
			strconv.FormatUint(res.Steps, 10), prop, strings.ReplaceAll(string(res.Linearizability), " ", "_")}, " ")
	}
	if r.Count < 0 || r.Count+len(r.Repros) > MaxParity {
		return nil, fmt.Errorf("parity: at most %d runs", MaxParity)
	}
	var out []string
	for i := 0; i < r.Count; i++ {
		seed := start + uint64(i)
		out = append(out, line("seed:"+strconv.FormatUint(seed, 10), harness.Run(harness.DefaultOptions(seed))))
	}
	for i, text := range r.Repros {
		o, err := ParseRepro(text)
		if err != nil {
			return nil, fmt.Errorf("repro %d: %w", i, err)
		}
		out = append(out, line(fmt.Sprintf("repro:%d", i), harness.Run(o)))
	}
	return out, nil
}

// DiffContext is how many events the diff op shows on each side of the
// first difference.
const DiffContext = 6

// diff compares the open run with the same options and fault schedule run
// with correct code (debug.Diff, as in raftlab-debug -diff).
func (b *Bridge) diff() Response {
	o := b.s.Options()
	if o.Mutations == 0 {
		return Response{Error: "diff: this run has no mutation to compare with correct code"}
	}
	o.Schedule = b.plan.Clone()
	o.Sink, o.TraceLog = nil, false
	c := o
	c.Mutations = 0
	d := debug.Diff(o, c, DiffContext)
	conv := func(es []sim.Event) []Event {
		out := make([]Event, 0, len(es))
		for _, e := range es {
			out = append(out, event(e))
		}
		return out
	}
	return Response{Diff: &Diff{
		Same: d.Same, Index: d.Index, Step: d.FirstStep,
		Common: conv(d.Common), Mutated: conv(d.A), Correct: conv(d.B),
		MutatedResult: result(d.ResA), CorrectResult: result(d.ResB),
		MutatedEvents: d.LenA, CorrectEvents: d.LenB,
	}}
}
