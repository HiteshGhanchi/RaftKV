// Browser speed (docs/design/P2-browser.md, W4): seeds per second and goto
// latency, with and without 4x CPU throttling as a rough stand-in for a
// phone. The engine runs on the page's main thread here, where Chromium's
// CPU throttling certainly applies; the site runs the same engine in a worker.
//
// Writes TIMINGS_OUT (default test-results/wasm-browser.json). The committed
// results/wasm-browser.json comes from a run on the development laptop:
//   cd web && TIMINGS_OUT=../results/wasm-browser.json npx playwright test timings
import { mkdirSync, writeFileSync } from "node:fs";
import { cpus, loadavg } from "node:os";
import { dirname } from "node:path";
import { test } from "@playwright/test";
import { call, loadEngineInPage } from "./helpers.js";

const SEEDS = 20;
const GOTOS = 50;
const GOTO_SEED = "151"; // the home page's commit-prev-term run
const GOTO_MUTATION = "commit-prev-term";

// Nearest-rank percentile. With 50 samples p90 is the 45th; a p99 would just
// be the maximum, so it is not reported.
function pct(xs: number[], p: number): number {
  const s = [...xs].sort((a, b) => a - b);
  return s[Math.min(s.length - 1, Math.ceil((p / 100) * s.length) - 1)]!;
}

const round = (x: number, d = 1) => Math.round(x * 10 ** d) / 10 ** d;

test("browser timings", async ({ page, browser }) => {
  // CI runs it too and uploads the file, but its numbers are not committed.
  test.setTimeout(600_000);
  await loadEngineInPage(page);
  const cdp = await page.context().newCDPSession(page);
  const out: Record<string, unknown> = {
    command: "cd web && TIMINGS_OUT=../results/wasm-browser.json npx playwright test timings",
    // The engine build's commit and Go version (from the -X flag at build time).
    ...(({ engine, go }) => ({ engine, go }))((await call(page, { op: "version" }))["version"] as { engine: string; go: string }),
    browser: `chromium ${browser.version()}`,
    cpus: cpus().length,
    seeds: SEEDS,
    gotos: GOTOS,
    goto_run: `seed ${GOTO_SEED}, ${GOTO_MUTATION}`,
  };
  await call(page, { op: "parity", start: "1", count: 3 }); // warm-up, untimed
  for (const rate of [1, 4]) {
    await cdp.send("Emulation.setCPUThrottlingRate", { rate });
    const t0 = Date.now();
    await call(page, { op: "parity", start: "1", count: SEEDS });
    const sec = (Date.now() - t0) / 1000;
    const opened = await call(page, { op: "open", seed: GOTO_SEED, mutation: GOTO_MUTATION });
    const steps = ((opened["run"] as { result: { steps: number } }).result.steps);
    // Gotos to evenly spread steps, in a fixed shuffled order, so both
    // directions are measured (a goto backwards re-runs from step 0).
    // 37 and 50 are coprime, so this visits each of the 50 spread steps once;
    // the first target is not 0, where the cursor already is.
    const targets = Array.from({ length: GOTOS }, (_, i) => Math.round((((i + 1) * 37) % GOTOS) * (steps / GOTOS)));
    const ms: number[] = [];
    for (const step of targets) {
      ms.push(await page.evaluate((s) => {
        const t = performance.now();
        (globalThis as unknown as { raftlabCall(x: string): string }).raftlabCall(JSON.stringify({ op: "goto", step: s }));
        return performance.now() - t;
      }, step));
    }
    const end = await page.evaluate((s) => {
      const call = (r: object) => (globalThis as unknown as { raftlabCall(x: string): string }).raftlabCall(JSON.stringify(r));
      call({ op: "goto", step: 0 });
      const t = performance.now();
      call({ op: "goto", step: s });
      return performance.now() - t;
    }, steps);
    const key = rate === 1 ? "unthrottled" : `cpu_throttle_${rate}x`;
    out[key] = {
      seeds_per_second: round(SEEDS / sec),
      goto_run_steps: steps,
      goto_ms_p50: round(pct(ms, 50)),
      goto_ms_p90: round(pct(ms, 90)),
      goto_ms_max: round(Math.max(...ms)),
      goto_start_to_end_ms: round(end),
    };
  }
  out["load_avg_1m_at_end"] = round(loadavg()[0]!, 2);
  out["note"] =
    "Measured with Playwright's Chromium, engine on the page's main thread, after an untimed warm-up. Gotos run in one fixed order, and a goto backwards re-runs from step 0, so each one's cost depends on the one before. Throttling is Chromium's CPU throttling, a rough proxy for a phone, not a phone measurement. Speeds depend on machine load (see load_avg_1m_at_end).";
  const file = process.env["TIMINGS_OUT"] ?? "test-results/wasm-browser.json";
  mkdirSync(dirname(file), { recursive: true });
  writeFileSync(file, JSON.stringify(out, null, 2) + "\n");
  console.log(JSON.stringify(out, null, 2));
});
