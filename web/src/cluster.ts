// The cluster view: one circle per node on a ring, a line per pair of nodes,
// and every message in flight as a dot moving from sender to receiver
// (docs/design/P2-browser.md, "Back and goto in the browser").
//
// Messages are placed by virtual time: a dot sent at `sent` and arriving at
// `arrive` sits at (t - sent) / (arrive - sent) of the way along its link,
// where t is the display time of the playback loop. With reduced motion the
// dots stay at the middle of their link.
//
// The Nodes table holds the same state as text and is the primary view for
// screen readers; each node here also carries an aria-label.

import type { Node, Snapshot } from "./api.js";

const NS = "http://www.w3.org/2000/svg";
const SIZE = 400;
const RING = 140;
const R = 36;

function el<K extends keyof SVGElementTagNameMap>(name: K, attrs: Record<string, string | number> = {}): SVGElementTagNameMap[K] {
  const e = document.createElementNS(NS, name);
  for (const [k, v] of Object.entries(attrs)) {
    e.setAttribute(k, String(v));
  }
  return e;
}

interface Point {
  x: number;
  y: number;
}

export class ClusterView {
  private readonly svg: SVGSVGElement;
  private readonly links: SVGGElement;
  private readonly messages: SVGGElement;
  private readonly nodes: SVGGElement;
  private readonly badge: SVGTextElement;
  private pos = new Map<number, Point>();
  private count = 0;
  private reduced: MediaQueryList;

  constructor(
    host: HTMLElement,
    private readonly onPick: (id: number) => void = () => {},
  ) {
    this.svg = el("svg", { viewBox: `0 0 ${SIZE} ${SIZE}`, class: "cluster", role: "group", "aria-label": "Cluster" });
    this.links = el("g", { class: "links" });
    this.messages = el("g", { class: "messages", "aria-hidden": "true" });
    this.nodes = el("g", { class: "nodes" });
    this.badge = el("text", { x: 12, y: SIZE - 14, class: "badge" });
    this.svg.append(this.links, this.messages, this.nodes, this.badge);
    host.replaceChildren(this.svg);
    this.reduced = matchMedia("(prefers-reduced-motion: reduce)");
  }

  private layout(ids: number[]): void {
    if (ids.length === this.count) {
      return;
    }
    this.count = ids.length;
    this.pos.clear();
    ids.forEach((id, i) => {
      const a = -Math.PI / 2 + (2 * Math.PI * i) / ids.length; // n1 at the top, clockwise
      this.pos.set(id, { x: SIZE / 2 + RING * Math.cos(a), y: SIZE / 2 + RING * Math.sin(a) });
    });
  }

  /** Draws the snapshot, with messages placed at display time t. */
  draw(s: Snapshot, t: number): void {
    this.layout(s.nodes.map((n) => n.id));
    this.svg.classList.toggle("violation", s.state === "violation");
    this.drawLinks(s);
    this.drawMessages(s, t);
    this.drawNodes(s);
    const notes: string[] = [];
    if (s.links.slow) {
      notes.push("slow network");
    }
    if (s.links.blocked.length > 0) {
      notes.push(`${s.links.blocked.length} link${s.links.blocked.length === 1 ? "" : "s"} cut`);
    }
    this.badge.textContent = notes.join(", ");
  }

  /** Moves the message dots only; cheap enough for every animation frame. */
  tick(s: Snapshot, t: number): void {
    this.drawMessages(s, t);
  }

