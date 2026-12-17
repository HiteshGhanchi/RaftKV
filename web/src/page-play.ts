// play.html: open a seed, step through it, watch the cluster, add faults at
// the cursor and share the run (docs/design/P2-browser.md, M2–M4).

import type { ClientOp, Event, Fault, Mutation, Node, Request, Response, Result, Run, Snapshot } from "./api.js";
import { type Challenge, fetchJSON, loadProgress, progressOf, saveProgress, validName } from "./challenge.js";
import { buildExpr, fieldsFor } from "./breakpoints.js";
import { inFlight, OpsStrip } from "./history.js";
import { ClusterView } from "./cluster.js";
import { Engine, EngineReset } from "./engine.js";
import { tabs } from "./tabs.js";
import { Timeline } from "./timeline.js";

const $ = <T extends HTMLElement>(id: string): T => {
  const el = document.getElementById(id);
  if (el === null) {
    throw new Error(`play.html has no #${id}`);
  }
  return el as T;
};

const ui = {
  form: $<HTMLFormElement>("open"),
  seed: $<HTMLInputElement>("seed"),
  mutation: $<HTMLSelectElement>("mutation"),
  mode: $<HTMLSelectElement>("mode"),
  rule: $<HTMLParagraphElement>("rule"),
  status: $<HTMLParagraphElement>("engine-status"),
  outcome: $<HTMLParagraphElement>("outcome"),
  controls: $<HTMLDivElement>("controls"),
  start: $<HTMLButtonElement>("b-start"),
  back: $<HTMLButtonElement>("b-back"),
  play: $<HTMLButtonElement>("b-play"),
  step: $<HTMLButtonElement>("b-step"),
  fwd10: $<HTMLButtonElement>("b-fwd10"),
  violation: $<HTMLButtonElement>("b-violation"),
  end: $<HTMLButtonElement>("b-end"),
  speed: $<HTMLSelectElement>("speed"),
  scrub: $<HTMLInputElement>("scrub"),
  position: $<HTMLParagraphElement>("position"),
  positionSub: $<HTMLParagraphElement>("position-sub"),
  nodes: $<HTMLTableSectionElement>("nodes-body"),
  events: $<HTMLOListElement>("events"),
  faults: $<HTMLOListElement>("faults"),
  showMessages: $<HTMLInputElement>("show-messages"),
  eventsPanel: $<HTMLDivElement>("p-events"),
  announce: $<HTMLDivElement>("announce"),
  inject: $<HTMLFieldSetElement>("inject"),
  injectNote: $<HTMLParagraphElement>("inject-note"),
  fNode: $<HTMLSelectElement>("f-node"),
  fCrash: $<HTMLButtonElement>("f-crash"),
  fPause: $<HTMLButtonElement>("f-pause"),
  fFrom: $<HTMLSelectElement>("f-from"),
  fTo: $<HTMLSelectElement>("f-to"),
  fBlock: $<HTMLButtonElement>("f-block"),
  fSide: $<HTMLSpanElement>("f-side"),
  fPartition: $<HTMLButtonElement>("f-partition"),
  fSlow: $<HTMLButtonElement>("f-slow"),
  planNote: $<HTMLParagraphElement>("plan-note"),
  sharePanel: $<HTMLDivElement>("p-share"),
  sCopy: $<HTMLButtonElement>("s-copy"),
  sRepro: $<HTMLButtonElement>("s-repro"),
  sLink: $<HTMLInputElement>("s-link"),
  sCli: $<HTMLInputElement>("s-cli"),
  sStatus: $<HTMLParagraphElement>("s-status"),
  challenge: $<HTMLElement>("challenge"),
  cTitle: $<HTMLHeadingElement>("challenge-title"),
  cRule: $<HTMLParagraphElement>("challenge-rule"),
  cDifficulty: $<HTMLParagraphElement>("challenge-difficulty"),
  cCheck: $<HTMLButtonElement>("c-check"),
  cHint: $<HTMLButtonElement>("c-hint"),
  cVerdict: $<HTMLParagraphElement>("c-verdict"),
  cHints: $<HTMLOListElement>("c-hints"),
  reproFile: $<HTMLInputElement>("repro-file"),
  hPanel: $<HTMLDivElement>("p-history"),
  hVerdict: $<HTMLParagraphElement>("h-verdict"),
  hBody: $<HTMLTableSectionElement>("h-body"),
  hViz: $<HTMLButtonElement>("h-viz"),
  hStatus: $<HTMLParagraphElement>("h-status"),
  hFrame: $<HTMLIFrameElement>("h-frame"),
  gForm: $<HTMLFormElement>("goto"),
  gUnit: $<HTMLSelectElement>("g-unit"),
  gValue: $<HTMLInputElement>("g-value"),
  bpForm: $<HTMLFormElement>("bp-form"),
  bpKind: $<HTMLSelectElement>("bp-kind"),
  bpNodeL: $<HTMLLabelElement>("bp-node-l"),
  bpNode: $<HTMLSelectElement>("bp-node"),
  bpOpL: $<HTMLLabelElement>("bp-op-l"),
  bpOp: $<HTMLSelectElement>("bp-op"),
  bpValueL: $<HTMLLabelElement>("bp-value-l"),
  bpValueName: $<HTMLSpanElement>("bp-value-name"),
  bpValue: $<HTMLInputElement>("bp-value"),
  bpTextForm: $<HTMLFormElement>("bp-text-form"),
  bpExpr: $<HTMLInputElement>("bp-expr"),
  bpList: $<HTMLOListElement>("bp-list"),
  bpContinue: $<HTMLButtonElement>("bp-continue"),
  bpStatus: $<HTMLParagraphElement>("bp-status"),
  dRun: $<HTMLButtonElement>("d-run"),
  dStatus: $<HTMLParagraphElement>("d-status"),
  dResult: $<HTMLDivElement>("d-result"),
  dGoto: $<HTMLButtonElement>("d-goto"),
  dCommon: $<HTMLOListElement>("d-common"),
  dMutated: $<HTMLOListElement>("d-mutated"),
  dCorrect: $<HTMLOListElement>("d-correct"),
  dMutatedEnd: $<HTMLParagraphElement>("d-mutated-end"),
  dCorrectEnd: $<HTMLParagraphElement>("d-correct-end"),
};

// ---------------------------------------------------------------- state

// What the URL fragment holds: a seed (readable) or an r1 link (an edited
// run or a repro), plus the step to open at.
interface Params {
  seed: string;
  mutation: string;
  faults: "seed" | "manual";
  link: string; // "r1=…" without the step, or ""
  challenge: string; // a bug-zoo challenge name, or ""
  repro?: string; // the text of a repro file to open (never in the URL)
}

let mutations: Mutation[] = []; // from the engine's version; read by readFragment
let params: Params = readFragment();
let fragmentStep = readStep(); // the step a shared link asks for, used once
let run: Run | null = null;
let snap: Snapshot | null = null;
let opening = false; // an open is in flight: playback and stepping wait
let reopened = false; // the watchdog already reopened this run once
let dragging = false; // the pointer is down on the scrubber

