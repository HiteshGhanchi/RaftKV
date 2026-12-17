//go:build !js

package bridge

// Learn-page scenarios (design W11): a run, a step in it, a condition that
// holds there, and a caption. TestScenarios_Assertions checks every one, so
// a caption cannot go stale silently when seeds move.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"raftlab/check"
	"raftlab/debug"
)

// Scenario is one web/scenarios/*.json file.
type Scenario struct {
	Name  string `json:"-"` // the file name without .json
	Title string `json:"title"`
	// Open is how the run is opened: seed, mutation and faults, or a link.
	Open Request `json:"open"`
	Step uint64  `json:"step"`
	// Assert is a breakpoint condition (debug.Parse) that holds at Step.
	Assert string `json:"assert"`
	// First, if set, is a condition that first holds at Step (often the
	// same as Assert, or a part of it such as "elected").
	First string `json:"first,omitempty"`
	// Ends, if set, is how the whole run ends: "ok", "violation" or
	// "not linearizable", for captions that speak about the outcome.
	Ends    string `json:"ends,omitempty"`
	Caption string `json:"caption"`
}

// ReadScenarios reads every scenario in dir, sorted by name.
func ReadScenarios(dir string) ([]Scenario, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []Scenario
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		d := json.NewDecoder(strings.NewReader(string(b)))
		d.DisallowUnknownFields()
		var s Scenario
		if err := d.Decode(&s); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		s.Name = strings.TrimSuffix(filepath.Base(f), ".json")
		out = append(out, s)
	}
	return out, nil
}

var (
	digits = regexp.MustCompile(`\d+`)
	// The paper's figures and sections captions may cite.
	refs   = regexp.MustCompile(`Figure (?:2|8)\b|§(?:5\.[1-4](?:\.[12])?|6\.[34])\b`)
	nameRE = regexp.MustCompile(`^[a-z0-9-]+$`)
	// Numbers written as words, which the rule below could not check.
	numberWords = regexp.MustCompile(`(?i)\b(?:two|three|four|five|six|seven|eight|nine|ten|twice|dozens?|hundreds?|thousands?)\b`)
)

// Check opens the scenario's run and checks its assertion at its step, and,
// with First, at no earlier step. It also checks the caption: every number
// in it must be the step or a number in the assertion (paper references
// such as "Figure 8" and "§5.4.1" aside), so a typed number cannot go stale.
func (s Scenario) Check() error {
	if !nameRE.MatchString(s.Name) {
		return fmt.Errorf("name %q: use lower-case letters, digits and dashes", s.Name)
	}
	if s.Title == "" || s.Caption == "" || s.Assert == "" {
		return fmt.Errorf("needs a title, an assertion and a caption")
	}
	if s.Open.Op != "" || s.Open.Swarm || s.Open.Repro != "" {
		return fmt.Errorf("open: use seed, mutation, faults or link (the play page opens nothing else from a link)")
	}
	allowed := map[string]bool{fmt.Sprint(s.Step): true}
	for _, n := range digits.FindAllString(s.Assert+" "+s.First, -1) {
		allowed[n] = true
	}
	for field, text := range map[string]string{"title": s.Title, "caption": s.Caption} {
		text = refs.ReplaceAllString(text, "")
		for _, n := range digits.FindAllString(text, -1) {
			if !allowed[n] {
				return fmt.Errorf("%s: %s is neither the step nor a number in the conditions", field, n)
			}
		}
		if w := numberWords.FindString(text); w != "" {
			return fmt.Errorf("%s: %q is a number in words, which cannot be checked; use digits from the conditions", field, w)
		}
	}
	pred, err := debug.Parse(s.Assert)
	if err != nil {
		return fmt.Errorf("assert: %w", err)
	}
	var first debug.Pred
	if s.First != "" {
		if first, err = debug.Parse(s.First); err != nil {
			return fmt.Errorf("first: %w", err)
		}
	}
	switch s.Ends {
	case "", "ok", "violation", "not linearizable":
	default:
		return fmt.Errorf("ends %q: want ok, violation or not linearizable", s.Ends)
	}
	b := New()
	o := s.Open
	o.Op = "open"
	if r := b.Do(o); r.Error != "" {
		return fmt.Errorf("open: %s", r.Error)
	}
	if s.Ends != "" {
		got := "ok"
		switch {
		case b.shadow.Violation != "":
			got = "violation"
		case b.shadow.Linearizability == check.NotLinearizable:
			got = "not linearizable"
		case b.shadow.Linearizability != check.Linearizable:
			got = string(b.shadow.Linearizability)
		}
		if got != s.Ends {
			return fmt.Errorf("the run ends %q, not %q", got, s.Ends)
		}
	}
	if first != nil {
		b.s.Goto(0)
		// RunTo's limit 0 means no limit, so step 0 is checked on its own.
		if !first(b.s) && (s.Step == 0 || !b.s.RunTo(first, s.Step)) {
			return fmt.Errorf("%q never holds up to step %d", s.First, s.Step)
		}
		if got := b.s.Step(); got != s.Step {
			return fmt.Errorf("%q first holds at step %d, not %d", s.First, got, s.Step)
		}
	} else {
		b.s.Goto(s.Step)
	}
	if got := b.s.Step(); got != s.Step {
		return fmt.Errorf("the run ends at step %d, before step %d", got, s.Step)
	}
	if !pred(b.s) {
		return fmt.Errorf("%q does not hold at step %d", s.Assert, s.Step)
	}
	return nil
}
