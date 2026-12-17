// Learn pages (design W11): each scenario widget is filled by the generator
// with its title, caption and a link to Play. "Show it here" loads the
// engine, opens the scenario's run at its step and draws the cluster, with
// steps around it and whether the scenario's condition holds at each.
//
// The page has one engine, so one widget is live at a time; showing another
// one closes the first.

import type { Request, Snapshot } from "./api.js";
import { ClusterView } from "./cluster.js";
import { Engine, EngineReset } from "./engine.js";

let engine: Engine | null = null;
let active: Widget | null = null;
let failed: (e: Error) => void = () => {};
// Rejects if the engine cannot start, so nothing waits on it forever.
const fatal = new Promise<never>((_, reject) => {
  failed = reject;
});
fatal.catch(() => {});

function getEngine(): Engine {
  engine ??= new Engine(new URL("./worker.js", import.meta.url), {
    onFatal: (msg) => failed(new Error(`The engine could not start: ${msg}`)),
    onReset: (reason) => active?.close(`${reason}. Press "Show it here" to try again.`),
  });
  return engine;
}

function button(label: string, onClick: () => void): HTMLButtonElement {
  const b = document.createElement("button");
  b.type = "button";
  b.textContent = label;
  b.addEventListener("click", onClick);
  return b;
}

class Widget {
  private readonly view: HTMLDivElement;
  private readonly show: HTMLButtonElement;
  private readonly open: Request;
  private readonly step: number;
  private readonly assert: string;
  private cluster: ClusterView | null = null;
  private readonly live = document.createElement("div");
  private readonly position = document.createElement("p");
  private readonly holds = document.createElement("p");
  private readonly nodes = document.createElement("ul");
  private readonly status = document.createElement("p");
  private gen = 0; // bumped by every start and close: older answers are dropped
  private seq = 0; // bumped by every move: only the latest one renders

  constructor(root: HTMLElement) {
    this.view = root.querySelector<HTMLDivElement>(".sc-view")!;
    this.show = root.querySelector<HTMLButtonElement>(".sc-show")!;
    this.open = { ...(JSON.parse(root.dataset["open"] ?? "{}") as Request), op: "open" };
    this.step = Number(root.dataset["step"]);
    this.assert = root.dataset["assert"] ?? "";
    this.status.className = "note";
    this.status.setAttribute("role", "status");
    root.querySelector(".sc-bar")!.append(this.status);
    this.show.addEventListener("click", () => void this.start());
  }

  private say(text: string): void {
    this.status.textContent = text;
  }

  close(reason = ""): void {
    this.gen++;
    this.view.hidden = true;
    this.show.hidden = false;
    this.say(reason);
    if (active === this) {
      active = null;
    }
  }

  private async start(): Promise<void> {
    if (active !== this) {
      active?.close();
    }
    active = this;
    const gen = ++this.gen;
    this.show.hidden = true;
    this.say("Loading the engine…");
    try {
      const e = getEngine();
      await Promise.race([e.ready(), fatal]);
      if (gen !== this.gen) {
        return;
      }
      this.say("Opening the run…");
      const r = await e.call(this.open);
      if (gen !== this.gen || r === null) {
        return;
      }
      if (r.error !== undefined) {
        throw new Error(r.error);
      }
      this.build();
      if (await this.go({ op: "goto", step: this.step })) {
        this.position.focus();
      }
    } catch (err) {
      if (gen === this.gen && !(err instanceof EngineReset)) {
        this.close(err instanceof Error ? err.message : String(err));
      }
    }
  }

  private build(): void {
    if (this.cluster === null) {
      const host = document.createElement("div");
      host.className = "sc-cluster";
      this.cluster = new ClusterView(host);
      const bar = document.createElement("p");
      bar.className = "sc-controls";
      bar.append(
        button("◀ Back", () => void this.go({ op: "back", n: 1 })),
        button("Step ▶", () => void this.go({ op: "forward", n: 1 })),
        button("Back to the scenario's step", () => void this.go({ op: "goto", step: this.step })),
      );
      this.position.className = "sc-position";
      this.position.tabIndex = -1;
      this.holds.className = "sc-holds";
      this.nodes.className = "sc-nodes";
      this.live.setAttribute("aria-live", "polite");
      this.live.append(this.position, this.holds);
      const side = document.createElement("div");
      side.className = "sc-side";
      side.append(bar, this.live, this.nodes);
      this.view.replaceChildren(host, side);
    }
    this.view.hidden = false;
  }

  /** Moves and renders; false if the answer was dropped or failed. */
  private async go(req: Request): Promise<boolean> {
    if (active !== this || engine === null) {
      return false;
    }
    const gen = this.gen;
    const seq = ++this.seq;
    try {
      const r = await engine.call({ ...req, expr: this.assert });
      if (r === null || gen !== this.gen || seq !== this.seq) {
        return false; // a newer move or a close replaced this one
      }
      if (r.error !== undefined || r.snapshot === undefined) {
        throw new Error(r.error ?? "no snapshot");
      }
      this.render(r.snapshot, r.holds === true);
      return true;
    } catch (err) {
      if (gen === this.gen && !(err instanceof EngineReset)) {
        this.say(err instanceof Error ? err.message : String(err));
      }
      return false;
    }
  }

  private render(s: Snapshot, holds: boolean): void {
    this.say("");
    this.cluster?.draw(s, s.t);
    this.position.textContent = `Step ${s.step.toLocaleString("en")}, t = ${(s.t / 1e9).toFixed(3)} s${s.step === this.step ? " (the scenario's step)" : ""}`;
    this.holds.textContent = `${this.assert}: ${holds ? "holds here" : "does not hold here"}`;
    this.holds.classList.toggle("yes", holds);
    this.nodes.replaceChildren(
      ...s.nodes.map((n) => {
        const li = document.createElement("li");
        li.textContent = n.up ? `n${n.id}: ${n.role}, term ${n.term}, commit ${n.commit}` : `n${n.id}: down`;
        return li;
      }),
    );
  }
}

for (const el of document.querySelectorAll<HTMLElement>("figure.scenario")) {
  new Widget(el);
}
