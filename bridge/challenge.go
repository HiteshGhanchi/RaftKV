package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"raftlab/check"
	"raftlab/harness"
	"raftlab/mutation"
)

// The bug-zoo challenge (docs/design/P2-browser.md, "Bug-zoo challenge"):
// each challenge is a mutated cluster with a fixed configuration and no
// faults. The visitor adds faults until a safety property or
// linearizability fails, and the same schedule must pass with correct code,
// so the mutation, not the faults alone, caused the failure.

// Challenge is one challenge definition, written to web/challenges/<name>.json.
type Challenge struct {
	Name string `json:"name"` // the mutation
	Rule string `json:"rule"` // the rule of the protocol it breaks
	// Start is the repro file text to open: the configuration with an empty
	// fault schedule. It stays text so its uint64 seed never becomes a JS number.
	Start string `json:"start"`
	// Difficulty quotes the bug zoo: how often random faults caught the
	// mutation, with the options that number is about.
	Caught     int    `json:"caught"`
	Seeds      int    `json:"seeds"`
	Difficulty string `json:"difficulty"`
	// The reference solution: a schedule that solves it, the property it
	// breaks, and its fault kinds (the second hint).
	Reference         []Fault  `json:"reference"`
	ReferenceProperty string   `json:"referenceProperty"`
	Kinds             []string `json:"kinds"`
	Source            string   `json:"source"` // where the reference came from
}

// Verdict is the answer of the check op.
type Verdict struct {
	Mutated Result `json:"mutated"` // the run as opened (with the mutation)
	Correct Result `json:"correct"` // the same options and schedule, correct code
	Solved  bool   `json:"solved"`
	Why     string `json:"why"`
}

// Judge decides a challenge: the mutated run breaks a safety property or
// linearizability (Progress does not count: it says nothing about safety),
// and correct code with the same schedule passes and is linearizable.
func Judge(mutated, correct harness.Result) (bool, string) {
	mp, cp := harness.Property(mutated), harness.Property(correct)
	switch {
	case mp == "" && mutated.Linearizability != check.Linearizable:
		return false, fmt.Sprintf("Nothing broke a safety property, and the linearizability check was %s, so there is no verdict. Try a shorter or different schedule.", mutated.Linearizability)
	case mp == "":
		return false, "The mutated cluster survived this schedule: nothing broke."
	case mp == "Progress":
		return false, "The mutated cluster stopped making progress, but no safety property broke. A stall is not a safety bug; keep going."
	case cp == "Progress":
		return false, fmt.Sprintf("The mutated run breaks %s, but correct code did not recover in the settle period with this schedule, so the check cannot rule out the faults. Leave the cluster healthier near the end.", mp)
	case cp != "":
		return false, fmt.Sprintf("The mutated run breaks %s, but correct code breaks %s with the same schedule, so the faults alone did it.", mp, cp)
	case correct.Linearizability != check.Linearizable:
		return false, fmt.Sprintf("The mutated run breaks %s, but the check of correct code was %s, so the verdict is unclear.", mp, correct.Linearizability)
	}
	return true, fmt.Sprintf("Solved: the mutated run breaks %s, and correct code passes the same schedule.", mp)
}

// check judges the open run for the challenge whose start is r.Repro: the
// run must be that challenge (same options, Manual), its shadow result is the
// mutated run, and one more run checks the same schedule with correct code.
// The shadow result is what the open run does to the end, so no rerun is needed.
func (b *Bridge) check(r Request) Response {
	start, err := ParseRepro(r.Repro)
	if err != nil {
		return Response{Error: "check: " + err.Error()}
	}
	o := b.s.Options()
	// An explicit schedule (the challenge's empty start, edited, or a repro)
	// and the challenge's configuration; never the seed's random faults.
	if o.Schedule == nil || !sameConfig(o, start) {
		return Response{Error: "check: the open run is not this challenge (other options, or the seed's own faults); open the challenge again"}
	}
	o.Schedule = b.plan.Clone()
	o.Sink, o.TraceLog = nil, false
	o.Mutations = 0
	correct := harness.Run(o)
	ok, why := Judge(b.shadow, correct)
	return Response{Verdict: &Verdict{Mutated: result(b.shadow), Correct: result(correct), Solved: ok, Why: why}}
}

