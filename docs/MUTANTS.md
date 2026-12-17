# Mutation testing of `raft/`, `storage/` and `kv/`

Mutation testing checks the tests. A tool makes one small change to the code at a time (a `<`
becomes `<=`, an `if` condition becomes `true`, a statement is deleted) and asks whether any test
fails. A mutant that no test notices is a *survivor*. This is the first step of automatic mutation
testing (P8.1). It covers three packages, each with its own runs:

- `raft/`: the sections from [What was run](#what-was-run) to
  [Problems found along the way](#problems-found-along-the-way).
- `storage/` and `kv/`: the section [storage/ and kv/](#storage-and-kv).
- [Caveats](#caveats) applies to all three.

Design note: [`docs/design/P8.1-mutation-testing.md`](design/P8.1-mutation-testing.md). Raw data
for `raft/`: [`results/mutants-before.json`](../results/mutants-before.json) (first run) and
[`results/mutants.json`](../results/mutants.json) (final run). Raw data for `storage/` and `kv/`:
[`results/mutants-storage-before.json`](../results/mutants-storage-before.json),
[`results/mutants-storage.json`](../results/mutants-storage.json),
[`results/mutants-kv-before.json`](../results/mutants-kv-before.json) and
[`results/mutants-kv.json`](../results/mutants-kv.json). Every number here comes from one of these
files.

---

## What was run

- **Mutants.** The mutator in [`mutate/`](../mutate/mutate.go) walks the syntax tree of the package
  under test (`raft/`, `storage/` or `kv/`) and makes one change per mutant:
  - `boundary`: `<` ↔ `<=`, `>` ↔ `>=`
  - `negate`: `==` ↔ `!=`
  - `logical`: `&&` ↔ `||`
  - `off-by-one`: `x+1` → `x`, `x-1` → `x`
  - `if-true`, `if-false`: an `if` condition is replaced by `true` or by `false`
  - `remove-stmt`: one statement is deleted

  Each mutant has a stable id, `file:line:col:operator` (for example
  `raft/raft.go:215:7:if-true`). It is applied with `go build -overlay` and `go test -overlay`, so
  no file in the repository is changed. A mutant that does not compile is counted separately.
- **Unit tests.** Each compiled mutant runs the unit tests of `./raft ./peer ./storage ./kv`. It is
  killed if any test fails.
- **Chaos harness.** Each compiled mutant also runs against the chaos harness, one seed at a time,
  stopping at the first failure, for K = 2,000 seeds. A mutant that survives is run again up to
  K2 = 10,000 seeds.
- **What counts as a harness kill.** A safety-property failure, a `Progress` failure (see
  [How correctness is checked](../README.md#how-correctness-is-checked), item 4), a panic, a crash
  (the process exits without a property failure, for example when it hits the memory cap), or a
  timeout.
- **Before any mutant runs**, the unmutated code must pass the unit tests and the harness.
- **Cost.** The final full run took 5,252 s on 16 CPUs with go1.22.2.

## How to reproduce

```bash
make build                                   # builds bin/, including bin/raftlab-mutants
./bin/raftlab-mutants -list                  # every mutant id
./bin/raftlab-mutants -id raft/raft.go:215:7:if-true      # one mutant
./bin/raftlab-mutants -progress data/mutants-progress.jsonl -out results/mutants.json   # full run
```

- The full run takes about 1.5 hours on 16 CPUs. Run it detached and keep its output in `data/`.
  `-progress` appends each finished mutant to a JSON Lines file and skips the mutants already in
  it, so after an interruption the same command carries on. The first line is a config header, so
  a resume with different flags fails.
- CI runs a sample of 10 mutants with 300 harness seeds each:
  `./bin/raftlab-mutants -sample 10 -k 300 -k2 0 -unit-timeout 20s -harness-timeout 60s -baseline results/mutants.json`.
  `-baseline` exits with status 1 if a mutant that the baseline lists as killed now survives.
  See [`.github/workflows/ci.yml`](../.github/workflows/ci.yml).
- The nightly workflow, [`.github/workflows/mutants-nightly.yml`](../.github/workflows/mutants-nightly.yml),
  runs the full set in four shards (`-shard N/4`) at 03:00 UTC. It can also be started by hand from
  the Actions tab.

## Results

Percentages are of compiled mutants. The "before" run is the first full run. The "after" run is
the final full run. The three mutants that were killed later are re-run with `-id`, and the merged
file records them in its `Reruns` field.

| | Before | After, full run | After, with 3 reruns |
|---|---|---|---|
| Mutants generated | 387 | 388 | 388 |
| Compiled | 371 | 376 | 376 |
| Killed by unit tests | 243 (65.5%) | 286 (76.1%) | 289 (76.9%) |
| Killed by the harness | 268 (72.2%) | 275 (73.1%) | 275 (73.1%) |
| Killed by both | 215 | 232 | 232 |
| Killed by either | 296 (79.8%) | 329 (87.5%) | 332 (88.3%) |
| Survived | 75 | 47 | 44 |
| Run time | 6,080 s | 5,252 s | 5,252 s (reruns not timed) |

The 76.1% for the full run is computed from 286 / 376 here; the file does not record it.

The mutant set changed between the two runs (387 and 388 mutants), because the mutator was fixed
after review (see [Problems found along the way](#problems-found-along-the-way)). Operator totals
are therefore not from identical sets.

### By operator

Each cell is total / killed / survived. The "after" column is the merged result.

| Operator | Before | After |
|---|---|---|
| `boundary` | 43 / 30 / 13 | 43 / 31 / 12 |
| `if-true` | 63 / 50 / 13 | 67 / 62 / 5 |
| `if-false` | 63 / 50 / 13 | 67 / 58 / 9 |
| `negate` | 46 / 41 / 5 | 46 / 45 / 1 |
| `remove-stmt` | 97 / 73 / 24 | 94 / 84 / 10 |
| `off-by-one` | 29 / 28 / 1 | 29 / 28 / 1 |
| `logical` | 30 / 24 / 6 | 30 / 24 / 6 |
| **Total** | **371 / 296 / 75** | **376 / 332 / 44** |

### Harness kill reasons (after, merged)

The 275 harness kills by the property that failed first. Descriptions are from the names in
`harness/harness.go` and `raft/`.

| Reason | Kills | What fails |
|---|---|---|
| `Progress` | 126 | After faults stop and the network heals, no client operation completes before the run ends. |
| `crash` | 51 | The harness process exits with no property failure, for example at the 4,096 MiB memory cap. |
| `Panic` | 36 | A node panics. |
| `LeaderCompleteness` | 14 | A leader lacks an entry that was committed in an earlier term. |
| `ElectionSafety` | 11 | Two leaders in one term. |
| `StateMachineSafety` | 8 | Nodes apply different entries at the same index. |
| `Linearizability` | 6 | The client history is not linearizable (Porcupine). |
| `LogBounds` | 6 | A log slice bound check in `raft/log.go` fails. |
| `LogContiguous` | 5 | A restored log has a gap. |
| `LogMatching` | 4 | Two logs have an entry with the same index and term but differ before it. |
| `CommitWithinLog` | 3 | The commit index is beyond the last log index. |
| `Config` | 2 | A required config field (`Config.Rand`) is missing. |
| `timeout` | 2 | The run exceeds its time limit. |
| `CompactApplied` | 1 | The log is compacted past the applied index. |
| **Total** | **275** | |

## The 13 tests from the first run

The first run had 75 survivors. Thirteen new tests in [`raft/gaps_test.go`](../raft/gaps_test.go)
pin down behaviour that no existing test checked:

| Test | What it pins down |
|---|---|
| `TestAppendEntriesBelowSnapshotIsIgnored` | An AppendEntries that starts below the follower's snapshot does not append committed entries again. |
| `TestRestoreKeepsMatchingSuffixAndAdvancesCommit` | Installing a snapshot keeps the entries after it that match, and moves the commit index up to the snapshot. |
| `TestNewAppliesConfigDefaults` | Zero `Config` values get their defaults, and set values are kept. |
| `TestLeaderSendsHeartbeatEveryHeartbeatTick` | With `HeartbeatTick = 3`, heartbeats go out on ticks 3 and 6 only. |
| `TestEveryNodeKnowsTheLeader` | After an election, every node reports the new leader. |
| `TestCampaignOnLeaderIsNoop` | `Campaign` on a leader does nothing and does not start a new term. |
| `TestCheckQuorumKeepsLeaderWithBareMajority` | CheckQuorum keeps a leader that hears from exactly a majority (3 of 5). |
| `TestPendingReadsDroppedOnStepDown` | Pending ReadIndex reads are dropped when the leader steps down. |
| `TestDeposedLeaderForgetsItself` | A leader deposed by CheckQuorum no longer names itself as leader. |
| `TestCheckQuorumWithSlowHeartbeatsKeepsHealthyLeader` | With heartbeats every third tick, a healthy leader keeps its role under CheckQuorum. |
| `TestHigherTermVoteRequestClearsLeaderHint` | A higher-term vote request clears the leader hint instead of naming the candidate. |
| `TestCandidateStepsDownOnAppendFromLeader` | A candidate becomes a follower when it gets AppendEntries from the leader of its term. |
| `TestProbingFollowerGetsOneAppendAtATime` | A probing follower that has not answered gets no further AppendEntries. |

## The 3 gaps from the final run

The final run had 47 survivors. Three of them were real gaps. Each now has a unit test, and each
mutant is killed by the unit tests when re-run with `-id`:

| Mutant | Test | What was missing |
|---|---|---|
| `raft/raft.go:215:7` if-true (`if n.cfg.CheckQuorum`) | `TestWithoutCheckQuorumIsolatedLeaderKeepsRole` | A leader without CheckQuorum keeps its role when isolated. |
| `raft/raft.go:586:5` if-false (`HasReady`) | `TestHigherTermFromResponseIsPersisted` | A higher term learned from a response sends no message, so nothing else made `HasReady` true, and the new term was not handed out for persistence. |
| `raft/raft.go:485:5` if-true (`if m.Index > pr.match`) | `TestStaleAppendReplyDoesNotLowerMatch` | A delayed success reply could move `matchIndex` backwards. That is safe but conservative, and it breaks the rule that `matchIndex` only increases (Figure 2). |

## The 44 survivors

Each survivor is grouped by the reason it survives. The "equivalent" group is an argument from
reading the code. It is **not a proof**.

### Equivalent: the behaviour is identical (18)

| Mutant | Why it survives |
|---|---|
| `raft/log.go:56:9` boundary | The `i == l.snapIndex` case is matched first in the switch, so `<` and `<=` give the same result. |
| `raft/log.go:70:5` if-false, `raft/log.go:70:8` boundary | For `lo == hi` the mutant returns an empty slice instead of nil. Callers only use the length. |
| `raft/log.go:97:15` boundary | At `prevIndex == snapIndex` the snapshot's last entry is committed, so it always matches (Log Matching). |
| `raft/log.go:102:14` boundary | At `e.Index == snapIndex`, `term()` returns the snapshot term, which matches, so the entry is skipped anyway. |
| `raft/log.go:109:6` if-true (`if ok`) | When `!ok` the entry is past the end of the log, so the truncation is a no-op. |
| `raft/log.go:130:7` boundary (`commitTo`) | At `i == committed` the assignment writes the same value. |
| `raft/raft.go:140:5` if-true (`if m.Term == 0`) | No send path sets `Term`, so the condition is always true already. |
| `raft/raft.go:179:6` if-true (`if p != n.id`) | The candidate also asks itself. It has already voted for itself in this term, and the reply goes into a vote set that already contains it. |
| `raft/raft.go:292:5` if-false, `raft/raft.go:293:3` remove-stmt | In ReadIndex, `processReads`, which is called right after, fills in the read index the same way. |
| `raft/raft.go:341:6` if-false, `341:23` logical, `341:49` logical, `342:4` remove-stmt | The leader hint for a higher-term message is set again at `raft.go:375`, when the AppendEntries, heartbeat or snapshot is handled. |
| `raft/raft.go:583:5` if-false, `raft/raft.go:583:34` logical (`HasReady`) | The check is redundant. Every path that sets a pending snapshot or appends entries also queues a message, sets `needBcast`, or changes the hard state. |
| `raft/raft.go:613:5` if-true | Committed entries are handed out together with a pending snapshot. The peer installs the snapshot before it applies them (`peer/peer.go:219-227`), so the result is the same. |

### Weakened internal check: correct code never trips it (4)

| Mutant | Why it survives |
|---|---|
| `raft/log.go:73:15` boundary, `raft/log.go:73:29` logical | The LogBounds invariant is checked less strictly. Correct code never trips it, so only a bug that the invariant would catch can kill these. |
| `raft/log.go:113:22` boundary | The "committed entry is never truncated" assertion is weaker. The harness checks the same property independently on every step. |
| `raft/log.go:159:15` logical | The CompactApplied invariant is checked less strictly. |

### Bug-zoo scaffolding: only matters when a bug-zoo switch is on (4)

| Mutant | Why it survives |
|---|---|
| `raft/log.go:144:5` if-false (`if applyUncommitted`) | The apply-before-commit switch is passed in as a parameter, so the mutator's switch filter does not skip it. It only changes behaviour when that bug-zoo mutation is on. |
| `raft/raft.go:346:6` if-false, `raft/raft.go:346:13` negate | The accept-stale-term switch, combined with `m.Type == MsgApp`. It only changes behaviour when that bug-zoo mutation is on. |
| `raft/raft.go:617:2` remove-stmt (`rd.HardState = n.HardState()`) | The value differs from the one set above only under the forget-vote bug-zoo mutation. |

### Unreachable guard (2)

| Mutant | Why it survives |
|---|---|
| `raft/log.go:170:45` boundary (`restore`) | `handleSnapshot` rejects `s.Index <= committed`, and `committed >= snapIndex`, so `restore` never sees `s.Index == snapIndex`. |
| `raft/raft.go:367:6` if-false (`if n.state == Leader`) | Reaching this branch needs two leaders in one term, which Election Safety rules out. |

### Liveness or performance only: safety holds, the cluster is slower or sends more (16)

The harness checks safety and one `Progress` operation after the faults. It does not measure speed,
so these mutants cannot be killed by it. Killing them would need performance assertions.

| Mutant | Why it survives |
|---|---|
| `raft/raft.go:112:2` remove-stmt (`n.prevHardState = n.hardState()`) | One extra hard-state write at start. |
| `raft/raft.go:195:2` remove-stmt (`n.prs[n.id].match = n.log.stable`) | The leader counts itself only after its first Advance, which sets it. |
| `raft/raft.go:196:2` remove-stmt (in `becomeLeader`) | The first heartbeat happens on a different tick. |
| `raft/raft.go:197:2` remove-stmt (in `becomeLeader`) | The first CheckQuorum check happens on a different tick. |
| `raft/raft.go:213:24` boundary | CheckQuorum runs one tick later. |
| `raft/raft.go:313:6` if-true (`if r.index == 0`) | The read index is taken when the heartbeat round completes, not when the read arrives. A later commit index is still a valid linearization point. |
| `raft/raft.go:432:5` if-false (`handleAppend`) | A follower answers an old AppendEntries through `maybeAppend` instead of with its commit index. Still correct, with less information. |
| `raft/raft.go:467:2` remove-stmt (`pr.active = true`) | Heartbeat responses no longer also mark the follower active. |
| `raft/raft.go:472:6` if-false, `raft/raft.go:472:25` logical | A stale reject causes one extra probe. The next index is never set below `match+1`. |
| `raft/raft.go:475:39` off-by-one (`m.Hint + 1` → `m.Hint`) | One extra probe round. |
| `raft/raft.go:485:13` boundary (`m.Index > pr.match` → `>=`) | The leader may leave probing mode one reply earlier. |
| `raft/raft.go:492:20` boundary | The last entry waits for the next broadcast or heartbeat. |
| `raft/raft.go:563:3` remove-stmt (`pr.probing, pr.paused = true, true`) | After a snapshot is sent, the snapshot may be sent again. |
| `raft/raft.go:616:32` boundary | `MustSync` is always true, so there are extra fsyncs. |
| `raft/raft.go:653:4` remove-stmt (`n.needBcast = true` in `Advance`) | Followers learn the new commit index on the next heartbeat. |

## Problems found along the way

- **The run ran out of memory.** Mutant `raft/log.go:37:2` (remove-stmt `l.stable = l.lastIndex()`
  in `newLog`) made the simulated disk grow without limit. The machine ran out of memory twice.
  Every test and harness process now runs under a virtual-memory cap (`ulimit -v`, 4,096 MiB by
  default). The mutant now fails in about 4 seconds and counts as a crash kill. The unit tests do
  not catch it.
- **A reboot stopped the run at mutant 273.** This led to the `-progress` resume file.
- **Review of the runner found several bugs** (see commit `e010223`):
  - The filter that skips bug-zoo switches also skipped the Figure 8 commit condition. Now only a
    condition that is exactly `X.mut.Has(...)` is skipped.
  - Panics were counted as "unknown" kills. They are now `Panic`.
  - Timed-out tests left orphan `raft.test` processes. Each run now gets its own process group.
  - Baseline comparisons ignored the seed budget, and `Seconds` was always 0.
  - The nightly job would have exceeded GitHub's job time limit, so it now runs in four shards.
  - Build timeouts were counted as compile errors.
  - Nothing checked that the unmutated code passes first. Now it does.
  - Mutant ids move when lines move, so the baseline matches on id and description.
- **The Figure 8 mutant did not compile.** An `if t, _ := ...;` line has an init statement, which
  the mutator could not replace. Now an if-true or if-false on such an `if` becomes
  `(cond) || true` or `(cond) && false`. That mutant is killed by the unit tests and by the
  harness (`LeaderCompleteness`).
- **A gofmt slip failed CI** on the runner commit. Fixed in `f82e2d7`.

## storage/ and kv/

Both packages were run with the same mutator and runner as `raft/`. Final runs: `storage/` took
2,125 s and `kv/` took 1,180 s, on 16 CPUs with go1.22.2.

### What was run

- **Command.** `-pkg storage` and `-pkg kv`. The unit tests are those of
  `./raft ./peer ./storage ./kv ./server` for both (the `raft/` run did not include `./server`).
- **Mutants.** The fixes added code, so the mutant set grew between the first and the final run:
  `storage/` from 116 to 126 generated (108 to 117 compiled), `kv/` from 62 to 68 (58 to 64). The
  before and after columns are therefore not from identical sets.
- **Harness.** The same K = 2,000 seeds per mutant, and survivors re-run to K2 = 10,000 seeds.

### How to reproduce

```bash
make build
./bin/raftlab-mutants -pkg storage -unit "./raft ./peer ./storage ./kv ./server" -progress data/mutants-storage-progress.jsonl -out results/mutants-storage.json
./bin/raftlab-mutants -pkg kv -unit "./raft ./peer ./storage ./kv ./server" -progress data/mutants-kv-progress.jsonl -out results/mutants-kv.json
```

The `storage/` run takes about 35 minutes and the `kv/` run about 20 minutes on 16 CPUs. The
`-progress` file resumes an interrupted run, as for `raft/`.

### Results

Percentages are of compiled mutants. Counts come from the `summary` of each results file.

| | `storage/` before | `storage/` after | `kv/` before | `kv/` after |
|---|---|---|---|---|
| Mutants generated | 116 | 126 | 62 | 68 |
| Compiled | 108 | 117 | 58 | 64 |
| Killed by unit tests | 75 (69.4%) | 110 (94.0%) | 51 (87.9%) | 62 (96.9%) |
| Killed by the harness | 65 (60.2%) | 70 (59.8%) | 42 (72.4%) | 45 (70.3%) |
| Killed by both | 61 | 68 | 42 | 45 |
| Killed by either | 79 (73.1%) | 112 (95.7%) | 51 (87.9%) | 62 (96.9%) |
| Survived | 29 | 5 | 7 | 2 |

The harness percentage fell slightly in `storage/` (60.2% to 59.8%) even though its kill count rose
from 65 to 70. The compiled set grew from 108 to 117, so the same count is a smaller share.

Harness kill reasons after the final run, by the property that failed first:

- `storage/` (70 kills): `LeaderCompleteness` 27, `Recovery` 25 (a node could not restart), `Panic` 14,
  `timeout` 3, `LogContiguous` 1.
- `kv/` (45 kills): `Panic` 34, `Linearizability` 9, `timeout` 2.

By operator after the final run (total / killed / survived):

| Operator | `storage/` | `kv/` |
|---|---|---|
| `boundary` | 10 / 7 / 3 | 5 / 5 / 0 |
| `if-true` | 23 / 23 / 0 | 9 / 9 / 0 |
| `if-false` | 23 / 21 / 2 | 9 / 8 / 1 |
| `negate` | 22 / 22 / 0 | 10 / 10 / 0 |
| `remove-stmt` | 28 / 28 / 0 | 25 / 24 / 1 |
| `off-by-one` | 2 / 2 / 0 | none |
| `logical` | 9 / 9 / 0 | 6 / 6 / 0 |
| **Total** | **117 / 112 / 5** | **64 / 62 / 2** |

### Gaps from the first run and the tests that closed them

The first runs left survivors in these places. Each now has a test in `storage/gaps_test.go` or
`kv/gaps_test.go`, and the final run kills the mutants that the test targets.

| Gap | Test |
|---|---|
| Decoder error paths on truncated input (`storage/codec.go`) | `TestDecoderRejectsTruncatedEntries` |
| Replay of records that pass the CRC but are malformed | `TestReplayStopsAtMalformedRecord` |
| The snapshot file checksum | `TestSnapshotChecksumIsChecked` |
| Recovery keeps only the entries after the snapshot (`reconcile`, `>`) | `TestRecoveryDropsEntriesCoveredBySnapshot` |
| The buffer reset in `SaveSnapshot` leaves no leftovers in the rewritten log | `TestSnapshotLogRewriteHasNoLeftovers` |
| The `Bytes` and `Syncs` counters | `TestSaveCountsBytesAndSyncs` |
| I/O errors from every file operation (through `failFS`, a wrapper over `sim.Disk`) | `TestIOErrorsAreReturned` |
| Truncated snapshot and command encodings (`kv/`) | `TestTruncatedEncodingsAreRejected` |
| A retried command older than the client's last one (`kv/kv.go` sequence check) | `TestOlderCommandIsIgnored` |

The new tests are seven in `storage/` and two in `kv/`.

### Two bugs the new tests found

Both are fixed in commit `dbc03f4` ("fix: never apply a malformed log record or snapshot").

1. **A truncated hard-state record replaced the hard state.** Replay assigned a hard-state record to
   the recovered state before it checked that the record decoded. A record with a valid CRC but a
   truncated body replaced the hard state with a partial one, and the commit index dropped to 0. A
   survivor led to the test that found it. The decode check now comes before the assignment in
   `storage/wal.go`.
2. **Extra bytes were accepted.** Records, snapshots and `kv/` commands with bytes after the last
   field were accepted silently. Code review of the fix found this. The fix rejects trailing bytes in
   `replay`, in `decodeSnapshot` (`errTrailing`) and in `reader.end()` in `kv/kv.go`.

Both need a malformed record behind a valid CRC. The simulator never writes one, so the harness could
not see either bug. Bug 1 was found by writing a test for a survivor, and bug 2 by reviewing the fix.

### Survivors

The five `storage/` and two `kv/` mutants below survive both the unit tests and the harness. Each is
classified as equivalent. That classification is an argument from reading the code, not a proof.

| Mutant | Why it survives |
|---|---|
| `storage/codec.go:22:5` if-false (`decoder.uvarint`, early return removed) | The error is sticky: once set it stays set, and callers discard the values when it is set. |
| `storage/codec.go:36:5` if-false (`decoder.bytes`, same early return) | Same as above. |
| `storage/wal.go:100:20` boundary (`len(data)-off >= headerSize` → `>`) | A record body is never empty, so no valid record is exactly one header long. |
| `storage/wal.go:104:8` boundary (`n > len(data)` → `>=`) | When `n == len(data)`, the record end is past the end of `data`, so the next check (`end > len(data)`) stops the loop in both versions. |
| `storage/wal.go:230:12` boundary (`len(p) < 4` → `<= 4`, `readSnapshotFile`) | A snapshot file is a 4-byte CRC plus an encoded snapshot. A 4-byte file is rejected by both versions, with a different message. |
| `kv/kv.go:53:5` if-false (`reader.uvarint`) | Same sticky-error argument as `storage/codec.go`. |
| `kv/kv.go:67:3` remove-stmt (`reader.byte` does not set `errCorrupt` on empty input) | `byte()` is only called in `DecodeCommand`, right before `str()`. `str()` fails on the same empty input and sets the error. |

Two more `storage/` mutants at `storage/wal.go:147` (`e.Index == s.Index`, if-true and negate) pass the
unit tests. The harness kills both, at seed 10 with `LeaderCompleteness`, so they are not survivors.

## Caveats

- **Equivalence is argued, not proven.** The 18 "equivalent" survivors of `raft/` and the 7 survivors
  of `storage/` and `kv/` were judged by reading the code. Some input that the reading missed could
  still kill one of them.
- **The harness does not measure speed.** The 16 liveness and performance survivors can only be
  killed by a performance assertion, or by a change that stops progress.
- **Harness seeds are a sample.** A survivor of 10,000 seeds is not proof that no seed catches it.
  The harness kills are also dominated by `Progress` (126 of 275): many mutants stop the cluster
  from doing anything rather than breaking safety.
- **Scores are per package.** Each package has its own run. The `raft/` scores say nothing about
  `storage/` or `kv/`, and the other way round.
- **Mutant ids change when code moves.** A change to `raft/` shifts the ids, so compare results by
  id and description, and re-run the full set after such a change.
- **The two runs use slightly different mutant sets** (see [Results](#results)).
- **Panics in the first run were counted as "unknown"** (36 kills). The final run counts them as
  `Panic`.
- **One machine, one run.** The timings come from a single 16-CPU run with go1.22.2. They are not
  benchmarks.
