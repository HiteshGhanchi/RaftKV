# P2 design: Raftlab in the browser

Status: **approved by the owner on 2026-12-09** (all decisions as recommended; see `docs/DECISIONS.md`).
Progress: **M1 done** (`bridge/`, `cmd/raftlab-wasm`, the parity check in CI, `results/wasm.json`,
the checker-timeout test under wasm). **M2 done** (`web/` with `tsc`, worker and engine client,
`cmd/raftlab-site`, `play.html` with the Nodes table and transport controls, CI `site`). The
facts below come from scratch programs run against a copy of the repository outside the tree
(nothing was committed). M1 turns each of these programs into a command in the repo with a file in
`results/`. Until then, none of these numbers goes into the README.

## Goal

Put the real, tested simulated path (`raft/`, `peer/`, `kv/`, `storage/`, `sim/`, `harness/`,
`debug/`, `check/`) on a static website. A visitor can:

- run any seed and watch the cluster;
- step forward and back and set breakpoints;
- inject faults by clicking, and share the exact run as a link;
- try to break a mutated Raft (the bug-zoo challenge);
- inspect the linearizability check;
- read learn pages and an engineering page whose numbers all come from `results/`.

CI must prove that the browser build and the native build produce identical trace hashes. The
site is hosted on GitHub Pages and needs no server.

Constraints carried over from the project rules:

- **Determinism.** The bridge adds no wall-clock reads, global randomness, goroutines or
  behaviour-affecting map iteration to the simulated path.
- **Evidence only.** Every number is either measured with its command or marked as an estimate.
- **Process.** Two options per real decision, with a recommendation. Small milestones, each ending
  with green tests and a commit.
- **Dependencies.** The Go module keeps Porcupine as its only dependency. Nothing from npm is
  shipped to visitors.

## Facts measured or checked (2026-12-09)

Method: a copy of the tree in a scratch directory, Go 1.22.2 and Node v22.17.1. Two programs:

- a measurement program built both natively and with `GOOS=js GOARCH=wasm`, run under
  `$(go env GOROOT)/misc/wasm/wasm_exec_node.js`;
- a prototype bridge (`syscall/js`, one exported function taking and returning JSON strings)
  driven from a Node script.