// sameConfig compares two runs' options, ignoring the fault schedule.
func sameConfig(a, b harness.Options) bool {
	a.Schedule, b.Schedule, a.Sink, b.Sink, a.TraceLog, b.TraceLog = nil, nil, nil, nil, false, false
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

// ZooRow is the part of a results/bugzoo.json row a challenge quotes.
type ZooRow struct {
	Mutation string
	Rule     string
	Seeds    int
	Caught   int
}

// GenerateChallenges builds the challenge for every mutation. corpus holds
// the shrunk repros (harness/testdata/schedules); a mutation without one, or
// whose repro fails with no faults, gets its reference by shrinking the first
// failing seed of DefaultOptions on a lossless network. Every challenge is
// checked: the start passes, the reference solves it.
func GenerateChallenges(corpus string, zoo []ZooRow) ([]Challenge, error) {
	var out []Challenge
	for _, m := range mutation.All {
		row := ZooRow{Mutation: m.Name, Rule: m.Rule}
		for _, r := range zoo {
			if r.Mutation == m.Name {
				row = r
			}
		}
		if row.Seeds == 0 {
			return nil, fmt.Errorf("%s: no bug-zoo row", m.Name)
		}
		ref, source, err := reference(corpus, m.Name)
		if err != nil {
			return nil, err
		}
		c, err := makeChallenge(m.Name, m.Rule, row, ref, source)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// reference returns a run that should solve the challenge and says where it came from.
func reference(corpus, name string) (harness.Options, string, error) {
	path := filepath.Join(corpus, name+".json")
	if rp, err := harness.LoadRepro(path); err == nil {
		o := rp.Options()
		start := o
		start.Schedule = &harness.Schedule{}
		if harness.Property(harness.Run(start)) == "" {
			return o, "the shrunk corpus repro " + filepath.ToSlash(filepath.Join("harness/testdata/schedules", name+".json")), nil
		}
	} else if !os.IsNotExist(err) {
		return harness.Options{}, "", err
	}
	m, err := mutation.Parse(name)
	if err != nil {
		return harness.Options{}, "", err
	}
	for seed := uint64(1); seed <= 200; seed++ {
		o := harness.DefaultOptions(seed)
		// A lossless network, so dropped messages alone cannot break it:
		// the visitor's faults have to.
		o.Net.DropRate, o.Net.DupRate, o.Mutations = 0, 0, m
		if p := harness.Property(harness.Run(o)); p == "" || p == "Progress" {
			continue
		}
		rp, _, err := harness.Shrink(o, 3000)
		if err != nil {
			return harness.Options{}, "", err
		}
		return rp.Options(), fmt.Sprintf("seed %d with no message loss, shrunk by harness.Shrink", seed), nil
	}
	return harness.Options{}, "", fmt.Errorf("%s: no failing seed in 1..200 on a lossless network", name)
}

func makeChallenge(name, rule string, row ZooRow, ref harness.Options, source string) (Challenge, error) {
	ref.Sink, ref.TraceLog = nil, false
	start := ref
	start.Schedule = &harness.Schedule{}
	text, err := json.MarshalIndent(harness.Repro{Version: harness.ReproVersion,
		Note: "bug-zoo challenge " + name + ": add faults until a safety property breaks", Opts: start}, "", "  ")
	if err != nil {
		return Challenge{}, err
	}
	if p := harness.Property(harness.Run(start)); p != "" {
		return Challenge{}, fmt.Errorf("%s: fails with no faults (%s), so there is nothing to solve", name, p)
	}
	mutated := harness.Run(ref)
	correct := ref
	correct.Mutations = 0
	if ok, why := Judge(mutated, harness.Run(correct)); !ok {
		return Challenge{}, fmt.Errorf("%s: the reference does not solve it: %s", name, why)
	}
	diff := fmt.Sprintf("Random faults caught it in %d of %d seeds (bug zoo, default options).", row.Caught, row.Seeds)
	if start.Net.DropRate == 0 && start.Net.DupRate == 0 && harness.DefaultOptions(start.Seed).Net.DropRate > 0 {
		diff += " This challenge's network never drops or duplicates messages, so only your faults can break it."
	}
	c := Challenge{Name: name, Rule: rule, Start: string(text) + "\n", Caught: row.Caught, Seeds: row.Seeds,
		Difficulty: diff,
		Reference:  faultsOut(effective(ref.Schedule)), ReferenceProperty: harness.Property(mutated), Source: source}
	for _, f := range c.Reference {
		if f.Kind != harness.FaultStop && !slices.Contains(c.Kinds, f.Kind) {
			c.Kinds = append(c.Kinds, f.Kind)
		}
	}
	slices.Sort(c.Kinds)
	return c, nil
}

// effective drops "none" entries but keeps "stop", which the replay needs.
func effective(s *harness.Schedule) []harness.Fault {
	var out []harness.Fault
	for _, f := range s.Faults {
		if f.Kind != harness.FaultNone {
			out = append(out, f)
		}
	}
	return out
}

// WriteChallenges writes one file per challenge and an index for the list page.
func WriteChallenges(dir string, cs []Challenge) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	type entry struct {
		Name       string   `json:"name"`
		Rule       string   `json:"rule"`
		Difficulty string   `json:"difficulty"`
		Caught     int      `json:"caught"`
		Seeds      int      `json:"seeds"`
		Kinds      []string `json:"kinds"`
	}
	var index []entry
	for _, c := range cs {
		if err := writeJSON(filepath.Join(dir, c.Name+".json"), c); err != nil {
			return err
		}
		index = append(index, entry{c.Name, c.Rule, c.Difficulty, c.Caught, c.Seeds, c.Kinds})
	}
	return writeJSON(filepath.Join(dir, "index.json"), index)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// ReadZoo reads the rows of results/bugzoo.json.
func ReadZoo(path string) ([]ZooRow, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct{ Rows []ZooRow }
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(doc.Rows) == 0 {
		return nil, fmt.Errorf("%s: no rows", path)
	}
	return doc.Rows, nil
}
