package bridge

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"raftlab/harness"
)

// Share links (docs/design/P2-browser.md, "Share links").
//
// An unedited seed travels readably:
//
//	play.html#seed=151&mutation=commit-prev-term&step=3556
//
// Anything else (an edited schedule, an opened repro) travels as the repro
// itself, compressed:
//
//	play.html#r1=<base64url(deflate(JSON))>&step=3556
//
// where the JSON is {"engine": "<sha>", "mode": "manual"?, "repro": <harness.Repro>}.
// The fragment never reaches a server. Links are untrusted input: the
// decompressed size is bounded and the options go through Validate.

// LinkVersion is the "r1" in r1=…; a new encoding gets a new key.
const LinkVersion = "r1"

// MaxLinkJSON bounds a decompressed link, so a small link cannot expand into
// gigabytes. The largest repro measured (88 faults) is about 10 KB of JSON.
const MaxLinkJSON = 1 << 20

type linkDoc struct {
	Engine string        `json:"engine"`
	Mode   string        `json:"mode,omitempty"` // "manual" when the run started with no faults
	Repro  harness.Repro `json:"repro"`
}

// Link is a parsed share link.
type Link struct {
	Opts   harness.Options
	Step   uint64
	Engine string // the engine that made an r1 link; "" for a readable link
	Manual bool   // the run started with no faults (the page's Manual mode)
}

// EncodeLink returns the r1 fragment (without '#' and without the step) for a
// run. expect is the property the run is expected to break, "" if it passes.
func EncodeLink(o harness.Options, expect string, manual bool) (string, error) {
	o.Sink, o.TraceLog = nil, false
	doc := linkDoc{Engine: Engine, Repro: harness.Repro{Version: harness.ReproVersion, Expect: expect, Opts: o}}
	if manual {
		doc.Mode = "manual"
	}
	js, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.BestCompression)
	if err != nil {
		return "", err
	}
	if _, err := w.Write(js); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	return LinkVersion + "=" + base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

// ParseLink reads a share link: a whole URL, a fragment with or without '#',
// in either the readable or the r1 form.
func ParseLink(s string) (Link, error) {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '#'); i >= 0 {
		s = s[i+1:]
	}
	q, err := url.ParseQuery(s)
	if err != nil {
		return Link{}, fmt.Errorf("link: %w", err)
	}
	var l Link
	if st := q.Get("step"); st != "" {
		if l.Step, err = strconv.ParseUint(st, 10, 64); err != nil {
			return Link{}, fmt.Errorf("link: step %q: want a number", st)
		}
	}
	if enc := q.Get(LinkVersion); enc != "" {
		doc, err := decodeDoc(enc)
		if err != nil {
			return Link{}, err
		}
		if doc.Repro.Version != harness.ReproVersion {
			return Link{}, fmt.Errorf("link: repro_version %d, want %d", doc.Repro.Version, harness.ReproVersion)
		}
		o := doc.Repro.Options()
		o.Sink, o.TraceLog = nil, false
		if err := Validate(o); err != nil {
			return Link{}, fmt.Errorf("link: %w", err)
		}
		l.Opts, l.Engine, l.Manual = o, doc.Engine, doc.Mode == "manual"
		return l, nil
	}
	for k := range q {
		if len(k) >= 2 && k[0] == 'r' && k[1] >= '0' && k[1] <= '9' {
			return Link{}, fmt.Errorf("link: %s links come from a newer version of the site", k)
		}
	}
	if !q.Has("seed") {
		return Link{}, errors.New("link: no seed and no r1 run in it")
	}
	o, err := Options(Request{Seed: q.Get("seed"), Mutation: q.Get("mutation"), Faults: q.Get("faults")})
	if err != nil {
		return Link{}, fmt.Errorf("link: %w", err)
	}
	l.Opts, l.Manual = o, q.Get("faults") == "manual"
	return l, nil
}

func decodeDoc(enc string) (linkDoc, error) {
	var doc linkDoc
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return doc, fmt.Errorf("link: not base64url: %w", err)
	}
	js, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(raw)), MaxLinkJSON+1))
	if err != nil {
		return doc, fmt.Errorf("link: not deflate: %w", err)
	}
	if len(js) > MaxLinkJSON {
		return doc, fmt.Errorf("link: more than %d bytes once expanded", MaxLinkJSON)
	}
	if err := json.Unmarshal(js, &doc); err != nil {
		return doc, fmt.Errorf("link: %w", err)
	}
	return doc, nil
}

// readableLink is the short form for a seed opened with default options.
func readableLink(o harness.Options, manual bool, step uint64) string {
	q := url.Values{}
	q.Set("seed", strconv.FormatUint(o.Seed, 10))
	if o.Mutations != 0 {
		q.Set("mutation", o.Mutations.String())
	}
	if manual {
		q.Set("faults", "manual")
	}
	return withStep(q.Encode(), step)
}

func withStep(fragment string, step uint64) string {
	if step == 0 {
		return fragment
	}
	return fragment + "&step=" + strconv.FormatUint(step, 10)
}
