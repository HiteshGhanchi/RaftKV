import { expect, type Page } from "@playwright/test";

/** Fails the test on any console error or uncaught exception on the page. */
export function watchErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on("console", (m) => {
    if (m.type() === "error") {
      errors.push(m.text());
    }
  });
  page.on("pageerror", (e) => errors.push(String(e)));
  // Uncaught errors in the engine worker do not reach pageerror.
  page.on("worker", (w) => w.on("console", (m) => m.type() === "error" && errors.push(`worker: ${m.text()}`)));
  return errors;
}

/** Waits until the play page has opened a run and drawn its cursor. */
export async function opened(page: Page): Promise<void> {
  await expect(page.locator("#engine-status")).toContainText("Opened in", { timeout: 60_000 });
  await expect(page.locator("#position")).toHaveAttribute("data-step", /\d+/);
}

export async function step(page: Page): Promise<number> {
  return Number(await page.locator("#position").getAttribute("data-step"));
}

/** Waits for the cursor to reach a step. */
export async function atStep(page: Page, n: number): Promise<void> {
  await expect(page.locator("#position")).toHaveAttribute("data-step", String(n), { timeout: 30_000 });
}

/** The cursor's virtual time and everything the Nodes tab shows. */
export async function nodesText(page: Page): Promise<string> {
  const t = await page.locator("#position").getAttribute("data-t");
  return `t=${t}\n${(await page.locator("#nodes-body").innerText()).trim()}`;
}

/** The trace hash of the open run's full result. */
export async function traceHash(page: Page): Promise<string> {
  return (await page.locator("#outcome").getAttribute("data-trace-hash")) ?? "";
}

/**
 * Loads the engine on the page's main thread (not in the worker) and returns
 * after it is ready, so a test can call it directly with
 * page.evaluate(() => raftlabCall(...)).
 */
export async function loadEngineInPage(page: Page): Promise<void> {
  await page.goto("about.html");
  await page.addScriptTag({ url: "wasm_exec.js" });
  await page.evaluate(async () => {
    const w = globalThis as unknown as { Go: new () => { importObject: WebAssembly.Imports; run(i: WebAssembly.Instance): Promise<void> }; raftlabReady?: () => void };
    const ready = new Promise<void>((r) => (w.raftlabReady = r));
    const go = new w.Go();
    const { instance } = await WebAssembly.instantiateStreaming(fetch("raftlab.wasm"), go.importObject);
    void go.run(instance);
    await ready;
  });
}

/** One bridge request on the in-page engine; throws on an error response. */
export async function call(page: Page, req: object): Promise<Record<string, unknown>> {
  return page.evaluate((r) => {
    const res = JSON.parse((globalThis as unknown as { raftlabCall(s: string): string }).raftlabCall(JSON.stringify(r)));
    if (res.error) {
      throw new Error(res.error);
    }
    return res;
  }, req);
}
