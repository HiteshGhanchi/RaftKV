package main

import (
	"encoding/json"
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	dataMark = regexp.MustCompile(`<data value="([^"]*)" data-from="([^"#]*)#([^"]*)" data-fmt="([^"]*)">([^<]*)</data>`)
	textMark = regexp.MustCompile(`<span data-from="([^"#]*)#([^"]*)">([^<]*)</span>`)
	anyTag   = regexp.MustCompile(`(?s)<[^>]*>`)
	attrText = regexp.MustCompile(`\b(?:aria-label|aria-description|title|alt|placeholder|content)\s*=\s*"([^"]*)"`)
	digit    = regexp.MustCompile(`\p{N}`)
	shownNum = regexp.MustCompile(`^-?[0-9][0-9,]*(?:\.[0-9]+)?`)
	// Words with digits that are names, not figures: percentiles, the
	// paper's figure, and file names under results/.
	names = regexp.MustCompile(`\bp(?:50|90|99)\b|Figure 8|results/[A-Za-z0-9.*_-]+`)
	// Numbers written as words, which no mark can carry.
	numberWords = regexp.MustCompile(`(?i)\b(?:one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|twenty|hundreds?|thousands?|millions?|dozens?|twice|half)\b`)
)

// expect is the test's own idea of each format, so a wrong scale or unit
// in the generator is not checked against itself.
var expect = map[string]struct {
	scale    float64
	decimals int
	unit     string
	grouped  bool
}{
	"int": {1, 0, "", true},
	"raw": {1, 0, "", false},
	"1":   {1, 1, "", true},
	"2":   {1, 2, "", true},
	"3":   {1, 3, "", true},
	"pct": {100, 1, "%", true},
	"x":   {1, 2, "×", true},
	"s":   {1e-9, 1, " s", true},
}

// provenance checks a page's <main>: every marked figure equals its value in
// results/, the shown number is that value in its format, and no digit or
// number word is left outside the marks. Digits in <code> and in attributes
// count too; only the names in `names` (p50, Figure 8, results/ file names)
// are let through.
func provenance(page, resultsDir string) (marks int, errs []string) {
	start, end := strings.Index(page, "<main"), strings.LastIndex(page, "</main>")
	if start < 0 || end < start {
		return 0, []string{"no <main> element"}
	}
	main := page[start:end]
	files := map[string]any{}
	get := func(file, path string) (any, error) {
		v, ok := files[file]
		if !ok {
			b, err := os.ReadFile(filepath.Join(resultsDir, file))
			if err != nil {
				return nil, err
			}
			if v, err = decodeResult(b); err != nil {
				return nil, err
			}
			files[file] = v
		}
		return lookup(v, path)
	}
	for _, m := range dataMark.FindAllStringSubmatch(main, -1) {
		marks++
		raw, file, path, format, shown := m[1], m[2], html.UnescapeString(m[3]), m[4], html.UnescapeString(m[5])
		v, err := get(file, path)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s#%s: %v", file, path, err))
			continue
		}
		if n, ok := v.(json.Number); !ok || n.String() != raw {
			errs = append(errs, fmt.Sprintf("%s#%s is %v in the file, the page says %s", file, path, v, raw))
			continue
		}
		f, ok := expect[format]
		if !ok {
			errs = append(errs, fmt.Sprintf("%s#%s: unknown format %q", file, path, format))
			continue
		}
		// The whole text is the number and its unit, nothing more.
		num := shownNum.FindString(shown)
		want, _ := strconv.ParseFloat(raw, 64)
		got, err := strconv.ParseFloat(strings.ReplaceAll(num, ",", ""), 64)
		tol := 0.5*math.Pow(10, -float64(f.decimals)) + 1e-9
		if err != nil || shown != num+f.unit || (!f.grouped && strings.Contains(num, ",")) || math.Abs(got-want*f.scale) > tol {
			errs = append(errs, fmt.Sprintf("%s#%s: shows %q for %s", file, path, shown, raw))
		}
	}
	for _, m := range textMark.FindAllStringSubmatch(main, -1) {
		marks++
		file, path, shown := m[1], html.UnescapeString(m[2]), html.UnescapeString(m[3])
		v, err := get(file, path)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s#%s: %v", file, path, err))
			continue
		}
		if showText(v) != shown {
			errs = append(errs, fmt.Sprintf("%s#%s is %q in the file, the page says %q", file, path, showText(v), shown))
		}
	}
	rest := dataMark.ReplaceAllString(main, " ")
	rest = textMark.ReplaceAllString(rest, " ")
	var shown []string // text a reader sees or hears, outside the marks
	for _, m := range attrText.FindAllStringSubmatch(rest, -1) {
		shown = append(shown, html.UnescapeString(m[1]))
	}
	shown = append(shown, strings.Split(html.UnescapeString(anyTag.ReplaceAllString(rest, " ")), "\n")...)
	for _, line := range shown {
		line = names.ReplaceAllString(line, " ")
		if digit.MatchString(line) || numberWords.MatchString(line) {
			errs = append(errs, fmt.Sprintf("a number that comes from no results file: %q", strings.Join(strings.Fields(line), " ")))
		}
	}
	return marks, errs
}

