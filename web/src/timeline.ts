// The timeline, drawn as a scope trace: virtual time runs left to right over
// a graticule, the trace is the shadow run's network activity (deliveries per
// 1/200 of the run), and markers show leader elections, faults and the
// violation before the cursor reaches them. Clicking or dragging seeks to
// that virtual time; the position slider below is the keyboard equivalent.

import type { Marker, Run } from "./api.js";

const NS = "http://www.w3.org/2000/svg";
const W = 1000;
const H = 120;
const TOP = 14; // room for marker heads
const BASE = H - 10;

function el<K extends keyof SVGElementTagNameMap>(name: K, attrs: Record<string, string | number> = {}): SVGElementTagNameMap[K] {
  const e = document.createElementNS(NS, name);
  for (const [k, v] of Object.entries(attrs)) {
    e.setAttribute(k, String(v));
  }
  return e;
}

export class Timeline {
  private readonly svg: SVGSVGElement;
  private readonly cursor: SVGLineElement;
  private run: Run | null = null;
  private dragging = false;

  constructor(
    host: HTMLElement,
    private readonly seek: (t: number) => void,
  ) {
    this.svg = el("svg", { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: "none", class: "timeline", "aria-hidden": "true" });
    this.cursor = el("line", { y1: 0, y2: H, class: "cursor" });
    host.replaceChildren(this.svg);
    this.svg.addEventListener("pointerdown", (e) => {
      if (this.run === null || e.button !== 0) {
        return;
      }
      this.dragging = true;
      this.svg.setPointerCapture(e.pointerId);
      this.seekTo(e);
    });
    this.svg.addEventListener("pointermove", (e) => {
      if (this.dragging) {
        this.seekTo(e);
      }
    });
    const end = () => {
      this.dragging = false;
    };
    this.svg.addEventListener("pointerup", end);
    this.svg.addEventListener("pointercancel", end);
    this.svg.addEventListener("lostpointercapture", end);
  }

  private x(t: number): number {
    return this.run === null || this.run.end <= 0 ? 0 : (t / this.run.end) * W;
  }

  private seekTo(e: PointerEvent): void {
    if (this.run === null) {
      return;
    }
    const box = this.svg.getBoundingClientRect();
    const f = Math.min(1, Math.max(0, (e.clientX - box.left) / box.width));
    const t = Math.round(f * this.run.end);
    this.place(t); // follow the pointer, not the answers to older seeks
    this.seek(t);
  }

  /** Draws everything that depends only on the run. */
  setRun(run: Run): void {
    this.run = run;
    const parts: SVGElement[] = [];
    // Graticule: ten divisions across, four down, as on a scope.
    for (let i = 1; i < 10; i++) {
      parts.push(el("line", { x1: (i * W) / 10, y1: 0, x2: (i * W) / 10, y2: H, class: "grat" }));
    }
    for (let i = 1; i < 4; i++) {
      parts.push(el("line", { x1: 0, y1: (i * H) / 4, x2: W, y2: (i * H) / 4, class: "grat" }));
    }
    // After `duration` no new faults start: the settle period.
    const settle = this.x(run.duration);
    parts.push(el("rect", { x: settle, y: 0, width: W - settle, height: H, class: "settle" }));
    // The trace: activity as a stepped line, scaled to the busiest bucket.
    const peak = Math.max(1, ...run.activity);
    const n = run.activity.length;
    let d = "";
    run.activity.forEach((c, i) => {
      const y = BASE - (c / peak) * (BASE - TOP - 6);
      const x0 = (i * W) / n;
      const x1 = ((i + 1) * W) / n;
      d += `${i === 0 ? "M" : "L"}${x0.toFixed(1)},${y.toFixed(1)}L${x1.toFixed(1)},${y.toFixed(1)}`;
    });
    parts.push(el("path", { d, class: "trace" }));
    for (const m of run.markers) {
      parts.push(...this.marker(m));
    }
    parts.push(this.cursor);
    this.svg.replaceChildren(...parts);
  }

  private marker(m: Marker): SVGElement[] {
    const x = this.x(m.t);
    switch (m.kind) {
      case "violation":
        return [el("line", { x1: x, y1: 0, x2: x, y2: H, class: "mk-violation" })];
      case "fault":
        return [el("line", { x1: x, y1: TOP - 10, x2: x, y2: TOP + 6, class: "mk-fault" })];
      case "leader":
        // A short tick at the foot: circles would stretch with the width.
        return [el("line", { x1: x, y1: H - 8, x2: x, y2: H, class: "mk-leader" })];
      default:
        return [];
    }
  }

  /** Moves the cursor to virtual time t, unless the user is dragging it. */
  setTime(t: number): void {
    if (!this.dragging) {
      this.place(t);
    }
  }

  private place(t: number): void {
    const x = this.x(t).toFixed(1);
    this.cursor.setAttribute("x1", x);
    this.cursor.setAttribute("x2", x);
  }
}
