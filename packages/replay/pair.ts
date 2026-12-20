import type { Browser } from "playwright";
import type { Action, Dataset, Pair } from "../contracts/model.ts";
import { play } from "../scheduler-browser/session.ts";
export type Targets = {
  base: string;
  candidate: string;
  data: Dataset;
  allowed: readonly string[];
};
export async function replay(
  browser: Browser,
  targets: Targets,
  steps: Action[],
  signal?: AbortSignal,
): Promise<Pair> {
  if (targets.base === targets.candidate)
    throw Error("Use separate disposable origins");
  const [base, candidate] = await Promise.all(
    [targets.base, targets.candidate].map((origin) =>
      play(browser, origin, targets.data, targets.allowed, steps, signal),
    ),
  );
  if (!base || !candidate) throw Error("Missing trace");
  return { base, candidate };
}
