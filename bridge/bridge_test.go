package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"raftlab/debug"
	"raftlab/harness"
	"raftlab/mutation"
)

func call(t *testing.T, b *Bridge, req string) Response {
	t.Helper()
	var r Response
	if err := json.Unmarshal(b.Handle([]byte(req)), &r); err != nil {
		t.Fatalf("%s: bad response JSON: %v", req, err)
	}
	if r.API != API {
		t.Fatalf("%s: api %d, want %d", req, r.API, API)
	}
	return r
}

func mustOK(t *testing.T, b *Bridge, req string) Response {
	t.Helper()
	r := call(t, b, req)
	if r.Error != "" {
		t.Fatalf("%s: %s", req, r.Error)
	}
	return r
}

// The same commands through the bridge and directly on a debug.Session reach
// the same state.
func TestBridge_MatchesSession(t *testing.T) {
	b := New()
	mustOK(t, b, `{"op":"open","seed":"151","mutation":"commit-prev-term"}`)
	o := harness.DefaultOptions(151)
	o.Mutations = mutation.CommitPrevTerm
	s := debug.Open(o)

	steps := []struct {
		req string
		do  func()
	}{
		{`{"op":"forward","n":500}`, func() { s.Forward(500) }},
		{`{"op":"back","n":120}`, func() { s.Back(120) }},
		{`{"op":"goto","step":2000}`, func() { s.Goto(2000) }},
		{`{"op":"goto","step":10}`, func() { s.Goto(10) }},
		{`{"op":"until","t":"x"}`, nil}, // bad request: must not change state
		{`{"op":"forward"}`, func() { s.Forward(1) }},
	}
	for _, st := range steps {
		r := call(t, b, st.req)
		if st.do == nil {
			if r.Error == "" {
				t.Fatalf("%s: want an error", st.req)
			}
			continue
		}
		st.do()
		if r.Error != "" {
			t.Fatalf("%s: %s", st.req, r.Error)
		}
		if r.Snapshot.Step != s.Step() || r.Snapshot.T != int64(s.Now()) {
			t.Fatalf("%s: bridge at step %d t=%d, session at step %d t=%d", st.req, r.Snapshot.Step, r.Snapshot.T, s.Step(), s.Now())
		}
		for i, ns := range s.Sim().Nodes() {
			got := r.Snapshot.Nodes[i]
			if got.ID != ns.ID || got.Up != ns.Up || got.Term != ns.Status.Term || got.Commit != ns.Status.Commit || got.LogLen != len(ns.Log) {
				t.Fatalf("%s: node %d differs: %+v vs %+v", st.req, ns.ID, got, ns)
			}
		}
	}
	if b.s.Sim().TraceHash() != s.Sim().TraceHash() {
		t.Fatal("trace hashes differ")
	}
}

// The shadow run tells the page the outcome before the cursor gets there, and
// continuing to the violation lands on the step it announced.
func TestBridge_ShadowRunPredictsViolation(t *testing.T) {
	b := New()
	r := mustOK(t, b, `{"op":"open","seed":"151","mutation":"commit-prev-term"}`)
	if r.Run.Result.Property != "LeaderCompleteness" || r.Run.Result.ViolationStep == 0 {
		t.Fatalf("shadow result %+v, want a LeaderCompleteness violation", r.Run.Result)
	}
	if r.Snapshot.Step != 0 || r.Snapshot.State != "running" {
		t.Fatalf("a new run starts at step %d, state %s", r.Snapshot.Step, r.Snapshot.State)
	}
	mustOK(t, b, `{"op":"breaks","set":["violation"]}`)
	c := mustOK(t, b, `{"op":"continue"}`)
	if c.Hit != "violation" || c.Snapshot.State != "violation" || c.Snapshot.Step != r.Run.Result.ViolationStep {
		t.Fatalf("continue: hit %q state %s step %d, want the violation at step %d",
			c.Hit, c.Snapshot.State, c.Snapshot.Step, r.Run.Result.ViolationStep)
	}
}