const engine = new Engine(new URL("./worker.js", import.meta.url), {
  onReady: (ms) => setStatus(`Engine loaded in ${Math.round(ms)} ms.`),
  onFatal: (msg) => setStatus(`The engine could not start: ${msg}`, true),
  onReset: (reason, op) => {
    stop();
    // A challenge check is two runs' work; when it is too slow, the run is
    // reopened (the engine restarted) and the panel says so, without using
    // up the one automatic reopen.
    if (op === "viz" && run !== null) {
      void open(params, snap?.step ?? 0, `${reason}. The run was reopened at the same step.`).then(() => {
        ui.hStatus.textContent = "Drawing the history took too long in this browser, so the engine was restarted.";
      });
      return;
    }
    if (op === "diff" && run !== null) {
      void open(params, snap?.step ?? 0, `${reason}. The run was reopened at the same step.`).then(() => {
        ui.dStatus.textContent = "The comparison took too long in this browser, so the engine was restarted.";
      });
      return;
    }
    if (op === "check" && run !== null) {
      ui.cVerdict.textContent = "The check took too long in this browser, so the engine was restarted. Your schedule is kept; try Check again, or a shorter schedule.";
      void open(params, snap?.step ?? 0, `${reason}. The run was reopened at the same step.`);
      return;
    }
    // A hung open would hang again: its shadow run is what took too long.
    // Anything else gets one automatic reopen at the same step.
    if (op === "open" || reopened || run === null) {
      setStatus(`${reason}. This run is too slow to check in the browser; try another seed.`, true);
      return;
    }
    reopened = true;
    void open(params, snap?.step ?? 0, `${reason}. The run was reopened at the same step.`);
  },
});

// Clicking a node in the drawing picks it for the fault buttons.
const cluster = new ClusterView($<HTMLDivElement>("cluster"), (id) => {
  ui.fNode.value = String(id);
  ui.fNode.dispatchEvent(new Event("change"));
});
// Clicking or dragging the trace seeks in virtual time; the worker keeps only
// the newest of a burst of these (W4).
const timeline = new Timeline($<HTMLDivElement>("timeline"), (t) => {
  stop();
  if (!opening && !editing) {
    void apply(engine.call({ op: "gotoTime", t }));
  }
});
tabs($<HTMLDivElement>("t-nodes").parentElement as HTMLElement, (id) => {
  if (id === "p-events") {
    void loadEvents();
  }
  if (id === "p-share") {
    void loadLink();
  }
  if (id === "p-history") {
    if (snap !== null && historyRows.length > 0) {
      markHistory(snap); // the cursor may have moved while the tab was hidden
    }
    void loadHistory();
  }
});
ui.showMessages.addEventListener("change", () => void loadEvents());

// ---------------------------------------------------------------- helpers

function readFragment(): Params {
  const f = new URLSearchParams(location.hash.slice(1));
  const seed = f.get("seed") ?? "1";
  const r1 = f.get("r1");
  return {
    seed: /^\d{1,20}$/.test(seed) ? seed : "1",
    mutation: knownMutation(f.get("mutation") ?? ""),
    faults: f.get("faults") === "manual" ? "manual" : "seed",
    // The Go side checks the link; here it only has to be the r1 form.
    link: r1 !== null && /^[A-Za-z0-9_-]+$/.test(r1) ? `r1=${r1}` : "",
    challenge: validName(f.get("challenge") ?? "") ? f.get("challenge")! : "",
  };
}

function readStep(): number {
  const st = new URLSearchParams(location.hash.slice(1)).get("step") ?? "";
  return /^\d{1,9}$/.test(st) ? Number(st) : 0;
}

function sameParams(a: Params, b: Params): boolean {
  if (a.challenge !== b.challenge) {
    return false;
  }
  if (a.challenge !== "" && a.link === "" && b.link === "") {
    return true; // the same unedited challenge (its seed comes from the definition)
  }
  if (a.link !== "" || b.link !== "") {
    return a.link === b.link;
  }
  return a.seed === b.seed && a.mutation === b.mutation && a.faults === b.faults;
}

// Before the version arrives every name is kept; main() checks it again.
function knownMutation(name: string): string {
  return mutations.length === 0 || mutations.some((m) => m.name === name) ? name : "";
}

function writeFragment(p: Params): void {
  const challenge = p.challenge !== "" ? `challenge=${p.challenge}` : "";
  if (p.link !== "") {
    history.replaceState(null, "", `#${p.link}${challenge !== "" ? `&${challenge}` : ""}`);
    return;
  }
  if (challenge !== "") {
    history.replaceState(null, "", `#${challenge}`);
    return;
  }
  const f = new URLSearchParams({ seed: p.seed });
  if (p.mutation !== "") {
    f.set("mutation", p.mutation);
  }
  if (p.faults === "manual") {
    f.set("faults", "manual");
  }
  history.replaceState(null, "", `#${f.toString()}`);
}

function seconds(ns: number): string {
  return `${(ns / 1e9).toFixed(3)} s`;
}

function setStatus(text: string, error = false): void {
  ui.status.textContent = text;
  ui.status.classList.toggle("error", error);
}

function cell(row: HTMLTableRowElement, text: string, header = false): void {
  const c = document.createElement(header ? "th" : "td");
  if (header) {
    c.scope = "row";
  }
  c.textContent = text;
  row.appendChild(c);
}

// Role is shown by a letter as well as colour (design: Accessibility).
function roleText(n: Node): string {
  if (!n.up) {
    return "— down";
  }
  return n.role === "" ? "?" : `${n.role[0]} ${n.role}`;
}

// ---------------------------------------------------------------- announcements

// A throttled polite live region: at most one update a second, holding the
// newest few changes, so playback does not flood screen readers.
let pendingNews: string[] = [];
let newsTimer: number | undefined;

function announce(items: string[]): void {
  if (items.length === 0) {
    return;
  }
  pendingNews = [...pendingNews, ...items].slice(-3);
  if (newsTimer === undefined) {
    ui.announce.textContent = ""; // so identical news is announced again
    newsTimer = window.setTimeout(() => {
      ui.announce.textContent = pendingNews.join(". ");
      pendingNews = [];
      newsTimer = undefined;
    }, 1000);
  }
}

function changes(before: Snapshot | null, after: Snapshot): string[] {
  const out: string[] = [];
  if (before !== null) {
    for (const n of after.nodes) {
      const was = before.nodes.find((m) => m.id === n.id);
      if (was === undefined) {
        continue;
      }
      if (was.up && !n.up) {
        out.push(`n${n.id} crashed`);
      } else if (!was.up && n.up) {
        out.push(`n${n.id} restarted`);
      }
      if (n.role === "Leader" && (was.role !== "Leader" || was.term !== n.term)) {
        out.push(`n${n.id} became leader in term ${n.term}`);
      }
    }
  }
  if (after.state === "violation" && before?.state !== "violation") {
    out.push(`Violation: ${after.violation ?? ""}`);
  }
  return out;
}

// ---------------------------------------------------------------- rendering

function renderOutcome(r: Run): void {
  const res = r.result;
  const what = r.mutations === "none" ? "correct code" : `the ${r.mutations} mutation`;
  const any = r.plan.some((f) => f.kind !== "none" && f.kind !== "stop");
  const faults = r.manual ? (any ? "only the faults you added" : "no faults yet") : r.edited ? "a saved or edited fault schedule" : "the seed's own faults";
  let text = `Seed ${r.seed}, ${r.nodes} nodes, ${r.clients} clients, ${what}, ${faults}. `;
  if (res.property === "") {
    text += `The full run passes every check in ${res.steps} steps (linearizability: ${res.linearizability}).`;
  } else if (res.violationStep !== undefined) {
    text += `The full run breaks ${res.property} at step ${res.violationStep} (t = ${seconds(res.violationAt ?? 0)}).`;
  } else {
    text += `The full run fails ${res.property}, which is checked once the run ends.`;
  }
  ui.outcome.textContent = text;
  ui.outcome.dataset["traceHash"] = res.traceHash; // read by the browser tests
  ui.outcome.classList.toggle("violates", res.property !== "");
  ui.outcome.classList.toggle("passes", res.property === "");
  ui.scrub.max = String(res.steps);
}

