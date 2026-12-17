// Accessible tabs (WAI-ARIA Authoring Practices, "Tabs" pattern with
// automatic activation): arrow keys move between tabs, Home and End jump.

export function tabs(list: HTMLElement, onShow: (id: string) => void = () => {}): void {
  const all = [...list.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
  const show = (tab: HTMLButtonElement, focus: boolean) => {
    for (const t of all) {
      const on = t === tab;
      t.setAttribute("aria-selected", String(on));
      t.tabIndex = on ? 0 : -1;
      const panel = document.getElementById(t.getAttribute("aria-controls") ?? "");
      if (panel !== null) {
        panel.hidden = !on;
      }
    }
    if (focus) {
      tab.focus();
    }
    onShow(tab.getAttribute("aria-controls") ?? "");
  };
  for (const t of all) {
    t.addEventListener("click", () => show(t, false));
    t.addEventListener("keydown", (e) => {
      const i = all.indexOf(t);
      const next =
        e.key === "ArrowRight" ? all[(i + 1) % all.length]
        : e.key === "ArrowLeft" ? all[(i - 1 + all.length) % all.length]
        : e.key === "Home" ? all[0]
        : e.key === "End" ? all[all.length - 1]
        : undefined;
      if (next !== undefined) {
        e.preventDefault();
        e.stopPropagation();
        show(next, true);
      }
    });
  }
  const first = all.find((t) => t.getAttribute("aria-selected") === "true") ?? all[0];
  if (first !== undefined) {
    show(first, false);
  }
}
