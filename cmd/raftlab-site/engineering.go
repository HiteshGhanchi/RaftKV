package main

// The engineering page (design W10): web/pages/engineering.tmpl.html is a
// template over results/*.json. Every figure goes through n or s, which read
// it from a results file and mark it with where it came from:
//
//	<data value="RAW" data-from="FILE#PATH" data-fmt="FMT">shown</data>
//	<span data-from="FILE#PATH">text</span>
//
// TestEngineering_EveryNumberHasSource checks every mark against its file and
// that no digit or number word appears on the page outside them, in text,
// attributes or <code> (apart from the few names the test lets through, such
// as p50 and Figure 8).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// results reads results/*.json on demand and keeps them.
type results struct {
	dir   string
	ref   string // the commit the files are linked at
	files map[string]any
}

func (r *results) file(name string) (any, error) {
	if v, ok := r.files[name]; ok {
		return v, nil
	}
	b, err := os.ReadFile(filepath.Join(r.dir, name))
	if err != nil {
		return nil, err
	}
	v, err := decodeResult(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	r.files[name] = v
	return v, nil
}

// decodeResult keeps numbers as written, so a figure can be compared with
// its file exactly.
func decodeResult(b []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	err := d.Decode(&v)
	return v, err
}

// lookup follows a dotted path: object keys, array indexes, and a final "#"
// for an array's length.
func lookup(v any, path string) (any, error) {
	if path == "" {
		return v, nil
	}
	for _, part := range strings.Split(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			next, ok := x[part]
			if !ok {
				return nil, fmt.Errorf("no key %q", part)
			}
			v = next
		case []any:
			if part == "#" {
				v = json.Number(strconv.Itoa(len(x)))
				continue
			}
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil, fmt.Errorf("no index %q in a list of %d", part, len(x))
			}
			v = x[i]
		default:
			return nil, fmt.Errorf("%q: not an object or a list", part)
		}
	}
	return v, nil
}

func (r *results) get(file, path string) (any, error) {
	v, err := r.file(file)
	if err != nil {
		return nil, err
	}
	v, err = lookup(v, path)
	if err != nil {
		return nil, fmt.Errorf("%s#%s: %w", file, path, err)
	}
	return v, nil
}

// formats for n. Each says how the raw number becomes what is shown, and
// how close the shown number must be to it (TestEngineering checks this).
var formats = map[string]struct {
	scale    float64
	decimals int
	unit     string
}{
	"int": {1, 0, ""},
	"1":   {1, 1, ""},
	"2":   {1, 2, ""},
	"3":   {1, 3, ""},
	"pct": {100, 1, "%"},
	"raw": {1, 0, ""}, // no grouping, for numbers inside commands
	"x":   {1, 2, "×"},
	"s":   {1e-9, 1, " s"}, // nanoseconds shown as seconds
}

func group(s string) string {
	intPart, frac, _ := strings.Cut(s, ".")
	neg := strings.HasPrefix(intPart, "-")
	intPart = strings.TrimPrefix(intPart, "-")
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if neg {
		out = "-" + out
	}
	if frac != "" {
		out += "." + frac
	}
	return out
}

func showNumber(raw json.Number, format string) (string, error) {
	f, ok := formats[format]
	if !ok {
		return "", fmt.Errorf("unknown format %q", format)
	}
	v, err := raw.Float64()
	if err != nil {
		return "", err
	}
	s := strconv.FormatFloat(v*f.scale, 'f', f.decimals, 64)
	if format != "raw" {
		s = group(s)
	}
	return s + f.unit, nil
}

func (r *results) funcs() template.FuncMap {
	return template.FuncMap{
		// n shows a number from a results file.
		"n": func(file, path, format string) (template.HTML, error) {
			v, err := r.get(file, path)
			if err != nil {
				return "", err
			}
			raw, ok := v.(json.Number)
			if !ok {
				return "", fmt.Errorf("%s#%s is %T, not a number", file, path, v)
			}
			shown, err := showNumber(raw, format)
			if err != nil {
				return "", fmt.Errorf("%s#%s: %w", file, path, err)
			}
			return template.HTML(fmt.Sprintf(`<data value="%s" data-from="%s#%s" data-fmt="%s">%s</data>`,
				template.HTMLEscapeString(raw.String()), template.HTMLEscapeString(file), template.HTMLEscapeString(path), format, template.HTMLEscapeString(shown))), nil
		},
		// s shows a string or a boolean from a results file.
		"s": func(file, path string) (template.HTML, error) {
			v, err := r.get(file, path)
			if err != nil {
				return "", err
			}
			switch v.(type) {
			case string, bool:
			default:
				return "", fmt.Errorf("%s#%s is %T, not a string or a boolean", file, path, v)
			}
			return template.HTML(fmt.Sprintf(`<span data-from="%s#%s">%s</span>`,
				template.HTMLEscapeString(file), template.HTMLEscapeString(path), template.HTMLEscapeString(showText(v)))), nil
		},
		// count is a list's length, for range; it is not shown.
		"count": func(file, path string) ([]int, error) {
			v, err := r.get(file, path)
			if err != nil {
				return nil, err
			}
			l, ok := v.([]any)
			if !ok {
				return nil, fmt.Errorf("%s#%s is %T, not a list", file, path, v)
			}
			idx := make([]int, len(l))
			for i := range idx {
				idx[i] = i
			}
			return idx, nil
		},
		// p joins path parts: p "rows" 3 "Caught" is "rows.3.Caught".
		"p": func(parts ...any) string {
			s := make([]string, len(parts))
			for i, x := range parts {
				s[i] = fmt.Sprint(x)
			}
			return strings.Join(s, ".")
		},
		"list":     func(xs ...string) []string { return xs },
		"contains": strings.Contains,
		// src links a results file in the repository.
		"src": func(file string) (template.HTML, error) {
			if _, err := os.Stat(filepath.Join(r.dir, file)); err != nil {
				return "", err
			}
			return template.HTML(fmt.Sprintf(`<a href="%s/blob/%s/results/%s"><code>results/%s</code></a>`,
				Source, r.ref, template.HTMLEscapeString(file), template.HTMLEscapeString(file))), nil
		},
	}
}

// renderTemplate executes a page body that is a template over results/.
// Source links point at engine, the commit the site is built from, so they
// show the files the figures were read from; "main" when it is not a commit.
func renderTemplate(resultsDir, engine, name, body string) (string, error) {
	if _, err := os.Stat(resultsDir); err != nil {
		return "", fmt.Errorf("%w (run from the repository root, or pass -results)", err)
	}
	ref := "main"
	if commit.MatchString(engine) {
		ref = engine
	}
	r := &results{dir: resultsDir, ref: ref, files: map[string]any{}}
	t, err := template.New(name).Funcs(r.funcs()).Option("missingkey=error").Parse(body)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, nil); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// showText is how s shows a string or a boolean.
func showText(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "yes"
		}
		return "no"
	default:
		return fmt.Sprint(x)
	}
}

var commit = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