function render(s: Snapshot): void {
  if (run === null) {
    return;
  }
  const news = changes(snap, s);
  snap = s;
  ui.position.textContent = `Step ${s.step.toLocaleString("en")} of ${run.result.steps.toLocaleString("en")}`;
  ui.position.dataset["step"] = String(s.step); // read by the browser tests
  ui.position.dataset["t"] = String(s.t);
  if (!ui.hPanel.hidden) {
    markHistory(s);
  }
  ui.position.classList.toggle("violation", s.state === "violation");
  ui.position.classList.toggle("done", s.state === "done");
  const state = s.state === "violation" ? `violation: ${s.violation ?? ""}` : s.state;
  ui.positionSub.textContent = `t = ${seconds(s.t)}, ${state}`;
  if (!dragging) {
    ui.scrub.value = String(s.step);
  }
  ui.scrub.setAttribute("aria-valuetext", `step ${s.step} of ${run.result.steps}`);

  const rows = s.nodes.map((n) => {
    const tr = document.createElement("tr");
    tr.className = n.up ? `role-${n.role.toLowerCase()}` : "down";
    cell(tr, `n${n.id}`, true);
    cell(tr, roleText(n));
    cell(tr, n.up ? (n.pausedUntil > s.t ? `paused until ${seconds(n.pausedUntil)}` : "up") : "down");
    cell(tr, String(n.term));
    cell(tr, n.vote === 0 ? "—" : `n${n.vote}`);
    cell(tr, n.lead === 0 ? "—" : `n${n.lead}`);
    cell(tr, String(n.commit));
    cell(tr, String(n.applied));
    cell(tr, String(n.last));
    cell(tr, String(n.snap));
    cell(tr, n.logTail.map((e) => `${e.i}:${e.t}${e.noop === true ? "·" : ""}`).join(" "));
    return tr;
  });
  ui.nodes.replaceChildren(...rows);

  cluster.draw(s, playing ? displayT : s.t);
  timeline.setTime(playing ? displayT : s.t);
  renderPlan(s);
  renderInject(s);
  if (!playing) {
    void loadEvents();
    void loadLink();
  }

  const running = s.state === "running";
  const vs = run.result.violationStep;
  enable(ui.start, s.step > 0);
  enable(ui.back, s.step > 0);
  enable(ui.step, running);
  enable(ui.fwd10, running);
  enable(ui.end, running);
  enable(ui.play, running || playing);
  enable(ui.violation, vs !== undefined && vs !== s.step);
  announce(news);
}

// A disabled button loses focus, which would throw keyboard users back to the
// top of the page; focus moves to the position line instead.
function enable(b: HTMLButtonElement, on: boolean): void {
  if (!on && document.activeElement === b) {
    ui.position.focus();
  }
  b.disabled = !on;
}

function eventLine(e: Event): string {
  const who = e.node !== undefined ? ` n${e.node}${e.peer !== undefined ? `→n${e.peer}` : ""}` : "";
  return `${seconds(e.t)}  ${e.kind}${who} ${e.detail ?? ""}`;
}

// ---------------------------------------------------------------- faults

function nodeList(ids: number[] | undefined): string {
  return (ids ?? []).map((n) => `n${n}`).join(", ");
}

function describeFault(f: Fault): string {
  switch (f.kind) {
    case "crash":
      return `crash n${f.node}`;
    case "pause":
      return `pause n${f.node}`;
    case "partition":
      return `partition {${nodeList(f.side)}} | {${nodeList(f.other)}}`;
    case "oneway":
      return `block n${f.node} → n${f.peer}`;
    case "slow":
      return "slow network";
    default:
      return f.kind;
  }
}

const isFault = (f: Fault) => f.kind !== "none" && f.kind !== "stop";

/** The newest fault in snap.live (effect still on at the cursor) matching. */
function liveFault(s: Snapshot, match: (f: Fault) => boolean): number {
  if (run === null) {
    return -1;
  }
  for (let k = s.live.length - 1; k >= 0; k--) {
    const i = s.live[k]!;
    if (match(run.plan[i]!)) {
      return i;
    }
  }
  return -1;
}

// The list is keyed by plan index; focus on one of its buttons survives the
// rebuild that every step causes.
function renderPlan(s: Snapshot): void {
  if (run === null) {
    return;
  }
  const focused = document.activeElement instanceof HTMLElement && ui.faults.contains(document.activeElement) ? document.activeElement.id : "";
  const live = new Set(s.live);
  const items: HTMLLIElement[] = [];
  run.plan.forEach((f, i) => {
    if (!isFault(f)) {
      return;
    }
    const li = document.createElement("li");
    const end = f.at + (f.dur ?? 0);
    // "Over" includes faults whose effect another fault or the end of the
    // fault period already cancelled (a later partition heals this one).
    const state = f.at > s.t ? "planned" : live.has(i) ? "in effect" : "over";
    li.className = state.replace(" ", "-");
    const text = document.createElement("span");
    text.textContent = `${seconds(f.at)}–${seconds(Math.min(end, run!.duration))}  ${describeFault(f)}  (${state})`;
    li.append(text);
    if (state === "in effect") {
      li.append(planButton(`plan-end-${i}`, "End now", `End ${describeFault(f)} now`, { op: "fault", action: "end", index: i }));
    }
    li.append(planButton(`plan-rm-${i}`, "Remove", `Remove ${describeFault(f)} at ${seconds(f.at)}`, { op: "fault", action: "remove", index: i }));
    items.push(li);
  });
  if (items.length === 0) {
    const li = document.createElement("li");
    li.textContent = "No faults. Add one with the buttons under the timeline.";
    items.push(li);
  }
  ui.faults.replaceChildren(...items);
  if (focused !== "") {
    (document.getElementById(focused) ?? ui.faults).focus();
  }
}

function planButton(id: string, label: string, name: string, req: Request): HTMLButtonElement {
  const b = document.createElement("button");
  b.type = "button";
  b.id = id;
  b.textContent = label;
  b.setAttribute("aria-label", name);
  b.addEventListener("click", () => void editFaults(req));
  return b;
}

// Node pickers follow the run's size; their choices survive a re-render.
function fillNodes(n: number): void {
  if (ui.fNode.options.length === n) {
    return;
  }
  for (const sel of [ui.fNode, ui.fFrom, ui.fTo]) {
    sel.replaceChildren(...Array.from({ length: n }, (_, i) => new Option(`n${i + 1}`, String(i + 1))));
  }
  ui.fTo.value = String(Math.min(2, n));
  ui.fSide.replaceChildren(
    ...Array.from({ length: n }, (_, i) => {
      const l = document.createElement("label");
      l.className = "check";
      const c = document.createElement("input");
      c.type = "checkbox";
      c.value = String(i + 1);
      c.checked = i === 0;
      l.append(c, ` n${i + 1}`);
      return l;
    }),
  );
}