// Design W10: every number on the engineering page comes from results/.
func TestEngineering_EveryNumberHasSource(t *testing.T) {
	web, wasm := fakeWeb(t)
	out := filepath.Join(t.TempDir(), "site")
	results := filepath.Join("..", "..", "results")
	if _, err := Build(Config{Web: web, Wasm: wasm, Results: results, Out: out}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "engineering.html"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	marks, errs := provenance(page, results)
	for _, e := range errs {
		t.Error(e)
	}
	if marks < 100 {
		t.Errorf("only %d marked figures; the page should show well over 100", marks)
	}

	// The check itself catches a bare number, a changed figure and a
	// misformatted one.
	for _, c := range []struct{ name, from, to string }{
		{"bare number", "Bug zoo</h2>", "Bug zoo</h2><p>It took 42 ms.</p>"},
		{"changed value", `<data value="10000" data-from="chaos-10000.json#Runs"`, `<data value="9999" data-from="chaos-10000.json#Runs"`},
		{"misformatted", `data-from="chaos-10000.json#Runs" data-fmt="int">10,000<`, `data-from="chaos-10000.json#Runs" data-fmt="int">1,000<`},
		{"changed text", `<span data-from="wasm.json#engine">`, `<span data-from="wasm.json#engine">0`},
		{"extra text in a mark", `data-fmt="int">10,000<`, `data-fmt="int">10,000 (or 42)<`},
		{"number in an attribute", `aria-label="Bug zoo, scrolls"`, `aria-label="Bug zoo, 42 rows"`},
		{"number in code", "Bug zoo</h2>", "Bug zoo</h2><p><code>-seeds 42</code></p>"},
		{"other digits", "Bug zoo</h2>", "Bug zoo</h2><p>４２</p>"},
		{"number word", "Bug zoo</h2>", "Bug zoo</h2><p>forty-two, or twenty</p>"},
	} {
		if !strings.Contains(page, c.from) {
			t.Fatalf("%s: the page lacks %q", c.name, c.from)
		}
		if _, errs := provenance(strings.Replace(page, c.from, c.to, 1), results); len(errs) == 0 {
			t.Errorf("%s: not caught", c.name)
		}
	}
}

// A template that reads a missing figure fails the build.
func TestEngineering_MissingFigureFailsBuild(t *testing.T) {
	_, err := renderTemplate(filepath.Join("..", "..", "results"), "dev", "x", `{{n "chaos-10000.json" "NoSuchKey" "int"}}`)
	if err == nil || !strings.Contains(err.Error(), "NoSuchKey") {
		t.Fatalf("err = %v, want a missing-key error", err)
	}
}
