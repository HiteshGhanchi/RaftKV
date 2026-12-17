// challenges.html: one card per challenge, with the visitor's status.

import { type ChallengeSummary, fetchJSON, loadProgress, progressOf } from "./challenge.js";

const list = document.getElementById("challenge-list") as HTMLOListElement;
const status = document.getElementById("challenges-status") as HTMLParagraphElement;

async function main(): Promise<void> {
  const cs = await fetchJSON<ChallengeSummary[]>("challenges/index.json");
  const progress = loadProgress();
  let solved = 0;
  list.replaceChildren(
    ...cs.map((c) => {
      const p = progressOf(progress, c.name);
      solved += p.solved !== undefined ? 1 : 0;
      const li = document.createElement("li");
      li.className = p.solved !== undefined ? "card solved" : "card";
      const h = document.createElement("h2");
      const a = document.createElement("a");
      a.href = `play.html#challenge=${encodeURIComponent(c.name)}`;
      a.textContent = c.name;
      h.append(a);
      const rule = document.createElement("p");
      rule.textContent = c.rule;
      const diff = document.createElement("p");
      diff.className = "note";
      diff.textContent = c.difficulty;
      const st = document.createElement("p");
      st.className = "card-status";
      st.textContent =
        p.solved !== undefined
          ? `Solved (${p.property ?? "a safety property"} broke).`
          : (p.hints ?? 0) > 0
            ? `Not solved yet; ${p.hints} hint${p.hints === 1 ? "" : "s"} seen.`
            : "Not tried.";
      li.append(h, rule, diff, st);
      return li;
    }),
  );
  status.textContent = `${solved} of ${cs.length} solved in this browser.`;
}

main().catch((e: unknown) => {
  status.textContent = `Could not load the challenges: ${String(e)}`;
});
