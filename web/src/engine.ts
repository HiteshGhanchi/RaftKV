// The page's handle on the engine worker: request ids, promises, and the
// watchdog (docs/design/P2-browser.md, "Data flow").
//
// The checker's timeout cannot be relied on inside WebAssembly (measured in
// M1: once more than 10 minutes late), so a request that runs longer than
// WATCHDOG_MS gets the worker terminated and a fresh one started. Pending
// requests then fail with EngineReset, and onReset lets the page reopen its run.

import type { Request, Response, WorkerReply } from "./api.js";

export const WATCHDOG_MS = 15_000; // an arbitrary bound, from the design
export const LOAD_MS = 60_000; // the engine is about 1.1 MB gzipped

export class EngineReset extends Error {
  constructor(
    reason: string,
    readonly op: string, // the request that did not finish
  ) {
    super(reason);
    this.name = "EngineReset";
  }
}

interface Pending {
  op: string;
  resolve: (r: Response | null) => void;
  reject: (e: Error) => void;
  started?: number; // when the worker began running it
}

export interface EngineHooks {
  onReady?: (ms: number) => void;
  /** The engine was restarted because a request of kind op ran too long. */
  onReset?: (reason: string, op: string) => void;
  onFatal?: (message: string) => void;
}

export class Engine {
  private worker!: Worker;
  private nextId = 1;
  private pending = new Map<number, Pending>();
  private timer: number | undefined;
  private loadTimer: number | undefined;
  private readyPromise!: Promise<void>;
  private markReady!: () => void;
  // The last request's time inside the worker, for speed readouts.
  lastMs = 0;

  constructor(
    private readonly workerURL: URL,
    private readonly hooks: EngineHooks = {},
  ) {
    this.spawn();
  }

  /** Resolves once the engine has loaded. */
  ready(): Promise<void> {
    return this.readyPromise;
  }

  /**
   * Sends one request. Resolves with the response (check its error field), or
   * with null if a newer goto replaced this one before it ran.
   */
  call(req: Request): Promise<Response | null> {
    const id = this.nextId++;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { op: req.op, resolve, reject });
      this.worker.postMessage({ id, req });
    });
  }

  /** Like call, but throws on an error response or a superseded request. */
  async must(req: Request): Promise<Response> {
    const r = await this.call(req);
    if (r === null) {
      throw new Error(`${req.op}: replaced by a newer request`);
    }
    if (r.error !== undefined) {
      throw new Error(r.error);
    }
    return r;
  }

  /** True while any request is waiting for an answer. */
  busy(): boolean {
    return this.pending.size > 0;
  }

  private spawn(): void {
    this.readyPromise = new Promise((resolve) => {
      this.markReady = resolve;
    });
    this.worker = new Worker(this.workerURL);
    this.loadTimer = window.setTimeout(
      () => this.hooks.onFatal?.(`the engine did not load within ${LOAD_MS / 1000} s`),
      LOAD_MS,
    );
    this.worker.onmessage = (e: MessageEvent<WorkerReply>) => this.receive(e.data);
    this.worker.onerror = (e: ErrorEvent) => this.hooks.onFatal?.(e.message || "the engine failed to load");
  }

  private receive(m: WorkerReply): void {
    if ("ready" in m) {
      clearTimeout(this.loadTimer);
      this.markReady();
      this.hooks.onReady?.(m.ms);
      return;
    }
    if ("fatal" in m) {
      clearTimeout(this.loadTimer);
      this.hooks.onFatal?.(m.fatal);
      return;
    }
    const p = this.pending.get(m.id);
    if (p === undefined) {
      return; // answered before a reset; nobody is waiting any more
    }
    if ("started" in m) {
      p.started = performance.now();
      this.arm();
      return;
    }
    this.pending.delete(m.id);
    if ("superseded" in m) {
      p.resolve(null);
    } else {
      this.lastMs = m.ms;
      p.resolve(m.res);
    }
    this.arm();
  }

  // The watchdog times the request the worker is running (it runs one at a
  // time), from when it started, so time spent queued does not count.
  private arm(): void {
    if (this.timer !== undefined) {
      clearTimeout(this.timer);
      this.timer = undefined;
    }
    for (const p of this.pending.values()) {
      if (p.started !== undefined) {
        const wait = Math.max(0, p.started + WATCHDOG_MS - performance.now());
        this.timer = window.setTimeout(() => this.reset(p.op), wait);
        return;
      }
    }
  }

  private reset(op: string): void {
    const reason = `the engine spent more than ${WATCHDOG_MS / 1000} s on one ${op} request, so it was restarted`;
    this.timer = undefined;
    this.worker.terminate();
    const waiting = [...this.pending.values()];
    this.pending.clear();
    this.spawn();
    for (const p of waiting) {
      p.reject(new EngineReset(reason, op));
    }
    this.hooks.onReset?.(reason, op);
  }
}
