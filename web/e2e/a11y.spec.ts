// Accessibility checks (design: "Accessibility and mobile basics", M11).
//
// Axe audits every page, in both themes, and the play page in its tabs and
// states. Axe cannot decide contrast over the measurement-grid gradient (about
// three quarters of the text in the notebook theme), so contrast is also
// checked directly from the theme's colour tokens against every surface and
// tint they are used on. Target size, the keyboard, reduced motion and the
// live region are checked by their own tests.
import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";
import { opened, watchErrors } from "./helpers.js";

const pages = [
  "index.html",
  "challenges.html",
  "engineering.html",
  "about.html",
  "learn/index.html",
  "learn/election.html",
  "learn/replication.html",
  "learn/figure8.html",
  "learn/partitions.html",
  "learn/crashes.html",
  "learn/linearizability.html",
];
const learnPages = pages.filter((p) => p.startsWith("learn/"));
const tabs = ["nodes", "events", "faults", "debug", "history", "compare", "share"];
const TAGS = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa", "best-practice"];

/** Stores a theme choice, as the header toggle would. */
async function chooseTheme(page: Page, theme: string): Promise<void> {
  await page.addInitScript((t) => {
    try {
      localStorage.setItem("raftlab-theme", t);
    } catch {
      /* a frame without storage, such as the sandboxed history view */
    }
  }, theme);
}

/** Waits for what a page builds after it loads (the challenge cards). */
async function settled(page: Page, p: string): Promise<void> {
  await expect(page.locator("main")).toBeVisible();
  if (p === "challenges.html") {
    await expect(page.locator("ol.cards > li")).toHaveCount(8);
  }
}

/** The violations axe finds, as short readable lines (empty when clean). */
async function violations(page: Page): Promise<string[]> {
  const r = await new AxeBuilder({ page }).withTags(TAGS).analyze();
  return r.violations.map((v) => `${v.id} (${v.impact}): ${v.help}\n    ${v.nodes.slice(0, 4).map((n) => n.target.join(" ")).join("\n    ")}`);
}

for (const theme of ["lab", "notebook"]) {
  test(`axe finds no violations on any static page, ${theme} theme`, async ({ page }) => {
    await chooseTheme(page, theme);
    const bad: string[] = [];
    for (const p of pages) {
      await page.goto(p);
      await settled(page, p);
      // Learn pages pin the notebook theme; the others follow the choice.
      await expect(page.locator("html")).toHaveAttribute("data-theme", learnPages.includes(p) ? "notebook" : theme);
      bad.push(...(await violations(page)).map((v) => `${p}: ${v}`));
    }
    expect(bad, bad.join("\n")).toEqual([]);
  });

  test(`axe finds no violations on the play page, its tabs and its states, ${theme} theme`, async ({ page }) => {
    await chooseTheme(page, theme);
    const errors = watchErrors(page);
    await page.goto("play.html#seed=151&mutation=commit-prev-term");
    await opened(page);
    await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
    const bad: string[] = [];
    for (const t of tabs) {
      await page.locator(`#t-${t}`).click();
      await expect(page.locator(`#p-${t}`)).toBeVisible();
      bad.push(...(await violations(page)).map((v) => `play, ${t} tab: ${v}`));
    }
    // The violation state: the readout, the cluster and the events list in red.
    await page.locator("#t-events").click();
    await page.locator("#b-violation").click();
    await expect(page.locator("svg.cluster")).toHaveClass(/violation/);
    bad.push(...(await violations(page)).map((v) => `play, at the violation: ${v}`));
    // Compare's result, and the Debug tab with a breakpoint set.
    await page.locator("#t-compare").click();
    await page.locator("#d-run").click();
    await expect(page.locator("#d-result")).toBeVisible({ timeout: 30_000 });
    bad.push(...(await violations(page)).map((v) => `play, Compare result: ${v}`));
    expect(bad, bad.join("\n")).toEqual([]);
    expect(errors).toEqual([]);
  });

  test(`axe finds no violations in challenge mode, ${theme} theme`, async ({ page }) => {
    await chooseTheme(page, theme);
    await page.goto("play.html#challenge=commit-prev-term");
    await opened(page);
    await expect(page.locator("#challenge")).toBeVisible();
    const bad = await violations(page);
    expect(bad, bad.join("\n")).toEqual([]);
  });
}