| Question | Result |
|---|---|
| Native vs wasm on the current tree: seeds 1–50 (trace hash, steps, violation, verdict) plus all 8 `harness/testdata/schedules` repros (hash, steps, property) | **Byte-identical output** (58 lines, `cmp` clean) |
| wasm size, harness only (same as the spike) | 3,001,061 bytes raw, **850,105 gzip -9** |
| plus `debug/`, `syscall/js`, `encoding/json` (minimal bridge) | 3,138,687 raw, **882,523 gzip -9** |
| Prototype bridge with every op below, Porcupine HTML and `compress/flate` links | 4,026,455 raw, **1,117,034 gzip -9**; 1,094,475 with `-ldflags="-s -w"` |
| Share of `compress/flate` | about 46 KB gzip (1,091,752 → 1,045,440 when removed) |
| Share of Porcupine's HTML visualisation | about 25 KB gzip (1,117,034 vs 1,091,752) |
| `wasm_exec.js` (Go 1.22) | 16,687 bytes raw, 4,277 gzip -9 |
| Snapshot JSON at 50% of a run (nodes with full logs, in-flight messages, last step's events, faults), seeds 1–50 | p50 8,732 B, max 34,078 B. Nodes alone are up to 28,605 B, almost all of it logs |
| Events per run, seeds 1–50 | p50 14,381, max 31,885. As JSON Lines: p50 1.46 MB, max 3.57 MB |
| Retained heap of one finished `debug.Session` (which keeps every event) | p50 2.1 MB, max 4.3 MB, the same in wasm and native |
| Porcupine HTML for the 8 corpus repros | 38,822–149,054 B |
| **A clicked fault keeps the prefix:** fault inserted at `Now()+1ns`, cursor before the faults stop, seeds 1–300 where that holds | Trace prefix through the current step identical in **228/228** |
| Same, fault inserted at exactly `Now()` | Identical in only **32/228**. The fault's timer was scheduled earlier, so it has a lower sequence number and can run before events already shown at the same instant |
| Dropping the recorded `stop` entry when rebuilding a schedule | Changes the trace after the faults stop. The `stop` timer is itself a trace event; this showed up in 45 of 200 seeds whose cut point was in the settle phase. The entry must be kept |
| Challenge sanity: corpus repro with its schedule removed, mutation on | 7/8 pass, so faults are needed to fail; with their schedules all 8 fail, and correct code passes. `no-dedup` fails with no faults in 37/100 seeds of its options; with drop = dup = 0 it fails in 0/100 without faults and 58/100 with the seed's random faults, and correct code passes all 58 |
| Share-link size, options + schedule JSON → raw DEFLATE → base64url | Corpus repros 396–966 chars. Recorded schedules of seeds 1–200: p50 1,075, max 2,310 chars (27 faults p50, 88 max). Seed-only session 366–372 |
| `syscall/js` callback path, including Porcupine's goroutines inside `finish` | Works under Node: open, forward, back, break, continue, finish, link, unlink |
| `uint64` in JSON | Trace hashes sent as JSON numbers arrive in JS rounded (for example `4704848543819510000`). **Hashes and seeds must be strings** |
| GitHub Pages headers (an existing github.io site) | `.wasm` is served as `content-type: application/wasm` with `vary: Accept-Encoding`; HTML is served gzipped. Verified at the first deploy (2026-12-17): the 3,823,579-byte `raftlab.wasm` is served with `content-encoding: gzip`, 1,187,887 bytes on the wire, so the `.wasm.gz` fallback is not needed |
| Go 1.24 moved `wasm_exec.js` from `misc/wasm` to `lib/wasm`, and the file must match the toolchain version | Checked (golang/go#68024, CL 604696). The build script looks in both places |
| Browser URL limits | Chromium caps URLs at 2 MB and shows up to 32 KB in the address bar (Chromium URL display guidelines). The fragment is never sent to the server |

**Timings: do not quote.** Another job held the machine at a load average of about 18–25
throughout. In the same window native ran anywhere from 34 to 116 seeds/s, against 106–108 idle in
`docs/PLAN_V2.md` §2.1. Under that load:

- Best runs: native 115.7 seeds/s, wasm under Node 22.0 seeds/s (45.5 ms per seed). This agrees
  with the idle spike (about 5x slower).
- `back 1` at 90% of a run, 50 seeds: native p50 22.9 / p99 57.3 ms; wasm p50 63.5 / p99 224.4 ms.
- Warm-up: instantiate and start took 42 ms. The first `forward 5000` took 148 ms, later ones
  49–78 ms. The first `finish` (with Porcupine) took 235 ms, later ones 6–14 ms.
- **Estimate for an idle laptop**, from `results/debug-back.json` (9.2 ms p50, 24.8 ms p99 at 90%)
  times the measured 5x: `back 1` at 90% costs about 46 ms p50 and 124 ms p99 in wasm. Browser and
  phone speed are **not measured**.

## Design decisions (two options each, with a recommendation)

**W1. JS ↔ Go transport.**
(a) One exported function, `raftlabCall(request string) string`, carrying JSON.
(b) Build JS objects field by field with `js.ValueOf` and `js.Value.Set`.
**Recommend (a).** It crosses the boundary once per call, and `JSON.parse` is native. Marshalling a
typical snapshot took 0.29 ms p50 in wasm (loaded machine). The same JSON contract can be tested
natively in Go.

**W2. How state reaches the UI.**
(a) A full snapshot after every command; the view is a pure function of the snapshot.
(b) Event deltas, with the UI rebuilding cluster state from events.
**Recommend (a).** With (b) the UI would re-implement simulator logic, could drift from it, and
would have to rebuild everything after every `back`. Snapshots are 8.7 KB p50. Sending only the
last 16 log entries per node by default, with the full log on request (`node` op), keeps the worst
case small: the worst case was 34 KB, and logs are most of it.

**W3. Where the bridge logic lives.**
(a) Everything in `cmd/raftlab-wasm` behind `syscall/js`.
(b) A platform-independent package `bridge/` (request → response, JSON in and out), plus about 60
lines of `syscall/js` glue in `cmd/raftlab-wasm/main_js.go`. A native `main_other.go` speaks the
same protocol as JSON lines on stdin/stdout.
**Recommend (b).** The whole API is then tested by `go test` natively. The native driver produces
the reference lines for the parity check. The Node and Playwright tests call the exact
`raftlab.wasm` that gets deployed.

**W4. Back, goto and timeline scrubbing.**
(a) Deterministic re-execution, as in V1. The worker coalesces requests: while one `goto` runs,
newer ones queue up, and only the latest is executed.
(b) Also record view-only keyframes every N steps for an instant preview while dragging, with an
exact `goto` on release.
**Recommend (a)**, the same reasoning as V1. M6 measures it in Chromium with Playwright, with and
without 4x CPU throttling as a rough stand-in for phones (labelled as a proxy). Add (b) only if a
`goto` to the end of a run measures above **200 ms p99 on the development laptop**, the threshold
V1 already set.

**W5. What a clicked fault does to the seed's own random faults.**
In both options a click turns the session into an explicit schedule and inserts the fault at
`Now()+1ns`.
(a) Keep the seed's future faults, resolved exactly as the seed would have injected them (taken
from the recorded `Result.Schedule`, including `stop`). They appear in a list, and each can be
deleted.
(b) Drop every future random fault.
**Recommend (a) for Explore mode**, with a separate **Manual mode** (an empty schedule, so no
random faults) chosen when the run is opened. Challenges always use Manual. With (a) a converted
but unedited run is the original seed bit for bit (to be tested), so editing never changes
anything before the edit.

**W6. Share-link encoding.**
(a) A `harness.Repro` (options, schedule, expected property) plus the engine id, as JSON → raw
DEFLATE → base64url in the URL fragment, encoded and decoded **in Go**. Unedited seeds use a
readable short form.
(b) Encode in JS with `CompressionStream('deflate-raw')`, or invent a compact custom text format.
**Recommend (a).** There is one implementation, it is tested natively, and
`raftlab-debug -link URL` can open any shared link in the terminal and print the same trace hash.
The cost is about 46 KB of gzipped wasm. If the size budget gets tight, switch the browser side to
`CompressionStream`, which produces the same raw DEFLATE, so links stay compatible.

**W7. Challenge mechanics.**
(a) Fault crafting with a two-part verdict. The visitor gets a mutation, a fixed configuration and
no random faults, and must inject faults until a safety or linearizability property fails. The
same schedule must then pass with correct code (no violation, linearizable, not inconclusive).
(b) Seed hunting (try seeds until one fails) or a quiz (name the mutation from a failing replay).
**Recommend (a).** It is the real skill the bug zoo demonstrates. The correct-code half of the
verdict means the mutation caused the failure, which mirrors `TestCorpusSchedulesStillFail`. Seed
hunting is what `make bugzoo` already automates. The quiz is a cheap later addition.

**W8. Front-end build** (amends only the build-tool part of V7; plain TypeScript and SVG stay).
(a) `tsc` only. TypeScript compiles to native ES modules, with no bundler or minifier. The worker
is a classic script built from a second `tsconfig`.
(b) esbuild for bundling and minifying, plus `tsc --noEmit` for type checking (esbuild does not
type-check).
**Recommend (a).** It is one dev dependency, pinned with a lockfile. Estimate: about 3,000 lines of
TS gives about 100 KB of JS, about 25 KB gzipped, far under the 200 KB budget without minifying.
Modules load in parallel over HTTP/2. esbuild is a Go program and can be built from source with the
Go toolchain if bundling is ever needed (exact command [TO VERIFY then]).

**W9. Linearizability view.**
(a) Show Porcupine's own HTML (via a new `check.History.VisualizeTo(io.Writer)`) in a sandboxed
`<iframe srcdoc>`, plus a simple client-operations strip in the play page that links each
operation to its step.
(b) A full own SVG history view built from `PartialLinearizations()`.
**Recommend (a).** Porcupine's view is already tested and shows partial linearizations. It costs
about 25 KB of gzipped wasm and 39–149 KB of HTML per view. The strip covers the integration that
matters, jumping from an operation to its step.

**W10. Engineering page.**
(a) A build-time Go generator (`cmd/raftlab-site`, `html/template`) reads typed `results/*.json`
and writes static HTML. Every figure links to its source file and the command that produced it.
(b) TypeScript fetches `results/*.json` at runtime and renders it.
**Recommend (a).** The page works without JS. A Go test checks that every rendered number appears
in its source file, so the "every number from `results/`" rule is enforced by a test.

**W11. Learn-page format.**
(a) Hand-written HTML fragments wrapped by the generator's page template, with scenario widgets
(`<div class="scenario" data-src="scenarios/x.json" data-step="812">`).
(b) Markdown converted by a library, which adds a dependency.
**Recommend (a).** It needs no dependency. The owner writes the text.

**W12. Real-browser tests.**
(a) Playwright with Chromium only, in its own CI job.
(b) Node-only tests, plus manual browser checks.
**Recommend (a).** It is the only way to measure browser speed and catch UI regressions. It is a
dev dependency only, and it is kept out of the Go job.

**W13. Old links after the engine changes** (P3 will move seeds).
(a) Warn. The link carries the engine id and the property the run violated when it was shared. On
a mismatch, show a banner with the exact `git checkout` + `raftlab-debug -link` command that
replays it on the old engine.
(b) Keep an archive of old wasm builds on Pages.
**Recommend (a).** For (b), each deployment would have to carry every older build forward.

## How it works

### Data flow

```
page (TS, main thread)  --postMessage(obj)-->  worker.ts  --raftlabCall(JSON)-->  bridge.Handle  -->  debug.Session  -->  harness.Sim
        ^  render(snapshot)                     queue, coalescing,                 (Go, wasm)          (+ a "shadow" full run per
        +---------------------------------------  ids, watchdog  <----JSON string---+                    options, for markers/result)
```

- **The worker** owns one Go instance. Requests carry an `id`. `onmessage` only pushes requests
  onto a queue and schedules a drain with `setTimeout(0)`. The drain keeps only the newest `goto`
  or `gotoTime` among those pending.
- **Callbacks are synchronous.** Per the `syscall/js` documentation, a wrapped Go function blocks
  the JS event loop while it runs. The bridge is therefore fully synchronous and never waits on
  anything that needs the event loop.
- **Watchdog.** The page times every request and terminates and respawns the worker after 15 s (an
  arbitrary bound). It then reopens the session from its link and explains what happened. Reason:
  Porcupine's timeout uses `time.After` and goroutines, and js/wasm has no preemption, so a
  CPU-bound check cannot be interrupted reliably from inside. Tested in M1 (2026-12-17, Go 1.22.2,
  Node v22.17.1, while a mutation run loaded the CPU) with a deliberately hard history: 16
  concurrent appends to one key, then a read no order can produce. Natively the verdict came back
  "inconclusive (checker timed out)" within 5 ms of the limit (100 ms, 500 ms, 2 s, 5 s). Under
  wasm it came back after 1.97 s for a 100 ms limit, 2.12 s for 500 ms and 2.04 s for 2 s, and for
  a 5 s limit it had not returned after 10 minutes, when it was stopped. The select that waits for
  the timer only runs when the checking goroutine happens to yield, so the watchdog is required.
- **No wall clock in Go.** All wall-clock timing (speed numbers, the watchdog) happens in JS with
  `performance.now()`.

### Bridge API (`bridge/`, protocol `api: 1`)

All times are integer nanoseconds of virtual time. They are safe as JS numbers up to 2^53 ns,
about 104 days, and a run lasts 6 s. Seeds, trace hashes and the engine id are **strings**.

| op | Request fields | Response | Cost |
|---|---|---|---|
| `version` | none | `{api, engine, go}` | none |
| `open` | `{seed:"151", mutation:"commit-prev-term", faults:"seed"\|"manual"}` or `{repro:"<repro file text>"}` or `{link:"…"}` | `run` (nodes, duration, settle, end, options summary, engine-mismatch flag, shadow-run summary: property, violation step and time, verdict, hash, markers) + `snapshot` | one full shadow run |
| `forward` | `{n}` | snapshot | n steps |
| `until` | `{t}` | snapshot; runs every event with `At ≤ t`, without overshooting (for animation) | events up to t |
| `goto` / `gotoTime` | `{step}` / `{t}` | snapshot | re-execution when going backwards |
| `back` | `{n}` | snapshot | re-execution |
| `breaks` | `{set:["violation","leader 2 and term > 3"]}` | `{breaks, errors}` (V2 expressions, parsed by `debug.Parse`) | parse only |
| `continue` | none | snapshot + `hit` | up to one run |
| `fault` | `{action:"add", fault:{kind,node,peer,side,dur}}`, `{action:"end", index}` or `{action:"remove", index}` | snapshot + `schedule` | reopen and re-execute to the same step, plus a new shadow run |
| `node` | `{id}` | that node's full log | none |
| `events` | `{from, limit, kinds?}` | one page of events (the full stream is 1.46 MB p50, too big to send whole) | none |
| `result` | none | shadow run's `Result` summary, client operations, annotations | cached |
| `viz` | none | Porcupine HTML (string; `check.History.VisualizeTo`, at most 4 MB) | one verbose check |
| `holds` | `expr` (added in M10) | `holds`: whether the breakpoint condition is true at the current step. `forward`, `back`, `goto` and `snapshot` also take `expr` and answer with `holds` beside the snapshot (the Learn widgets) | none |
| `history` | none (added in M8) | `history: {ops, total, linearizability}`: the shadow run's client operations by call time (at most 2,000), each with its call and answer steps, taken from the `client-call` and `client-ok` events (a client runs one operation at a time) | none |
| `link` / `repro` | none | `{fragment, chars}` / repro JSON for download | none |
| `check` | none: judges the open run (built in M5 this way, so the page sends no schedule) | `verdict: {mutated, correct, solved, why}` | 2 runs |
| `diff` | none: the open run against correct code on the same fault schedule (added in M7; `debug.Diff`, as `raftlab-debug -diff`) | `diff: {same, index, step, common, mutated, correct, mutatedResult, correctResult, mutatedEvents, correctEvents}` | 2 runs, holding both runs' events in memory at once (the largest repro Validate allows, 7 nodes and 60 s, gave about 800k events and took 1.16 s natively in the M7 review; a slow browser can hit the 15 s watchdog there, and the page then says so) |
| `parity` | `{start, count, repros:["<repro file text>", …]}` (at most 10,000 runs) | one line per run: `seed hash steps property verdict` | n runs |

Snapshot (abbreviated):

```json
{"api":1,"step":3556,"t":2873146935,"state":"violation","violation":"LeaderCompleteness: …",
 "nodes":[{"id":1,"up":true,"pausedUntil":0,"role":"Leader","term":14,"vote":1,"lead":1,
           "commit":29,"applied":29,"last":31,"snap":20,"logLen":11,
           "logTail":[{"i":30,"t":14,"noop":true}]}],
 "links":{"blocked":[[2,1],[2,3]],"slow":false},
 "inflight":[{"id":881,"from":1,"to":3,"sent":2871000000,"arrive":2879000000,"desc":"MsgApp t14 i30 n1 c29 rfalse"}],
 "clients":[{"idx":0,"op":"append(k1, \"0.7;\")","target":1,"since":2860000000}],
 "last":[{"step":3556,"t":2873146935,"kind":"role","node":2,"detail":"Leader"}],
 "faults":{"injected":13,"schedule":[{"at":126720706,"kind":"crash","node":2,"dur":365852151}]}}
```

- Repros travel as the text of the repro file and are parsed in Go, so their `uint64` seeds never
  pass through a JavaScript number. Repros are untrusted (they come from links): `bridge.Validate`
  bounds nodes, clients, run time (60 s), tick (≥ 1 ms), rates and the fault schedule (200 faults,
  nodes in range, times in order) before anything runs, and a request that panics closes the run.
- A `Progress` failure is found only when the run finishes, after its last step, so the shadow
  result gives it no violation step.
- The JSON shapes are explicit DTO structs in `bridge/api.go`. Harness types are not marshalled
  directly, so the contract only changes on purpose.
- A golden file (`bridge/testdata/snapshot-*.json`) pins the contract. The TS build type-checks the
  same golden file against `web/src/api.ts` (`resolveJsonModule`; string fields typed as `string`).

**New read-only accessors** (one commit in `harness/`, `debug/` and `check/`, with no new random
draws):

- `harness.Sim.NextAt()` (wraps `World.NextAt`, which `Sim.Step` already calls);
- `Sim.Blocked() [][2]raft.NodeID` (sorted);
- `Sim.Slow() bool`;
- `Sim.Clients()`;
- `debug.Session.RunUntil(t)`;
- `debug.Session.Reopen(opts)`, which keeps the breakpoints;
- `check.History.VisualizeTo(io.Writer)`.

Project rule 3 still applies to this commit: run `make bugzoo` and confirm `results/bugzoo.json`
is unchanged.

### Back and goto in the browser

`Back` and `Goto` re-execute from step 0 (`debug.Session.reset`). Their cost grows with the target
step:

- Native, idle: 9.2 ms p50 and 24.8 ms p99 at 90% of a run (`results/debug-back.json`).
- wasm, estimated at 5x: about 46 ms p50 and 124 ms p99, plus one-time warm-up (the first calls
  were about 2–3x slower).

Forward steps are cheap. An animation frame at real speed covers about 40 events (estimate: 14,381
events in 6 s of virtual time).

Playback is driven by virtual time. Each frame calls `until(displayTime)`, and the view places each
in-flight message between `sent` and `arrive`. The speed slider ranges from 0.01x to 1x, with 0.05x
as the default, because message delays of 1–15 ms are invisible at 1x. Dragging the scrubber relies
on W4 coalescing. Timeline markers (leader changes, faults, violation) come from the shadow run, so
"jump to violation" works before the cursor gets there.

### Clicked faults → `harness.Fault`, and why replay stays exact

| Click | Schedule effect |
|---|---|
| Crash node N | `Fault{Kind:"crash", Node:N, At:now+1ns, Dur:Duration−now}` ("until restarted") |
| Restart N | Edit that crash: `Dur = now+1ns − At` |
| Pause / resume N | `pause` with an open-ended `Dur`, then edit it |
| Partition: tap nodes into side A, then confirm / Heal | `partition` with `Side` and `Other`; Heal edits `Dur` |
| Block link a→b / unblock | `oneway` with `Node:a, Peer:b`; unblock edits `Dur` |
| Slow network on / off | `slow`, then edit `Dur` |

Rules enforced by `bridge`:

1. **Insert at `Now()+1ns`.** Measured: 228/228 identical prefixes, against 32/228 at exactly
   `Now()`.
2. **Keep the recorded `stop` entry and keep faults time-sorted.** The insert is stable for equal
   times.
3. **No new faults once virtual time reaches `Options.Duration`.** The harness's own fault loop
   stops there, and the `Progress` check needs the quiet settle phase. The UI disables the fault
   buttons with an explanation.
4. **Ending a fault edits `Dur` to `now+1ns − At`.** Fault timers are scheduled when the fault
   fires, so changing `Dur` only moves an event that has not run yet. Deferred deliveries during a
   pause are also scheduled later than the cursor. Covered by a test for every fault kind. One
   recorded value does change (found by that test, 2026-12-17): the `pause` event stores its
   planned end as `until`, so after ending a pause early that past event shows the new end. What
   the nodes did before the cursor is unchanged; the test allows exactly this difference.
5. **Network faults do not stack.** `Network.Heal` clears every blocked link, so a new partition,
   or the end of one, also lifts one-way blocks. The view therefore draws links from
   `Sim.Blocked()`, never from its own idea of what is blocked, and the UI warns when this will
   happen.
6. **Edits before the cursor reopen at the same virtual time**, not the same step, and show
   "history changed from t=…".
7. **A run holds at most 200 faults, the seed's own included** (`MaxFaults`, checked by
   `bridge.Validate` for edits, repros and links alike). This is an arbitrary bound that keeps
   links small.

