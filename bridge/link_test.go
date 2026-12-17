package bridge

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"raftlab/harness"
)

// Design test 7: an edited run's link reopens the same run at the same step.
func TestLink_RoundTrip(t *testing.T) {
	b := New()
	run := do(t, b, Request{Op: "open", Seed: "7"}).Run
	do(t, b, Request{Op: "gotoTime", T: run.Duration / 3})
	do(t, b, Request{Op: "fault", Action: "add", Fault: &Fault{Kind: "crash", Node: 2}})
	do(t, b, Request{Op: "forward", N: 25})
	link := do(t, b, Request{Op: "link"}).Link
	if !strings.HasPrefix(link.Fragment, "r1=") || link.Step != b.s.Step() {
		t.Fatalf("link %q at step %d, cursor at %d", link.Fragment, link.Step, b.s.Step())
	}
	l, err := ParseLink("https://example.org/play.html#" + link.Fragment)
	if err != nil {
		t.Fatal(err)
	}
	if l.Step != b.s.Step() || l.Engine != Engine {
		t.Fatalf("parsed step %d engine %q", l.Step, l.Engine)
	}
	c := New()
	again := do(t, c, Request{Op: "open", Link: link.Fragment})
	if again.Run.Result.TraceHash != b.run.Result.TraceHash || len(again.Run.Plan) != len(b.run.Plan) || !again.Run.Edited {
		t.Fatalf("reopened run differs: hash %s vs %s", again.Run.Result.TraceHash, b.run.Result.TraceHash)
	}
	snap := do(t, c, Request{Op: "goto", Step: l.Step}).Snapshot
	want := b.snapshot()
	a, _ := json.Marshal(snap)
	w, _ := json.Marshal(want)
	if string(a) != string(w) {
		t.Fatal("the link's step shows a different state")
	}
}

// An unedited seed gets the readable form, which reopens it.
func TestLink_ReadableForUneditedSeeds(t *testing.T) {
	b := New()
	do(t, b, Request{Op: "open", Seed: "151", Mutation: "commit-prev-term", Faults: "manual"})
	do(t, b, Request{Op: "forward", N: 40})
	got := do(t, b, Request{Op: "link"}).Link.Fragment
	if got != "faults=manual&mutation=commit-prev-term&seed=151&step=40" {
		t.Fatalf("readable link %q", got)
	}
	l, err := ParseLink(got)
	if err != nil || l.Opts.Seed != 151 || !l.Manual || l.Step != 40 || l.Opts.Mutations.String() != "commit-prev-term" {
		t.Fatalf("parsed %+v, %v", l, err)
	}
}

// A fixed fragment decodes to a fixed repro (the format must not drift), and
// every corpus repro makes a link of at most 1,100 characters.
func TestLink_Golden(t *testing.T) {
	frag, err := os.ReadFile("testdata/link-commit-prev-term.txt")
	if err != nil {
		t.Fatal(err)
	}
	l, err := ParseLink(string(frag))
	if err != nil {
		t.Fatal(err)
	}
	rp, err := harness.LoadRepro("../harness/testdata/schedules/commit-prev-term.json")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(l.Opts)
	want, _ := json.Marshal(rp.Options())
	if string(got) != string(want) || l.Step != 3000 || l.Engine != "golden" {
		t.Fatalf("golden link decodes to a different run (step %d, engine %q)", l.Step, l.Engine)
	}
	for _, text := range corpus(t) {
		var rp harness.Repro
		if err := json.Unmarshal([]byte(text), &rp); err != nil {
			t.Fatal(err)
		}
		frag, err := EncodeLink(rp.Options(), rp.Expect, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(frag) > 1100 {
			t.Errorf("%s link: %d chars, want at most 1,100", rp.Expect, len(frag))
		}
	}
}

func TestLink_Rejects(t *testing.T) {
	big := func(n int) string {
		var buf bytes.Buffer
		w, _ := flate.NewWriter(&buf, flate.BestCompression)
		w.Write([]byte(`{"engine":"x","repro":{"repro_version":1,"note":"`))
		w.Write(bytes.Repeat([]byte("a"), n))
		w.Write([]byte(`"}}`))
		w.Close()
		return "r1=" + base64.RawURLEncoding.EncodeToString(buf.Bytes())
	}
	bad := map[string]string{
		"r2=abc": "newer version",
		"r1=!!!": "base64",
		"r1=" + base64.RawURLEncoding.EncodeToString([]byte("plain")): "deflate",
		big(MaxLinkJSON + 10):       "expanded",
		"seed=abc":                  "seed",
		"mutation=commit-prev-term": "no seed",
		"seed=1&step=x":             "step",
		"seed=1&faults=chaos":       "faults",
	}
	for link, want := range bad {
		if _, err := ParseLink(link); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40s: err %v, want %q", link, err, want)
		}
	}
	// A partition naming one node 20,000 times would ask for 4e8 blocks.
	o2 := harness.DefaultOptions(1)
	side, other := make([]uint64, 20000), make([]uint64, 20000)
	for i := range side {
		side[i], other[i] = 1, 2
	}
	o2.Schedule = &harness.Schedule{Faults: []harness.Fault{{At: 1, Kind: "partition", Side: side, Other: other, Dur: 1}}}
	frag2, _ := EncodeLink(o2, "", false)
	if _, err := ParseLink(frag2); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("huge partition (%d chars): %v", len(frag2), err)
	}
	o2.Schedule = &harness.Schedule{Faults: []harness.Fault{{At: 1, Kind: "stop"}, {At: 2, Kind: "crash", Node: 1, Dur: 1}}}
	frag2, _ = EncodeLink(o2, "", false)
	if _, err := ParseLink(frag2); err == nil || !strings.Contains(err.Error(), "last") {
		t.Fatalf("stop before a fault: %v", err)
	}
	// A repro that asks for too much work is refused like any other repro.
	o := harness.DefaultOptions(1)
	o.Nodes = 50
	frag, _ := EncodeLink(o, "", false)
	if _, err := ParseLink(frag); err == nil || !strings.Contains(err.Error(), "nodes") {
		t.Fatalf("50 nodes: %v", err)
	}
}

// The repro op writes a file raftlab-debug -repro reads, which replays the run.
func TestBridge_ReproDownloadReplays(t *testing.T) {
	b := New()
	run := do(t, b, Request{Op: "open", Seed: "151", Mutation: "commit-prev-term"}).Run
	text := do(t, b, Request{Op: "repro"}).Repro
	path := t.TempDir() + "/r.json"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	rp, err := harness.LoadRepro(path)
	if err != nil {
		t.Fatal(err)
	}
	if res := harness.Run(rp.Options()); fmt.Sprint(res.TraceHash) != run.Result.TraceHash || rp.Expect != run.Result.Property {
		t.Fatalf("repro hash %d, run %s; expect %q, property %q", res.TraceHash, run.Result.TraceHash, rp.Expect, run.Result.Property)
	}
}

// Writes the golden link fixture: UPDATE_GOLDEN=1 go test -run LinkFixture.
func TestLinkFixture(t *testing.T) {
	if os.Getenv("UPDATE_GOLDEN") == "" {
		t.Skip("set UPDATE_GOLDEN=1 to rewrite")
	}
	rp, err := harness.LoadRepro("../harness/testdata/schedules/commit-prev-term.json")
	if err != nil {
		t.Fatal(err)
	}
	saved := Engine
	Engine = "golden"
	defer func() { Engine = saved }()
	frag, err := EncodeLink(rp.Options(), rp.Expect, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("testdata/link-commit-prev-term.txt", []byte(withStep(frag, 3000)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}
