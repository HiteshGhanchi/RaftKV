package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fakeWeb copies the real web/ pages, layout and styles into a temp dir and
// adds stand-ins for the compiled scripts and the engine, so the generator
// can be tested without Node or a wasm build.
func fakeWeb(t *testing.T) (web, wasm string) {
	t.Helper()
	dir := t.TempDir()
	web = filepath.Join(dir, "web")
	for _, sub := range []string{"pages", "styles", "challenges", "scenarios"} {
		if err := copyTree(filepath.Join("..", "..", "web", sub), filepath.Join(web, sub)); err != nil {
			t.Fatal(err)
		}
	}
	if err := copyFile(filepath.Join("..", "..", "web", "layout.html"), filepath.Join(web, "layout.html")); err != nil {
		t.Fatal(err)
	}
	script := regexp.MustCompile(`<!--\s*script:\s*(\S+)\s*-->`)
	pages, _ := filepath.Glob(filepath.Join(web, "pages", "*.html"))
	sub, _ := filepath.Glob(filepath.Join(web, "pages", "*", "*.html"))
	pages = append(pages, sub...)
	for _, p := range pages {
		b, _ := os.ReadFile(p)
		for _, m := range script.FindAllStringSubmatch(string(b), -1) {
			write(t, filepath.Join(web, "dist", "js", m[1]+".js"), "// stand-in\n")
		}
	}
	wasm = filepath.Join(dir, "wasm")
	write(t, filepath.Join(wasm, "raftlab.wasm"), "\x00asm")
	write(t, filepath.Join(wasm, "wasm_exec.js"), "// stand-in\n")
	return web, wasm
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The real pages build, every internal link resolves, and they fit the budget.
func TestSite_InternalLinksResolve(t *testing.T) {
	web, wasm := fakeWeb(t)
	out := filepath.Join(t.TempDir(), "site")
	r, err := Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: out, Engine: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Pages < 4 {
		t.Fatalf("built %d pages, want at least index, play, challenges and about", r.Pages)
	}
	for _, f := range []string{"challenges/index.json", "challenges/commit-prev-term.json"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("the site lacks %s", f)
		}
	}
	play, _ := os.ReadFile(filepath.Join(out, "play.html"))
	for _, want := range []string{`<title>Play · raftlab</title>`, `<a href="play.html" aria-current="page">Play</a>`, `src="js/page-play.js"`, `Engine test`} {
		if !strings.Contains(string(play), want) {
			t.Errorf("play.html lacks %q", want)
		}
	}
	if !strings.Contains(string(play), `<a href="learn/index.html">Learn</a>`) {
		t.Error("the nav lacks the Learn link")
	}
}

func TestSite_BrokenLinkFails(t *testing.T) {
	web, wasm := fakeWeb(t)
	write(t, filepath.Join(web, "pages", "extra.html"), "<!-- title: X -->\n<!-- description: x -->\n<a href=\"missing.html\">x</a>\n")
	_, err := Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site")})
	if err == nil || !strings.Contains(err.Error(), `"missing.html" not found`) {
		t.Fatalf("err = %v, want a broken-link error", err)
	}
	// A colon in the fragment does not make a link external.
	write(t, filepath.Join(web, "pages", "extra.html"), "<!-- title: X -->\n<!-- description: x -->\n<a href='gone.html#t=1:2'>x</a>\n")
	_, err = Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site")})
	if err == nil || !strings.Contains(err.Error(), `"gone.html#t=1:2" not found`) {
		t.Fatalf("err = %v, want a broken-link error", err)
	}
	write(t, filepath.Join(web, "pages", "extra.html"), "<!-- title: X -->\n<!-- description: x -->\n<a href=\"/play.html\">x</a>\n")
	_, err = Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site")})
	if err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("err = %v, want an absolute-link error", err)
	}
	// A plain anchor fragment to a missing id fails; a route-style fragment
	// (with "=", as the play page's own links use) is never checked as an id.
	write(t, filepath.Join(web, "pages", "extra.html"), "<!-- title: X -->\n<!-- description: x -->\n<a href=\"engineering.html#no-such-section\">x</a>\n")
	_, err = Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site")})
	if err == nil || !strings.Contains(err.Error(), `no id="no-such-section"`) {
		t.Fatalf("err = %v, want a broken-anchor error", err)
	}
	write(t, filepath.Join(web, "pages", "extra.html"), "<!-- title: X -->\n<!-- description: x -->\n<a href=\"engineering.html#bugzoo\">x</a>\n<a href=\"play.html#seed=1&amp;mutation=none\">y</a>\n<a href=\"#main\">z</a>\n")
	if _, err := Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site")}); err != nil {
		t.Fatalf("a real anchor, a route fragment and a same-page anchor: err = %v", err)
	}
	// A broken same-page anchor is checked against the page's own ids.
	write(t, filepath.Join(web, "pages", "extra.html"), "<!-- title: X -->\n<!-- description: x -->\n<a href=\"#nope\">x</a>\n")
	_, err = Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site")})
	if err == nil || !strings.Contains(err.Error(), `no id="nope" on extra.html`) {
		t.Fatalf("err = %v, want a broken same-page anchor error", err)
	}
	// A broken anchor from a subdirectory page resolves "../engineering.html"
	// relative to that page, not to the top-level index.
	write(t, filepath.Join(web, "pages", "learn", "extra.html"), "<!-- title: X -->\n<!-- description: x -->\n<!-- draft: yes -->\n<a href=\"../engineering.html#no-such-section\">x</a>\n")
	_, err = Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site"), Drafts: true})
	if err == nil || !strings.Contains(err.Error(), `no id="no-such-section" on engineering.html`) {
		t.Fatalf("err = %v, want a broken anchor error naming engineering.html, not learn/engineering.html", err)
	}
	os.Remove(filepath.Join(web, "pages", "learn", "extra.html"))
	// A fragment after a query string is still checked, not lost with the query.
	write(t, filepath.Join(web, "pages", "extra.html"), "<!-- title: X -->\n<!-- description: x -->\n<a href=\"engineering.html?x=1#no-such-section\">x</a>\n")
	_, err = Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site")})
	if err == nil || !strings.Contains(err.Error(), `no id="no-such-section"`) {
		t.Fatalf("err = %v, want a broken-anchor error even with a query string first", err)
	}
}

