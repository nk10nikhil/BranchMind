import type { Action, Pair } from "../contracts/model.ts";
import { compare, digest } from "./compare.ts";
import { minimize } from "../reducer/index.ts";
import type { Execute } from "../explorer/search.ts";

export function stepsOf(pair: Pair) {
  return pair.base.flatMap((f) => (f.action ? [f.action] : []));
}
export async function confirm(
  original: Pair,
  execute: Execute,
  remaining: number,
  signal?: AbortSignal,
) {
  const attempts: Pair[] = [];
  let spent = 0,
    reductions = 0;
  const initial = compare(original),
    steps = stepsOf(original);
  function result(
    classification: "flaky" | "confirmed" | "incomplete",
    minimal = original,
    failedRecheck?: Pair,
  ) {
    return {
      classification,
      attempts,
      failedRecheck,
      original,
      minimal,
      spent,
      reductions,
      diff: compare(minimal),
    };
  }
  if (!initial.signature) throw Error("No selection violation");
  async function run(path: Action[]) {
    signal?.throwIfAborted();
    spent += path.length;
    const pair = await execute(path, signal);
    signal?.throwIfAborted();
    return pair;
  }
  for (let i = 0; i < 3; i++) {
    if (spent + steps.length > remaining) return result("incomplete");
    attempts.push(await run(steps));
  }
  let baseline = digest(original.base);
  if (
    attempts.some(
      (p) =>
        digest(p.base) !== baseline ||
        compare(p).signature !== initial.signature,
    )
  )
    return result("flaky");
  if (spent + steps.length > remaining) return result("incomplete");
  const reduced = await minimize(steps, async (trial) => {
    if (spent + trial.length + steps.length > remaining) return false;
    const candidate = await run(trial);
    reductions++;
    if (compare(candidate).signature !== initial.signature) return false;
    // The reduced prefix can have a different baseline from the original.
    // Retain the baseline for the last accepted trial, never a rejected one.
    baseline = digest(candidate.base);
    return true;
  });
  const final = await run(reduced.steps);
  if (
    digest(final.base) !== baseline ||
    compare(final).signature !== initial.signature
  )
    return result("flaky", original, final);
  return result("confirmed", final);
}