Only a fault whose effect is still on can be ended. The bridge works this out from the simulator
and sends it as `snapshot.live`: at `Options.Duration` the harness heals everything; a partition
starting or healing lifts every cut link, including one-way blocks; a later pause or slow spike
overwrites an earlier one, and the end of any slow spike restores the normal network. The page
draws its End/Heal/Restart buttons and the "in effect" list from `live`, never from the schedule's
time windows.

Each edit costs one re-execution to the current step plus one shadow run.

### Share links

- **Unedited seed:** `play.html#seed=151&mutation=commit-prev-term&step=3556`, about 50 chars,
  readable.
- **Edited run or repro:** `play.html#r1=<base64url(deflate(JSON))>&step=K`, where the JSON is
  `{"engine":"<sha>","repro":<harness.Repro>}`. Measured sizes before the wrapper: 396–966 chars for
  the corpus, up to 2,310 for an 88-fault recorded schedule. That is far under Chromium's 2 MB cap.
- **Every session also offers:** "Download repro.json" (works with `raftlab-debug -repro` today)
  and "Open in terminal: `raftlab-debug -link '<url>'`".

The fragment never reaches GitHub's servers, so a shared run is not visible in server logs.

### Bug-zoo challenge

- **Definitions.** `web/challenges/<mutation>.json` is a repro whose start has an empty schedule,
  plus hints and a reference solution.
  - 7 come from the shrunk corpus. Measured: they pass with no faults, fail with their schedule,
    and pass with correct code.
  - `no-dedup` needs a lossless network (drop = dup = 0, measured above). Its reference solution
    comes from shrinking one of the 58 failing seeds.
  - A generator, `go run ./cmd/raftlab-site -gen-challenges`, writes the files, which are
    committed.