  private drawLinks(s: Snapshot): void {
    const cut = new Set(s.links.blocked.map(([a, b]) => `${a}>${b}`));
    const out: SVGElement[] = [];
    const ids = s.nodes.map((n) => n.id);
    for (let i = 0; i < ids.length; i++) {
      for (let j = i + 1; j < ids.length; j++) {
        const a = ids[i]!;
        const b = ids[j]!;
        const p = this.pos.get(a)!;
        const q = this.pos.get(b)!;
        const ab = cut.has(`${a}>${b}`);
        const ba = cut.has(`${b}>${a}`);
        const line = el("line", { x1: p.x, y1: p.y, x2: q.x, y2: q.y, class: ab || ba ? "link cut" : s.links.slow ? "link slow" : "link" });
        out.push(line);
        // A cross near the receiving end marks each blocked direction.
        for (const [from, to, blocked] of [[p, q, ab], [q, p, ba]] as const) {
          if (blocked) {
            const x = from.x + (to.x - from.x) * 0.7;
            const y = from.y + (to.y - from.y) * 0.7;
            const c = el("text", { x, y: y + 5, class: "cut-mark", "text-anchor": "middle" });
            c.textContent = "×";
            out.push(c);
          }
        }
      }
    }
    this.links.replaceChildren(...out);
  }

  private drawMessages(s: Snapshot, t: number): void {
    const dots: SVGElement[] = [];
    const still = this.reduced.matches;
    for (const m of s.inflight) {
      const p = this.pos.get(m.from);
      const q = this.pos.get(m.to);
      if (p === undefined || q === undefined) {
        continue;
      }
      const span = m.arrive - m.sent;
      const f = still ? 0.5 : span <= 0 ? 1 : Math.min(1, Math.max(0, (t - m.sent) / span));
      // Start and end at the rim of each node, and keep the two directions of
      // a link apart, so replies do not sit on top of requests.
      const dx = q.x - p.x;
      const dy = q.y - p.y;
      const len = Math.hypot(dx, dy) || 1;
      const ux = dx / len;
      const uy = dy / len;
      const along = R + (len - 2 * R) * f;
      const x = p.x + ux * along - uy * 5;
      const y = p.y + uy * along + ux * 5;
      dots.push(el("circle", { cx: x.toFixed(1), cy: y.toFixed(1), r: 4, class: `msg ${kindClass(m.desc)}` }));
    }
    this.messages.replaceChildren(...dots);
  }

  private drawNodes(s: Snapshot): void {
    const groups = s.nodes.map((n) => {
      const p = this.pos.get(n.id)!;
      const state = nodeState(n, s.t);
      const g = el("g", { class: `node ${state}`, role: "img", "aria-label": describe(n, s.t) });
      // Pointer shortcut for the node picker; keyboard users use the picker.
      g.addEventListener("click", () => this.onPick(n.id));
      g.append(el("circle", { cx: p.x, cy: p.y, r: R }));
      const title = el("text", { x: p.x, y: p.y - 2, class: "node-id", "text-anchor": "middle" });
      title.textContent = `${roleLetter(n)} n${n.id}`;
      const sub = el("text", { x: p.x, y: p.y + 15, class: "node-sub", "text-anchor": "middle" });
      sub.textContent = n.up ? (state === "paused" ? "paused" : `t${n.term} c${n.commit}`) : "down";
      g.append(title, sub);
      return g;
    });
    this.nodes.replaceChildren(...groups);
  }
}

function nodeState(n: Node, t: number): string {
  if (!n.up) {
    return "down";
  }
  if (n.pausedUntil > t) {
    return "paused";
  }
  return n.role.toLowerCase();
}

function roleLetter(n: Node): string {
  return n.up && n.role !== "" ? n.role[0]! : "–";
}

function describe(n: Node, t: number): string {
  if (!n.up) {
    return `n${n.id}, down`;
  }
  const paused = n.pausedUntil > t ? ", paused" : "";
  return `n${n.id}, ${n.role.toLowerCase()}${paused}, term ${n.term}, commit ${n.commit}`;
}

// Message kinds by the start of their description ("MsgApp t14 i30 ...").
function kindClass(desc: string): string {
  const kind = desc.split(" ", 1)[0] ?? "";
  if (kind.startsWith("MsgVote") || kind.startsWith("MsgPreVote")) {
    return "vote";
  }
  if (kind.startsWith("MsgHeartbeat")) {
    return "heartbeat";
  }
  if (kind.startsWith("MsgSnap")) {
    return "snap";
  }
  return "app";
}
