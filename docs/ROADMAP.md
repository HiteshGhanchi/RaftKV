# Roadmap and handover

This file is the starting point for anyone picking the project up: on a new laptop, after a long
break, or as a new contributor. It says how to get everything running from a fresh clone, what is
finished, what is in progress (with the exact next steps), and what comes after. Keep it current:
update the "Status" and "In progress" sections in the same commit as the work.

Last updated: 2026-12-02.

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
   `harness/`, `debug/`) uses no wall clock, no global random generator, no goroutines and no map
   iteration that affects behaviour. `TestSim_SameSeedSameTrace`, `TestSameSeedReplaysExactly`,
   `TestTrace_SinkDoesNotChangeExecution` and `TestSchedule_RecordThenReplayIsIdentical` guard this.
2. **Evidence only.** Every number in the README or docs comes from a file in `results/` produced
   by a command in this repo, with its caveats. Measure on an idle machine. Anything not measured
   is marked as an estimate.
3. **Changing behaviour moves the bug-zoo seeds.** After any change to `raft/`, `peer/` or
   `harness/` that changes random draws or timing: run `make bugzoo`, update the regression seeds
   in `harness/harness_test.go`, re-shrink the corpus, regenerate transcripts, and update the
   README, `docs/BUGZOO.md` and `docs/DEBUGGER.md` quotes in the same commit. Re-run the
   10,000-seed sweep too.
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
| **P8.1 automatic mutation testing** | **in progress** | section 5 |
| Ownership exercises (re-implement four core functions) | not started | `docs/BUILD_GUIDE.md` steps 6–8, `docs/OWNERSHIP.md` |

History of how each part was built, with problems and fixes: `docs/JOURNAL.md`.

## 5. In progress: P8.1 automatic mutation testing

Design (approved): `docs/design/P8.1-mutation-testing.md`. First version covers `raft/` only.

**Done and pushed**
- `mutate/`: the mutator (387 mutants of `raft/`, stable ids, applied with `-overlay`, never
  touching files). Tests in `mutate/mutate_test.go`.
- Harness `Progress` check (liveness after faults stop), verified on 10,000 seeds; bug zoo,
  corpus, transcripts and docs regenerated.

- `cmd/raftlab-mutants/`: the runner. Build, unit tests, then 2000 harness seeds per mutant and
  survivors re-run to 10,000; timeouts and crashes count as kills; `-baseline` makes CI fail when a
  previously killed mutant survives (fairly, within the seed budget used). Tests in
  `cmd/raftlab-mutants/main_test.go`.
- Every test and harness process runs under a virtual-memory cap (`-mem`, default 4096 MiB). This
  matters: mutant `raft/log.go:37:2:remove-stmt` (dropping `l.stable = l.lastIndex()` in `newLog`)
  makes the simulated disk grow without bound and, before the cap existed, exhausted the
  machine's memory twice. With the cap it fails in about 4 seconds and counts as a harness kill
  (crash). The unit tests do not catch it.

**Written but not yet committed** (they need `results/mutants.json` as their baseline, so they go
in together with it): a CI step running `./bin/raftlab-mutants -sample 20 -k 500 -k2 0 -baseline
results/mutants.json`, and `.github/workflows/mutants-nightly.yml` (daily full run at 03:00 UTC plus
manual `workflow_dispatch`, report uploaded as an artifact). If they are missing on a new machine,
recreate them from this description.

**Next steps, in order**
1. Run the full set:
   `make build && ./bin/raftlab-mutants -progress data/mutants-progress.jsonl -out results/mutants.json`.
   It takes hours on a laptop (survivors are re-run to 10,000 seeds), so run it detached with its
   output in `data/`. `-progress` records each finished mutant; after an interruption (a reboot
   stopped one attempt at mutant 273) the same command skips what is done and carries on.
2. Write `docs/MUTANTS.md`: the summary (unit-only, harness-only, both, survivors), a table by
   operator and by property, and every survivor classified as *equivalent* (one-line argument),
   *liveness-only*, or *real gap*.
3. For each real gap, add a unit test or harness check, re-run those mutants with `-id`, and
   update the report.
4. README section with the headline (unit score vs harness score vs combined), a line in
   `docs/JOURNAL.md`, and mark P8.1 done here and in `docs/PLAN_V2.md`.
5. Commit the runner, workflows, `results/mutants.json` and docs together; push; check that the
   CI sample step and a manual run of the nightly workflow (`workflow_dispatch`) pass.
6. Second step of P8.1 (approved for later): the same for `storage/` and `kv/` (`-pkg storage`,
   `-pkg kv`; the unit list may need `./server` for `kv`).

## 6. After P8.1, in order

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