- **Difficulty labels** quote `results/bugzoo.json` with its caveat, for example "random chaos
  caught it in 7 of 3000 seeds".
- **Solved** means: the mutated run violates any safety property or linearizability (not
  `Progress`), and the same schedule passes with correct code. The page names the property that
  broke.
- **Progress** is kept in `localStorage`, with no cookies and no server. There is no leaderboard,
  because that would need a server.
- **Hints** come in stages. The rule the mutation breaks (`mutation.Info.Rule`) is shown from the
  start, since it is the subject of the challenge; the hints are then which fault kinds the
  reference uses, how many faults it has and what it breaks, and the reference schedule itself.
- As built (M5): `bridge.GenerateChallenges` checks every definition while writing it (the start
  passes, the reference solves it), and `TestChallenges_GeneratorMatchesFiles` fails when the
  committed files drift from the corpus, `results/bugzoo.json` or the engine. `no-dedup`'s corpus
  repro fails with no faults, so its reference is seed 1 on a lossless network, shrunk to one
  partition.
- **"Shrink my solution"** (`harness.Shrink` in the worker) is optional and comes later. Estimate:
  187 runs for `commit-prev-term` (`results/shrink.json`) at 45–90 ms each is 8–17 s.

### Pages and navigation

Top bar: Play · Challenges · Learn · Engineering · About · Source. All links are relative, so the
site works under `/RaftKV/` and under a custom domain later. The wasm (about 1.1 MB gzipped) loads
lazily, only on pages that run the engine.

