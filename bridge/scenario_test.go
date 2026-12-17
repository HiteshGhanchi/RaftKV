//go:build !js

package bridge

import (
	"path/filepath"
	"strings"
	"testing"
)

// Design test 9: each learn scenario's assertion holds at its step (and,
// with first, at no earlier step), and its caption types no number that
// could go stale.
func TestScenarios_Assertions(t *testing.T) {
	ss, err := ReadScenarios(filepath.Join("..", "web", "scenarios"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) == 0 {
		t.Fatal("no scenarios in web/scenarios")
	}
	for _, s := range ss {
		t.Run(s.Name, func(t *testing.T) {
			if err := s.Check(); err != nil {
				t.Error(err)
			}
		})
	}
}

// The check itself fails a wrong step, a condition that holds earlier, and
// a typed number in a caption.
func TestScenarios_CheckCatchesStaleScenarios(t *testing.T) {
	good := Scenario{Name: "x", Title: "x", Open: Request{Seed: "1"}, Step: 151, Assert: "elected", First: "elected", Ends: "ok", Caption: "A leader at step 151."}
	if err := good.Check(); err != nil {
		t.Fatalf("good scenario: %v", err)
	}
	for name, want := range map[string]struct {
		mod  func(*Scenario)
		says string
	}{
		"moved step":       {func(s *Scenario) { s.Step = 160; s.Caption = "A leader." }, "first holds at step 151"},
		"never holds":      {func(s *Scenario) { s.First = "violation" }, "never holds"},
		"not at step":      {func(s *Scenario) { s.First = ""; s.Assert = "leader 9" }, "does not hold"},
		"typed number":     {func(s *Scenario) { s.Caption = "Elected in term 4." }, "caption: 4"},
		"bad condition":    {func(s *Scenario) { s.Assert = "leeder 1" }, "assert"},
		"past the end":     {func(s *Scenario) { s.First = ""; s.Step = 1 << 40; s.Caption = "A leader." }, "ends at step"},
		"paper reference":  {func(s *Scenario) { s.Caption = "Figure 8 and §5.4.1 at step 151." }, ""},
		"other figure":     {func(s *Scenario) { s.Caption = "As in Figure 9." }, "caption: 9"},
		"number in title":  {func(s *Scenario) { s.Title = "Term 4" }, "title: 4"},
		"number word":      {func(s *Scenario) { s.Caption = "Two leaders." }, "in words"},
		"wrong ending":     {func(s *Scenario) { s.Ends = "not linearizable" }, "the run ends"},
		"first and assert": {func(s *Scenario) { s.Assert = "elected and term >= 9" }, "does not hold"},
		"swarm":            {func(s *Scenario) { s.Open.Swarm = true }, "open:"},
		"not cut":          {func(s *Scenario) { s.Assert = "elected and cut 1" }, "does not hold"},
	} {
		s := good
		want.mod(&s)
		err := s.Check()
		switch {
		case want.says == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case want.says != "" && (err == nil || !strings.Contains(err.Error(), want.says)):
			t.Errorf("%s: err = %v, want %q", name, err, want.says)
		}
	}
}