func TestSite_Budget(t *testing.T) {
	web, wasm := fakeWeb(t)
	// Random-looking text does not compress, so this alone exceeds the budget.
	var b strings.Builder
	x := uint32(1)
	for b.Len() < 2*Budget {
		x = x*1664525 + 1013904223
		b.WriteByte("abcdefghijklmnopqrstuvwxyz0123456789"[x>>27])
	}
	write(t, filepath.Join(web, "dist", "js", "big.js"), b.String())
	_, err := Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site")})
	if err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatalf("err = %v, want a budget error", err)
	}
}

// The generator only empties directories it wrote itself.
func TestSite_RefusesToDeleteOtherDirectories(t *testing.T) {
	web, wasm := fakeWeb(t)
	out := t.TempDir()
	write(t, filepath.Join(out, "precious.txt"), "keep me")
	if _, err := Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: out}); err == nil {
		t.Fatal("built into a directory it did not create")
	}
	if _, err := os.Stat(filepath.Join(out, "precious.txt")); err != nil {
		t.Fatal("deleted a file it did not write")
	}
}

func TestSite_MissingHeaderFails(t *testing.T) {
	web, wasm := fakeWeb(t)
	write(t, filepath.Join(web, "pages", "extra.html"), "<p>no headers</p>\n")
	if _, err := Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site")}); err == nil {
		t.Fatal("built a page without a title")
	}
}

func TestSite_ScriptedPagesNeedTheEngine(t *testing.T) {
	web, _ := fakeWeb(t)
	if _, err := Build(Config{Web: web, Out: filepath.Join(t.TempDir(), "site")}); err == nil {
		t.Fatal("built pages that run the engine without the engine")
	}
}

// A page can pin a theme; then it gets no toggle. Other values are refused.
func TestSite_ThemeHeader(t *testing.T) {
	web, wasm := fakeWeb(t)
	write(t, filepath.Join(web, "pages", "notes.html"), "<!-- title: Notes -->\n<!-- description: x -->\n<!-- theme: notebook -->\n<p>x</p>\n")
	out := filepath.Join(t.TempDir(), "site")
	if _, err := Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: out}); err != nil {
		t.Fatal(err)
	}
	notes, _ := os.ReadFile(filepath.Join(out, "notes.html"))
	play, _ := os.ReadFile(filepath.Join(out, "play.html"))
	if !strings.Contains(string(notes), `data-theme-lock="notebook"`) || strings.Contains(string(notes), `id="theme-toggle"`) {
		t.Error("a pinned page lacks the lock or still has the toggle")
	}
	if !strings.Contains(string(play), `id="theme-toggle"`) || strings.Contains(string(play), `data-theme-lock="`) {
		t.Error("an ordinary page lacks the toggle or is pinned")
	}
	write(t, filepath.Join(web, "pages", "notes.html"), "<!-- title: Notes -->\n<!-- description: x -->\n<!-- theme: dark -->\n<p>x</p>\n")
	if _, err := Build(Config{Web: web, Wasm: wasm, Results: filepath.Join("..", "..", "results"), Out: filepath.Join(t.TempDir(), "site")}); err == nil {
		t.Fatal("accepted theme: dark")
	}
}
