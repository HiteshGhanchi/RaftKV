// Bug-zoo challenges: the definitions the generator writes to challenges/
// (bridge.Challenge) and the visitor's progress, kept in localStorage only.

import type { Fault } from "./api.js";

export interface ChallengeSummary {
  name: string;
  rule: string;
  difficulty: string;
  caught: number;
  seeds: number;
  kinds: string[];
}

export interface Challenge extends ChallengeSummary {
  start: string; // repro file text, opened as is
  reference: Fault[];
  referenceProperty: string;
  source: string;
}

export interface Progress {
  solved?: string; // ISO date of the first solve
  property?: string; // what broke
  hints?: number; // hints revealed, 0–3
}

const KEY = "raftlab-challenges";

export const validName = (s: string) => /^[a-z][a-z-]{1,40}$/.test(s);

// Storage is the visitor's own but can hold anything (an old format, an
// edit by hand), so every field is checked before use.
export function loadProgress(): Record<string, Progress> {
  const out: Record<string, Progress> = {};
  try {
    const v: unknown = JSON.parse(localStorage.getItem(KEY) ?? "{}");
    if (typeof v !== "object" || v === null) {
      return out;
    }
    for (const [name, raw] of Object.entries(v)) {
      if (!validName(name) || typeof raw !== "object" || raw === null) {
        continue;
      }
      const r = raw as Record<string, unknown>;
      const p: Progress = {};
      if (typeof r["solved"] === "string") {
        p.solved = r["solved"];
      }
      if (typeof r["property"] === "string") {
        p.property = r["property"];
      }
      if (typeof r["hints"] === "number" && Number.isInteger(r["hints"])) {
        p.hints = Math.min(3, Math.max(0, r["hints"]));
      }
      out[name] = p;
    }
  } catch {
    // storage off or a bad value: start fresh, never fail the page
  }
  return out;
}

/** Progress for one challenge; own keys only ("constructor" is not one). */
export function progressOf(all: Record<string, Progress>, name: string): Progress {
  return Object.hasOwn(all, name) ? all[name]! : {};
}

export function saveProgress(name: string, p: Progress): void {
  try {
    const all = loadProgress();
    const old = progressOf(all, name);
    // The date of the first solve stays.
    all[name] = { ...old, ...p, ...(old.solved !== undefined ? { solved: old.solved } : {}) };
    localStorage.setItem(KEY, JSON.stringify(all));
  } catch {
    // Private browsing can refuse storage; progress is then not kept.
  }
}

export async function fetchJSON<T>(path: string): Promise<T> {
  const r = await fetch(path);
  if (!r.ok) {
    throw new Error(`${path}: ${r.status} ${r.statusText}`);
  }
  return (await r.json()) as T;
}
