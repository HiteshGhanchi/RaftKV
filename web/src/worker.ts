// The engine worker: owns one Go WebAssembly instance and runs requests from
// the page one at a time (docs/design/P2-browser.md, "Data flow").
//
// A classic script, not a module: importScripts loads Go's wasm_exec.js.
// Paths are relative to this file (site/js/worker.js).
//
// Go callbacks are synchronous and block this thread while they run, so
// onmessage only queues requests, and the queue is drained one request per
// macrotask. Requests that arrive while Go is busy are queued in the meantime,
// and of consecutive goto or gotoTime requests only the last one runs; the
// others are answered as superseded (W4: dragging the timeline sends many).

declare class Go {
  importObject: WebAssembly.Imports;
  run(instance: WebAssembly.Instance): Promise<void>;
}
declare function importScripts(...urls: string[]): void;
declare function raftlabCall(request: string): string;

type WorkerRequest = import("./api.js").WorkerRequest;
type WorkerReply = import("./api.js").WorkerReply;

const queue: WorkerRequest[] = [];
let ready = false;
let draining = false;

function reply(r: WorkerReply): void {
  postMessage(r);
}

function seek(r: WorkerRequest): boolean {
  return r.req.op === "goto" || r.req.op === "gotoTime";
}

// Yield between requests with a MessageChannel rather than setTimeout(0),
// which browsers clamp to 4 ms once timers nest.
const tick = new MessageChannel();
tick.port1.onmessage = drainOne;

function schedule(): void {
  if (ready && !draining && queue.length > 0) {
    draining = true;
    tick.port2.postMessage(null);
  }
}

function drainOne(): void {
  draining = false;
  let next = queue.shift();
  // Of consecutive seeks only the last one matters: answer the rest at once.
  while (next !== undefined && seek(next) && queue[0] !== undefined && seek(queue[0])) {
    reply({ id: next.id, superseded: true });
    next = queue.shift();
  }
  if (next === undefined) {
    return;
  }
  // The page's watchdog times a request from here, not from when it was
  // queued, so a backlog of quick requests cannot look like a hang.
  reply({ id: next.id, started: true });
  const start = performance.now();
  let res: import("./api.js").Response;
  try {
    res = JSON.parse(raftlabCall(JSON.stringify(next.req)));
  } catch (err) {
    res = { api: 1, error: `the engine failed: ${String(err)}` };
  }
  reply({ id: next.id, res, ms: performance.now() - start });
  schedule();
}

onmessage = (e: MessageEvent<WorkerRequest>) => {
  queue.push(e.data);
  schedule();
};

async function boot(): Promise<void> {
  const start = performance.now();
  importScripts("../wasm_exec.js");
  const go = new Go();
  const started = new Promise<void>((resolve) => {
    (globalThis as unknown as { raftlabReady: () => void }).raftlabReady = resolve;
  });
  const url = new URL("../raftlab.wasm", location.href);
  let instance: WebAssembly.Instance;
  try {
    instance = (await WebAssembly.instantiateStreaming(fetch(url), go.importObject)).instance;
  } catch {
    // Servers that send the wrong MIME type break instantiateStreaming.
    const bytes = await (await fetch(url)).arrayBuffer();
    instance = (await WebAssembly.instantiate(bytes, go.importObject)).instance;
  }
  let running = true;
  const exited = go.run(instance).then(() => {
    running = false;
    if (ready) {
      reply({ id: -1, fatal: "the engine exited" });
    }
  });
  await Promise.race([started, exited]);
  if (!running) {
    throw new Error("the engine exited before it was ready");
  }
  ready = true;
  reply({ id: -1, ready: true, ms: performance.now() - start });
  schedule();
}

boot().catch((err: unknown) => {
  reply({ id: -1, fatal: String(err) });
});
