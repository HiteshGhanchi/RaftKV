package main

// Learn pages (design W11): hand-written HTML with scenario widgets. A widget
// is written as <div class="scenario" data-scenario="NAME"></div>; the
// generator fills it from web/scenarios/NAME.json, so it shows its title,
// caption and a link to the play page without JavaScript, and an unknown
// name fails the build. page-learn.js adds "Show it here".
//
// Pages marked <!-- draft: yes --> hold text slots (class="draft-text") for
// the owner to write; they are built only with -drafts, and a page that is
// not a draft may not keep a slot.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"regexp"
	"strings"

	"raftlab/bridge"
)

var (
	widget    = regexp.MustCompile(`<div class="scenario" data-scenario="([^"]*)"></div>`)
	anyWidget = regexp.MustCompile(`(?i)<div[^>]*\bdata-scenario\b`)
	draftText = regexp.MustCompile(`class="draft-text"`)
)

// isDraft reads a page's header lines the way writePage does and reports
// whether one of them is <!-- draft: yes -->.
func isDraft(path string) (bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		m := frontMatter.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			return false, nil
		}
		if m[1] == "draft" {
			return m[2] == "yes", nil
		}
	}
	return false, nil
}

var widgetTmpl = template.Must(template.New("scenario").Parse(`<figure class="scenario" data-scenario="{{.Name}}" data-open="{{.Open}}" data-step="{{.Step}}" data-assert="{{.Assert}}">
<figcaption id="sc-{{.Name}}"><strong>{{.Title}}.</strong> {{.Caption}}</figcaption>
<div class="sc-view" hidden></div>
<p class="sc-bar"><button type="button" class="sc-show" aria-describedby="sc-{{.Name}}">Show it here</button> <a href="{{.Play}}">Open in Play at step {{.Step}}</a> <span class="note">Holds here: <code>{{.Assert}}</code></span></p>
</figure>`))

// playLink is the play page's fragment for a scenario, at its step.
func playLink(root string, s bridge.Scenario) string {
	var f string
	if s.Open.Link != "" {
		// A link may be a whole URL or a fragment, and may carry its own
		// step: keep its fragment and replace the step with the scenario's.
		frag := s.Open.Link
		if i := strings.Index(frag, "#"); i >= 0 {
			frag = frag[i+1:]
		}
		var kept []string
		for _, kv := range strings.Split(frag, "&") {
			if kv != "" && !strings.HasPrefix(kv, "step=") {
				kept = append(kept, kv)
			}
		}
		f = strings.Join(kept, "&")
	} else {
		v := []string{"seed=" + url.QueryEscape(s.Open.Seed)}
		if s.Open.Mutation != "" {
			v = append(v, "mutation="+url.QueryEscape(s.Open.Mutation))
		}
		if s.Open.Faults == "manual" {
			v = append(v, "faults=manual")
		}
		f = strings.Join(v, "&")
	}
	return fmt.Sprintf("%splay.html#%s&step=%d", root, f, s.Step)
}

// expandScenarios fills a page's widgets and returns the scenarios it used.
func expandScenarios(content, root string, all map[string]bridge.Scenario) (string, []string, error) {
	var used []string
	var err error
	out := widget.ReplaceAllStringFunc(content, func(m string) string {
		name := widget.FindStringSubmatch(m)[1]
		s, ok := all[name]
		if !ok {
			err = fmt.Errorf("scenario %q: no web/scenarios/%s.json", name, name)
			return m
		}
		used = append(used, name)
		open, _ := json.Marshal(s.Open)
		var buf bytes.Buffer
		if e := widgetTmpl.Execute(&buf, map[string]any{
			"Name": s.Name, "Open": string(open), "Step": s.Step, "Assert": s.Assert,
			"Title": s.Title, "Caption": s.Caption, "Play": template.URL(playLink(root, s)),
		}); e != nil {
			err = e
		}
		return buf.String()
	})
	if err == nil && anyWidget.MatchString(out) {
		err = fmt.Errorf(`a scenario widget is not written exactly as <div class="scenario" data-scenario="NAME"></div>`)
	}
	return out, used, err
}
