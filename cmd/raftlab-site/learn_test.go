package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"raftlab/bridge"
)

func build(t *testing.T, web, wasm string, drafts bool) (Report, string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "site")
	r, err := Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: out, Drafts: drafts})
	return r, out, err
}

// Every scenario a Learn page uses exists (an unknown one fails the build),
// and every scenario file is used by some page.
func TestScenarios_Referenced(t *testing.T) {
	web, wasm := fakeWeb(t)
	r, out, err := build(t, web, wasm, true)
	if err != nil {
		t.Fatal(err)
	}
	all, err := bridge.ReadScenarios(filepath.Join(web, "scenarios"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range all {
		if !r.Scenarios[s.Name] {
			t.Errorf("web/scenarios/%s.json is used by no page", s.Name)
		}
	}
	page, err := os.ReadFile(filepath.Join(out, "learn", "partitions.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`data-scenario="stale-read"`, `href="../play.html#seed=35&amp;mutation=stale-read&amp;step=2227"`, `<a href="../learn/index.html">Learn</a>`} {
		if !strings.Contains(string(page), want) {
			t.Errorf("learn/partitions.html lacks %s", want)
		}
	}

	write(t, filepath.Join(web, "pages", "learn", "extra.html"), "<!-- title: x -->\n<!-- description: x -->\n<!-- draft: yes -->\n<div class=\"scenario\" data-scenario=\"no-such\"></div>\n")
	if _, _, err := build(t, web, wasm, true); err == nil || !strings.Contains(err.Error(), "no-such") {
		t.Errorf("an unknown scenario: err = %v", err)
	}
}

// Draft pages are left out unless asked for, with the Learn link, and a
// page that is not a draft may not keep a text slot.
func TestLearn_Drafts(t *testing.T) {
	web, wasm := fakeWeb(t)
	// Make the copied Learn pages drafts again.
	learn, err := filepath.Glob(filepath.Join(web, "pages", "learn", "*.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(learn) == 0 {
		t.Fatal("no Learn pages copied by fakeWeb")
	}
	for _, p := range learn {
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out := strings.Replace(string(src), "<!-- theme: notebook -->\n", "<!-- theme: notebook -->\n<!-- draft: yes -->\n", 1)
		if out == string(src) {
			t.Fatalf("%s: could not mark as draft (no \"theme: notebook\" line to insert after)", p)
		}
		write(t, p, out)
	}
	if _, out, err := build(t, web, wasm, false); err != nil {
		t.Fatal(err)
	} else {
		if _, err := os.Stat(filepath.Join(out, "learn", "index.html")); err == nil {
			t.Error("a draft page was built without -drafts")
		}
		index, _ := os.ReadFile(filepath.Join(out, "index.html"))
		if strings.Contains(string(index), "Learn") {
			t.Error("the nav links to Learn while its pages are drafts")
		}
	}
	write(t, filepath.Join(web, "pages", "slot.html"), "<!-- title: x -->\n<!-- description: x -->\n<p class=\"draft-text\">Your text</p>\n")
	if _, _, err := build(t, web, wasm, false); err == nil || !strings.Contains(err.Error(), "draft-text") {
		t.Errorf("a slot in a published page: err = %v", err)
	}
}

// A widget written another way is an error, not an empty div; a draft line
// must say yes; and a link scenario's play link replaces the link's step.
func TestLearn_WidgetAndDraftForms(t *testing.T) {
	web, wasm := fakeWeb(t)
	page := filepath.Join(web, "pages", "learn", "extra.html")
	for body, want := range map[string]string{
		"<!-- draft: yes -->\n<div class=\"scenario\" data-scenario=\"figure8\"> </div>\n": "not written exactly",
		"<!-- draft: true -->\n<p>x</p>\n":                                                 `draft "true"`,
	} {
		write(t, page, "<!-- title: x -->\n<!-- description: x -->\n"+body)
		if _, _, err := build(t, web, wasm, true); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", body, err, want)
		}
	}
	s := bridge.Scenario{Open: bridge.Request{Link: "https://example.org/play.html#r1=abc&step=7"}, Step: 42}
	if got := playLink("../", s); got != "../play.html#r1=abc&step=42" {
		t.Errorf("playLink = %q", got)
	}
}