// Each button adds a fault, or ends the live one of its kind. What is live
// comes from the engine (snapshot.live), which knows what each fault still
// does: a later partition heals an earlier one, the end of the fault period
// heals everything. Buttons are not disabled while an edit runs (that would
// throw keyboard focus away); clicks are ignored instead.
function renderInject(s: Snapshot): void {
  if (run === null) {
    return;
  }
  fillNodes(s.nodes.length);
  fillBreakNodes(s.nodes.length);
  const node = Number(ui.fNode.value);
  const from = Number(ui.fFrom.value);
  const to = Number(ui.fTo.value);
  const ended = s.state !== "running";
  const late = s.t >= run.duration;
  const n = s.nodes.find((x) => x.id === node);
  const set = (b: HTMLButtonElement, idx: number, add: string, end: string, canAdd: boolean) => {
    b.textContent = idx >= 0 ? end : add;
    b.dataset["end"] = String(idx);
    enable(b, idx >= 0 || (canAdd && !ended && !late));
  };
  set(ui.fCrash, liveFault(s, (f) => f.kind === "crash" && f.node === node), `Crash n${node}`, `Restart n${node}`, n?.up === true);
  set(ui.fPause, liveFault(s, (f) => f.kind === "pause" && f.node === node), `Pause n${node}`, `Resume n${node}`, n?.up === true);
  set(ui.fBlock, liveFault(s, (f) => f.kind === "oneway" && f.node === from && f.peer === to), "Block", "Unblock", from !== to);
  set(ui.fPartition, liveFault(s, (f) => f.kind === "partition"), "Partition", "Heal", true);
  set(ui.fSlow, liveFault(s, (f) => f.kind === "slow"), "Slow network", "Normal network", !s.links.slow);
  ui.injectNote.textContent = ended
    ? "The run has ended. Go back to add a fault."
    : late
      ? `Faults stop at t = ${seconds(run.duration)}: everything was healed, and the rest of the run is the quiet settle period the Progress check needs.`
      : "Faults start just after the cursor. Click a node in the drawing to pick it.";
}

function faultFrom(b: HTMLButtonElement): Request {
  const idx = Number(b.dataset["end"] ?? "-1");
  if (idx >= 0) {
    return { op: "fault", action: "end", index: idx };
  }
  const node = Number(ui.fNode.value);
  let fault: Fault;
  if (b === ui.fCrash) {
    fault = { at: 0, kind: "crash", node };
  } else if (b === ui.fPause) {
    fault = { at: 0, kind: "pause", node };
  } else if (b === ui.fBlock) {
    fault = { at: 0, kind: "oneway", node: Number(ui.fFrom.value), peer: Number(ui.fTo.value) };
  } else if (b === ui.fPartition) {
    const picks = [...ui.fSide.querySelectorAll("input")];
    const side = picks.filter((c) => c.checked).map((c) => Number(c.value));
    const other = picks.filter((c) => !c.checked).map((c) => Number(c.value));
    fault = { at: 0, kind: "partition", side, other };
  } else {
    fault = { at: 0, kind: "slow" };
  }
  return { op: "fault", action: "add", fault };
}

// One edit: the engine reopens the run with the new schedule and comes back
// to the cursor. A new fault starts, and an ended one stops, 1 ns after the
// cursor, so the page runs to that moment to show the change. Every open
// bumps runGen; an edit that sees it change stops touching the page.
let runGen = 0;
let editing = false;
let edits = 0; // counts edits, so a check answer for an older schedule is dropped

async function editFaults(req: Request): Promise<void> {
  if (opening || editing || checking || run === null || snap === null) {
    return;
  }
  stop();
  editing = true;
  edits++;
  clearVerdict();
  clearDiff();
  // Not reloaded yet: a history request sent now would reach the engine
  // before the edit and describe the old run. It loads once the edit answers.
  clearHistory(false);
  const gen = runGen;
  try {
    const r = await engine.call(req);
    if (r === null || gen !== runGen) {
      return;
    }
    if (r.error !== undefined || r.run === undefined || r.snapshot === undefined) {
      setStatus(r.error ?? "The fault edit returned no run.", true);
      return;
    }
    run = r.run;
    if (r.link !== undefined) {
      // The URL follows the edit at once, so a reload or a reopen after a
      // watchdog reset gets the edited run.
      params = { ...params, link: r.link.fragment.replace(/&step=\d+$/, "") };
      writeFragment(params);
    }
    renderOutcome(r.run);
    timeline.setRun(r.run);
    render(r.snapshot);
    if (req.action === "add" || req.action === "end") {
      const u = await engine.call({ op: "until", t: r.snapshot.t + 1 });
      if (gen !== runGen) {
        return;
      }
      if (u?.snapshot !== undefined) {
        render(u.snapshot);
      }
    }
    setStatus(
      r.historyFrom !== undefined
        ? `History changed from t = ${seconds(r.historyFrom)}: the run was replayed to the same time, so the step number may differ.`
        : "Fault schedule changed; everything before the cursor is as it was.",
    );
  } catch (e) {
    if (!(e instanceof EngineReset)) {
      setStatus(String(e instanceof Error ? e.message : e), true);
    }
  } finally {
    editing = false;
    void loadHistory(); // the edited run's (or, if the edit failed, the same run's)
  }
}

for (const b of [ui.fCrash, ui.fPause, ui.fBlock, ui.fPartition, ui.fSlow]) {
  b.addEventListener("click", () => void editFaults(faultFrom(b)));
}
for (const sel of [ui.fNode, ui.fFrom, ui.fTo]) {
  sel.addEventListener("change", () => {
    if (snap !== null) {
      renderInject(snap);
    }
  });
}

// ---------------------------------------------------------------- challenge

const challenges = new Map<string, Challenge>();
let current: Challenge | null = null;

async function loadChallenge(name: string): Promise<Challenge> {
  const have = challenges.get(name);
  if (have !== undefined) {
    return have;
  }
  const c = await fetchJSON<Challenge>(`challenges/${name}.json`);
  challenges.set(name, c);
  return c;
}

function showChallenge(c: Challenge | null): void {
  current = c;
  ui.challenge.hidden = c === null;
  if (c === null) {
    return;
  }
  ui.cTitle.textContent = `Challenge: ${c.name}`;
  ui.cRule.textContent = `The rule switched off: ${c.rule}`;
  ui.cDifficulty.textContent = c.difficulty;
  const p = progressOf(loadProgress(), c.name);
  clearVerdict();
  ui.cVerdict.textContent = p.solved !== undefined ? `You solved this one before (${p.property ?? "a safety property"} broke).` : "";
  showHints(p.hints ?? 0);
}

// Hints in stages: the fault kinds the reference uses, then its size and
// what it breaks, then the reference schedule itself.
function showHints(n: number): void {
  if (current === null) {
    return;
  }
  const c = current;
  const faults = c.reference.filter((f) => f.kind !== "stop");
  const stages = [
    `The reference solution uses these fault kinds: ${c.kinds.join(", ")}.`,
    `It needs ${faults.length} fault${faults.length === 1 ? "" : "s"}, and the mutated cluster then breaks ${c.referenceProperty}.`,
    `The reference schedule: ${faults.map((f) => `${seconds(f.at)} ${describeFault(f)}${f.dur !== undefined ? ` for ${seconds(f.dur)}` : ""}`).join("; ")}. (From ${c.source}.)`,
  ];
  ui.cHints.replaceChildren(
    ...stages.slice(0, n).map((t) => {
      const li = document.createElement("li");
      li.textContent = t;
      return li;
    }),
  );
  ui.cHint.textContent = n >= stages.length ? "No more hints" : n === 0 ? "Show a hint" : "Show another hint";
  // aria-disabled, not disabled: the button keeps keyboard focus.
  ui.cHint.setAttribute("aria-disabled", String(n >= stages.length));
}

function clearVerdict(): void {
  ui.cVerdict.textContent = "";
  ui.cVerdict.classList.remove("passes");
}

ui.cHint.addEventListener("click", () => {
  if (current === null) {
    return;
  }
  if (ui.cHint.getAttribute("aria-disabled") === "true") {
    return;
  }
  const n = Math.min(3, (progressOf(loadProgress(), current.name).hints ?? 0) + 1);
  saveProgress(current.name, { hints: n });
  showHints(n);
});