| Page | Contents | Loads wasm |
|---|---|---|
| `index.html` | What this is (no comparisons with other projects until the owner confirms the wording), "Run a seed", links | On click |
| `play.html` | Explore and replay debugger: SVG cluster (left); tabs for Nodes table, Events, Faults, Breakpoints, History (right); timeline with markers and controls (bottom). Modes come from the fragment (`seed=`, `r1=`, `challenge=`) | Yes |
| `challenges.html` | 8 cards: rule broken, difficulty, status | No |
| `learn/index.html` + about 6 pages | Election, replication and commit, Figure 8, partitions and ReadIndex, crashes and fsync, linearizability. Each has preset scenarios | Scenarios only |
| `engineering.html` | Generated from `results/` (W10) | No |
| `about.html` | Privacy line, credits (Porcupine is MIT; its visualisation is embedded), licence, source | No |

Learn scenarios (`web/scenarios/*.json`) are repros plus a step and an assertion, for example
"leader 2 at step 812". A Go test checks every assertion, so captions cannot go stale silently when
seeds move.

As built (M10): a scenario is `{title, open, step, assert, first, ends, caption}`. `open` holds
the open request's fields (seed, mutation, faults, or link); `assert` is a breakpoint condition
(`debug.Parse`) that holds at the step; `first`, if set, is a condition that first holds at the
step; `ends`, if set, is how the whole run ends (`ok`, `violation`, `not linearizable`). A new
condition, `cut N`, holds when every link to and from node N is blocked, so "cut off" in a caption
is checked too. Every number in a title or caption must be the step or a number in the conditions
(Figure 2 and 8 and the cited sections aside), and numbers in words are refused. The widget sends
`expr` with each move, so the step and whether the condition holds come back in one answer. A page writes
`<div class="scenario" data-scenario="NAME"></div>`; the generator fills in the title, caption and
an "Open in Play" link, and an unknown name fails the build. Pages marked `<!-- draft: yes -->`
keep text slots (`class="draft-text"`) and are built only with `-drafts`; the Learn link appears
once `learn/index.html` is published. The scenario reader is left out of the wasm build
(`//go:build !js`), which keeps the engine under its budget.