// until runs every event up to a time and never past it.
func TestBridge_UntilDoesNotOvershoot(t *testing.T) {
	b := New()
	mustOK(t, b, `{"op":"open","seed":"7"}`)
	for _, ms := range []int64{3, 50, 51, 900} {
		tt := ms * 1_000_000
		r := mustOK(t, b, `{"op":"until","t":`+strconv.FormatInt(tt, 10)+`}`)
		if r.Snapshot.T > tt {
			t.Fatalf("until %d ms: clock at %d ns", ms, r.Snapshot.T)
		}
		next, ok := b.s.Sim().NextAt()
		if ok && next <= time.Duration(tt) {
			t.Fatalf("until %d ms: an event at %v was left unrun", ms, next)
		}
	}
	// gotoTime backwards re-executes and lands on the same state as going forward.
	fwd := mustOK(t, b, `{"op":"gotoTime","t":51000000}`)
	again := New()
	mustOK(t, again, `{"op":"open","seed":"7"}`)
	direct := mustOK(t, again, `{"op":"until","t":51000000}`)
	if fwd.Snapshot.Step != direct.Snapshot.Step {
		t.Fatalf("gotoTime back to 51 ms: step %d, fresh run: step %d", fwd.Snapshot.Step, direct.Snapshot.Step)
	}
}

// Manual mode injects no faults; seed mode records the seed's faults.
func TestBridge_ManualModeHasNoFaults(t *testing.T) {
	b := New()
	r := mustOK(t, b, `{"op":"open","seed":"3","faults":"manual"}`)
	if !r.Run.Manual || r.Run.Result.Faults != 0 {
		t.Fatalf("manual run: manual=%v faults=%d", r.Run.Manual, r.Run.Result.Faults)
	}
	s := mustOK(t, b, `{"op":"goto","step":1000000}`)
	if s.Snapshot.Faults.Injected != 0 {
		t.Fatalf("manual run injected %d faults", s.Snapshot.Faults.Injected)
	}
	r = mustOK(t, b, `{"op":"open","seed":"3"}`)
	if r.Run.Manual || r.Run.Result.Faults == 0 {
		t.Fatalf("seed run: manual=%v faults=%d", r.Run.Manual, r.Run.Result.Faults)
	}
}

// Opening a repro replays it exactly: same hash and property as harness.Run.
func TestBridge_OpensRepro(t *testing.T) {
	files, _ := filepath.Glob("../harness/testdata/schedules/*.json")
	if len(files) == 0 {
		t.Fatal("no corpus repros")
	}
	text, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	rp, err := harness.LoadRepro(files[0])
	if err != nil {
		t.Fatal(err)
	}
	req, _ := json.Marshal(Request{Op: "open", Repro: string(text)})
	b := New()
	r := mustOK(t, b, string(req))
	want := harness.Run(rp.Options())
	if r.Run.Result.TraceHash != strconv.FormatUint(want.TraceHash, 10) || r.Run.Result.Property != rp.Expect {
		t.Fatalf("repro: hash %s property %q, want %d %q", r.Run.Result.TraceHash, r.Run.Result.Property, want.TraceHash, rp.Expect)
	}
}

// Every uint64 that can exceed 2^53 travels as a string.
func TestBridge_HashesAreStrings(t *testing.T) {
	b := New()
	out := b.Handle([]byte(`{"op":"open","seed":"18446744073709551615"}`))
	var raw map[string]any
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatal(err)
	}
	run := raw["run"].(map[string]any)
	if _, ok := run["seed"].(string); !ok {
		t.Fatalf("seed is %T, want string", run["seed"])
	}
	if _, ok := run["result"].(map[string]any)["traceHash"].(string); !ok {
		t.Fatal("traceHash is not a string")
	}
}