// Check: one more run (correct code) on the engine. Edits and opens wait for
// it, and an answer for an older schedule or another run is dropped.
let checking = false;

ui.cCheck.addEventListener("click", async () => {
  if (current === null || opening || editing || checking) {
    return;
  }
  stop();
  checking = true;
  ui.cCheck.setAttribute("aria-disabled", "true");
  const c = current;
  const gen = runGen;
  const edit = edits;
  clearVerdict();
  ui.cVerdict.textContent = "Checking: running the same schedule with correct code…";
  try {
    const r = await engine.call({ op: "check", repro: c.start });
    if (gen !== runGen || edit !== edits || current !== c) {
      return;
    }
    const v = r?.verdict;
    if (v === undefined) {
      ui.cVerdict.textContent = r?.error ?? "";
      return;
    }
    ui.cVerdict.textContent = v.why;
    ui.cVerdict.classList.toggle("passes", v.solved);
    if (v.solved) {
      saveProgress(c.name, { solved: new Date().toISOString().slice(0, 10), property: v.mutated.property });
    }
  } catch (e) {
    if (!(e instanceof EngineReset)) {
      ui.cVerdict.textContent = String(e);
    } // a reset: onReset already wrote the message
  } finally {
    checking = false;
    ui.cCheck.setAttribute("aria-disabled", "false");
  }
});

// ---------------------------------------------------------------- debug

// Go to a step or a time.
ui.gForm.addEventListener("submit", (e) => {
  e.preventDefault();
  if (run === null) {
    return;
  }
  const v = ui.gValue.value.trim();
  if (ui.gUnit.value === "step") {
    if (!/^\d{1,9}$/.test(v) || Number(v) > run.result.steps) {
      setStatus(`A step is a whole number from 0 to ${run.result.steps}.`, true);
      return;
    }
    jump(Number(v));
    return;
  }
  const sec = Number(v);
  if (!/^\d+(\.\d+)?$/.test(v) || sec * 1e9 > run.end) {
    setStatus(`A time is a number of seconds from 0 to ${seconds(run.end)}.`, true);
    return;
  }
  stop();
  if (!opening && !editing) {
    void apply(engine.call({ op: "gotoTime", t: Math.round(sec * 1e9) }));
  }
});

// Breakpoints live on the page and are sent whole after each change and each
// open (a restarted engine has none).
let breaks: string[] = [];

function fillBreakNodes(n: number): void {
  if (ui.bpNode.options.length === n) {
    return;
  }
  ui.bpNode.replaceChildren(
    ...Array.from({ length: n }, (_, i) => {
      const o = document.createElement("option");
      o.value = o.textContent = String(i + 1);
      return o;
    }),
  );
}

function showBreakFields(): void {
  const need = fieldsFor(ui.bpKind.value);
  ui.bpNodeL.hidden = !need.node;
  ui.bpOpL.hidden = !need.op;
  ui.bpValueL.hidden = need.value === "";
  ui.bpValueName.textContent = need.value;
  ui.bpValue.required = need.value !== "";
  if (ui.bpKind.value === "kind") {
    ui.bpValue.setAttribute("list", "bp-kinds");
  } else {
    ui.bpValue.removeAttribute("list");
  }
}
ui.bpKind.addEventListener("change", showBreakFields);
showBreakFields();

let breaksSent = 0; // only the newest answer describes what the engine holds

async function sendBreaks(report: boolean): Promise<void> {
  if (breaks.length === 0 && !report) {
    return;
  }
  const seq = ++breaksSent;
  try {
    const r = await engine.call({ op: "breaks", set: breaks });
    if (seq !== breaksSent || r === null) {
      return;
    }
    if (r.error !== undefined) {
      ui.bpStatus.textContent = r.error;
      return;
    }
    const errs = r.errors ?? [];
    if (errs.length > 0) {
      // Go is the judge of the language: drop what it rejects.
      breaks = r.breaks ?? [];
      renderBreaks();
      ui.bpStatus.textContent = `Not added: ${errs.join("; ")}`;
    } else if (report) {
      ui.bpStatus.textContent = breaks.length === 0 ? "No breakpoints." : `${breaks.length} breakpoint${breaks.length === 1 ? "" : "s"} set.`;
    }
  } catch (e) {
    if (!(e instanceof EngineReset)) {
      ui.bpStatus.textContent = String(e);
    }
  }
}

function renderBreaks(): void {
  ui.bpList.replaceChildren(
    ...breaks.map((b, i) => {
      const li = document.createElement("li");
      const span = document.createElement("span");
      span.textContent = b;
      const del = document.createElement("button");
      del.type = "button";
      del.textContent = "Remove";
      del.setAttribute("aria-label", `Remove breakpoint ${b}`);
      del.addEventListener("click", () => {
        breaks = breaks.filter((_, j) => j !== i);
        renderBreaks();
        void sendBreaks(true);
        (ui.bpList.querySelector("button") ?? ui.bpKind).focus();
      });
      li.append(span, del);
      return li;
    }),
  );
  ui.bpContinue.setAttribute("aria-disabled", String(breaks.length === 0));
}
renderBreaks();

function addBreak(expr: string): void {
  if (breaks.includes(expr)) {
    ui.bpStatus.textContent = `Already set: ${expr}`;
    return;
  }
  if (breaks.length >= 20) {
    ui.bpStatus.textContent = "At most 20 breakpoints.";
    return;
  }
  breaks = [...breaks, expr];
  renderBreaks();
  void sendBreaks(true);
}

ui.bpForm.addEventListener("submit", (e) => {
  e.preventDefault();
  const r = buildExpr({ kind: ui.bpKind.value, node: ui.bpNode.value, op: ui.bpOp.value, value: ui.bpValue.value });
  if ("error" in r) {
    ui.bpStatus.textContent = r.error;
    return;
  }
  addBreak(r.expr);
});
ui.bpTextForm.addEventListener("submit", (e) => {
  e.preventDefault();
  const v = ui.bpExpr.value.trim().replace(/\s+/g, " ");
  if (v === "" || v.length > 200) {
    ui.bpStatus.textContent = "Type an expression of at most 200 characters.";
    return;
  }
  addBreak(v);
  ui.bpExpr.value = "";
});

ui.bpContinue.addEventListener("click", async () => {
  if (run === null || opening || editing || breaks.length === 0) {
    if (breaks.length === 0) {
      ui.bpStatus.textContent = "Add a breakpoint first.";
    }
    return;
  }
  stop();
  const gen = runGen;
  ui.bpStatus.textContent = "Running to the next breakpoint…";
  try {
    const r = await engine.call({ op: "continue" });
    if (r === null || gen !== runGen) {
      return;
    }
    if (r.error !== undefined) {
      ui.bpStatus.textContent = r.error;
      return;
    }
    if (r.snapshot !== undefined) {
      render(r.snapshot);
      ui.bpStatus.textContent =
        r.hit !== undefined && r.hit !== ""
          ? `Stopped at step ${r.snapshot.step} (t = ${seconds(r.snapshot.t)}): ${r.hit}.`
          : `No breakpoint held; the run ended at step ${r.snapshot.step}.`;
    }
  } catch (e) {
    if (!(e instanceof EngineReset)) {
      ui.bpStatus.textContent = String(e);
    }
  }
});

// ---------------------------------------------------------------- history