test("axe finds no violations with each Learn scenario's view open", async ({ page }) => {
  const bad: string[] = [];
  for (const p of learnPages) {
    await page.goto(p);
    const shows = page.locator(".sc-show");
    for (let i = 0; i < (await shows.count()); i++) {
      await shows.nth(i).click();
      await expect(page.locator("figure.scenario").nth(i).locator(".sc-holds")).toContainText("hold", { timeout: 30_000 });
      bad.push(...(await violations(page)).map((v) => `${p}, scenario ${i + 1}: ${v}`));
    }
  }
  expect(bad, bad.join("\n")).toEqual([]);
});

// Axe can fail: a page with known problems is reported, so "no violations"
// above means something. This covers the rule families the tests rely on.
test("the audit catches deliberate contrast, labelling and target-size failures", async ({ page }) => {
  await page.goto("about.html");
  await page.evaluate(() => {
    const d = document.createElement("div");
    d.innerHTML =
      '<p style="color:#bbb;background:#fff">faint text</p><button type="button"></button><img src="favicon.svg">' +
      '<div style="position:absolute;left:0;top:0"><button type="button" style="width:10px;height:10px;padding:0;min-height:0">a</button>' +
      '<button type="button" style="width:10px;height:10px;padding:0;min-height:0">b</button></div>';
    document.querySelector("main")!.append(d);
  });
  const found = (await violations(page)).join("\n");
  expect(found).toContain("color-contrast");
  expect(found).toContain("button-name");
  expect(found).toContain("image-alt");
  expect(found).toContain("target-size");
});

// What axe could not decide is limited to known, explained cases. Anything
// else (an unreadable foreground, a pseudo-element, text under a sticky bar)
// is a new gap and fails here. The gradient cases are covered by the token
// test below.
for (const theme of ["lab", "notebook"]) {
  test(`axe leaves contrast undecided only for known reasons, ${theme} theme`, async ({ page }) => {
    await chooseTheme(page, theme);
    await page.goto("play.html#seed=1");
    await opened(page);
    const r = await new AxeBuilder({ page }).withRules(["color-contrast"]).analyze();
    const unexpected: string[] = [];
    for (const i of r.incomplete) {
      for (const n of i.nodes) {
        const msg = n.any[0]?.message ?? "";
        const where = n.target.join(" ");
        const ok =
          /background gradient/.test(msg) || // the measurement grid; see the token test
          (/overlapped by another element/.test(msg) && /cluster|text\[|node-id|node-sub/.test(where)) || // text drawn over the cluster's links
          (/too short to determine/.test(msg) && /\.role-|td:/.test(where)) || // one-digit Nodes table cells
          (/partially obscured/.test(msg) && /^th/.test(where)); // Nodes table headers clipped by their scroll box
        if (!ok) {
          unexpected.push(`${where}: ${msg}`);
        }
      }
    }
    expect(unexpected, unexpected.join("\n")).toEqual([]);
  });
}

// ---------------------------------------------------------------- contrast

const luminance = (hex: string): number => {
  const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0]! + 0.7152 * c[1]! + 0.0722 * c[2]!;
};
const ratio = (a: string, b: string): number => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi! + 0.05) / (lo! + 0.05);
};
const TOKENS = ["--ground", "--grid", "--panel", "--text", "--muted", "--live", "--fault", "--bad", "--control", "--focus", "--live-soft", "--fault-soft", "--bad-soft"];