func TestBridge_RejectsBadInput(t *testing.T) {
	b := New()
	for _, req := range []string{
		`not json`,
		`{"op":"forward"}`, // no run open
		`{"op":"open","seed":"-1"}`,
		`{"op":"open","seed":"1","mutation":"no-such-bug"}`,
		`{"op":"open","seed":"1","faults":"some"}`,
		`{"op":"open","repro":"{\\"repro_version\\":99}"}`,
		`{"op":"open","repro":"not json"}`,
		`{"op":"parity","count":100000}`,
		`{"op":"nope"}`,
	} {
		if r := call(t, b, req); r.Error == "" {
			t.Fatalf("%s: want an error", req)
		}
	}
	mustOK(t, b, `{"op":"open","seed":"1"}`)
	if r := call(t, b, `{"op":"node","id":99}`); r.Error == "" {
		t.Fatal("node 99: want an error")
	}
	r := mustOK(t, b, `{"op":"breaks","set":["violation","leader x"]}`)
	if len(r.Breaks) != 1 || len(r.Errors) != 1 {
		t.Fatalf("breaks %v errors %v, want one of each", r.Breaks, r.Errors)
	}
}

func TestBridge_NodeAndEvents(t *testing.T) {
	b := New()
	mustOK(t, b, `{"op":"open","seed":"1"}`)
	s := mustOK(t, b, `{"op":"goto","step":3000}`)
	for _, n := range s.Snapshot.Nodes {
		if len(n.LogTail) > TailLen || (n.LogLen > 0 && n.LogTail[len(n.LogTail)-1].I != n.LogTail[0].I+uint64(len(n.LogTail))-1) {
			t.Fatalf("node %d tail %+v", n.ID, n.LogTail)
		}
		full := mustOK(t, b, `{"op":"node","id":`+strconv.FormatUint(n.ID, 10)+`}`)
		if len(full.Node.Log) != n.LogLen {
			t.Fatalf("node %d: full log %d entries, snapshot says %d", n.ID, len(full.Node.Log), n.LogLen)
		}
	}
	e := mustOK(t, b, `{"op":"events","from":10,"limit":5000,"kinds":["deliver"]}`)
	if len(e.Events.Events) == 0 || len(e.Events.Events) > MaxEventsPage {
		t.Fatalf("events page has %d events", len(e.Events.Events))
	}
	for _, ev := range e.Events.Events {
		if ev.Kind != "deliver" {
			t.Fatalf("kind filter let %q through", ev.Kind)
		}
	}
}

// The JSON shapes are pinned: the page's TypeScript types are checked against
// the same files (web/src/golden.check.ts), so a field renamed on either side
// fails a build. Regenerate with UPDATE_GOLDEN=1 after a deliberate change.
func TestBridge_GoldenSnapshot(t *testing.T) {
	b := New()
	open := b.Handle([]byte(`{"op":"open","seed":"151","mutation":"commit-prev-term"}`))
	mid := b.Handle([]byte(`{"op":"goto","step":1500}`))
	mustOK(t, b, `{"op":"breaks","set":["violation"]}`)
	end := b.Handle([]byte(`{"op":"continue"}`))
	var ver Response
	_ = json.Unmarshal(b.Handle([]byte(`{"op":"version"}`)), &ver)
	ver.Version.Go = "go1.x" // differs between toolchains; only the shape matters
	version, _ := json.Marshal(ver)
	for name, got := range map[string][]byte{
		"snapshot-151-1500.json": mid,
		"open-151.json":          open,
		"violation-151.json":     end,
		"version.json":           version,
	} {
		checkGolden(t, "testdata/"+name, got)
	}
}

func checkGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	var pretty strings.Builder
	var v any
	if err := json.Unmarshal(got, &v); err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(&pretty)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(pretty.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with UPDATE_GOLDEN=1 to create it)", err)
	}
	if pretty.String() != string(want) {
		t.Fatalf("%s changed; if deliberate, bump API if needed and rerun with UPDATE_GOLDEN=1", path)
	}
}