// The run's client operations (W9). Loaded when the tab opens, once per run;
// an open or a fault edit makes a new shadow run and clears it.
let historyGen = -1; // the runGen and edit the table shows
let historyRows: { op: ClientOp; tr: HTMLTableRowElement }[] = [];
const strip = new OpsStrip($<HTMLDivElement>("h-strip"), (op) => jump(op.callStep));

function clearHistory(reload = true): void {
  historyGen = -1;
  historyRows = [];
  ui.hBody.replaceChildren();
  ui.hVerdict.textContent = "";
  ui.hStatus.textContent = "";
  ui.hFrame.hidden = true;
  ui.hFrame.removeAttribute("srcdoc");
  ui.hViz.setAttribute("aria-disabled", "false");
  if (reload && !ui.hPanel.hidden) {
    void loadHistory();
  }
}

function stepButton(stepNo: number, label: string): HTMLButtonElement {
  const b = document.createElement("button");
  b.type = "button";
  b.className = "step-link";
  b.textContent = String(stepNo);
  b.setAttribute("aria-label", `${label}: go to step ${stepNo}`);
  b.addEventListener("click", () => jump(stepNo));
  return b;
}

async function loadHistory(): Promise<void> {
  const gen = runGen * 1_000_000 + edits;
  if (run === null || editing || ui.hPanel.hidden || historyGen === gen) {
    return;
  }
  historyGen = gen;
  ui.hVerdict.textContent = "Loading the operations…";
  try {
    const r = await engine.call({ op: "history" });
    if (gen !== runGen * 1_000_000 + edits || r === null) {
      return;
    }
    const h = r.history;
    if (h === undefined) {
      ui.hVerdict.textContent = r.error ?? "";
      historyGen = -1;
      return;
    }
    ui.hVerdict.textContent =
      `${h.total.toLocaleString("en")} operations, ${h.unknown} without an answer; linearizability: ${h.linearizability}.` +
      (h.total > h.ops.length ? ` Showing the first ${h.ops.length.toLocaleString("en")}, called by t = ${seconds(h.ops[h.ops.length - 1]?.call ?? 0)}.` : "");
    historyRows = h.ops.map((op) => {
      const tr = document.createElement("tr");
      const cell = (text: string) => {
        const td = document.createElement("td");
        td.textContent = text;
        return td;
      };
      const called = document.createElement("td");
      called.append(stepButton(op.callStep, `${op.op}, called`));
      const answered = document.createElement("td");
      if (op.returnStep !== undefined) {
        answered.append(stepButton(op.returnStep, `${op.op}, answered`));
      } else {
        answered.textContent = "never";
      }
      tr.append(cell(`c${op.client}`), cell(op.op), cell(op.unknown === true ? "unknown" : op.result), called, answered);
      if (op.unknown === true) {
        tr.className = "unknown";
      }
      return { op, tr };
    });
    ui.hBody.replaceChildren(...historyRows.map((x) => x.tr));
    // A capped list covers only the start of the run: the strip then spans
    // just that part, rather than looking idle after it.
    strip.show(h.ops, h.total > h.ops.length ? Math.max(...h.ops.map((o) => o.return)) : run.end);
    if (snap !== null) {
      markHistory(snap);
    }
  } catch (e) {
    historyGen = -1;
    if (!(e instanceof EngineReset)) {
      ui.hVerdict.textContent = String(e);
    }
  }
}

function markHistory(s: Snapshot): void {
  strip.at(s.t, s.step);
  for (const x of historyRows) {
    x.tr.classList.toggle("now", inFlight(x.op, s.step));
  }
}

ui.hViz.addEventListener("click", async () => {
  if (run === null || opening || editing || ui.hViz.getAttribute("aria-disabled") === "true") {
    return;
  }
  const gen = runGen * 1_000_000 + edits;
  ui.hViz.setAttribute("aria-disabled", "true");
  ui.hStatus.textContent = "Checking the history again with Porcupine to draw it…";
  try {
    const r = await engine.call({ op: "viz" });
    if (r === null || gen !== runGen * 1_000_000 + edits) {
      return;
    }
    if (r.viz === undefined) {
      ui.hStatus.textContent = r.error ?? "";
      return;
    }
    // A sandbox with scripts but no same-origin access: the page's own
    // script draws it and cannot reach this page or its storage.
    ui.hFrame.srcdoc = r.viz;
    ui.hFrame.hidden = false;
    ui.hStatus.textContent = `Porcupine's view, ${Math.round(r.viz.length / 1024)} KB. Scroll inside it; hover an operation for details.`;
  } catch (e) {
    if (!(e instanceof EngineReset)) {
      ui.hStatus.textContent = String(e);
    }
  } finally {
    if (gen === runGen * 1_000_000 + edits) {
      ui.hViz.setAttribute("aria-disabled", "false");
    }
  }
});

// ---------------------------------------------------------------- compare

let diffStep = -1;
let diffing = false;

// aria-disabled, not disabled: a button that disables itself while it has
// focus would drop keyboard focus to the page.
function setDiffButton(): void {
  const off = diffing || run === null || run.mutations === "none";
  ui.dRun.setAttribute("aria-disabled", String(off));
}

function clearDiff(): void {
  ui.dResult.hidden = true;
  ui.dStatus.textContent = "";
  diffStep = -1;
  const none = run === null || run.mutations === "none";
  setDiffButton();
  if (none && run !== null) {
    ui.dStatus.textContent = "This run uses correct code; open it with a mutation to compare.";
  }
}

function eventItems(es: Event[], mark: boolean): HTMLLIElement[] {
  return es.map((e, i) => {
    const li = document.createElement("li");
    li.textContent = `#${e.step} ${eventLine(e)}`;
    if (mark && i === 0) {
      li.className = "diverges";
    }
    return li;
  });
}

function endLine(r: Result, events: number): string {
  const what = r.property === "" ? `passes every check (linearizability: ${r.linearizability})` : `breaks ${r.property}${r.violationStep !== undefined ? ` at step ${r.violationStep}` : ""}`;
  return `${events.toLocaleString("en")} events in all; the run ${what}.`;
}

ui.dRun.addEventListener("click", async () => {
  if (run === null || opening || editing || diffing || ui.dRun.getAttribute("aria-disabled") === "true") {
    return;
  }
  stop();
  const gen = runGen;
  const edit = edits;
  diffing = true;
  setDiffButton();
  ui.dResult.hidden = true;
  ui.dStatus.textContent = "Running both versions and comparing them event by event…";
  try {
    const r = await engine.call({ op: "diff" });
    if (r === null || gen !== runGen || edit !== edits) {
      return;
    }
    const d = r.diff;
    if (d === undefined) {
      ui.dStatus.textContent = r.error ?? "";
      return;
    }
    if (d.same) {
      ui.dStatus.textContent = `The two runs are identical (${d.mutatedEvents.toLocaleString("en")} events): with these faults the bug never changes what happens.`;
      return;
    }
    if (d.mutated.length === 0) {
      // The bug's run is a prefix of the correct one (not seen in practice:
      // a violation is itself an event).
      const last = d.common[d.common.length - 1]?.step ?? 0;
      diffStep = last;
      ui.dStatus.textContent = `This run ends after ${d.index.toLocaleString("en")} events, all shared with correct code, which goes on.`;
      ui.dGoto.textContent = `Go to step ${last}`;
      ui.dCommon.replaceChildren(...eventItems(d.common, false));
      ui.dMutated.replaceChildren();
      ui.dCorrect.replaceChildren(...eventItems(d.correct, true));
      ui.dMutatedEnd.textContent = endLine(d.mutatedResult, d.mutatedEvents);
      ui.dCorrectEnd.textContent = endLine(d.correctResult, d.correctEvents);
      ui.dResult.hidden = false;
      return;
    }
    diffStep = d.step;
    ui.dStatus.textContent = `The runs share their first ${d.index.toLocaleString("en")} events and first differ at step ${d.step} (t = ${seconds(d.mutated[0]?.t ?? 0)}).`;
    ui.dGoto.textContent = `Go to step ${d.step}`;
    ui.dCommon.replaceChildren(...eventItems(d.common, false));
    ui.dMutated.replaceChildren(...eventItems(d.mutated, true));
    ui.dCorrect.replaceChildren(...eventItems(d.correct, true));
    ui.dMutatedEnd.textContent = endLine(d.mutatedResult, d.mutatedEvents);
    ui.dCorrectEnd.textContent = endLine(d.correctResult, d.correctEvents);
    ui.dResult.hidden = false;
  } catch (e) {
    if (!(e instanceof EngineReset)) {
      ui.dStatus.textContent = String(e);
    }
  } finally {
    diffing = false;
    setDiffButton();
  }
});
ui.dGoto.addEventListener("click", () => {
  if (diffStep >= 0) {
    jump(diffStep);
  }
});

