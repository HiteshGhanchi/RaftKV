// The checks from docs/design/P2-browser.md, test 13 and the `browser` CI job.
import { execFile } from "node:child_process";
import { resolve } from "node:path";
import { promisify } from "node:util";
import { expect, test } from "@playwright/test";
import { atStep, call, loadEngineInPage, nodesText, opened, step, traceHash, watchErrors } from "./helpers.js";

test("every page loads without console errors", async ({ page }) => {
  const errors = watchErrors(page);
  for (const p of ["index.html", "challenges.html", "about.html"]) {
    await page.goto(p);
    await expect(page.locator("main")).toBeVisible();
  }
  await page.goto("challenges.html");
  await expect(page.locator("ol.cards > li")).toHaveCount(8);
  await page.goto("play.html#seed=151&mutation=commit-prev-term");
  await opened(page);
  await expect(page.locator("#outcome")).toContainText("breaks");
  expect(errors).toEqual([]);
});

test("the browser engine gives the native trace hashes on 20 seeds", async ({ page }) => {
  // The repo root, wherever playwright was started from.
  const root = resolve(test.info().config.rootDir, "../..");
  const { stdout: native } = await promisify(execFile)("go", ["run", "./cmd/raftlab-wasm", "-parity", "-seeds", "20"], { cwd: root, timeout: 90_000 });
  await loadEngineInPage(page);
  const res = await call(page, { op: "parity", start: "1", count: 20 });
  expect((res["parity"] as string[]).join("\n") + "\n").toBe(native);
});

test("stepping forward then back returns to the same state", async ({ page }) => {
  await page.goto("play.html#seed=7&step=40");
  await opened(page);
  await atStep(page, 40);
  const before = await nodesText(page);
  for (let i = 0; i < 5; i++) {
    await page.locator("#b-step").click();
    await atStep(page, 41 + i);
  }
  expect(await nodesText(page)).not.toBe(before); // the steps changed something
  await page.locator("#b-back").click();
  await atStep(page, 44);
  for (let i = 0; i < 4; i++) {
    await page.locator("#b-back").click();
    await atStep(page, 43 - i);
  }
  expect(await nodesText(page)).toBe(before);
});

test("a clicked fault survives the share link and a reload", async ({ page }) => {
  const errors = watchErrors(page);
  await page.goto("play.html#seed=3&faults=manual&step=200");
  await opened(page);
  await atStep(page, 200);
  const clean = await traceHash(page);
  expect(clean).toMatch(/^\d+$/);
  await page.locator("#f-node").selectOption("2");
  await page.locator("#f-crash").click();
  // The edit is over once the page says so (it runs on to the fault first).
  await expect(page.locator("#engine-status")).toContainText("Fault schedule changed");
  await expect(page.locator("#faults li")).toHaveCount(1);
  await expect(page).toHaveURL(/#r1=/);
  const edited = await traceHash(page);
  expect(edited).not.toBe(clean);
  const at = await step(page);
  const nodes = await nodesText(page);
  // The Share tab's link carries the cursor's step.
  await page.locator("#t-share").click();
  await expect(page.locator("#s-link")).toHaveValue(new RegExp(`r1=.*&step=${at}$`));
  const url = await page.locator("#s-link").inputValue();
  await page.goto("about:blank");
  await page.goto(url);
  await opened(page);
  await atStep(page, at);
  expect(await traceHash(page)).toBe(edited);
  expect(await nodesText(page)).toBe(nodes);
  expect(errors).toEqual([]);
});

test("a challenge is solved with its reference schedule", async ({ page, context }) => {
  const errors = watchErrors(page);
  const name = "stale-read";
  await page.goto(`play.html#challenge=${name}`);
  await opened(page);
  await expect(page.locator("#challenge-title")).toHaveText(`Challenge: ${name}`);
  // Nothing added yet: the mutated cluster survives.
  await page.locator("#c-check").click();
  await expect(page.locator("#c-verdict")).toContainText("survived");

  // The reference schedule, turned into a share link by a second engine.
  // (Adding these faults with the buttons was checked by hand in M5; seeking
  // to an exact time by dragging is too coarse for a test.)
  const c = await (await page.request.get(`challenges/${name}.json`)).json();
  const repro = JSON.parse(c.start);
  repro.options.Schedule = { faults: c.reference };
  const helper = await context.newPage();
  await loadEngineInPage(helper);
  await call(helper, { op: "open", repro: JSON.stringify(repro) });
  const link = (await call(helper, { op: "link" }))["link"] as { fragment: string };
  await helper.close();

  await page.goto("about:blank"); // a real load, not a same-page hash change
  await page.goto(`play.html#${link.fragment}&challenge=${name}`);
  await opened(page);
  await page.locator("#c-check").click();
  await expect(page.locator("#c-verdict")).toContainText("Solved", { timeout: 30_000 });
  const saved = await page.evaluate(() => localStorage.getItem("raftlab-challenges"));
  expect(JSON.parse(saved ?? "{}")[name]?.solved).toMatch(/^\d{4}-\d{2}-\d{2}$/);
  await page.goto("challenges.html");
  await expect(page.locator("#challenges-status")).toContainText("1 of 8");
  expect(errors).toEqual([]);
});

test("a run can be opened and stepped with the keyboard alone", async ({ page }) => {
  await page.goto("play.html");
  await opened(page);
  // Tab to the seed field, type a seed, and open with Enter.
  const seed = page.locator("#seed");
  for (let i = 0; i < 30 && !(await seed.evaluate((e) => e === document.activeElement)); i++) {
    await page.keyboard.press("Tab");
  }
  await expect(seed).toBeFocused();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.type("12");
  await page.keyboard.press("Enter");
  await expect(page.locator("#outcome")).toContainText("Seed 12,");
  await atStep(page, 0);
  // Step with the arrow keys once focus leaves the form.
  await page.locator("#position").focus();
  await page.keyboard.press("ArrowRight");
  await atStep(page, 1);
  await page.keyboard.press("Shift+ArrowRight");
  await atStep(page, 11);
  await page.keyboard.press("ArrowLeft");
  await atStep(page, 10);
  await page.keyboard.press("Home");
  await atStep(page, 0);
  // Every control in the bench is reachable by Tab and shows a focus ring.
  // (Start and Back are disabled at step 0, so Tab skips them.)
  const stepButton = page.locator("#b-step");
  const unfocused = await stepButton.evaluate((e) => getComputedStyle(e).outlineStyle);
  await page.locator("#b-play").focus();
  await page.keyboard.press("Tab");
  await expect(stepButton).toBeFocused();
  const ring = await stepButton.evaluate((e) => getComputedStyle(e).outlineStyle);
  expect(ring).not.toBe("none");
  expect(ring).not.toBe(unfocused);
});

test("a phone-sized screen has no sideways scrolling", async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  const page = await ctx.newPage();
  const errors = watchErrors(page);
  try {
    for (const p of ["index.html", "challenges.html", "about.html", "play.html#seed=151&mutation=commit-prev-term"]) {
      await page.goto(p);
      if (p.startsWith("play")) {
        await opened(page);
      }
      const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(wide, `${p} scrolls sideways by ${wide}px`).toBeLessThanOrEqual(0);
    }
    expect(errors).toEqual([]);
  } finally {
    await ctx.close();
  }
});
