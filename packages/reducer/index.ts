import type { Action } from "../contracts/model.ts";
// Reject response deliveries without a corresponding request in the retained prefix.
export function causal(steps: Action[]) {
  const starts = new Map<string, number>(),
    pending = new Set<string>();
  for (const a of steps) {
    if (a.kind === "fill") {
      const n = (starts.get(a.value) ?? 0) + 1;
      starts.set(a.value, n);
      pending.add(`${a.value}#${n}`);
    }
    if (a.kind === "release" && !pending.delete(a.id)) return false;
  }
  return true;
}
export async function minimize(
  original: Action[],
  preserves: (steps: Action[]) => Promise<boolean>,
  limit = 24,
) {
  let best = original,
    attempts = 0;
  const seen = new Set<string>();
  for (
    let width = Math.ceil(best.length / 2);
    width >= 1;
    width = Math.floor(width / 2)
  ) {
    for (let start = 0; start + width <= best.length;) {
      if (attempts >= limit) return { steps: best, attempts };
      const trial = best.filter((_, i) => i < start || i >= start + width);
      const key = JSON.stringify(trial);
      if (trial.length && causal(trial) && !seen.has(key)) {
        seen.add(key);
        attempts++;
        if (await preserves(trial)) {
          best = trial;
          continue;
        }
      }
      start++;
    }
  }
  return { steps: best, attempts };
}
