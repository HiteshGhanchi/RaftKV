# Plan

The project's plan, from the original brief to what comes next. This page is the entry point; the
details live in the files it links to.

| Part | Where |
|---|---|
| v1: the original brief (Raft KV store, simulator, verification) | this page, sections 1–4 |
| v2: replay debugger, browser product, hardening (phases P1–P8) | [`PLAN_V2.md`](PLAN_V2.md) |
| Current status, next steps, rules, setup on a new machine | [`ROADMAP.md`](ROADMAP.md) |
| Every design decision and its outcome | [`DECISIONS.md`](DECISIONS.md) |

Status (2026-12-09): v1 is complete. In v2, P1 (replay debugger) and P8.1 (automatic mutation
testing of `raft/`) are done; next are mutation testing for `storage/` and `kv/`, then P2.

---

## 1. Goal

Build a replicated, linearizable key-value store in Go on a from-scratch Raft implementation,
together with a deterministic simulation and verification harness: seed-reproducible failures,
Porcupine linearizability checks, a TLA+ spec checked with TLC, and a bug zoo of injected Raft
bugs that the harness must catch.

**Why.** Plain Raft is not new; the point is evidence of correctness with measurable numbers. The
simulator, network and history packages are meant to be reused, first by a deterministic replay
debugger (now built, v2 P1).

**Ways it should stand out:**

- deterministic simulation from day one, not added later;
- verified, not just tested (model checking plus linearizability checking);
- a bug zoo reported as "N/N caught, seeds to first detection";
- a harness that knows nothing about Raft and can be reused;
- documentation that teaches: each component comes with a short explanation and interview
  questions ([`BUILD_GUIDE.md`](BUILD_GUIDE.md), [`INTERVIEW.md`](INTERVIEW.md)).

Prior art to study (not to make claims about without checking their current state): etcd-io/raft,
hashicorp/raft, dragonboat, MIT 6.5840, Jepsen, Porcupine, FoundationDB's simulation testing,
TigerBeetle's VOPR, MadRaft, and Ongaro's `raft.tla`.

## 2. Scope

**In:** leader election, log replication, a write-ahead log with fsync, crash recovery, client
sessions with duplicate detection, ReadIndex reads, snapshots and InstallSnapshot, a KV state
machine, single-server membership change (joint consensus as a stretch goal), a CLI and a network
API.

**Out:** multi-group sharding, SQL, TLS, production packaging, Byzantine faults.

**Packages:** `raft/` (a pure state machine driven by `Step`), `storage/`, `transport/`, `sim/`,
`kv/`, `check/`, `spec/`, `cmd/`, `docs/`.

## 3. What must hold, and how it is checked

**Properties.** Election Safety, Leader Append-Only, Log Matching, Leader Completeness, State
Machine Safety (Raft paper, Figure 3); linearizability of the client history; no acknowledged
write is lost; retried requests are applied once; no stale reads.

**Fault model.** Message drop, delay, duplication and reordering; symmetric and one-way
partitions; crash and restart at any point, including torn and lost writes; clock skew and
pauses; slow disk; retrying clients. One seed gives one identical execution.

**Verification.** Unit tests per Figure 2 rule; the Figure 7 and Figure 8 scenarios; thousands of
seeds checked with Porcupine; TLA+ with TLC on small configurations; the bug zoo, keeping the
minimal failing seed for each bug; the race detector on the real network code.

**Benchmarks.** Throughput and p50/p99 latency for 3 and 5 nodes, with and without batching;
failover time; cost of log compaction; cost of WAL fsync. The method is written down before
measuring ([`BENCHMARKS.md`](BENCHMARKS.md)).

**Done means:** green CI, a README with an architecture diagram and a results table, a "bugs the
harness found" section with seeds, and a write-up ([`WRITEUP.md`](WRITEUP.md)).

## 4. Where the result differs from the brief

Recorded with reasons in [`DECISIONS.md`](DECISIONS.md):

- no membership change (S1);
- HTTP with gob encoding instead of gRPC (S3);
- slow disk is not modelled;
- the cost of log compaction is not benchmarked separately;
- v1 was built in one long session rather than one approved step at a time; later phases went back
  to design note first, approval, then code.

## 5. How the work is done

The rules (determinism, evidence only, re-running the bug zoo after behaviour changes, citing the
paper rule, design notes first, commit style) are in [`ROADMAP.md`](ROADMAP.md) §3. In short:
propose the invariants and tests for a component before writing it; one component per step, each
ending with green tests and a readable commit; never write a number that no file in `results/`
backs; for a design trade-off, give two options with a recommendation and record the decision.
