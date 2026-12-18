// Command raftlab-site builds the static website from web/ (docs/design/P2-browser.md).
//
//	cd web && npm ci && npm run build     # TypeScript -> web/dist/js
//	./scripts/wasm.sh 0                   # or any build of bin/wasm/raftlab.wasm
//	go run ./cmd/raftlab-site -out site   # writes site/, checks links and the budget
//	go run ./cmd/raftlab-site -serve :8080
//
// Each page in web/pages is an HTML fragment whose first lines are comments
// naming its title, description and (optionally) its script:
//
//	<!-- title: Play -->
//	<!-- description: ... -->
//	<!-- script: page-play -->
//	<!-- theme: notebook -->   (optional: pin a theme, as Learn pages do)
//
// The generator wraps it in web/layout.html, copies web/styles, web/dist/js
// and the WebAssembly engine, then fails if an internal link is broken or the
// pages (HTML, CSS and JS, gzipped) are over the budget.
package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"raftlab/bridge"
)

// Budget is the most the pages may weigh, gzipped: every .html, .css and .js
// file, not counting the engine (design: CI `site` job).
const Budget = 200_000

// Source is the repository the footer links to.
const Source = "https://github.com/HiteshGhanchi/RaftKV"

// marker marks a directory as generator output, so it may be emptied.
const marker = ".raftlab-site"

// Config says where the inputs are and where the site goes.
type Config struct {
	Web     string // the web/ directory
	Wasm    string // directory with raftlab.wasm and wasm_exec.js; "" to skip
	Out     string
	Engine  string // shown in the footer
	Results string // the results/ directory, for *.tmpl.html pages
	Drafts  bool   // also build pages marked <!-- draft: yes -->
}

// navItems is the top bar in order. Pages that do not exist yet are left out.
var navItems = []struct{ Label, Page string }{
	{"Play", "play.html"},
	{"Challenges", "challenges.html"},
	{"Learn", "learn/index.html"},
	{"Engineering", "engineering.html"},
	{"About", "about.html"},
}

type navLink struct {
	Label, Href string
	Current     bool
}

type pageData struct {
	Title, Description, Script, Theme, Root, Engine, Source string
	Nav                                                     []navLink
	Content                                                 template.HTML
}

// Report is what a build produced.
type Report struct {
	Pages     int
	Scenarios map[string]bool // the scenarios the built pages use
	GzipBytes int             // HTML, CSS and JS, each file gzipped at level 9
}

func main() {
	var c Config
	flag.StringVar(&c.Web, "web", "web", "the web/ directory")
	flag.StringVar(&c.Wasm, "wasm", "bin/wasm", `directory holding raftlab.wasm and wasm_exec.js ("" to leave them out)`)
	flag.StringVar(&c.Out, "out", "site", "output directory")
	flag.StringVar(&c.Engine, "engine", "dev", "engine id shown in the footer (a git commit)")
	flag.StringVar(&c.Results, "results", "results", "the results/ directory the engineering page is generated from")
	flag.BoolVar(&c.Drafts, "drafts", false, "also build draft pages (Learn pages whose text is not written yet)")
	serve := flag.String("serve", "", "after building, serve the site on this address, for example :8080")
	static := flag.Bool("static", false, "with -serve: serve -out as it is, without building (for testing a built or downloaded site)")
	gen := flag.Bool("gen-challenges", false, "write web/challenges/*.json from harness/testdata/schedules and results/bugzoo.json (run from the repo root), then exit")
	flag.Parse()

	if *gen {
		zoo, err := bridge.ReadZoo("results/bugzoo.json")
		if err != nil {
			log.Fatal(err)
		}
		cs, err := bridge.GenerateChallenges("harness/testdata/schedules", zoo)
		if err != nil {
			log.Fatal(err)
		}
		if err := bridge.WriteChallenges(filepath.Join(c.Web, "challenges"), cs); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("wrote %d challenges to %s\n", len(cs), filepath.Join(c.Web, "challenges"))
		return
	}

	if *static && *serve == "" {
		log.Fatal("-static needs -serve")
	}
	if *static {
		if _, err := os.Stat(filepath.Join(c.Out, "index.html")); err != nil {
			log.Fatalf("-static: %s holds no built site: %v", c.Out, err)
		}
	} else {
		r, err := Build(c)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%d pages, %d bytes gzipped (budget %d), written to %s\n", r.Pages, r.GzipBytes, Budget, c.Out)
	}
	if *serve != "" {
		_ = mime.AddExtensionType(".wasm", "application/wasm")
		fmt.Printf("serving %s on http://localhost%s/\n", c.Out, *serve)
		log.Fatal(http.ListenAndServe(*serve, http.FileServer(http.Dir(c.Out))))
	}
}

