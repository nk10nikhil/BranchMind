import { normalizationVersion } from "../contracts/model.ts";
import type { Browser } from "playwright";
import { compare, digest } from "../diff/compare.ts";
import { confirm } from "../diff/confirm.ts";
import { replay, type Targets } from "./pair.ts";
import type { Config } from "../config/index.ts";
import { search, type Execute, type Progress } from "../explorer/search.ts";
import { selectionActions } from "../explorer/selection.ts";
import { contextOptions } from "../scheduler-browser/session.ts";
import type { Action } from "../contracts/model.ts";

type PinnedTrace = { steps: Action[]; signature: string; browser: string };
async function reproduce(
  trace: PinnedTrace,
  execute: Execute,
  config: Config,
  browser: Browser,
  signal: AbortSignal,
): Promise<Awaited<ReturnType<typeof search>>> {
  const start = performance.now();
  const { steps, signature } = trace;
  if (
    trace.browser !== browser.version() ||
    !/^[a-f0-9]{64}$/.test(signature) ||
    steps.length === 0 ||
    steps.length > config.budgets.depth ||
    steps.length > config.budgets.transitions ||
    steps.length + 1 > config.budgets.states
  )
    throw Error("Incompatible replay source or budget");
  const pair = await execute(steps, signal);
  signal.throwIfAborted();
  const matches = compare(pair).signature === signature;
  const graph = pair.base.map((frame, index) => {
    const peer = pair.candidate[index]?.state;
    return {
      from: index - 1,
      action: frame.action,
      key: digest([frame.state, peer]),
      difference: digest(frame.state) !== digest(peer),
    };
  });
  return {
    reason: matches ? "replayed" : "signature-changed",
    found: matches ? pair : undefined,
    review: matches ? undefined : pair,
    graph,
    states: graph.length,
    transitions: steps.length,
    pruned: 0,
    untested: 0,
    remaining: 0,
    depthStops: 0,
    searchMs: Math.round(performance.now() - start),
  };
}

export async function analyze(
  browser: Browser,
  targets: Targets,
  config: Config,
  cancel?: AbortSignal,
  trace?: PinnedTrace,
  scope?: "selection-v1",
  onProgress?: (progress: Progress) => void,
) {
  const start = performance.now();
  const timeout = AbortSignal.timeout(config.budgets.wallSeconds * 1000);
  const signal = cancel ? AbortSignal.any([timeout, cancel]) : timeout;
  const execute: Execute = (steps, inner) =>
    replay(browser, targets, steps, inner ?? signal);
  const { found, review, ...stats } = trace
    ? await reproduce(trace, execute, config, browser, signal)
    : await search(execute, config, {
        signal,
        onProgress,
        ...(scope === "selection-v1"
          ? { grammar: selectionActions, prune: false }
          : {}),
      });
  if (trace) onProgress?.(stats);
  let transitions = stats.transitions;
  const check: Execute = async (steps, inner) => {
    const pair = await execute(steps, inner);
    transitions += steps.length;
    onProgress?.({ graph: stats.graph, transitions, pruned: stats.pruned });
    return pair;
  };
  const finding = found
    ? await confirm(
        found,
        onProgress ? check : execute,
        config.budgets.transitions - stats.transitions,
        signal,
      )
    : null;
  const classification =
    finding?.classification ??
    (review
      ? "review"
      : stats.reason === "exhausted"
        ? "passed"
        : "incomplete");
  const report = {
    version: 1 as const,
    engine: "0.1.0",
    normalization: normalizationVersion,
    project: config.project,
    ...(scope ? { scope } : {}),
    started: new Date(Date.now() - (performance.now() - start)).toISOString(),
    seed: config.seed,
    dataset: config.dataset,
    rule: config.rules[0],
    budgets: config.budgets,
    browser: browser.version(),
    context: contextOptions,
    revisions: targets.documents.map(digest),
    stats,
    classification,
    transitions: stats.transitions + (finding?.spent ?? 0),
    ms: Math.round(performance.now() - start),
    finding,
    review: finding ? undefined : review,
    reviewDiff: !finding && review ? compare(review) : undefined,
  };
  if (
    Buffer.byteLength(JSON.stringify(report)) >
    config.budgets.evidenceMiB * 1048576
  )
    throw Error("Evidence budget exhausted");
  return report;
}
export type Report = Awaited<ReturnType<typeof analyze>>;
