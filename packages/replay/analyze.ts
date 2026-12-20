import type { Browser } from "playwright";
import { compare, digest } from "../diff/compare.ts";
import { confirm } from "../diff/confirm.ts";
import { replay, type Targets } from "./pair.ts";
import type { Config } from "../config/index.ts";
import { search, type Execute } from "../explorer/search.ts";
import { contextOptions } from "../scheduler-browser/session.ts";
export async function analyze(
  browser: Browser,
  targets: Targets,
  config: Config,
  cancel?: AbortSignal,
) {
  const start = performance.now();
  const timeout = AbortSignal.timeout(config.budgets.wallSeconds * 1000);
  const signal = cancel ? AbortSignal.any([timeout, cancel]) : timeout;
  const execute: Execute = (steps, inner) =>
    replay(browser, targets, steps, inner ?? signal);
  const { found, review, ...stats } = await search(execute, config, { signal });
  const finding = found
    ? await confirm(
        found,
        execute,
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
    normalization: 1,
    project: config.project,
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
