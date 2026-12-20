import type { Action, State, Target } from "../contracts/model.ts";
type Input = Target & { values: string[] };
export type Choice = { action: Action; weight: number };
export function actions(
  state: State,
  inputs: Input[],
  history: Action[],
): Choice[] {
  const choices: Choice[] = [];
  function allow(action: Action, weight: number) {
    choices.push({ action, weight });
  }
  if (state.count > 0) return choices;
  for (const [index, id] of state.pending.entries())
    allow(
      { kind: "release", id },
      80 +
        index * 5 +
        (state.controls.some((c) => c.role === "option") ? 25 : 0),
    );
  for (const c of state.controls.filter((c) => !c.disabled)) {
    const match = inputs.find((i) => i.name === c.name && i.role === c.role);
    if (match) {
      const { role, name } = match;
      const previous = history.findLast(
        (a) =>
          "name" in a &&
          a.name === name &&
          (a.kind === "fill" || a.kind === "clear"),
      );
      const current = previous?.kind === "fill" ? previous.value : "";
      for (const value of match.values) {
        if (current === value) continue;
        const extendsPrefix = value.startsWith(current);
        allow(
          { kind: "fill", role, name, value },
          (extendsPrefix ? 100 : 35) - value.length,
        );
      }
      if (state.active !== name) allow({ kind: "focus", role, name }, 30);
      if (current) allow({ kind: "clear", role, name }, 10);
      if (state.active === name && c.expanded === "true") {
        if (state.descendant) allow({ kind: "key", key: "Enter" }, 130);
        else allow({ kind: "key", key: "ArrowDown" }, 90);
        allow({ kind: "key", key: "ArrowUp" }, 18);
        allow({ kind: "key", key: "Escape" }, 15);
      }
    }
    if (c.role === "option" || c.role === "button")
      allow({ kind: "click", role: c.role, name: c.name }, 60);
    if (c.role === "button" && state.active === c.name)
      allow({ kind: "key", key: "Space" }, 50);
  }
  allow({ kind: "key", key: "Tab" }, 12);
  allow({ kind: "key", key: "Shift+Tab" }, 11);
  if (state.pending.length) allow({ kind: "tick", ms: 100 }, 5);
  return choices;
}
