// play.html: open a seed, step through it, and watch the nodes table.
// M2 scope (docs/design/P2-browser.md): the Nodes table and transport
// controls. The SVG cluster view and the event timeline come in M3.

import type { Mutation, Node, Response, Run, Snapshot } from "./api.js";
import { Engine, EngineReset } from "./engine.js";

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
  last: $<HTMLUListElement>("last-events"),
  announce: $<HTMLDivElement>("announce"),
};

// ---------------------------------------------------------------- state

interface Params {
  seed: string;
  mutation: string;
}

let mutations: Mutation[] = []; // from the engine's version; read by readFragment
let params: Params = readFragment();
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

// ---------------------------------------------------------------- helpers

function readFragment(): Params {
  const f = new URLSearchParams(location.hash.slice(1));
  const seed = f.get("seed") ?? "1";
  return { seed: /^\d{1,20}$/.test(seed) ? seed : "1", mutation: knownMutation(f.get("mutation") ?? "") };
}

// Before the version arrives every name is kept; main() checks it again.
function knownMutation(name: string): string {
  return mutations.length === 0 || mutations.some((m) => m.name === name) ? name : "";
}

function writeFragment(p: Params): void {
  const f = new URLSearchParams({ seed: p.seed });
  if (p.mutation !== "") {
    f.set("mutation", p.mutation);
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
  let text = `Seed ${r.seed}, ${r.nodes} nodes, ${r.clients} clients, ${what}. `;
  if (res.property === "") {
    text += `The full run passes every check in ${res.steps} steps (linearizability: ${res.linearizability}).`;
  } else if (res.violationStep !== undefined) {
    text += `The full run breaks ${res.property} at step ${res.violationStep} (t = ${seconds(res.violationAt ?? 0)}).`;
  } else {
    text += `The full run fails ${res.property}, which is checked once the run ends.`;
  }
  ui.outcome.textContent = text;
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

  const items = s.last.map((e) => {
    const li = document.createElement("li");
    const who = e.node !== undefined ? ` n${e.node}${e.peer !== undefined ? `→n${e.peer}` : ""}` : "";
    li.textContent = `${seconds(e.t)} ${e.kind}${who} ${e.detail ?? ""}`;
    return li;
  });
  ui.last.replaceChildren(...items);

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
  opening = true;
  enable(ui.play, false);
  setStatus(note !== "" ? note : `Opening seed ${p.seed}…`, note !== "");
  try {
    await engine.ready();
    const req = { op: "open", seed: p.seed, ...(p.mutation !== "" ? { mutation: p.mutation } : {}) };
    const r = await engine.must(req);
    if (r.run === undefined || r.snapshot === undefined) {
      throw new Error("open: no run in the response");
    }
    const ms = engine.lastMs;
    if (p.seed !== params.seed || p.mutation !== params.mutation) {
      reopened = false; // a new run gets its own automatic reopen
    }
    params = p;
    writeFragment(p);
    run = r.run;
    snap = null;
    renderOutcome(r.run);
    render(r.snapshot);
    if (atStep > 0) {
      await apply(engine.call({ op: "goto", step: atStep }));
    }
    if (note === "") {
      setStatus(`Opened in ${Math.round(ms)} ms (including one full run for the outcome).`);
    }
    ui.controls.hidden = false;
  } catch (e) {
    if (!(e instanceof EngineReset)) {
      setStatus(String(e instanceof Error ? e.message : e), true);
      ui.seed.value = params.seed; // the form shows the run on screen again
      ui.mutation.value = params.mutation;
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
  if (opening || snap === null || snap.state !== "running") {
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
  playing = false;
  loop++;
  ui.play.textContent = "▶ Play";
}

function step(op: "forward" | "back", n: number): void {
  stop();
  if (!opening) {
    void apply(engine.call({ op, n }));
  }
}

function jump(stepNo: number): void {
  stop();
  if (!opening) {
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
  void open({ seed, mutation: ui.mutation.value });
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
  if (run !== null) {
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
  if (e.ctrlKey || e.metaKey || e.altKey || t.closest("input, select, textarea, .table-wrap") !== null || run === null) {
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
  const p = readFragment(); // unknown mutation names fall back to correct code
  if (p.seed !== params.seed || p.mutation !== params.mutation) {
    ui.seed.value = p.seed;
    ui.mutation.value = p.mutation;
    void open(p);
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
  await open({ seed: params.seed, mutation: ui.mutation.value });
}

main().catch((e: unknown) => setStatus(String(e), true));
