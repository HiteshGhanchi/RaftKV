# The browser site

The site at https://hiteshghanchi.github.io/RaftKV/ runs the project's own Go simulator, compiled
to WebAssembly, in the visitor's browser. There is no server: GitHub Pages serves static files, and
the engine runs on the visitor's own machine. This page is for a developer who has never seen the
site. The design and its decisions are in [`docs/design/P2-browser.md`](design/P2-browser.md); this
page says how the site is put together now.

## What it is

- **Home** (`web/pages/index.html`): what the site is, and a link to start a run.
- **Play** (`play.html`): the replay debugger in the browser. A cluster view, tabs for the Nodes
  table, Events, Faults, Debug (breakpoints and go-to), History (client operations and Porcupine's
  view), Compare (first divergence from correct code), and Share; a timeline; repro files and
  share links.
- **Challenges** (`challenges.html`): one card per bug-zoo mutation. The visitor injects faults
  until the mutated Raft fails a safety or linearizability property, and the same schedule must
  then pass with correct code.
- **Learn** (`learn/index.html` and six topic pages in `web/pages/learn/`): short lessons, each
  with preset scenarios that open at a step in Play.
- **Engineering** (`engineering.html`): the project's measurements, generated from `results/`.
- **About** (`about.html`): what the site is, the privacy statement, credits, licence and source.

## Layout of the code