// ---------------------------------------------------------------- repro file

// The file is read here and parsed and checked in Go (bridge Validate).
const MAX_REPRO_BYTES = 1 << 20;
ui.reproFile.addEventListener("change", async () => {
  const f = ui.reproFile.files?.[0];
  ui.reproFile.value = ""; // the same file can be opened again
  if (f === undefined) {
    return;
  }
  if (f.size > MAX_REPRO_BYTES) {
    setStatus(`${f.name} is larger than 1 MB; a repro file is a few kilobytes.`, true);
    return;
  }
  let text: string;
  try {
    text = await f.text();
  } catch (e) {
    setStatus(`Could not read ${f.name}: ${String(e)}`, true);
    return;
  }
  void open({ seed: "1", mutation: "", faults: "seed", link: "", challenge: "", repro: text });
});

// ---------------------------------------------------------------- share

function shareURL(fragment: string): string {
  return `${location.origin}${location.pathname}#${fragment}`;
}

let linkWanted = 0;

// Kept current while the Share tab is open and the run is paused.
async function loadLink(): Promise<void> {
  if (ui.sharePanel.hidden || run === null) {
    return;
  }
  const ticket = ++linkWanted;
  try {
    const r = await engine.call({ op: "link" });
    if (ticket !== linkWanted) {
      return;
    }
    if (r?.link === undefined) {
      ui.sStatus.textContent = r?.error ?? "";
      return;
    }
    const url = shareURL(r.link.fragment);
    ui.sLink.value = url;
    ui.sCli.value = `raftlab-debug -link '${url}'`;
    ui.sStatus.textContent = `${url.length.toLocaleString("en")} characters, at step ${(r.link.step ?? 0).toLocaleString("en")}.`;
  } catch (e) {
    if (!(e instanceof EngineReset)) {
      throw e;
    }
  }
}

ui.sCopy.addEventListener("click", async () => {
  await loadLink();
  try {
    await navigator.clipboard.writeText(ui.sLink.value);
    ui.sStatus.textContent = "Link copied.";
  } catch {
    ui.sLink.select();
    ui.sStatus.textContent = "Copying was blocked; the link is selected, so copy it from the field.";
  }
});

ui.sRepro.addEventListener("click", async () => {
  const r = await engine.call({ op: "repro" }).catch(() => null);
  if (r?.repro === undefined || run === null) {
    ui.sStatus.textContent = r?.error ?? "Could not make the repro file.";
    return;
  }
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([r.repro], { type: "application/json" }));
  a.download = `raftlab-seed-${run.seed}.json`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  ui.sStatus.textContent = `Saved ${a.download}. Open it with: raftlab-debug -repro ${a.download}`;
});

// The Events tab shows the newest events up to the cursor. It is loaded only
// while visible and paused, so it never slows playback down.
let eventsWanted = 0;

async function loadEvents(): Promise<void> {
  if (ui.eventsPanel.hidden || snap === null) {
    return;
  }
  const ticket = ++eventsWanted;
  const skip = ui.showMessages.checked ? ["tick"] : ["send", "deliver", "drop", "tick", "deliver-deferred"];
  let r: Response | null;
  try {
    r = await engine.call({ op: "events", from: -200, skip });
  } catch (e) {
    if (e instanceof EngineReset) {
      return; // the reset handler reports it
    }
    throw e;
  }
  if (ticket !== eventsWanted || r === null || snap === null) {
    return; // a newer request replaced this one
  }
  if (r.error !== undefined || r.events === undefined) {
    const li = document.createElement("li");
    li.textContent = `Could not load events: ${r.error ?? "no events in the answer"}`;
    ui.events.replaceChildren(li);
    return;
  }
  const step = snap.step;
  const items = r.events.events.map((e) => {
    const li = document.createElement("li");
    li.textContent = eventLine(e);
    li.className = `ev-${e.kind}${e.step === step ? " current" : ""}`;
    return li;
  });
  ui.events.replaceChildren(...items);
  ui.events.scrollTop = ui.events.scrollHeight; // the list only, never the page
}

// ---------------------------------------------------------------- engine calls

async function apply(p: Promise<Response | null>): Promise<void> {
  try {
    const r = await p;
    if (r === null) {
      return; // a newer goto replaced this one
    }
    if (r.error !== undefined) {
      setStatus(r.error, true);
      stop();
      return;
    }
    if (r.snapshot !== undefined) {
      render(r.snapshot);
    }
  } catch (e) {
    if (!(e instanceof EngineReset)) {
      setStatus(String(e), true);
    }
  }
}

async function open(p: Params, atStep = 0, note = ""): Promise<void> {
  stop();
  runGen++; // an edit still in flight stops touching the page
  opening = true;
  ui.sLink.value = "";
  ui.sCli.value = "";
  ui.sStatus.textContent = "";
  enable(ui.play, false);
  setStatus(note !== "" ? note : p.repro !== undefined ? "Opening the repro file…" : `Opening seed ${p.seed}…`, note !== "");
  try {
    await engine.ready();
    const ch = p.challenge !== "" ? await loadChallenge(p.challenge) : null;
    const req: Request =
      p.repro !== undefined
        ? { op: "open", repro: p.repro }
        : p.link !== ""
        ? { op: "open", link: p.link }
        : ch !== null
          ? { op: "open", repro: ch.start }
          : { op: "open", seed: p.seed, faults: p.faults, ...(p.mutation !== "" ? { mutation: p.mutation } : {}) };
    const r = await engine.must(req);
    if (r.run === undefined || r.snapshot === undefined) {
      throw new Error("open: no run in the response");
    }
    const ms = engine.lastMs;
    if (p.repro !== undefined || !sameParams(p, params)) {
      reopened = false; // a new run gets its own automatic reopen
    }
    params =
      p.link !== "" || ch !== null || p.repro !== undefined
        ? { seed: r.run.seed, mutation: r.run.mutations === "none" ? "" : r.run.mutations, faults: r.run.manual ? "manual" : "seed", link: p.link, challenge: p.challenge }
        : p;
    let linked = true;
    if (p.repro !== undefined) {
      // A repro file is not in the URL: its share link is, so a reload or a
      // reopen after a watchdog reset gets the same run. The run is already
      // open, so a failed link only keeps the file's text for reopening.
      try {
        const l = await engine.must({ op: "link" });
        params = { ...params, link: (l.link?.fragment ?? "").replace(/&step=\d+$/, "") };
      } catch {
        params = { ...params, repro: p.repro };
        linked = false;
      }
    }
    showChallenge(ch);
    ui.seed.value = params.seed;
    ui.mutation.value = knownMutation(params.mutation);
    ui.mode.value = r.run.manual ? "manual" : "seed";
    if (linked) {
      writeFragment(params);
    }
    run = r.run;
    clearDiff();
    clearHistory();
    void sendBreaks(false);
    snap = null;
    renderOutcome(r.run);
    timeline.setRun(r.run);
    render(r.snapshot);
    if (atStep > 0) {
      await apply(engine.call({ op: "goto", step: atStep }));
    }
    if (note === "") {
      setStatus(
        r.run.linkEngine !== undefined
          ? `Opened in ${Math.round(ms)} ms. This link was made by engine ${r.run.linkEngine}, so the run may differ from what its author saw.`
          : `Opened in ${Math.round(ms)} ms (including one full run for the outcome).`,
      );
    }
    ui.controls.hidden = false;
  } catch (e) {
    if (!(e instanceof EngineReset)) {
      const msg = String(e instanceof Error ? e.message : e);
      setStatus(p.repro !== undefined ? `That file is not a repro this engine can open (${msg}); the run on screen is unchanged.` : msg, true);
      ui.seed.value = params.seed; // the form shows the run on screen again
      if (ui.dStatus.textContent?.startsWith("Running") === true) {
        clearDiff(); // an answer for the old run was dropped
      }
      if (ui.bpStatus.textContent?.startsWith("Running") === true) {
        ui.bpStatus.textContent = "";
      }
      ui.mutation.value = params.mutation;
      ui.mode.value = params.faults;
    }
  } finally {
    opening = false;
    if (snap !== null) {
      render(snap);
    }
  }
}

