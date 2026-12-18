// The checks from docs/design/P2-browser.md, test 13 and the `browser` CI job.
import { execFile } from "node:child_process";
import { resolve } from "node:path";
import { promisify } from "node:util";
import { expect, test } from "@playwright/test";
import { atStep, call, loadEngineInPage, nodesText, opened, step, traceHash, watchErrors } from "./helpers.js";

test("every page loads without console errors", async ({ page }) => {
  const errors = watchErrors(page);
  for (const p of ["index.html", "challenges.html", "engineering.html", "about.html"]) {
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
    for (const p of ["index.html", "challenges.html", "engineering.html", "about.html", "play.html#seed=151&mutation=commit-prev-term"]) {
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

test("the debugger goes to a step and a time, and stops at breakpoints", async ({ page }) => {
  const errors = watchErrors(page);
  await page.goto("play.html#seed=151&mutation=commit-prev-term");
  await opened(page);
  await page.locator("#t-debug").click();
  await page.locator("#g-value").fill("2000");
  await page.locator("#g-value").press("Enter");
  await atStep(page, 2000);
  await page.locator("#g-unit").selectOption("time");
  await page.locator("#g-value").fill("1.5");
  await page.locator("#g-value").press("Enter");
  await expect(page.locator("#position-sub")).toContainText("t = 1.500 s");

  await page.locator("#b-start").click();
  await atStep(page, 0);
  await page.locator("#bp-kind").selectOption("violation");
  await page.locator("#bp-form button[type=submit]").click();
  await expect(page.locator("#bp-list li")).toHaveCount(1);
  await page.locator("#bp-continue").click();
  const end = Number(await page.locator("#outcome").textContent().then((t) => /at step (\d+)/.exec(t ?? "")?.[1]));
  await atStep(page, end);
  await expect(page.locator("#bp-status")).toContainText("violation");

  // Go rejects what it cannot parse, and the list keeps only valid ones.
  await page.locator("details.bp-text summary").click();
  await page.locator("#bp-expr").fill("leader 2 and nonsense");
  await page.locator("#bp-expr").press("Enter");
  await expect(page.locator("#bp-status")).toContainText("Not added");
  await expect(page.locator("#bp-list li")).toHaveCount(1);
  expect(errors).toEqual([]);
});

test("compare finds where the bug first changes the run", async ({ page }) => {
  await page.goto("play.html#seed=151&mutation=commit-prev-term");
  await opened(page);
  await page.locator("#t-compare").click();
  await page.locator("#d-run").click();
  await expect(page.locator("#d-status")).toContainText("first differ at step");
  const at = Number(/at step (\d+)/.exec((await page.locator("#d-status").textContent()) ?? "")?.[1]);
  await expect(page.locator("#d-mutated li.diverges")).toHaveCount(1);
  await expect(page.locator("#d-correct li.diverges")).toHaveCount(1);
  expect(await page.locator("#d-mutated li.diverges").textContent()).not.toBe(await page.locator("#d-correct li.diverges").textContent());
  await page.locator("#d-goto").click();
  await atStep(page, at);
  // Correct code has nothing to compare with.
  await page.goto("about:blank");
  await page.goto("play.html#seed=151");
  await opened(page);
  await expect(page.locator("#d-run")).toHaveAttribute("aria-disabled", "true");
  await expect(page.locator("#d-status")).toContainText("correct code");
});

test("a repro file opens, and a reload keeps its run", async ({ page }) => {
  const errors = watchErrors(page);
  const c = await (await page.request.get("challenges/forget-vote.json")).json();
  const repro = JSON.parse(c.start);
  repro.options.Schedule = { faults: c.reference };
  await page.goto("play.html#seed=1");
  await opened(page);
  const before = await traceHash(page);
  await page.locator("#repro-file").setInputFiles({ name: "r.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(repro)) });
  await expect(page.locator("#outcome")).toContainText("forget-vote");
  await expect(page.locator("#outcome")).toContainText(`breaks ${c.referenceProperty}`);
  await expect(page).toHaveURL(/#r1=/);
  const hash = await traceHash(page);
  expect(hash).not.toBe(before);
  await page.reload();
  await opened(page);
  expect(await traceHash(page)).toBe(hash);
  // A file that is not a repro leaves the run alone.
  await page.locator("#repro-file").setInputFiles({ name: "bad.json", mimeType: "application/json", buffer: Buffer.from('{"not":"a repro"}') });
  await expect(page.locator("#engine-status")).toContainText("not a repro");
  expect(await traceHash(page)).toBe(hash);
  expect(errors).toEqual([]);
});

test("the history lists client operations, links them to steps and draws Porcupine's view", async ({ page }) => {
  const errors = watchErrors(page);
  await page.goto("play.html#seed=7");
  await opened(page);
  await page.locator("#t-history").click();
  await expect(page.locator("#h-verdict")).toContainText("linearizability: linearizable");
  const rows = page.locator("#h-body tr");
  expect(await rows.count()).toBeGreaterThan(10);
  expect(await page.locator(".ops-strip rect").count()).toBe(await rows.count());
  // A step button goes to that step, and the operation is then in flight.
  const button = rows.nth(10).locator("td:nth-child(4) button");
  const to = Number(await button.textContent());
  await button.click();
  await atStep(page, to);
  await expect(rows.nth(10)).toHaveClass(/now/);
  // Porcupine's own page, in a sandbox with scripts only.
  await page.locator("#h-viz").click();
  await expect(page.locator("#h-frame")).toBeVisible({ timeout: 30_000 });
  expect(await page.locator("#h-frame").getAttribute("sandbox")).toBe("allow-scripts");
  await expect(page.frameLocator("#h-frame").locator("#canvas svg")).toBeVisible();
  expect(errors).toEqual([]);
});

test("the history follows a fault edit made with its tab open", async ({ page }) => {
  await page.goto("play.html#seed=3&faults=manual&step=400");
  await opened(page);
  await atStep(page, 400);
  await page.locator("#t-history").click();
  await expect(page.locator("#h-verdict")).toContainText("operations");
  const rowsOf = async () => (await page.locator("#h-body").innerText()).trim();
  const before = await rowsOf();
  await page.locator("#f-node").selectOption("1");
  await page.locator("#f-crash").click();
  await expect(page.locator("#engine-status")).toContainText("Fault schedule changed");
  await expect.poll(rowsOf).not.toBe(before);
  const after = await rowsOf();
  // The same run opened fresh from its link shows the same history.
  await page.locator("#t-share").click();
  const url = await page.locator("#s-link").inputValue();
  await page.goto("about:blank");
  await page.goto(url);
  await opened(page);
  await page.locator("#t-history").click();
  await expect(page.locator("#h-verdict")).toContainText("operations");
  expect(await rowsOf()).toBe(after);
});

// Learn pages are drafts until their text is written, and drafts are not
// deployed, so these run on a build with -drafts and skip on the deployed one.
const learnPages = ["index", "election", "replication", "figure8", "partitions", "crashes", "linearizability"];

test("learn pages load and a scenario shows its step, its condition and its Play link", async ({ page }) => {
  const res = await page.request.get("learn/index.html");
  test.skip(!res.ok() && process.env["LEARN_REQUIRED"] === undefined, "the Learn pages are drafts and this build left them out");
  expect(res.ok(), "learn/index.html is missing from a build that must have it").toBe(true);
  const errors = watchErrors(page);
  for (const p of learnPages) {
    await page.goto(`learn/${p}.html`);
    await expect(page.locator("main h1")).toBeVisible();
  }
  await page.goto("learn/partitions.html");
  const fig = page.locator("figure.scenario").first();
  await fig.locator(".sc-show").click();
  await expect(fig.locator(".sc-holds")).toHaveText("leader 1 and leader 2 and cut 1: holds here", { timeout: 30_000 });
  // Focus moves into the view when it opens, so keyboard users are not lost.
  await expect(fig.locator(".sc-position")).toBeFocused();
  await expect(fig.locator(".sc-position")).toContainText("(the scenario's step)");
  await fig.getByRole("button", { name: "◀ Back" }).click();
  await expect(fig.locator(".sc-holds")).toHaveText("leader 1 and leader 2 and cut 1: does not hold here");
  // Showing the second scenario closes the first: the page has one engine.
  const second = page.locator("figure.scenario").nth(1);
  await second.locator(".sc-show").click();
  await expect(second.locator(".sc-holds")).toHaveText("leader 1 and leader 3 and cut 1: holds here", { timeout: 30_000 });
  await expect(fig.locator(".sc-view")).toBeHidden();
  await fig.getByRole("link", { name: /Open in Play at step 5104/ }).click();
  await opened(page);
  await atStep(page, 5104);
  expect(errors).toEqual([]);
});

test("learn pages have no sideways scrolling on a phone", async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  const page = await ctx.newPage();
  try {
    const res = await page.request.get("learn/index.html");
    test.skip(!res.ok() && process.env["LEARN_REQUIRED"] === undefined, "the Learn pages are drafts and this build left them out");
    expect(res.ok(), "learn/index.html is missing from a build that must have it").toBe(true);
    for (const p of learnPages) {
      await page.goto(`learn/${p}.html`);
      const show = page.locator(".sc-show").first();
      if ((await show.count()) > 0) {
        await show.click();
        await expect(page.locator(".sc-holds").first()).toContainText("holds here", { timeout: 30_000 });
      }
      const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(wide, `${p} scrolls sideways by ${wide}px`).toBeLessThanOrEqual(0);
    }
  } finally {
    await ctx.close();
  }
});

// The About page and docs/SITE.md promise that nothing leaves the browser:
// no request to another origin, no cookie, on any page or while using a run.
test("no request leaves the site and no cookie is set", async ({ page, baseURL }) => {
  const origin = new URL(baseURL!).origin;
  const foreign: string[] = [];
  page.on("request", (r) => {
    const u = new URL(r.url());
    if (u.protocol !== "data:" && u.protocol !== "blob:" && u.origin !== origin) {
      foreign.push(r.url());
    }
  });
  for (const p of ["index.html", "challenges.html", "engineering.html", "about.html", "learn/index.html", "learn/figure8.html"]) {
    await page.goto(p);
  }
  await page.goto("play.html#seed=151&mutation=commit-prev-term");
  await opened(page);
  await page.locator("#t-history").click();
  await page.locator("#h-viz").click();
  await expect(page.locator("#h-frame")).toBeVisible({ timeout: 30_000 });
  await page.goto("learn/partitions.html");
  await page.locator(".sc-show").first().click();
  await expect(page.locator(".sc-holds").first()).toContainText("holds here", { timeout: 30_000 });
  expect(foreign, foreign.join("\n")).toEqual([]);
  expect(await page.context().cookies()).toEqual([]);
});
