import type { Browser } from "playwright";
import type { Action, Dataset, Pair } from "../contracts/model.ts";
import { play } from "../scheduler-browser/session.ts";
export type Targets = {
  base: string;
  candidate: string;
  data: Dataset;
  documents: readonly [string, string];
};
export async function replay(
  browser: Browser,
  targets: Targets,
  steps: Action[],
  signal?: AbortSignal,
): Promise<Pair> {
  if (targets.base === targets.candidate)
    throw Error("Use separate disposable origins");
  const cancel = new AbortController();
  const linked = signal
    ? AbortSignal.any([cancel.signal, signal])
    : cancel.signal;
  const side = (i: 0 | 1) =>
    play(
      browser,
      i === 0 ? targets.base : targets.candidate,
      targets.data,
      [targets.documents[i]],
      steps,
      linked,
    );
  const tasks = [side(0), side(1)] as const;
  try {
    const [base, candidate] = await Promise.all(tasks);
    return { base, candidate };
  } catch (error) {
    cancel.abort();
    await Promise.allSettled(tasks);
    throw error;
  }
}