// Build writes the site and checks it.
func Build(c Config) (Report, error) {
	var r Report
	if err := clean(c.Out); err != nil {
		return r, err
	}
	layout, err := template.ParseFiles(filepath.Join(c.Web, "layout.html"))
	if err != nil {
		return r, err
	}
	pagesDir := filepath.Join(c.Web, "pages")
	var pages []string
	err = filepath.WalkDir(pagesDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".html") {
			if draft, err := isDraft(p); err != nil || (draft && !c.Drafts) {
				return err
			}
			rel, _ := filepath.Rel(pagesDir, p)
			pages = append(pages, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		return r, err
	}
	sort.Strings(pages)
	exists := map[string]bool{}
	for _, p := range pages {
		if exists[outName(p)] {
			return r, fmt.Errorf("%s: two pages would both be written as %s", p, outName(p))
		}
		exists[outName(p)] = true
	}
	scenarios, err := bridge.ReadScenarios(filepath.Join(c.Web, "scenarios"))
	if err != nil {
		return r, err
	}
	byName := map[string]bridge.Scenario{}
	for _, s := range scenarios {
		byName[s.Name] = s
	}
	r.Scenarios = map[string]bool{}
	scripted := false
	for _, p := range pages {
		d, err := writePage(c, layout, p, exists, byName, r.Scenarios)
		if err != nil {
			return r, fmt.Errorf("%s: %w", p, err)
		}
		scripted = scripted || d.Script != ""
		r.Pages++
	}
	if err := copyTree(filepath.Join(c.Web, "styles"), filepath.Join(c.Out, "styles")); err != nil {
		return r, err
	}
	if err := copyTree(filepath.Join(c.Web, "challenges"), filepath.Join(c.Out, "challenges")); err != nil {
		return r, fmt.Errorf("%w (write them with: go run ./cmd/raftlab-site -gen-challenges)", err)
	}
	if err := copyTree(filepath.Join(c.Web, "dist", "js"), filepath.Join(c.Out, "js")); err != nil {
		return r, fmt.Errorf("%w (build the TypeScript first: cd web && npm ci && npm run build)", err)
	}
	if c.Wasm == "" && scripted {
		return r, errors.New("pages run the engine but -wasm is empty")
	}
	if c.Wasm != "" {
		for _, f := range []string{"raftlab.wasm", "wasm_exec.js"} {
			if err := copyFile(filepath.Join(c.Wasm, f), filepath.Join(c.Out, f)); err != nil {
				return r, fmt.Errorf("%w (build the engine first: ./scripts/wasm.sh 0)", err)
			}
		}
	}
	if err := CheckLinks(c.Out); err != nil {
		return r, err
	}
	n, err := GzipSize(c.Out)
	if err != nil {
		return r, err
	}
	r.GzipBytes = n
	if n > Budget {
		return r, fmt.Errorf("pages weigh %d bytes gzipped, over the %d-byte budget", n, Budget)
	}
	return r, nil
}

// clean empties out if it is earlier generator output (or creates it).
func clean(out string) error {
	entries, err := os.ReadDir(out)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(entries) == 0) {
		if err := os.MkdirAll(out, 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(out, marker), nil, 0o644)
	}
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(out, marker)); err != nil {
		return fmt.Errorf("%s is not empty and was not written by raftlab-site; refusing to delete it", out)
	}
	for _, e := range entries {
		if e.Name() == marker {
			continue
		}
		if err := os.RemoveAll(filepath.Join(out, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// outName is where a page is written: x.tmpl.html becomes x.html.
func outName(page string) string {
	if base, ok := strings.CutSuffix(page, ".tmpl.html"); ok {
		return base + ".html"
	}
	return page
}

var frontMatter = regexp.MustCompile(`^<!--\s*(\w+):\s*(.*?)\s*-->$`)

func writePage(c Config, layout *template.Template, page string, exists map[string]bool, scenarios map[string]bridge.Scenario, used map[string]bool) (pageData, error) {
	src, err := os.ReadFile(filepath.Join(c.Web, "pages", filepath.FromSlash(page)))
	if err != nil {
		return pageData{}, err
	}
	d := pageData{Engine: c.Engine, Source: Source}
	fail := func(err error) (pageData, error) { return d, err }
	d.Root = strings.Repeat("../", strings.Count(page, "/"))
	draft := false
	lines := strings.Split(string(src), "\n")
	body := 0
	for ; body < len(lines); body++ {
		m := frontMatter.FindStringSubmatch(strings.TrimSpace(lines[body]))
		if m == nil {
			break
		}
		switch m[1] {
		case "title":
			d.Title = m[2]
		case "description":
			d.Description = m[2]
		case "script":
			d.Script = m[2]
		case "draft":
			if m[2] != "yes" {
				return fail(fmt.Errorf("draft %q: write <!-- draft: yes -->, or remove the line", m[2]))
			}
			draft = true
		case "theme":
			if m[2] != "notebook" && m[2] != "lab" {
				return fail(fmt.Errorf("theme %q: want notebook or lab", m[2]))
			}
			d.Theme = m[2]
		default:
			return fail(fmt.Errorf("unknown header %q", m[1]))
		}
	}
	if d.Title == "" || d.Description == "" {
		return fail(errors.New("needs <!-- title: ... --> and <!-- description: ... --> lines first"))
	}
	content := strings.Join(lines[body:], "\n")
	if outName(page) != page {
		if content, err = renderTemplate(c.Results, c.Engine, page, content); err != nil {
			return fail(err)
		}
	}
	content, names, err := expandScenarios(content, d.Root, scenarios)
	if err != nil {
		return fail(err)
	}
	for _, n := range names {
		used[n] = true
	}
	if draftText.MatchString(content) && !draft {
		return fail(errors.New(`still has a class="draft-text" slot; write the text, or mark the page <!-- draft: yes -->`))
	}
	d.Content = template.HTML(content)
	page = outName(page)
	for _, n := range navItems {
		if exists[n.Page] {
			d.Nav = append(d.Nav, navLink{Label: n.Label, Href: d.Root + n.Page, Current: n.Page == page})
		}
	}
	var buf bytes.Buffer
	if err := layout.Execute(&buf, d); err != nil {
		return fail(err)
	}
	out := filepath.Join(c.Out, filepath.FromSlash(page))
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return fail(err)
	}
	return d, os.WriteFile(out, buf.Bytes(), 0o644)
}

var (
	linkAttr = regexp.MustCompile(`\b(?:href|src)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	scheme   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
	idAttr   = regexp.MustCompile(`(?:^|\s)id\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

// anchors returns the id="..." values an HTML page defines.
func anchors(html string) map[string]bool {
	ids := map[string]bool{}
	for _, m := range idAttr.FindAllStringSubmatch(html, -1) {
		ids[m[1]+m[2]+m[3]] = true
	}
	return ids
}

// anchorFrag matches a plain in-page anchor fragment (a real id, such as
// "bugzoo" or "main"). The play page's own fragments carry a route instead
// (seed=1&mutation=x, or r1=...), which is never an id and is left unchecked.
var anchorFrag = regexp.MustCompile(`^[A-Za-z][\w-]*$`)

// CheckLinks fails if any page links to a file of the site that does not
// exist, or to a fragment that looks like an in-page anchor but is not an id
// on the target page (itself, for a same-page link). Links with a scheme
// (https:, mailto:) are skipped.
func CheckLinks(out string) error {
	var broken []string
	pageAnchors := map[string]map[string]bool{} // relative path -> its ids, cached
	idsOf := func(rel string) (map[string]bool, error) {
		if ids, ok := pageAnchors[rel]; ok {
			return ids, nil
		}
		b, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		ids := anchors(string(b))
		pageAnchors[rel] = ids
		return ids, nil
	}
	err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(out, p)
		page := filepath.ToSlash(rel)
		pageAnchors[page] = anchors(string(b))
		for _, m := range linkAttr.FindAllStringSubmatch(string(b), -1) {
			link := strings.ReplaceAll(m[1]+m[2]+m[3], "&amp;", "&")
			// Split on "#" first, so a fragment after a "?" is not lost with it.
			beforeFrag, frag := link, ""
			if i := strings.Index(link, "#"); i >= 0 {
				beforeFrag, frag = link[:i], link[i+1:]
			}
			target := strings.SplitN(beforeFrag, "?", 2)[0]
			if strings.HasPrefix(link, "//") || scheme.MatchString(beforeFrag) {
				continue // another site
			}
			full := page // a fragment-only link points at its own page
			if target != "" {
				if strings.HasPrefix(target, "/") {
					broken = append(broken, fmt.Sprintf("%s: %q is absolute; links must be relative so the site works under any path", page, link))
					continue
				}
				full = path.Join(path.Dir(page), target)
				if strings.HasPrefix(full, "../") {
					broken = append(broken, fmt.Sprintf("%s: %q leaves the site", page, link))
					continue
				}
				if st, err := os.Stat(filepath.Join(out, filepath.FromSlash(full))); err != nil || st.IsDir() {
					broken = append(broken, fmt.Sprintf("%s: %q not found", page, link))
					continue
				}
			}
			if frag == "" || !anchorFrag.MatchString(frag) {
				continue // empty, or a route fragment rather than an anchor
			}
			ids, err := idsOf(full)
			if err != nil {
				return err
			}
			if !ids[frag] {
				broken = append(broken, fmt.Sprintf("%s: %q: no id=%q on %s", page, link, frag, full))
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(broken) > 0 {
		return fmt.Errorf("broken links:\n  %s", strings.Join(broken, "\n  "))
	}
	return nil
}

// GzipSize adds up every .html, .css and .js file under dir, each gzipped at
// level 9 (wasm_exec.js, Go's loader, counts too).
func GzipSize(dir string) (int, error) {
	total := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch filepath.Ext(p) {
		case ".html", ".css", ".js":
		default:
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		w, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		_, _ = w.Write(b)
		_ = w.Close()
		total += buf.Len()
		return nil
	})
	return total, err
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		return copyFile(p, filepath.Join(dst, rel))
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