- `web/pages/*.html`: the page bodies. Each starts with header comments (see below).
- `web/pages/engineering.tmpl.html`: the engineering page, a template over `results/`.
- `web/layout.html`: the shared layout (top bar, footer, theme handling, the page's script tag).
- `web/styles/site.css`: the one stylesheet.
- `web/src/*.ts`: TypeScript, compiled with `tsc` only, with no bundler and no minifier. The
  page entry points are `page-play.ts`, `page-learn.ts` and `page-challenges.ts`. `engine.ts` is the
  engine client on the page, with request ids and the watchdog. `worker.ts` runs the engine in a
  Web Worker. The views and controls are in `cluster.ts`, `timeline.ts`, `history.ts`,
  `breakpoints.ts` and `tabs.ts`. `challenge.ts` holds challenge progress. `api.ts` types the
  bridge's JSON, and `golden.check.ts` checks those types against the Go golden snapshot.
- `web/scenarios/*.json`: the Learn scenarios (see "How to add things").
- `web/challenges/*.json`: the challenge definitions. They are generated, and committed.
- `web/e2e/*.spec.ts`: the Playwright tests (`site.spec.ts`, `a11y.spec.ts`, `timings.spec.ts`),
  with `helpers.ts`.
- `web/test/parity.mjs`: runs the engine under Node, for the native/wasm parity check.
- `bridge/`: the Go JSON API that the engine exposes. The operations and their shapes are in the op
  table in `docs/design/P2-browser.md`. The golden file `bridge/testdata/snapshot-*.json` pins the
  contract, and the TypeScript build checks it.
- `cmd/raftlab-wasm`: the WebAssembly entry point (`main_js.go`), and a native driver
  (`main_other.go`) that prints the same lines, for the parity check.
- `cmd/raftlab-site`: the page generator and its checks. `main.go` holds the build, the link and
  anchor check and the budget. `learn.go` expands scenario widgets. `engineering.go` fills in the
  engineering page.

Each page in `web/pages` begins with header comments that `writePage` in `cmd/raftlab-site/main.go`
reads:

```html
<!-- title: Play -->
<!-- description: One line about the page -->
<!-- script: page-play -->
<!-- theme: notebook -->
<!-- draft: yes -->
```

- `title` and `description` are required.
- `script: NAME` loads `js/NAME.js` (built from `web/src/NAME.ts`).
- `theme: notebook` or `theme: lab` pins a theme. Without it, the page follows the visitor's system
  setting, or the choice the visitor saved.
- `draft: yes` builds the page only with `-drafts`.

A page named `*.tmpl.html` is a Go template over `results/`. It is written as `*.html`. The
engineering page is the only one today.

## Build and run locally

You need Go 1.22 or newer (the module's version), Node 22 (the version CI uses), and `python3`
(used by `scripts/wasm.sh`). Run the steps in this order. Each builds on the one before.

Build the TypeScript:

```bash
cd web && npm ci && npm run build
```

`npm run build` compiles `web/src` into `web/dist/js` with three `tsc` configurations. The last one
type-checks the Go golden snapshot against `api.ts`, and emits nothing.

Build the engine:

```bash
./scripts/wasm.sh 0
```

The script builds `bin/wasm/raftlab.wasm` and copies `wasm_exec.js` next to it. The argument is the
number of seeds to compare between the native and the wasm build. The eight repros in
`harness/testdata/schedules` are always compared, so `0` checks only those. The script fails if the
two builds print different lines. It also prints the sizes, and it rewrites `results/wasm.json`.
Run `git checkout results/wasm.json` afterwards, unless you mean to update the committed numbers.

Build the site into `site/`:

```bash
go run ./cmd/raftlab-site -out site
```

The generator prints a line such as `N pages, N bytes gzipped (budget 200000), written to site`. It
refuses to delete the contents of `-out` unless the directory is empty or an earlier run of the
generator made it.

Build the site and serve it on port 8088:

```bash
go run ./cmd/raftlab-site -serve :8088
```

Serve the site already in `-out`, without rebuilding it:

```bash
go run ./cmd/raftlab-site -out site -serve :8088 -static
```

Flags of `cmd/raftlab-site`:

| Flag | Default | What it does |
|---|---|---|
| `-web` | `web` | the `web/` directory |
| `-wasm` | `bin/wasm` | where `raftlab.wasm` and `wasm_exec.js` are; `""` leaves them out (pages that run the engine then fail the build) |
| `-out` | `site` | the output directory |
| `-engine` | `dev` | the engine id shown in the footer (a git commit) |
| `-results` | `results` | the directory the engineering page reads |
| `-drafts` | off | also build pages marked `draft: yes` |
| `-serve` | none | after building, serve the output on this address |
| `-static` | off | with `-serve`: serve `-out` as it is, without building |
| `-gen-challenges` | off | rewrite `web/challenges` from `harness/testdata/schedules` and `results/bugzoo.json` (run from the repository root), then exit |

## Tests

Go tests for the generator, the link and anchor check, the scenario rules, the budget and the
engineering page (`TestEngineering_EveryNumberHasSource`):

```bash
go test ./cmd/raftlab-site ./bridge
```

Browser tests, in Chromium only (run the build steps above first):

```bash
cd web && npx playwright install chromium && npx playwright test
```

The Playwright config (`web/playwright.config.ts`) starts the site itself, on port 8090. By default
it builds the site with drafts, so the Learn tests run. With `PW_STATIC=1` it serves `site/` as it
was built, which is what CI does. `PW_CHROMIUM=PATH` uses a Chromium binary that is already on the
machine instead of Playwright's download.

The spec files are:

- `site.spec.ts`: page smoke tests with no console errors, the browser engine against the native
  trace hashes on 20 seeds, stepping and going back, a clicked fault surviving a share link and a
  reload, a challenge solved with its reference schedule, the keyboard flow, a phone-width check, the
  debugger, Compare, repro files, History and the Learn pages.
- `a11y.spec.ts`: accessibility. See the section below.
- `timings.spec.ts`: browser timings. It writes to `TIMINGS_OUT`, and the committed numbers are in
  `results/wasm-browser.json`:

  ```bash
  cd web && TIMINGS_OUT=../results/wasm-browser.json npx playwright test timings
  ```

The Learn tests skip when the Learn pages are not in the build, unless `LEARN_REQUIRED=1` is set.
CI sets it, so they cannot skip there. To run them by hand, build a drafts site into `site/` and
test it as built:

```bash
go run ./cmd/raftlab-site -drafts -out site
```

```bash
cd web && PW_STATIC=1 LEARN_REQUIRED=1 npx playwright test site -g "learn pages"
```

Native and wasm parity is checked in two places. `scripts/wasm.sh` compares the native driver with
Node on the seeds you pass and on the repros. The parity test in `site.spec.ts` compares the
browser's engine with the native hashes on 20 seeds.

## Budgets

Two limits are enforced, one at build time and one in CI.

- **Pages.** Every `.html`, `.css` and `.js` file in the output, each gzipped at level 9 and added
  up. The total must be at most 200,000 bytes (`Budget` in `cmd/raftlab-site/main.go`). The build
  fails over the limit. The engine is not counted. To see the current size, run
  `go run ./cmd/raftlab-site -out site` and read the printed line.
- **Engine.** `bin/wasm/raftlab.wasm`, gzipped at level 9, must be at most 1,200,000 bytes when built
  with Go 1.22. The `wasm` job in `.github/workflows/ci.yml` fails otherwise. To see the current
  size, run `./scripts/wasm.sh 0` and then `gzip -9 -c bin/wasm/raftlab.wasm | wc -c`. Newer Go
  versions produce a larger file. CI reports their size but does not enforce the limit on them.

## CI and deploy

The workflow is `.github/workflows/site.yml`. It runs on every push and every pull request.

- **`site`** installs the dependencies, runs `npm run build` and `npm run check:e2e` (a type check of
  the tests), builds the engine with Go 1.22, and runs the generator. The generator checks links and
  the budget. The job uploads `site/` as the `site` artifact. It then builds a second site with
  `-drafts` and uploads it as `site-drafts`. That copy is tested and never deployed. The job also
  prepares the Pages artifact, but only on a push to `main` when `PAGES_DEPLOY` is `"true"`.
- **`browser`** needs `site`. It runs the Playwright tests against the `site` artifact with
  `PW_STATIC=1`. It then runs the Learn tests against `site-drafts` with `LEARN_REQUIRED=1`. The
  Playwright reports are uploaded whether the tests pass or not.
- **`deploy`** needs `site` and `browser`. It runs only on a push to `main`, and only when the
  repository variable `PAGES_DEPLOY` is `"true"`. It publishes the Pages artifact with
  `actions/deploy-pages`.

The other workflow, `.github/workflows/ci.yml`, has the `wasm` job, which vets the browser build,
builds the engine, enforces the engine budget on Go 1.22 and checks parity on 200 seeds plus the
repros.

## How to add things

### A Learn scenario

A scenario is one file, `web/scenarios/NAME.json`. Its fields are:

| Field | Required | Meaning |
|---|---|---|
| `title` | yes | the widget's heading |
| `open` | yes | how the run opens: `seed`, `mutation` and `faults` (`seed` or `manual`), or `link` |
| `step` | yes | the step the widget opens at |
| `assert` | yes | a debugger condition that must hold at `step`; the conditions are in `docs/DEBUGGER.md` |
| `first` | no | a condition that must first hold at `step` (no earlier step) |
| `ends` | no | how the whole run ends: `ok`, `violation` or `not linearizable` |
| `caption` | yes | the text under the widget |

`bridge/scenario.go` and `TestScenarios_Assertions` check these rules:

- `assert` holds at `step`, and `first` (if set) first holds there.
- Every number in `title` and `caption` must be the step, or a number that appears in `assert` or
  `first`. The paper references `Figure 2`, `Figure 8`, and sections from §5.1 to §5.4.2 and from
  §6.3 to §6.4 are allowed.
- A number written in words (such as "two" or "dozens") is refused, because the check cannot read it.
- `open` may not use the `op`, `swarm` or `repro` fields.

Place the scenario in a page with exactly this line:

```html
<div class="scenario" data-scenario="NAME"></div>
```

The generator fills in the title, the caption and an "Open in Play" link. An unknown name fails the
build. A scenario file that no page uses fails `TestScenarios_Referenced`.

### A Learn page

Copy an existing page from `web/pages/learn/` and change its header comments. Add the page to
`web/pages/learn/index.html`, and to any navigation links that should point at it. Learn pages use
the notebook theme, which they pin with `<!-- theme: notebook -->`.

While the text is not written, mark the page `<!-- draft: yes -->` and put `class="draft-text"` on
each slot that still needs text. The build refuses a page that keeps a `draft-text` slot without
being a draft. Draft pages are built only with `-drafts`, so they are tested by CI and never
deployed.

### A figure on the engineering page

The engineering page is `web/pages/engineering.tmpl.html`. Every figure is read from a file in
`results/`, with one of two template functions:

- `{{n "file.json" "path" "format"}}` shows a number. The formats are `int` (grouped integer), `1`,
  `2` and `3` (that many decimal places), `pct` (a fraction shown as a percentage), `x` (a multiplier
  shown with ×), `raw` (no grouping, for numbers inside commands) and `s` (nanoseconds shown as
  seconds).
- `{{s "file.json" "path"}}` shows a string or a boolean. A boolean shows as yes or no.
- `{{src "file.json"}}` links to a results file in the repository.

A path uses dots: object keys, list indexes, and `#` for a list's length.

`TestEngineering_EveryNumberHasSource` in `cmd/raftlab-site/engineering_test.go` fails on any digit
or number word on the page that is not read from a results file. Digits inside `<code>` and inside
attributes such as `aria-label` are checked too. The exceptions are the names `p50`, `p90` and `p99`,
`Figure 8`, and file names under `results/`. The same test checks that each marked figure equals its
value in the file, and that it is shown in its format.

## Privacy and storage

The site has no analytics, no cookies and no third-party requests, and it uses system fonts only.
Nothing leaves the browser. A shared run is in the URL fragment, which the browser never sends to a
server. The test below checks the no-request and no-cookie claims. Analytics and the system-font
choice are not checked by name: the request test would catch an analytics script loaded from another
origin, and the font choice rests on the stylesheet.

The site uses two `localStorage` keys:

- `raftlab-theme` stores the visitor's theme choice. It is written only when the choice differs from
  the system setting, so that the page keeps following the system otherwise.
- `raftlab-challenges` stores the challenge progress.

A Playwright test (`no request leaves the site and no cookie is set`) visits the pages, opens a run,
draws Porcupine's view and opens a Learn widget, and fails on any request to another origin or any
cookie.

The engine runs in a Web Worker. The engine client times every request. If a request runs longer than
`WATCHDOG_MS` (15 seconds, in `web/src/engine.ts`), the client terminates the worker and starts a
fresh one. Pending requests then fail, and the page reopens its run. The watchdog is needed because
the checker's timeout cannot be relied on inside WebAssembly (see the design).

## Accessibility

`web/e2e/a11y.spec.ts` checks the following.

- **axe-core**, with the WCAG 2.0, 2.1 and 2.2 rules at levels A and AA, plus axe's best-practice
  rules (headings, landmarks, tabindex, the skip link and similar). It audits:
  - every static page, in both themes. The Learn pages pin the notebook theme, and the test checks
    that they do;
  - the play page in each of its seven tabs (Nodes, Events, Faults, Debug, History, Compare and
    Share), at the violation (the cluster and the events list in red), and with Compare's result
    shown, in both themes;
  - challenge mode, in both themes;
  - every Learn scenario's view, open, on each Learn page.
- **A self-test.** The audit runs on a page with a deliberate low-contrast paragraph, an unlabelled
  button, an image without alternative text, and two 10 px buttons. It must report `color-contrast`,
  `button-name`, `image-alt` and `target-size`, so a clean result means something.
- **Contrast that axe leaves undecided.** On the play page, in both themes, axe may return an
  "incomplete" contrast result only for four known reasons: the measurement grid's gradient (covered
  by the token test below); text drawn over the cluster drawing (the node labels and the link text);
  one-digit Nodes table cells; and Nodes table headers clipped by their scroll box. Any other reason
  fails the test.
- **Colour tokens.** The test reads the theme's colour tokens from the page and checks, in both
  themes:
  - each text colour on the ground, the grid and the panel, at 4.5:1;
  - the text colours used on each tint (the live, fault and bad tints) laid over each surface, at
    4.5:1;
  - the ground colour on the live colour (the primary button), at 4.5:1;
  - the control border and focus colours against each surface, at 3:1.

  These checks cover the colour combinations the stylesheet uses. They do not check every pixel. A
  separate test does the same for a visitor whose system is dark and who has chosen no theme: that
  visitor must get the same token values as the lab theme, and must pass the same checks. This page
  does not list the colour values; the token test is the reference.
- **Target size** (WCAG 2.5.8, 24 by 24 CSS px). The test covers buttons, inputs, selects, summaries,
  tabs, elements with `role="button"`, links, and cluster nodes. It runs on each play-page tab, and on
  every static page and an open Learn widget, at desktop and phone widths. A link is exempt only when
  it is inline in a sentence (its block holds other text) and is not in the navigation. The history
  strip's bars are exempt, because the table's step buttons are the 24 px targets.
- **Keyboard.** One test runs the play page with Tab, Enter, the arrow keys, `v`, and the arrow keys
  on the tab list. A second test, in each of the seven tabs, checks that every visible, enabled control
  is reached by Tab. The contents of a closed `details` element cannot take focus, so they are skipped.
- **Reduced motion.** The test first checks, with motion on, that the in-flight message dots are
  spread along their links. That is the control. With reduced motion on, it checks that every dot sits
  at the middle of its link, that no element has a CSS animation or transition, and that playback
  still works.
- **Live region.** The `aria-live="polite"` region announces an election ("became leader in term")
  and a violation ("Violation: LeaderCompleteness").

What these tests do not cover:

- No test uses a real screen reader (NVDA, JAWS, VoiceOver or TalkBack). The tests check the markup
  and the announcements, not how a screen reader speaks them.
- The SVG drawing's own announcements are not tested. The Nodes table holds the same state as text,
  and is the equivalent for a screen reader.
- The phone checks use Chromium's emulated 390 by 844 viewport, not a real phone.
- Only Chromium is tested.
- axe cannot decide contrast over the grid. The token test stands in for it, and checks the colour
  combinations the stylesheet uses, not every pixel.
- Some states are not audited: the Share tab with a link in a long run, a partition drawn on the
  cluster, and the history strip with 16 clients.

The commitments behind these tests are in `docs/design/P2-browser.md`, under "Accessibility and
mobile basics".

## Known limits

- Browser tests run in Chromium only.
- The diff operation (the Compare tab) holds both runs' events in memory at once. The design's API
  table describes the cost.
- The `no-dedup` Learn scenario stops at step 22, the run's first retry, which is before any leader
  exists. Its caption is worded to match: it describes the retry and the outcome of the whole run, not
  an election.
- Analytics are not enabled. Design question 14 (analytics) is still open.
- The home page makes no comparison with other tools until the owner decides the wording (design
  question 8).
- Speed figures come from one development laptop (see `results/wasm-browser.json`). Phone speed is
  not measured.