### Visual theme (chosen by the owner on 2026-12-17)

Two looks for one idea: the simulator is a bench instrument, and the notes are kept in an
engineering notebook beside it.

| | Lab (dark) | Notebook (light, and always on Learn pages) |
|---|---|---|
| Ground | warm bench `#1b1813`, graticule lines `#2c271f` | computation-pad green `#e9efe2`, grid `#d3e0cd` |
| Text | `#e2dccb`, muted `#b0a791` | pencil `#262b25`, muted `#4f574c` |
| Healthy / leader | phosphor green `#6ff59a` | ink blue `#1d3a7a` |
| Fault | amber `#f2a93b` | amber ink `#7a4f00` |
| Violation | signal red `#ff7a6b` | red pen `#a8221a` |
| Headings | monospace | serif (Charter, Cambria, Georgia) |

- Readouts (step, time, terms, log entries) are monospace in both themes.
- Colour always means something: green only on what is live (the leader, the trace, the readout),
  amber only on faults, red only on violations. Roles are also shown by letter.
- The one bold element is the play page's front panel: a framed instrument with a graticule behind
  the step readout. In M3 the timeline becomes a scope trace on the same panel.
- System fonts only, so no font downloads and nothing sent to a font host.
- The theme follows `prefers-color-scheme`; a header toggle overrides it and is remembered in
  `localStorage`. Pages can pin the notebook with a `<!-- theme: notebook -->` header.
- Text colours meet WCAG AA (4.5:1) on the ground, the panel and the tinted table rows, and control
  borders (`--control`) reach 3:1 (WCAG 1.4.11), checked with a contrast script on 2026-12-17.
- A theme choice that matches the system setting is not stored, so the page follows the system again.

### Accessibility and mobile basics

- **Nodes table.** A text table holds the same state as the SVG and is the primary representation
  for screen readers. Each node's `<g>` has an `aria-label` (for example "n2, leader, term 5,
  commit 12").
- **Live region.** A throttled `aria-live="polite"` region announces leader elections, crashes and
  violations.
- **Keyboard.** Every control is a `<button>`, with visible focus. Shortcuts: Space play/pause,
  → step, ← back, Shift+→ forward 10, `v` jump to violation.
- **Colour.** Role is shown by a letter (L/C/F) as well as colour, and contrast meets WCAG AA.
- **Motion.** `prefers-reduced-motion` turns off message animation.
- **Touch.** No interaction needs dragging (WCAG 2.2, 2.5.7): partitions use a "tap nodes into
  side A" mode. Targets are at least 24×24 CSS px (2.5.8). Tapping a node opens an action sheet.
- **Layout.** A single column below about 700 px. No hover-only information.
- **Memory.** About 2–4 MB per session (measured). One session plus one shadow run at a time.

### Determinism

- `bridge/` joins the determinism list (ROADMAP §3 rule 1): no wall clock, no goroutines, no global
  randomness, sorted output.
- Porcupine's internal goroutines are the same ones the native harness already uses inside
  `check/`.
- The `parity` op and CI (below) check that native and browser builds give identical trace hashes.
- ROADMAP rule 3 gains `web/challenges/` and `web/scenarios/`: when seeds move, their tests fail and
  the files get regenerated.

### CI (`wasm` job in `.github/workflows/ci.yml` from M1; site jobs in `.github/workflows/site.yml` from M2)

| Job | Steps | Runs on |
|---|---|---|
| `wasm` | `GOOS=js GOARCH=wasm go vet ./bridge ./cmd/raftlab-wasm`; build with `-trimpath -ldflags "-X raftlab/bridge.Engine=<first 7 characters of the commit>"`; fail if gzip -9 is over 1.2 MB on Go 1.22, the toolchain the site is built with (newer Go gives identical runs but a larger file: Go 1.27.5 gave 1,450,719 bytes gzipped and 58/58 identical parity lines, measured 2026-12-17); upload the artifact | Go 1.22 and stable |
| `parity` | Native `go run ./cmd/raftlab-wasm -parity -seeds 200 -corpus harness/testdata/schedules` vs `node web/test/parity.mjs site/raftlab.wasm` (the deployed artifact), then `diff`. `wasm_exec.js` comes from `lib/wasm` or `misc/wasm` | Go 1.22 and stable |
| `site` | `npm ci`; `npx tsc -p web` (including the golden-snapshot type check); `go run ./cmd/raftlab-site -results results -out site/`; budget check (HTML+CSS+JS ≤ 200 KB gzip); internal-link check | Every push |
| `browser` | Playwright (Chromium): page smoke tests (no console errors), browser parity on 20 seeds, share-link round trip, challenge solved with the reference, keyboard-only flow, a 390×844 viewport with no horizontal scroll. Uploads speed measurements as an artifact | Every push |
| `deploy` | `needs: [test, wasm, parity, site, browser]`, main only, `concurrency: pages`; `actions/upload-pages-artifact` + `actions/deploy-pages` (`pages: write`, `id-token: write`) | Push to main, **after the owner turns Pages on** |