async function tokens(page: Page): Promise<Record<string, string>> {
  return page.evaluate((names) => {
    const s = getComputedStyle(document.documentElement);
    return Object.fromEntries(names.map((n) => [n, s.getPropertyValue(n).trim()]));
  }, TOKENS);
}

/** A translucent rgba() tint laid over an opaque surface, as the browser composites it. */
function over(tint: string, surface: string): string {
  const m = /rgba\((\d+),\s*(\d+),\s*(\d+),\s*([\d.]+)\)/.exec(tint);
  expect(m, `${tint} is not an rgba() tint`).not.toBeNull();
  const a = Number(m![4]);
  const under = [1, 3, 5].map((i) => parseInt(surface.slice(i, i + 2), 16));
  const mix = [1, 2, 3].map((i, k) => Math.round(Number(m![i]) * a + under[k]! * (1 - a)));
  return "#" + mix.map((v) => v.toString(16).padStart(2, "0")).join("");
}

/** Every combination of text colour and background the stylesheet really uses. */
function contrastFailures(tok: Record<string, string>): string[] {
  for (const [k, v] of Object.entries(tok)) {
    if (!k.endsWith("-soft")) {
      expect(v, `${k} is not a plain #rrggbb colour`).toMatch(/^#[0-9a-f]{6}$/i);
    }
  }
  const bad: string[] = [];
  const need = (fg: string, bg: string, label: string, min: number) => {
    const r = ratio(fg, bg);
    if (r < min) {
      bad.push(`${label}: ${r.toFixed(2)}:1, needs ${min}:1`);
    }
  };
  // The surfaces under any element: the page ground with the grid lines
  // (the worst case under the gradient), and the panel.
  const surfaces = { "--ground": tok["--ground"]!, "--grid": tok["--grid"]!, "--panel": tok["--panel"]! };
  const texts = { "--text": tok["--text"]!, "--muted": tok["--muted"]!, "--live": tok["--live"]!, "--fault": tok["--fault"]!, "--bad": tok["--bad"]! };
  for (const [fg, c] of Object.entries(texts)) {
    for (const [bg, s] of Object.entries(surfaces)) {
      need(c, s, `${fg} on ${bg}`, 4.5);
    }
  }
  // Tinted rows (table rows, the current event, faults in effect, the challenge
  // box): a tint over each surface, with the text colours the rows really use.
  const onTint: Record<string, string[]> = {
    "--live-soft": ["--text", "--muted", "--live", "--bad", "--fault"], // leader rows, current event (also a violation), a link in a challenge
    "--fault-soft": ["--text", "--muted", "--fault", "--live"], // down rows, faults in effect, the challenge box
    "--bad-soft": ["--text", "--muted", "--bad"],
  };
  for (const [tint, fgs] of Object.entries(onTint)) {
    for (const [bg, s] of Object.entries(surfaces)) {
      for (const fg of fgs) {
        need(texts[fg as keyof typeof texts]!, over(tok[tint]!, s), `${fg} on ${tint} over ${bg}`, 4.5);
      }
    }
  }
  // Filled buttons: the ground colour on the live colour.
  need(tok["--ground"]!, tok["--live"]!, "--ground on --live (primary button)", 4.5);
  // Control borders and the focus ring need 3:1 (WCAG 1.4.11) against every surface they touch.
  for (const [bg, s] of Object.entries(surfaces)) {
    need(tok["--control"]!, s, `--control on ${bg}`, 3);
    need(tok["--focus"]!, s, `--focus on ${bg}`, 3);
  }
  return bad;
}

for (const theme of ["lab", "notebook"]) {
  test(`text, control and focus colours meet WCAG AA on every surface and tint, ${theme} theme`, async ({ page }) => {
    await chooseTheme(page, theme);
    await page.goto("play.html");
    await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
    const bad = contrastFailures(await tokens(page));
    expect(bad, bad.join("\n")).toEqual([]);
  });
}

// A visitor whose system is dark and who never chose a theme gets a second,
// hand-copied token block in the stylesheet; it must stay equal to the lab theme.
test("the system dark theme uses the same colours as the lab theme", async ({ browser }) => {
  const read = async (colorScheme: "dark" | "light", stored: string | null) => {
    const ctx = await browser.newContext({ colorScheme });
    const page = await ctx.newPage();
    if (stored !== null) {
      await chooseTheme(page, stored);
    }
    await page.goto("play.html");
    const attr = await page.locator("html").getAttribute("data-theme");
    const tok = await tokens(page);
    await ctx.close();
    return { attr, tok };
  };
  const system = await read("dark", null);
  expect(system.attr, "a visitor with no stored choice has no data-theme").toBeNull();
  const lab = await read("dark", "lab");
  expect(system.tok).toEqual(lab.tok);
  const bad = contrastFailures(system.tok);
  expect(bad, bad.join("\n")).toEqual([]);
});

// ---------------------------------------------------------------- target size

// WCAG 2.5.8: pointer targets are at least 24 by 24 CSS px. A link inside
// running text is exempt, as in the standard. The history strip's bars are a
// picture of the table beside them, whose step buttons are the 24 px targets.
async function smallTargets(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const out: string[] = [];
    const sel = 'button, input:not([type="hidden"]), select, textarea, summary, [role="tab"], [role="button"], a[href], .cluster .node';
    for (const el of document.querySelectorAll<HTMLElement | SVGElement>(sel)) {
      const r = el.getBoundingClientRect();
      if (r.width === 0 || r.height === 0 || getComputedStyle(el).visibility === "hidden" || el.matches(".skip")) {
        continue; // not shown, or off-screen until focused
      }
      if (el.matches("a") && getComputedStyle(el).display === "inline" && el.closest("nav") === null) {
        // Inline in a sentence: its block holds other text too.
        const block = el.closest("p, li, figcaption");
        if (block !== null && (block.textContent ?? "").trim().length > (el.textContent ?? "").trim().length + 10) {
          continue;
        }
      }
      if (r.width < 24 || r.height < 24) {
        out.push(`${el.tagName.toLowerCase()}${el.id ? "#" + el.id : ""}${typeof el.className === "string" && el.className ? "." + el.className.split(" ").join(".") : ""} ${Math.round(r.width)}x${Math.round(r.height)} "${(el.textContent ?? "").trim().slice(0, 24)}"`);
      }
    }
    return out;
  });
}

