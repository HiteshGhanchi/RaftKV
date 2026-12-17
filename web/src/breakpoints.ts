// The breakpoint builder: turns the Debug tab's fields into an expression in
// raftlab-debug's breakpoint language (debug.Parse; docs/DEBUGGER.md). Go
// parses and checks every expression; this only assembles one.

export interface BreakFields {
  kind: string; // the select's value: violation, elected, leader, …
  node: string;
  op: string;
  value: string;
}

/** Which inputs a condition kind needs, and what its value means. */
export function fieldsFor(kind: string): { node: boolean; op: boolean; value: string } {
  switch (kind) {
    case "leader":
    case "down":
    case "up":
      return { node: true, op: false, value: "" };
    case "term":
      return { node: false, op: true, value: "Term" };
    case "commit":
    case "applied":
      return { node: true, op: true, value: "Index" };
    case "kind":
      return { node: false, op: false, value: "Kind" };
    case "time":
      return { node: false, op: true, value: "Seconds" };
    case "step":
      return { node: false, op: true, value: "Step" };
    default:
      return { node: false, op: false, value: "" };
  }
}

/** The expression for the fields, or an error message for the visitor. */
export function buildExpr(f: BreakFields): { expr: string } | { error: string } {
  const need = fieldsFor(f.kind);
  const v = f.value.trim();
  const parts: string[] = [f.kind];
  if (need.node) {
    parts.push(f.node);
  }
  if (need.op) {
    parts.push(f.op);
  }
  if (need.value !== "") {
    if (f.kind === "kind") {
      if (!/^[a-z][a-z-]{0,30}$/.test(v)) {
        return { error: "An event kind is a word such as crash, partition or role." };
      }
      parts.push(v);
    } else if (f.kind === "time") {
      if (!/^\d+(\.\d+)?$/.test(v)) {
        return { error: "A time is a number of seconds, such as 1.5." };
      }
      parts.push(`${v}s`);
    } else {
      if (!/^\d{1,9}$/.test(v)) {
        return { error: `${need.value} must be a whole number.` };
      }
      parts.push(v);
    }
  }
  return { expr: parts.join(" ") };
}