// ---------------------------------------------------------------- playback

// Playback runs in virtual time: each frame advances the display clock by the
// wall time since the last frame times the speed, then runs every event up to
// it. Message delays of 1–15 ms are invisible at 1x, hence the 0.05x default.
let playing = false;
let displayT = 0;
let lastFrame = 0;
let loop = 0; // each play() starts a new loop; older frames see a stale token
let playRun: Run | null = null;

// At most this much wall time per frame, so a tab that was hidden for minutes
// does not run the rest of the run in one go.
const MAX_FRAME_MS = 100;

function frame(token: number, now: number): void {
  if (!playing || token !== loop || run === null || run !== playRun || snap === null) {
    return;
  }
  const speed = Number(ui.speed.value);
  displayT = Math.min(run.end, displayT + Math.min(now - lastFrame, MAX_FRAME_MS) * 1e6 * speed);
  lastFrame = now;
  cluster.tick(snap, displayT);
  timeline.setTime(displayT);
  if (snap.state !== "running") {
    stop();
    return;
  }
  if (!engine.busy()) {
    void apply(engine.call({ op: "until", t: Math.round(displayT) }));
  }
  requestAnimationFrame((t) => frame(token, t));
}

function play(): void {
  if (opening || editing || snap === null || snap.state !== "running") {
    return;
  }
  playing = true;
  playRun = run;
  displayT = snap.t;
  lastFrame = performance.now();
  ui.play.textContent = "❚❚ Pause";
  const token = ++loop;
  requestAnimationFrame((t) => frame(token, t));
}

function stop(): void {
  const was = playing;
  playing = false;
  loop++;
  ui.play.textContent = "▶ Play";
  if (was && snap !== null) {
    render(snap); // messages back at the cursor's time; events reload
  }
}

function step(op: "forward" | "back", n: number): void {
  stop();
  if (!opening && !editing) {
    void apply(engine.call({ op, n }));
  }
}

function jump(stepNo: number): void {
  stop();
  if (!opening && !editing) {
    void apply(engine.call({ op: "goto", step: stepNo }));
  }
}

// ---------------------------------------------------------------- wiring

ui.form.addEventListener("submit", (e) => {
  e.preventDefault();
  const seed = ui.seed.value.trim();
  if (!/^\d{1,20}$/.test(seed)) {
    setStatus("A seed is a whole number, for example 151.", true);
    return;
  }
  void open({ seed, mutation: ui.mutation.value, faults: ui.mode.value === "manual" ? "manual" : "seed", link: "", challenge: "" });
});
ui.mutation.addEventListener("change", () => {
  ui.rule.textContent = mutations.find((m) => m.name === ui.mutation.value)?.rule ?? "";
});
ui.start.addEventListener("click", () => jump(0));
ui.back.addEventListener("click", () => step("back", 1));
ui.step.addEventListener("click", () => step("forward", 1));
ui.fwd10.addEventListener("click", () => step("forward", 10));
ui.play.addEventListener("click", () => (playing ? stop() : play()));
ui.violation.addEventListener("click", () => {
  const vs = run?.result.violationStep;
  if (vs !== undefined) {
    jump(vs);
  }
});
ui.end.addEventListener("click", () => {
  stop();
  if (run !== null && !opening && !editing) {
    void apply(engine.call({ op: "until", t: run.end }));
  }
});
// Dragging sends many gotos; the worker skips all but the newest (W4). While
// the pointer is down, answers to older gotos do not move the thumb back.
ui.scrub.addEventListener("pointerdown", () => (dragging = true));
window.addEventListener("pointerup", () => {
  dragging = false;
  if (snap !== null) {
    ui.scrub.value = String(snap.step);
  }
});
ui.scrub.addEventListener("input", () => jump(Number(ui.scrub.value)));

document.addEventListener("keydown", (e) => {
  const t = e.target instanceof Element ? e.target : document.body;
  // Form fields and the scrollable table keep their own keys.
  if (e.ctrlKey || e.metaKey || e.altKey || t.closest("input, select, textarea, .table-wrap, #events") !== null || run === null) {
    return;
  }
  // A held key repeats about 30 times a second; each back re-runs from step 0,
  // so repeats are dropped while the engine is still busy.
  if (e.repeat && engine.busy()) {
    e.preventDefault();
    return;
  }
  if (e.key === " " && t.closest("button") === null) {
    e.preventDefault();
    playing ? stop() : play();
  } else if (e.key === "ArrowRight") {
    e.preventDefault();
    step("forward", e.shiftKey ? 10 : 1);
  } else if (e.key === "ArrowLeft") {
    e.preventDefault();
    step("back", e.shiftKey ? 10 : 1);
  } else if (e.key === "Home") {
    e.preventDefault();
    jump(0);
  } else if (e.key === "v") {
    ui.violation.click();
  }
});

window.addEventListener("hashchange", () => {
  const f = new URLSearchParams(location.hash.slice(1));
  if (!f.has("seed") && !f.has("r1") && !f.has("challenge")) {
    writeFragment(params); // not a run (the skip link's #main): keep the run's URL
    return;
  }
  const p = readFragment(); // unknown mutation names fall back to correct code
  if (!sameParams(p, params)) {
    void open(p, readStep());
  } else if (readStep() > 0 && !opening) {
    jump(readStep()); // the same run, another step
  }
});

async function main(): Promise<void> {
  ui.seed.value = params.seed;
  await engine.ready();
  const v = (await engine.must({ op: "version" })).version;
  mutations = v?.mutations ?? [];
  for (const m of mutations) {
    ui.mutation.add(new Option(m.name, m.name));
  }
  ui.mutation.value = knownMutation(params.mutation);
  ui.mutation.dispatchEvent(new Event("change"));
  ui.mode.value = params.faults;
  await open({ ...params, mutation: ui.mutation.value }, fragmentStep);
  fragmentStep = 0;
}

main().catch((e: unknown) => setStatus(String(e), true));
