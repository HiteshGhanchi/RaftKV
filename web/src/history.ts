// The client-operations strip (W9): one lane per client, each operation a bar
// from its call to its answer, over the run's virtual time. Clicking a bar
// goes to the step where the operation was called. It is a picture of the
// table under it, which is the keyboard and screen-reader way in.

import type { ClientOp } from "./api.js";

const NS = "http://www.w3.org/2000/svg";
const W = 1000;
const LANE = 14;

function el<K extends keyof SVGElementTagNameMap>(name: K, attrs: Record<string, string | number> = {}): SVGElementTagNameMap[K] {
  const e = document.createElementNS(NS, name);
  for (const [k, v] of Object.entries(attrs)) {
    e.setAttribute(k, String(v));
  }
  return e;
}

export class OpsStrip {
  private readonly svg: SVGSVGElement;
  private readonly cursor: SVGLineElement;
  private end = 1;
  private bars: { op: ClientOp; rect: SVGRectElement }[] = [];

  constructor(
    host: HTMLElement,
    private readonly go: (op: ClientOp) => void,
  ) {
    this.svg = el("svg", { class: "ops-strip", "aria-hidden": "true", preserveAspectRatio: "none" });
    this.cursor = el("line", { class: "cursor", y1: 0 });
    host.replaceChildren(this.svg);
  }

  show(ops: ClientOp[], end: number): void {
    this.end = Math.max(1, end);
    const lanes = Math.max(1, ...ops.map((o) => o.client + 1));
    const h = lanes * LANE + 4;
    this.svg.setAttribute("viewBox", `0 0 ${W} ${h}`);
    this.svg.style.height = `${Math.min(14, lanes) * 0.9 + 0.5}rem`;
    this.cursor.setAttribute("y2", String(h));
    const x = (t: number) => (Math.min(t, this.end) / this.end) * W;
    this.bars = ops.map((op) => {
      const x0 = x(op.call);
      const rect = el("rect", {
        x: x0,
        y: op.client * LANE + 3,
        width: Math.max(2, x(op.return) - x0),
        height: LANE - 4,
        class: op.unknown === true ? "op unknown" : op.op.startsWith("get") ? "op read" : "op write",
      });
      const title = el("title");
      title.textContent = `client ${op.client}: ${op.op}${op.unknown === true ? ", no answer" : ` → ${op.result}`}`;
      rect.append(title);
      rect.addEventListener("click", () => this.go(op));
      return { op, rect };
    });
    this.svg.replaceChildren(...this.bars.map((b) => b.rect), this.cursor);
  }

  /** Moves the cursor to time t and marks the operations in flight at step. */
  at(t: number, step: number): void {
    const cx = (Math.min(t, this.end) / this.end) * W;
    this.cursor.setAttribute("x1", String(cx));
    this.cursor.setAttribute("x2", String(cx));
    for (const b of this.bars) {
      b.rect.classList.toggle("now", inFlight(b.op, step));
    }
  }
}

/**
 * In flight at a step: called at or before it, and not yet answered (an
 * operation that never got an answer stays in flight to the end).
 */
export function inFlight(op: ClientOp, step: number): boolean {
  return op.callStep <= step && (op.returnStep === undefined || step < op.returnStep);
}