for (const [name, viewport] of [["desktop", { width: 1280, height: 800 }], ["phone", { width: 390, height: 844 }]] as const) {
  test(`every control is at least 24x24 px on the play page's tabs, ${name}`, async ({ browser }) => {
    const ctx = await browser.newContext({ viewport, isMobile: name === "phone", hasTouch: name === "phone" });
    const page = await ctx.newPage();
    try {
      await page.goto("play.html#seed=151&mutation=commit-prev-term");
      await opened(page);
      const bad: string[] = [];
      for (const t of tabs) {
        await page.locator(`#t-${t}`).click();
        await expect(page.locator(`#p-${t}`)).toBeVisible();
        bad.push(...(await smallTargets(page)).map((s) => `${t}: ${s}`));
      }
      expect(bad, bad.join("\n")).toEqual([]);
    } finally {
      await ctx.close();
    }
  });

  test(`every control is at least 24x24 px on the static pages and an open Learn widget, ${name}`, async ({ browser }) => {
    const ctx = await browser.newContext({ viewport, isMobile: name === "phone", hasTouch: name === "phone" });
    const page = await ctx.newPage();
    try {
      const bad: string[] = [];
      for (const p of pages) {
        await page.goto(p);
        await settled(page, p);
        bad.push(...(await smallTargets(page)).map((s) => `${p}: ${s}`));
      }
      await page.goto("learn/partitions.html");
      await page.locator(".sc-show").first().click();
      await expect(page.locator(".sc-holds").first()).toContainText("holds here", { timeout: 30_000 });
      bad.push(...(await smallTargets(page)).map((s) => `learn widget: ${s}`));
      expect(bad, bad.join("\n")).toEqual([]);
    } finally {
      await ctx.close();
    }
  });
}