func TestParity_Format(t *testing.T) {
	lines, err := Parity(Request{Start: "1", Count: 2})
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`^seed:\d+ \d+ \d+ \S+ \S+$`)
	if len(lines) != 2 || !re.MatchString(lines[0]) {
		t.Fatalf("parity lines %q", lines)
	}
	if !strings.HasSuffix(lines[0], " ok linearizable") {
		t.Fatalf("seed 1 should pass: %q", lines[0])
	}
}

// Repros come from shared links, so they are untrusted: options that would
// run for minutes or crash the harness are refused before anything runs.
func TestBridge_RejectsUnboundedRepros(t *testing.T) {
	files, _ := filepath.Glob("../harness/testdata/schedules/*.json")
	text, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	good, err := ParseRepro(string(text))
	if err != nil {
		t.Fatalf("corpus repro refused: %v", err)
	}
	bad := map[string]func(o *harness.Options){
		"huge duration": func(o *harness.Options) { o.Duration = 1000 * time.Hour },
		"zero tick":     func(o *harness.Options) { o.Tick = 0 },
		"many nodes":    func(o *harness.Options) { o.Nodes = 1000 },
		"drop rate > 1": func(o *harness.Options) { o.Net.DropRate = 2 },
		"fault node": func(o *harness.Options) {
			o.Schedule = &harness.Schedule{Faults: []harness.Fault{{At: 1, Kind: harness.FaultCrash, Node: 9}}}
		},
		"unknown kind": func(o *harness.Options) {
			o.Schedule = &harness.Schedule{Faults: []harness.Fault{{At: 1, Kind: "meteor"}}}
		},
		"faults unordered": func(o *harness.Options) {
			o.Schedule = &harness.Schedule{Faults: []harness.Fault{{At: 5, Kind: harness.FaultSlow}, {At: 1, Kind: harness.FaultSlow}}}
		},
		"too many faults": func(o *harness.Options) {
			o.Schedule = &harness.Schedule{Faults: make([]harness.Fault, MaxFaults+2)}
			for i := range o.Schedule.Faults {
				o.Schedule.Faults[i].Kind = harness.FaultNone
			}
		},
	}
	for name, edit := range bad {
		o := good
		edit(&o)
		text, _ := json.Marshal(harness.Repro{Version: harness.ReproVersion, Opts: o})
		req, _ := json.Marshal(Request{Op: "open", Repro: string(text)})
		if r := call(t, New(), string(req)); r.Error == "" {
			t.Errorf("%s: repro accepted", name)
		}
	}
}

// A Progress failure is only found when the run finishes, after its last
// step, so the shadow result gives it no step to jump to.
func TestBridge_ProgressHasNoViolationStep(t *testing.T) {
	r := result(harness.Result{Violation: "Progress: nothing completed", Steps: 900})
	if r.Property != "Progress" || r.ViolationStep != 0 {
		t.Fatalf("Progress result %+v, want no violation step", r)
	}
	r = result(harness.Result{Violation: "LeaderCompleteness: x", Steps: 900})
	if r.ViolationStep != 900 {
		t.Fatalf("safety violation step %d, want 900", r.ViolationStep)
	}
}

// Running until the end of the run reports the run as done, like the shadow run.
func TestBridge_UntilEndIsDone(t *testing.T) {
	b := New()
	r := mustOK(t, b, `{"op":"open","seed":"1"}`)
	s := mustOK(t, b, `{"op":"until","t":`+strconv.FormatInt(r.Run.End, 10)+`}`)
	if s.Snapshot.State != "done" || s.Snapshot.Step != r.Run.Result.Steps {
		t.Fatalf("until the end: state %s step %d, want done at step %d", s.Snapshot.State, s.Snapshot.Step, r.Run.Result.Steps)
	}
}

// The version lists every mutation, so the page can offer them by name.
func TestBridge_VersionListsMutations(t *testing.T) {
	r := mustOK(t, New(), `{"op":"version"}`)
	if len(r.Version.Mutations) != len(mutation.All) || r.Version.Mutations[0].Name != "commit-prev-term" || r.Version.Mutations[0].Rule == "" {
		t.Fatalf("mutations %+v", r.Version.Mutations)
	}
}