- **As built (M6):**
  - The tests are in `web/e2e/` and run against the `site` job's artifact (`raftlab-site -serve
    -static`), so they test what gets deployed. The browser parity test compares 20 seeds with
    `raftlab-wasm -parity` built natively.
  - The challenge test opens the reference schedule as a share link made by a second engine in the
    page, then presses Check; adding the faults with the buttons needs an exact seek that a test
    cannot do by dragging (checked by hand in M5).
  - The timing test runs the engine on the page's main thread, where Chromium's CPU throttling
    certainly applies; the site runs the same engine in a worker. On the development laptop the
    slowest of 50 gotos was 31.7 ms unthrottled and 86.6 ms at 4x throttling
    (`results/wasm-browser.json`), under the 200 ms threshold, so W4 (b) is not needed.
  - `deploy` runs only when the repository variable `PAGES_DEPLOY` is `true`, which the owner sets
    after turning Pages on (Source: GitHub Actions). It needs `site` and `browser`; the Go jobs are
    in another workflow and are not awaited.
- **CI time (estimate):** 200 wasm seeds at about 20 seeds/s is about 10 s. The Playwright job,
  including the Chromium download, is a few minutes.
- **Committed numbers come from the development laptop**, recorded in `docs/ENVIRONMENT.md`, not
  from CI runners:
  - `results/wasm.json`, written by `scripts/wasm.sh`: sizes, Node seeds/s, native seeds/s, parity
    count;
  - `results/wasm-browser.json`, written by a local Playwright run: browser seeds/s and goto
    latency, with and without throttling.

### Repo layout

```
bridge/                api.go (DTOs), bridge.go (Handle), link.go, challenge.go, parity.go, *_test.go, testdata/
cmd/raftlab-wasm/      main_js.go (js&&wasm glue), main_other.go (JSON-lines driver, -parity)
cmd/raftlab-site/      generator: page template, engineering page, copy, budgets, -gen-challenges, -serve
cmd/raftlab-debug/     + -link flag
web/                   package.json, package-lock.json, tsconfig.json, tsconfig.worker.json
  src/                 api.ts engine.ts worker.ts cluster.ts timeline.ts controls.ts faults.ts share.ts
                       challenge.ts history.ts a11y.ts page-*.ts
  pages/               index.html play.html challenges.html about.html learn/*.html engineering.tmpl.html
  styles/site.css   challenges/*.json   scenarios/*.json   test/parity.mjs   e2e/*.spec.ts
scripts/wasm.sh        results/wasm.json, results/wasm-browser.json
docs/SITE.md           .github/workflows/site.yml        .gitignore: /site/, /web/node_modules/
```

## Milestones

Effort figures are **estimates** of focused build hours. Each milestone ends with green tests, a
commit and a push.

| # | Milestone | Effort |
|---|---|---|
| M1 | Read-only accessors (`make bugzoo` unchanged); `bridge/` core (version, open, forward, until, goto, back, breaks, continue, node, events, result); `cmd/raftlab-wasm` (both builds); `parity` op and `web/test/parity.mjs`; `scripts/wasm.sh` → `results/wasm.json`; test the Porcupine-timeout behaviour in wasm; CI `wasm` + `parity` | 8–12 h |
| M2 | `web/` with `tsc`; worker and engine client (ids, coalescing, watchdog); `cmd/raftlab-site` skeleton (template, nav, copy, budgets); `play.html` with Nodes table and transport controls (no SVG yet); CI `site` | 6–10 h |
| M3 | SVG cluster view, in-flight message animation driven by virtual time, timeline with shadow-run markers, events panel, reduced motion, keyboard | 15–20 h |
| M4 | Fault clicks (`fault` op, conversion rules 1–7), schedule list UI, Explore/Manual modes, share links in Go, `raftlab-debug -link`, repro download | 8–12 h |
| M5 | Challenge: generator, 8 definitions, `check` op, UI, hints, `localStorage` | 6–8 h |
| M6 | Playwright suite, `results/wasm-browser.json`, first Pages deploy (owner go-ahead), check wasm compression on Pages. **MVP live** | 5–8 h |
| M7 | Replay-debugger polish: breakpoint builder producing V2 expressions, goto by step or time, opening a repro file, a correct-vs-mutated first-divergence panel (`debug.Diff`) | 4–6 h |
| M8 | Linearizability: `VisualizeTo` + iframe, client-operations strip linked to steps | 3–5 h |
| M9 | Engineering page generator with the number-provenance test | 4–6 h |
| M10 | Learn pages: scenarios and assertions (developer), text (owner) | 10–15 h |
| M11 | Accessibility and mobile pass, `docs/SITE.md`, README link, `docs/BUILD_GUIDE.md` entry with its 3 interview questions | 5–7 h |

**Total: about 74–109 h**, against 65–90 h in `PLAN_V2.md` §4. The extra time is the `bridge/`
package with its native driver, the accessors, the `-link` CLI and challenge generation. The launch
(posts, course instructors) is a separate step with its own numbers.

## Tests (written before the code in each milestone)

1. `TestBridge_MatchesSession`: the same command sequence through `bridge.Handle` and directly on
   `debug.Session` gives the same step, nodes and hash prefix.
2. `TestBridge_GoldenSnapshot`: the JSON contract is pinned; the same file is type-checked by
   `tsc`.
3. `TestBridge_FaultAddKeepsPrefix`: 300 seeds plus the corpus, Explore and Manual modes. A fault
   added at the cursor leaves the canonical events through the current step identical. This is the
   scratch experiment, moved into the repo.
4. `TestBridge_ConvertedScheduleReplaysSeed`: converting to an explicit schedule without edits
   (with `stop` kept) gives the seed's full trace hash.
5. `TestBridge_EndFaultKeepsPrefix`: for each kind (crash, pause, partition, oneway, slow), editing
   `Dur` to end the fault now keeps the prefix.
6. `TestBridge_FaultRejectedAfterFaultsStop`, plus the 200-fault cap.
7. `TestLink_RoundTrip`, `TestLink_Golden` (a fixed fragment decodes to a fixed repro),
   `TestLink_RejectsUnknownVersion`, and a size bound: corpus links ≤ 1,100 chars.
8. `TestChallenges_WellFormed`: the empty schedule passes with the mutation; the reference fails
   with a non-`Progress` property; the reference passes with correct code.
9. `TestScenarios_Assertions`: each learn scenario's assertion holds at its step.
10. `TestBridge_HashesAreStrings`: every `uint64` in the API is a string.
11. `cmd/raftlab-site`: `TestEngineering_EveryNumberHasSource`, `TestSite_InternalLinksResolve`,
    `TestSite_Budget`.
12. CI parity: native vs Node on the deployed `raftlab.wasm`, 200 seeds plus 8 repros; Playwright
    parity on 20 seeds.
13. Playwright: step then back gives the same snapshot hash as before; click fault → link → reload
    gives the same trace hash and step; challenge solved; keyboard-only; mobile viewport.
14. The existing determinism guards still pass unchanged: `TestSim_SameSeedSameTrace`,
    `TestSameSeedReplaysExactly`, `TestTrace_SinkDoesNotChangeExecution`,
    `TestSchedule_RecordThenReplayIsIdentical`, `TestCorpusSchedulesStillFail`.

## Risks

| Risk | Mitigation |
|---|---|
| Pages may not gzip a large `.wasm` (4.0 MB raw) | Check with `curl -I -H 'Accept-Encoding: gzip'` at the first deploy. Fallback: ship `raftlab.wasm.gz`, decompress with `DecompressionStream('gzip')` in the worker, then `WebAssembly.instantiate` |
| wasm budget headroom is about 80 KB (1.117 MB against 1.2 MB) | CI fails on overrun. Levers: `-s -w` (about −23 KB), `CompressionStream` for links (about −46 KB), TinyGo later (untested) |
| Browser and phone speed unknown; `back` near the end of a run is about 124 ms p99 on the laptop (estimate) | Coalescing; measured in M6 with throttling; keyframe preview (W4 b) if the 200 ms threshold is crossed |
| Porcupine's timeout cannot be relied on inside wasm (measured in M1: once more than 10 minutes late) | Watchdog terminates the worker |
| `uint64` precision in JS | Strings everywhere (test 10) |
| Shared links break when P3 moves seeds | Engine id and `expect` in the link; banner with the replay command for the old commit (W13) |
| Clicked faults at the same instant reorder events | `Now()+1ns` rule (measured), tests 3–5 |
| Partition semantics surprise users (Heal clears everything) | Links drawn from `Sim.Blocked()`; a warning in the UI |
| Frontend scope creep | MVP gate at M6. M7–M11 only after it is live |
| Accessor commit touches `harness/` | Read-only; `make bugzoo` must leave `results/bugzoo.json` byte-identical |
| Deploying publishes the site | First deploy only after the owner's go-ahead (question 7) |
| Playwright adds CI time and a browser download | Separate job; Chromium only |

## Questions for the owner

1. Approve W1–W13 as recommended? In particular W8, `tsc` only, which changes the build tool named
   in V7 from esbuild.
2. **Q13, website address.** Recommend **`hiteshghanchi.github.io/RaftKV`**: it is free, needs no
   renewal, and relative links keep a custom domain possible later. Whether the lower-case path also
   works was checked at the first deploy (2026-12-17): it does not; `hiteshghanchi.github.io/raftkv/` returns 404, so links must use `/RaftKV/`.
3. **Q14, analytics.** Recommend **GoatCounter (hosted)**. Its documentation says it builds sessions
   from site, User-Agent and IP in memory for 8 hours and never stores the IP or User-Agent. Its JS
   API supports custom events. Count page views plus two events (challenge solved, shared link
   opened) and say so in one line on `about.html`. The alternative is none, which is the most
   private but leaves the launch step with no usage evidence. The owner would create the account.
4. Is Playwright in CI acceptable? It is a dev dependency plus a Chromium download.
5. Learn pages: are the six topics above the right ones? The owner writes the text. Resolved in M10:
   the six topics stood, and the owner's text is published (`web/pages/learn/*.html`), fact-checked
   against the paper, the thesis and this project's code.
6. Challenges: accept any safety or linearizability failure (recommended), or require the property
   the corpus repro breaks?
7. When should GitHub Pages be turned on (Settings → Pages → Source: GitHub Actions) and the first
   deploy go out? Proposed: at the end of M6.
8. Home-page wording about RaftScope and The Secret Lives of Data: no comparison until the owner
   has looked at both sites (`PLAN_V2.md` §2.4).

## Sources

- Go `syscall/js` documentation (wrapped functions block the event loop): https://pkg.go.dev/syscall/js
- `wasm_exec.js` move to `lib/wasm` in Go 1.24: [golang/go#68024](https://golang.org/issue/68024),
  [Go 1.24 release notes](https://go.dev/doc/go1.24)
- Chromium URL length (2 MB cap, 32 KB display):
  [URL display guidelines](https://chromium.googlesource.com/chromium/src/+/main/docs/security/url_display_guidelines/url_display_guidelines.md),
  [url_constants.h](https://chromium.googlesource.com/chromium/src/+/main/url/url_constants.h)
- GitHub Pages limits: https://docs.github.com/en/pages/getting-started-with-github-pages/github-pages-limits.
  Header check: `curl -I` against `mdn.github.io/webassembly-examples` (2026-12-09)
- Pages double-gzipping pre-compressed files (one forum report):
  https://discourse.gohugo.io/t/serve-svgz-images-with-hugo-server-ignore-browser-support-is-not-there-yet-1-2023/42266
- GoatCounter events and sessions: https://www.goatcounter.com/help/events,
  https://www.goatcounter.com/help/sessions
- WCAG 2.2 success criteria 2.5.7 (Dragging Movements) and 2.5.8 (Target Size, Minimum):
  https://www.w3.org/TR/WCAG22/
- Porcupine v1.3.1 source (`visualization.go`, `checker.go`), read from the module cache