// ---------------------------------------------------------------- keyboard

test("the play page works with the keyboard alone", async ({ page }) => {
  await page.goto("play.html#seed=151&mutation=commit-prev-term");
  await opened(page);
  const at = async () => Number(await page.locator("#position").getAttribute("data-step"));
  // Tab to Step and press Enter: the cursor moves one step, focus stays on it.
  await page.locator("#b-play").focus();
  await page.keyboard.press("Tab");
  await expect(page.locator("#b-step")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect.poll(at).toBe(1);
  await expect(page.locator("#b-step")).toBeFocused();
  // Arrow keys step and go back; v jumps to the violation (a violating run).
  await page.keyboard.press("ArrowRight");
  await expect.poll(at).toBe(2);
  await page.keyboard.press("ArrowLeft");
  await expect.poll(at).toBe(1);
  await page.keyboard.press("v");
  await expect.poll(at).toBeGreaterThan(1000);
  // The tab list: focus a tab, arrow to the next, and its panel shows.
  await page.locator("#t-nodes").focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.locator("#t-events")).toBeFocused();
  await expect(page.locator("#p-events")).toBeVisible();
  await expect(page.locator("#t-events")).toHaveAttribute("aria-selected", "true");
});

test("every visible control of the play page is reachable by Tab, in each tab", async ({ page }) => {
  await page.goto("play.html#seed=151&mutation=commit-prev-term");
  await opened(page);
  const missed: string[] = [];
  for (const t of tabs) {
    await page.locator(`#t-${t}`).click();
    await expect(page.locator(`#p-${t}`)).toBeVisible();
    const tabbable = await page.evaluate(() => {
      document.querySelectorAll("[data-tabstop]").forEach((e) => e.removeAttribute("data-tabstop"));
      const els = [...document.querySelectorAll<HTMLElement>("a[href], button, input, select, textarea, summary, iframe, [contenteditable], [tabindex]")].filter((e) => {
        const r = e.getBoundingClientRect();
        // The content of a closed <details> cannot take focus; its summary can.
        const closed = e.closest("details:not([open])") !== null && !e.matches("summary");
        return r.width > 0 && r.height > 0 && e.tabIndex >= 0 && !(e as HTMLButtonElement).disabled && getComputedStyle(e).visibility !== "hidden" && !closed;
      });
      els.forEach((e, i) => e.setAttribute("data-tabstop", String(i)));
      return els.length;
    });
    expect(tabbable, `${t}: tab stops`).toBeGreaterThan(15);
    // Tab navigation starts where the last click was, not at the top of the page, so
    // two full cycles reach every stop whatever the starting point (and prove it wraps).
    await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
    const reached = new Set<string>();
    for (let i = 0; i < tabbable * 2 + 3; i++) {
      await page.keyboard.press("Tab");
      reached.add(await page.evaluate(() => document.activeElement?.getAttribute("data-tabstop") ?? "none"));
    }
    for (let i = 0; i < tabbable; i++) {
      if (!reached.has(String(i))) {
        missed.push(`${t}: tab stop ${i} never reached`);
      }
    }
  }
  expect(missed, missed.join("\n")).toEqual([]);
});

// ---------------------------------------------------------------- motion

