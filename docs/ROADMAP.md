# Roadmap and handover

This file is the starting point for anyone picking the project up: on a new laptop, after a long
break, or as a new contributor. It says how to get everything running from a fresh clone, what is
finished, what is in progress (with the exact next steps), and what comes after. Keep it current:
update the "Status" and "In progress" sections in the same commit as the work.

The overall plan (original brief, v2 phases) starts at `docs/PLAN.md`.

Last updated: 2026-12-17.

---

## 1. Set up a fresh machine

**Required**

| Tool | Version | Why |
|---|---|---|
| Git | any recent | clone and history |
| Go | 1.22 or newer (`go.mod` says `go 1.22`; developed on 1.22.2) | everything |
| make, bash | any | the Makefile and scripts |

**Optional**

| Tool | Needed for |
|---|---|
| Java 11+ (developed on OpenJDK 17) and `tools/tla2tools.jar` | TLA+ model checking (`make tla`, `scripts/tlc.sh`). Download `tla2tools.jar` from the TLA+ GitHub releases page (v1.8.0 was used) and put it in `tools/`; it is not committed. |
| Node.js (developed on v22) | running the WebAssembly build outside a browser (planned P2 work) |

**Steps**

```bash
git clone git@github.com:HiteshGhanchi/RaftKV.git
```

```bash
cd RaftKV && make vet && make test && make build
```

`make build` puts every tool in `bin/`. If Go tries to download a different toolchain version,
run with `GOTOOLCHAIN=local`.

**Check the clone is healthy**: `make test` passes, `make race` passes, and
`./bin/raftlab-chaos -seeds 2000` reports 0 failed. These are the same steps CI runs
(`.github/workflows/ci.yml`).

**Local git settings worth repeating on a new machine** (they live in `.git/`, which is not
cloned): a `pre-push` hook that scans outgoing commits for strings that must never be published,
and `.git/info/exclude` entries for personal notes kept next to the code. Neither is needed to
build or test.

## 2. Everyday commands

| Task | Command |
|---|---|
| All tests / quick tests | `make test` / `make test-short` |
| Vet and gofmt check | `make vet` |
| Race detector (real server, transport, client) | `make race` |
| Chaos sweep | `make chaos SEEDS=10000` |
| Replay one seed with its trace | `./bin/raftlab-chaos -seed N [-mutation NAME] -v` |
| Structured trace (JSON Lines) | `./bin/raftlab-chaos -seed N -trace run.jsonl` |
| Bug zoo (all 8 mutations, 3000 seeds) | `make bugzoo` (writes `results/bugzoo.json`) |
| Swarm-testing variant | `./bin/raftlab-chaos -bugzoo -swarm -seeds 3000 -out results/bugzoo-swarm.json` |
| Shrink one failing seed | `./bin/raftlab-chaos -seed N -mutation NAME -shrink -save r.json` |
| Re-shrink the regression corpus | `./bin/raftlab-chaos -shrink-zoo results/bugzoo.json -out results/shrink.json` |
| Browser build: size, native/wasm parity, timings (needs Node) | `./scripts/wasm.sh 50` (writes `results/wasm.json`) |
| Regenerate the site's bug-zoo challenges | `go run ./cmd/raftlab-site -gen-challenges` (writes `web/challenges/`) |
| Browser tests, Chromium (needs Node; build the site first) | `cd web && npx playwright install chromium && npx playwright test` |
| Browser timings | `cd web && TIMINGS_OUT=../results/wasm-browser.json npx playwright test timings` |
| Build and preview the site (needs Node) | `(cd web && npm ci && npm run build) && go run ./cmd/raftlab-site -serve :8080` |
| Debugger | `./bin/raftlab-debug -seed N [-mutation NAME]` or `-repro FILE`; type `help` |
| Diff correct vs mutated | `./bin/raftlab-debug -seed N -diff NAME` |
| Debugger transcripts for all bugs | `./scripts/transcripts.sh` |
| Mutation testing | `./bin/raftlab-mutants -list`, `-id ID`, `-sample 20 -k 500 -k2 0`, or a full run with `-out results/mutants.json` |
| Benchmarks | `make bench` |
| TLA+ | `make tla`, or `./scripts/tlc.sh check|simulate|bug|bugsim T L M [seconds]` |
| Local 3-node cluster | `./scripts/cluster.sh`, then `./bin/raftlab put|get|append|status` |

