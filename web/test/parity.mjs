// Runs the WebAssembly engine under Node and prints the same parity lines as
// `raftlab-wasm -parity` built natively. CI diffs the two outputs.
//
// usage: node web/test/parity.mjs WASM_EXEC_JS RAFTLAB_WASM START SEEDS [CORPUS_DIR]
import { readFileSync, readdirSync } from "node:fs";
import { join, resolve } from "node:path";
import { createRequire } from "node:module";

const [wasmExec, wasmFile, start = "1", seeds = "50", corpus] = process.argv.slice(2);
if (!wasmExec || !wasmFile) {
  console.error("usage: node parity.mjs WASM_EXEC_JS RAFTLAB_WASM START SEEDS [CORPUS_DIR]");
  process.exit(2);
}

// wasm_exec.js defines globalThis.Go; it expects crypto and performance, which Node provides.
createRequire(import.meta.url)(resolve(wasmExec));

const ready = new Promise((resolve) => { globalThis.raftlabReady = resolve; });
const go = new globalThis.Go();
const { instance } = await WebAssembly.instantiate(readFileSync(wasmFile), go.importObject);
// go.run settles only if main exits, which ours never does once it is ready:
// an early exit (for example a panic during start-up) is an error, not a hang.
await Promise.race([
  ready,
  go.run(instance).then(() => { throw new Error("the wasm engine exited before it was ready"); }),
]);

const call = (req) => {
  const res = JSON.parse(globalThis.raftlabCall(JSON.stringify(req)));
  if (res.error) throw new Error(res.error);
  return res;
};

// Repro files go to Go as text: parsing them here would turn their uint64
// seeds into JavaScript numbers, which are exact only up to 2^53.
const repros = corpus
  ? readdirSync(corpus).filter((f) => f.endsWith(".json")).sort()
      .map((f) => readFileSync(join(corpus, f), "utf8"))
  : [];
const res = call({ op: "parity", start, count: Number(seeds), repros });
for (const line of res.parity) console.log(line);
process.exit(0);