// In-flight messages are dots on their links. With reduced motion they sit at
// the middle of the link (offset 5 px to the side so replies do not cover
// requests) instead of travelling along it with the run's time.
async function dotsOffMidpoint(page: Page): Promise<{ dots: number; off: number }> {
  return page.evaluate(() => {
    const centres = [...document.querySelectorAll<SVGCircleElement>("svg.cluster g.node circle:first-of-type")].map((c) => [Number(c.getAttribute("cx")), Number(c.getAttribute("cy"))] as const);
    const mids: (readonly [number, number])[] = [];
    for (let i = 0; i < centres.length; i++) {
      for (let j = i + 1; j < centres.length; j++) {
        mids.push([(centres[i]![0] + centres[j]![0]) / 2, (centres[i]![1] + centres[j]![1]) / 2]);
      }
    }
    const dots = [...document.querySelectorAll<SVGCircleElement>("svg.cluster .messages circle")];
    const off = dots.filter((d) => {
      const x = Number(d.getAttribute("cx"));
      const y = Number(d.getAttribute("cy"));
      return !mids.some(([mx, my]) => Math.hypot(x - mx, y - my) <= 5.6);
    });
    return { dots: dots.length, off: off.length };
  });
}

test("with reduced motion, nothing animates and messages sit at the middle of their links", async ({ page }) => {
  // The control: with motion on, in-flight messages are spread along their links.
  await page.goto("play.html#seed=151&mutation=commit-prev-term&step=700");
  await opened(page);
  const moving = await dotsOffMidpoint(page);
  expect(moving.dots, "the control needs messages in flight at step 700").toBeGreaterThan(0);
  expect(moving.off, "with motion on, some message is away from the middle of its link").toBeGreaterThan(0);

  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("play.html#seed=151&mutation=commit-prev-term&step=701");
  await page.reload();
  await opened(page);
  expect(await page.evaluate(() => matchMedia("(prefers-reduced-motion: reduce)").matches)).toBe(true);
  const still = await dotsOffMidpoint(page);
  expect(still.dots).toBeGreaterThan(0);
  expect(still.off, "with reduced motion, every message is at the middle of its link").toBe(0);
  // No CSS animation or transition either (the stylesheet turns them off for reduced motion).
  const css = await page.evaluate(() => {
    const out: string[] = [];
    for (const el of document.querySelectorAll("*")) {
      const s = getComputedStyle(el);
      if (s.animationName !== "none" || s.transitionDuration.split(",").some((d) => parseFloat(d) > 0)) {
        out.push(`${el.tagName.toLowerCase()}${el.id ? "#" + el.id : ""}`);
      }
    }
    return out;
  });
  expect(css, css.join(", ")).toEqual([]);
  // Playback still works with motion off.
  const step0 = Number(await page.locator("#position").getAttribute("data-step"));
  await page.locator("#b-play").click();
  await expect.poll(async () => Number(await page.locator("#position").getAttribute("data-step"))).toBeGreaterThan(step0);
  await page.locator("#b-play").click();
});

// ---------------------------------------------------------------- live region

test("the live region announces an election and a violation", async ({ page }) => {
  await page.goto("play.html#seed=151&mutation=commit-prev-term");
  await opened(page);
  const said: string[] = [];
  await page.exposeFunction("said", (t: string) => said.push(t));
  await page.evaluate(() => {
    new MutationObserver(() => {
      const t = document.getElementById("announce")?.textContent ?? "";
      if (t !== "") {
        void (window as unknown as { said(t: string): void }).said(t);
      }
    }).observe(document.getElementById("announce")!, { childList: true, characterData: true, subtree: true });
  });
  await expect(page.locator("#announce")).toHaveAttribute("aria-live", "polite");
  // An election: step to where a leader first appears.
  await page.locator("#t-debug").click();
  await page.locator("#g-value").fill("200");
  await page.locator("#g-value").press("Enter");
  await expect.poll(() => said.join(" | "), { timeout: 15_000 }).toContain("became leader in term");
  // The violation: jump to it.
  await page.locator("#b-violation").click();
  await expect.poll(() => said.join(" | "), { timeout: 15_000 }).toContain("Violation: LeaderCompleteness");
});