Measurement tools: `./bin/raftlab-chaos -overhead -seeds 500` (tracing cost) and
`./bin/raftlab-debug -measure-back -seeds 200` (time-travel cost).

## 3. Rules this project follows

1. **Determinism.** Code on the simulated path (`raft/`, `peer/`, `kv/`, `storage/`, `sim/`,
   `harness/`, `debug/`, `bridge/`) uses no wall clock, no global random generator, no goroutines and no map
   iteration that affects behaviour. `TestSim_SameSeedSameTrace`, `TestSameSeedReplaysExactly`,
   `TestTrace_SinkDoesNotChangeExecution` and `TestSchedule_RecordThenReplayIsIdentical` guard this.
2. **Evidence only.** Every number in the README or docs comes from a file in `results/` produced
   by a command in this repo, with its caveats. Measure on an idle machine. Anything not measured
   is marked as an estimate.
3. **Changing behaviour moves the bug-zoo seeds.** After any change to `raft/`, `peer/` or
   `harness/` that changes random draws or timing: run `make bugzoo`, update the regression seeds
   in `harness/harness_test.go`, re-shrink the corpus, regenerate transcripts and the site's
   challenges (`go run ./cmd/raftlab-site -gen-challenges`; a test fails while they are stale),
   and update the README, `docs/BUGZOO.md` and `docs/DEBUGGER.md` quotes in the same commit.
   Re-run the 10,000-seed sweep too.
4. **Protocol code cites its rule** (Figure 2 or the thesis section) in a comment.
5. **Design first.** Each phase starts with a design note (`docs/design/`) with two options per
   decision and a recommendation, approved before code. Decisions are recorded in
   `docs/DECISIONS.md`.
6. **Commits**: a plain subject line plus one descriptive paragraph, no `feat:`-style prefixes; a
   commit that fixes a bug uses a `fix:` prefix. Push after each finished milestone, never in a red
   state.
7. **No claims about other projects** (etcd, hashicorp/raft, Jepsen, ...) without measuring or
   citing a source.

## 4. Status

