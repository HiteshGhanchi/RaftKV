// The bridge protocol (bridge/api.go, protocol API 1), mirrored in TypeScript.
// Seeds, trace hashes and the engine id are strings: JavaScript numbers are
// exact only up to 2^53. Times are integer nanoseconds of virtual time.
// golden.check.ts type-checks bridge/testdata/snapshot-*.json against these
// types, so a change on the Go side that this file misses fails the build.

export const API = 1;

export interface Request {
  op: string;
  // open
  seed?: string;
  mutation?: string;
  swarm?: boolean;
  faults?: "seed" | "manual";
  repro?: string; // the text of a repro file
  link?: string; // open: a share link; link: parse only
  // fault: "add" with fault, "end" or "remove" with index into run.plan
  action?: string;
  fault?: Fault;
  index?: number;
  // forward, back
  n?: number;
  // goto
  step?: number;
  // until, gotoTime
  t?: number;
  // breaks
  set?: string[];
  // node
  id?: number;
  // events: from >= 0 pages forward; from < 0 returns the last -from events
  from?: number;
  limit?: number;
  kinds?: string[];
  skip?: string[];
  // parity
  start?: string;
  count?: number;
  repros?: string[];
  expr?: string; // forward, back, goto, snapshot, holds: a condition to evaluate at the resulting step
}

export interface Response {
  api: number;
  error?: string;
  version?: Version;
  run?: Run;
  snapshot?: Snapshot;
  hit?: string;
  breaks?: string[];
  errors?: string[];
  node?: NodeLog;
  events?: Events;
  result?: Result;
  parity?: string[];
  link?: LinkInfo;
  repro?: string; // repro: the repro file text
  historyFrom?: number; // a fault edit changed the run from this time on (ns)
  verdict?: Verdict; // check: does the open run solve its challenge?
  diff?: Diff; // diff: the open run against correct code
  history?: HistoryInfo; // history: the run's client operations
  viz?: string; // viz: Porcupine's HTML view of the history
  holds?: boolean; // holds: whether expr is true at the current step
}

export interface HistoryInfo {
  ops: ClientOp[]; // by call time
  total: number; // operations in the run; more than ops.length if capped
  unknown: number; // operations in the run that never got an answer
  linearizability: string;
}

export interface ClientOp {
  client: number;
  op: string; // get(k1), put(k1, "v") or append(k1, "v")
  result: string; // a get's value (quoted), "ok", or "" when unknown
  unknown?: boolean;
  call: number; // ns
  return: number; // ns
  callStep: number;
  returnStep?: number;
}

export interface Diff {
  same: boolean;
  index: number; // events the two runs share
  step: number; // step of the first differing event in the open run
  common: Event[]; // the last shared events
  mutated: Event[]; // the open run from the divergence on
  correct: Event[]; // correct code from the divergence on
  mutatedResult: Result;
  correctResult: Result;
  mutatedEvents: number;
  correctEvents: number;
}

export interface Verdict {
  mutated: Result; // the run with the mutation
  correct: Result; // the same schedule with correct code
  solved: boolean;
  why: string;
}

export interface LinkInfo {
  fragment: string; // without '#'
  chars: number;
  step?: number;
  engine?: string;
}

export interface Version {
  api: number;
  engine: string;
  go: string;
  mutations: Mutation[];
}

export interface Mutation {
  name: string;
  rule: string;
}

export interface Run {
  seed: string;
  mutations: string;
  manual: boolean; // opened with no faults of its own
  edited: boolean; // the schedule is not the seed's own
  linkEngine?: string; // set when a link came from another engine build
  plan: Fault[]; // the whole fault schedule, past and future
  nodes: number;
  clients: number;
  duration: number;
  settle: number;
  end: number;
  result: Result;
  markers: Marker[];
  activity: number[]; // deliveries per 1/200 of [0, end], from the shadow run
}

export interface Marker {
  step: number;
  t: number;
  kind: string; // "leader", "fault" or "violation"
  node?: number;
  detail?: string;
}

export interface Result {
  property: string;
  violation?: string;
  violationAt?: number;
  violationStep?: number;
  linearizability: string;
  steps: number;
  traceHash: string;
  ops: number;
  completed: number;
  leaders: number;
  faults: number;
}

export interface Snapshot {
  step: number;
  t: number;
  state: string; // "running", "done" or "violation"
  violation?: string;
  nodes: Node[];
  inflight: Message[];
  last: Event[];
  faults: FaultsState;
  links: Links;
  live: number[]; // indexes in run.plan of faults whose effect is on at the cursor
}

export interface Links {
  blocked: number[][]; // directed links [from, to] that drop every message
  slow: boolean;
}

export interface Node {
  id: number;
  up: boolean;
  pausedUntil: number;
  role: string; // "Leader", "Candidate", "Follower", or "" when down
  term: number;
  vote: number;
  lead: number;
  commit: number;
  applied: number;
  last: number;
  snap: number;
  logLen: number;
  logTail: LogEntry[];
}

export interface LogEntry {
  i: number;
  t: number;
  noop?: boolean;
  size: number;
}

export interface NodeLog {
  id: number;
  log: LogEntry[];
}

export interface Message {
  id: number;
  from: number;
  to: number;
  sent: number;
  arrive: number;
  desc: string;
}

export interface Event {
  step: number;
  t: number;
  kind: string;
  node?: number;
  peer?: number;
  detail?: string;
  attrs?: Record<string, number>;
}

export interface Events {
  from: number;
  total: number;
  events: Event[];
}

export interface FaultsState {
  injected: number;
  schedule: Fault[];
}

export interface Fault {
  at: number;
  kind: string;
  node?: number;
  peer?: number;
  side?: number[];
  other?: number[];
  dur?: number;
}

// Messages between the page and the worker. The worker answers every request
// with the same id: first "started" when it begins to run (the watchdog times
// it from then), then the response. A goto or gotoTime that a newer one
// replaced before it ran is answered with superseded set and no response.
export interface WorkerRequest {
  id: number;
  req: Request;
}

export type WorkerReply =
  | { id: number; started: true }
  | { id: number; res: Response; ms: number }
  | { id: number; superseded: true }
  | { id: -1; ready: true; ms: number }
  | { id: -1; fatal: string };