| Phase | State | Where to look |
|---|---|---|
| Core: Raft, WAL, KV with sessions, peer driver | done | `raft/`, `storage/`, `kv/`, `peer/`, `docs/PROTOCOL.md` |
| Simulator, chaos harness, Porcupine, bug zoo (8/8) | done | `sim/`, `harness/`, `check/`, `docs/BUGZOO.md` |
| Real server, client, CLI, benchmarks | done | `server/`, `client/`, `docs/BENCHMARKS.md` |
| TLA+ spec, Figure 8 found, exhaustive check at terms ≤ 4 | done | `spec/`, `results/tlc.md` |
| CI on GitHub | done | `.github/workflows/ci.yml` |
| **P1 replay debugger** (trace, replayable schedule, time travel, shrinking, diff, ShiViz, corpus, transcripts) | done | `debug/`, `docs/DEBUGGER.md` |
| P8.2a swarm testing | built and measured, not the default | `docs/BUGZOO.md` |
| **P8.1 automatic mutation testing** (`raft/`) | **done** | `docs/MUTANTS.md`, section 5 |
| **P8.1 for `storage/` and `kv/`** | **done** | section 5 |
| **P2 browser site** | M1 done (JSON bridge, wasm build, native/wasm parity in CI); M2 done (TypeScript worker and engine client, site generator, play page with Nodes table); M3 done (SVG cluster view with messages moving in virtual time, scope-trace timeline with shadow-run markers, Events and Faults panels); M4 done (faults added at the cursor in Explore and Manual modes, the fault schedule list, share links, `raftlab-debug -link`, repro download); M5 done (8 bug-zoo challenges generated and checked, `check` op, challenge page, hints, progress in localStorage); M6 done (Playwright suite and `browser` CI job, `results/wasm-browser.json`, deploy to GitHub Pages; the site is live at hiteshghanchi.github.io/RaftKV and Pages gzips the engine to 1,187,887 bytes); M7 done (Debug tab: go to a step or time, a breakpoint builder in the `raftlab-debug` language; Compare tab: first divergence from correct code via the new `diff` op; opening a repro file); M8 done (History tab: client operations as a strip and a table linked to steps, Porcupine's view in a sandboxed iframe; the engine is 1,182,202 bytes gzipped, 17,798 under the 1.2 MB budget); M9 done (engineering page generated from `results/` at build time; `TestEngineering_EveryNumberHasSource` fails on any digit or number word outside a figure read from its file); M10 done (scenarios, their tests, the widget, and the six topic pages plus the index, fact-checked against the paper, the thesis and the code and published; `CheckLinks` also checks in-page anchor fragments against the target page's ids, leaving the play page's own route fragments unchecked); M11 done (axe on every page, theme and play tab; direct contrast checks; 24 px targets; keyboard, reduced-motion, live-region and no-third-party-request tests; docs/SITE.md, README link, BUILD_GUIDE Step 19). The browser site (P2) is complete; the launch is a separate step | `docs/design/P2-browser.md` |
| Ownership exercises (re-implement four core functions) | not started | `docs/BUILD_GUIDE.md` steps 6–8, `docs/OWNERSHIP.md` |

History of how each part was built, with problems and fixes: `docs/JOURNAL.md`.

## 5. Done: P8.1 automatic mutation testing (`raft/`, `storage/`, `kv/`)

Design: `docs/design/P8.1-mutation-testing.md`. Results and the survivor report: `docs/MUTANTS.md`.
Raw data: `results/mutants-before.json` (first full run) and `results/mutants.json` (final run).
The three mutants that the later tests killed are re-run with `-id`, and the merged file lists them
in its `Reruns` field.

**Result (`raft/`, 376 compiled mutants):** killed by unit tests 76.9%, by the harness 73.1%, by
either 88.3%. 44 mutants survive. Each survivor is classified in `docs/MUTANTS.md` as equivalent
(argued by reading the code, not proven), liveness or performance only, or a gap that was closed.

**What is in the repo**
- `mutate/`: the `go/ast` mutator. Seven operators, stable ids (`file:line:col:operator`), applied
  with `go build -overlay` and `go test -overlay`, so no file changes. Tests: `mutate/mutate_test.go`.
- `cmd/raftlab-mutants/`: the runner. It checks that the unmutated code passes, runs the unit tests
  of `./raft ./peer ./storage ./kv`, then 2,000 harness seeds per mutant, and re-runs survivors to
  10,000 seeds. Panics, crashes (virtual-memory cap `-mem`, default 4096 MiB) and timeouts count as
  kills. Tests: `cmd/raftlab-mutants/main_test.go`.
- Harness `Progress` check (`harness/harness.go`): after the faults stop, at least one client
  operation must complete.
- `raft/gaps_test.go`: 16 tests written from the survivors.
- `storage/gaps_test.go`: 7 tests, and `kv/gaps_test.go`: 2 tests, written from the `storage/` and
  `kv/` survivors.
- CI runs a sample of 10 mutants with `-baseline results/mutants.json` (`.github/workflows/ci.yml`).
  The baseline check fails the job if a mutant that the baseline lists as killed now survives.
- Nightly: `.github/workflows/mutants-nightly.yml` runs the full set in 4 shards (`-shard N/4`) at
  03:00 UTC. It can also be started by hand from the Actions tab (`workflow_dispatch`).

**Re-run**

```bash
make build
./bin/raftlab-mutants -list
./bin/raftlab-mutants -id raft/raft.go:215:7:if-true
./bin/raftlab-mutants -progress data/mutants-progress.jsonl -out results/mutants.json
```

The full run takes about 1.5 hours on 16 CPUs. Keep its output in `data/`. The same command resumes
after an interruption: `-progress` skips the mutants already recorded in the file, and it refuses a
file written with different flags. A change to `raft/` moves mutant ids and can change the results,
so re-run the full set and update `results/mutants.json`, the README and `docs/MUTANTS.md` together.

**storage/ and kv/ (done 2026-12-17)**

The same runner, with `-pkg storage` and `-pkg kv`. Final results: `results/mutants-storage.json`
(117 compiled, 112 killed by either, 5 survived) and `results/mutants-kv.json` (64 compiled, 62
killed by either, 2 survived). The first runs are `results/mutants-storage-before.json` and
`results/mutants-kv-before.json`. All seven survivors are classified as equivalent in
`docs/MUTANTS.md`, by reading the code. Re-run:

```bash
./bin/raftlab-mutants -pkg storage -unit "./raft ./peer ./storage ./kv ./server" -progress data/mutants-storage-progress.jsonl -out results/mutants-storage.json
./bin/raftlab-mutants -pkg kv -unit "./raft ./peer ./storage ./kv ./server" -progress data/mutants-kv-progress.jsonl -out results/mutants-kv.json
```

## 6. After P8.1, in order

The next phase is **P2** (item 1 below). Its design is approved: `docs/design/P2-browser.md`
(milestones M1–M11; the site goes live at the end of M6).

Full descriptions, effort estimates and sources: `docs/PLAN_V2.md`. Each item starts with a design
note.

1. **P2, the browser site.** The simulated path already compiles to WebAssembly unchanged with
   identical trace hashes (spike in `docs/PLAN_V2.md`). Build: a `cmd/raftlab-wasm` bridge over the
   `debug/` package in a Web Worker, a plain TypeScript + SVG cluster view (decision V7), clicked
   faults recorded into the schedule and shared through the URL, the bug-zoo challenge, the replay
   viewer, the linearizability view, learn pages and an engineering page generated from
   `results/`. CI must prove native and wasm give identical trace hashes. Host on GitHub Pages.
   Open questions Q13 (address) and Q14 (analytics) in `docs/DECISIONS.md`.
2. **P8.3 open-loop benchmark**: fixed-rate load, latency from the scheduled send time, HDR
   histograms, latency-vs-load curves; report closed-loop next to it.
3. **P3 Raft features**, each with unit tests, harness coverage, a new caught mutation, a
   `docs/PROTOCOL.md` update and TLA+ where feasible: pre-vote, session expiry driven by the log,
   slow-disk model with a liveness bound, leadership transfer, lease reads (clock skew becomes a
   safety fault), single-server membership change. Finish with a new 10,000-seed sweep.
4. **P8.5** replay TLC counterexamples (starting with `results/tlc-figure8-trace.txt`) as forced
   schedules in Go; **P8.2b** coverage-guided seed search.
5. **P4 hardening**: containers (compose for 3 and 5 nodes), metrics and structured logs, profiling
   (the transport creates a new gob encoder per batch, a known suspect), real-process fault testing
   checked with `check/`, TLS, multi-machine benchmarks (needs hardware, Q10).
6. **P8.8** parallel leader fsync, measured with the P8.3 method.
7. **P5** TLA+ for snapshots, then validating Go traces against the spec.
8. **P6** drive `go.etcd.io/raft` (check the current module path first) with this harness.

Not planned, with reasons in `docs/DECISIONS.md` (V8): multi-Raft sharding, cross-shard
transactions, an own linearizability checker, a gRPC transport (unless profiling shows the
transport dominates).

## 7. Open questions (answers go in `docs/DECISIONS.md`)

- Q1 deadline, Q8 where the blog post lives (draft: `docs/WRITEUP.md`), Q9 weekly hours, Q10
  hardware for multi-machine tests, Q11 phase priorities, Q13 website address, Q14 analytics.

## 8. Known pitfalls

- **Disk space for TLC.** Model checking writes large state files; check `df -h /` first.
  `scripts/tlc.sh` caps each file (`TLC_FILE_LIMIT_KB`) and deletes its working directory.
- **Memory for mutation testing.** Keep the `-mem` cap on; some mutants grow memory without bound.
- **The race detector is slow.** Wall-clock assertions are skipped under `-race`
  (`sim/race_on_test.go`); don't add new ones without the same guard.
- **zsh** does not split unquoted variables into words; run multi-argument loops with `bash -c`.
- **Measure on an idle machine.** A busy machine once produced a native speed figure 5x too low.
- **Stage files by name** and check `git status` before committing; a missed README once left the
  published numbers stale for a commit.
- **Machine used for the recorded results**: `docs/ENVIRONMENT.md` (results were recorded with
  7.4 GB of RAM; the machine reported 15.6 GB on 2026-12-02, so re-measure before comparing
  speed numbers across that change).
