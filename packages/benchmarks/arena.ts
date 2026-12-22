import { isDeepStrictEqual } from "node:util";
import { chromium } from "playwright";
import { platform, arch } from "node:os";
import {
  families,
  type Family as Component,
} from "../../fixtures/arena/catalog.ts";
import { clicks, replayComponent } from "../../fixtures/arena/session.ts";
import { variants, type Variant } from "../../fixtures/combobox/server.ts";
import type { Action, Pair } from "../../packages/contracts/model.ts";
import { defaults } from "../../packages/config/index.ts";
import { compare, digest } from "../../packages/diff/compare.ts";
import { confirm, stepsOf } from "../../packages/diff/confirm.ts";
import { search, type Execute } from "../../packages/explorer/search.ts";

import { fixturePair } from "../../fixtures/combobox/pair.ts";
import { scripted } from "../../fixtures/combobox/controls.ts";
import { replay } from "../replay/pair.ts";
import { selectionActions, SelectionCoverage } from "./selection.ts";

type Family = Component | "address";

// Ground truth and scripted paths are kept separate from fixture behavior,
// action enumeration and search. Outcomes also validate the reference build.
const button = (name: string): Action => ({
  kind: "click",
  role: "button",
  name,
});
type Oracle = { reference: Action[]; from: string; to: string };
const oracle: Record<Family, Oracle> = {
  address: { reference: scripted(true), from: "city-202", to: "city-101" },
  dropdown: {
    reference: [
      button("Route"),
      { kind: "click", role: "option", name: "East" },
    ],
    from: "east",
    to: "west",
  },
  dialog: {
    reference: [button("Edit details"), button("Dismiss")],
    from: "opener",
    to: "lost-focus",
  },
  datepicker: {
    reference: [button("Choose date"), button("29 February")],
    from: "2028-02-29",
    to: "2028-02-28",
  },
  wizard: {
    reference: [button("Continue"), button("Save changes")],
    from: "Confirm",
    to: "Complete",
  },
  cart: {
    reference: [button("Add one"), button("Review cart")],
    from: "2500",
    to: "1250",
  },
  offline: { reference: [button("Queue draft")], from: "1", to: "2" },
};
export const strategies = ["priority", "random", "script"] as const;
type Strategy = (typeof strategies)[number];
const componentBudgets = {
  ...defaults.budgets,
  states: 10,
  depth: 4,
  transitions: 64,
  wallSeconds: 20,
  evidenceMiB: 2,
};
const selectionBudgets = {
  ...defaults.budgets,
  states: 64,
  transitions: 384,
  wallSeconds: 60,
  evidenceMiB: 2,
};
type Verdict =
  | "confirmed"
  | "passed"
  | "incomplete"
  | "review"
  | "flaky"
  | "baseline-failure"
  | "error";
type Row = {
  family: Family;
  variant: Variant;
  strategy: Strategy;
  verdict: Verdict;
  reason: string;
  ms: number;
  states: number;
  transitions: number;
  traceBytes: number;
  firstMismatchMs: number | null;
  replays: number;
  stableReplays: number;
  steps: Action[];
  missingTerminals?: number;
  frontier?: { remaining: number; untested: number; depthStops: number };
  expected: string | null;
  actual: string | null;
};
function correct(family: Family, from: string | null, to: string | null) {
  const o = oracle[family];
  // Both query orders and both options in the reordered dropdown are valid.
  return (
    (from === o.from && to === o.to) ||
    ((family === "dropdown" || family === "address") &&
      from === o.to &&
      to === o.from)
  );
}
function randomGrammar(seed: number, generate: typeof clicks): typeof clicks {
  return (state, inputs, history) =>
    generate(state, inputs, history).map(({ action }) => ({
      action,
      weight: parseInt(digest([seed, history, action]).slice(0, 8), 16),
    }));
}
async function trial(
  play: Execute,
  family: Family,
  variant: Variant,
  strategy: Strategy,
  seed: number,
  abort: AbortSignal,
): Promise<Row> {
  const coverage = family === "address" ? new SelectionCoverage() : undefined;
  const budgets = coverage ? selectionBudgets : componentBudgets;
  const generate = coverage ? selectionActions : clicks;
  const now = performance.now();
  const timeout = AbortSignal.timeout(budgets.wallSeconds * 1000);
  const signal = AbortSignal.any([abort, timeout]);
  const elapsed = () => Math.round(performance.now() - now);
  const row: Row = {
    family,
    variant,
    strategy,
    verdict: "incomplete",
    reason: "unfinished",
    ms: 0,
    states: 0,
    transitions: 0,
    traceBytes: 0,
    firstMismatchMs: null,
    replays: 0,
    stableReplays: 0,
    steps: [],
    expected: null,
    actual: null,
  };
  let searching = true,
    sawReference = false,
    badBaseline = false;
  const execute: Execute = async (steps, cancel) => {
    if (
      steps.length > budgets.depth ||
      row.transitions + steps.length > budgets.transitions
    )
      throw Error("Transition limit");
    row.transitions += steps.length;
    const p = await play(steps, cancel ?? signal);
    if (searching) coverage?.observe(steps, p);
    row.traceBytes += Buffer.byteLength(JSON.stringify(p));
    if (row.traceBytes > budgets.evidenceMiB * 1048576)
      throw Error("Evidence limit");
    // This observer does not choose any action, edit the graph or stop search.
    if (isDeepStrictEqual(steps, oracle[family].reference)) {
      sawReference = true;
      const terminal = p.base.at(-1)?.state.selection;
      if (terminal?.id !== oracle[family].from || terminal.status !== 200)
        badBaseline = true;
    }
    return p;
  };
  try {
    let found: Pair | undefined;
    if (strategy === "script") {
      const p = await execute(oracle[family].reference);
      row.states = p.base.length;
      row.reason = "reference";
      if (compare(p).signature) found = p;
      else row.verdict = compare(p).divergence >= 0 ? "review" : "passed";
    } else {
      const result = await search(
        execute,
        { ...defaults, budgets, seed },
        {
          signal,
          grammar:
            strategy === "priority" ? generate : randomGrammar(seed, generate),
          prune: !coverage,
        },
      );
      row.states = result.states;
      row.reason = result.reason;
      const { remaining, untested, depthStops } = result;
      row.frontier = { remaining, untested, depthStops };
      found = result.found;
      if (coverage) row.missingTerminals = coverage.missing;
      if (!found)
        row.verdict = result.review
          ? "review"
          : result.reason === "exhausted" && sawReference && !coverage?.missing
            ? "passed"
            : "incomplete";
    }
    if (row.verdict === "incomplete" && row.reason === "exhausted")
      row.reason = sawReference ? "missing-terminals" : "missing-reference";
    searching = false;
    if (found) {
      row.firstMismatchMs = elapsed();
      const check = await confirm(
        found,
        execute,
        budgets.transitions - row.transitions,
        signal,
      );
      row.verdict = check.classification;
      row.replays = check.attempts.length;
      row.stableReplays = check.attempts.filter(
        (p) =>
          digest(p.base) === digest(found.base) &&
          compare(p).signature === compare(found).signature,
      ).length;
      row.expected = check.diff.expected?.id ?? null;
      row.actual = check.diff.actual?.id ?? null;
      row.steps = stepsOf(check.minimal);
    }
    if (badBaseline || coverage?.baselineFailure)
      row.verdict = "baseline-failure";
    signal.throwIfAborted();
  } catch (error) {
    abort.throwIfAborted();
    // Keep known causes in published results. Browser errors may include
    // internals such as local file paths and must not enter this report.
    const message = error instanceof Error ? error.message : "";
    row.reason = timeout.aborted
      ? "deadline"
      : message === "Transition limit"
        ? "transitions"
        : message === "Evidence limit"
          ? "evidence"
          : message === "Fixture contract violation"
            ? "fixture-contract"
            : message === "Contaminated initial state" ||
                message === "Contaminated replay prefix"
              ? "contamination"
              : "execution";
    row.verdict = ["deadline", "transitions", "evidence"].includes(row.reason)
      ? "incomplete"
      : "error";
  }
  row.ms = elapsed();
  return row;
}
export function summarize(rows: Row[]) {
  const latency = rows.map((r) => r.ms).sort((a, b) => a - b);
  const percentile = (x: number) =>
    latency[Math.ceil(latency.length * x) - 1] ?? null;
  const positives = rows.filter((r) => r.variant === "broken");
  const controls = rows.filter((r) => r.variant !== "broken");
  const benign = controls.filter((r) => r.variant === "benign");
  return {
    n: rows.length,
    positives: positives.length,
    truePositives: positives.filter(
      (r) =>
        r.verdict === "confirmed" && correct(r.family, r.expected, r.actual),
    ).length,
    misses: positives.filter((r) => r.verdict === "passed").length,
    wrongSignatures: positives.filter(
      (r) =>
        r.verdict === "confirmed" && !correct(r.family, r.expected, r.actual),
    ).length,
    controls: controls.length,
    clean: controls.filter((r) => r.verdict === "passed").length,
    falsePositives: controls.filter((r) => r.verdict === "confirmed").length,
    benign: benign.length,
    benignFalsePositives: benign.filter((r) => r.verdict === "confirmed")
      .length,
    inconclusive: rows.filter((r) =>
      ["incomplete", "flaky", "review"].includes(r.verdict),
    ).length,
    errors: rows.filter((r) =>
      ["error", "baseline-failure"].includes(r.verdict),
    ).length,
    replays: rows.reduce((n, r) => n + r.replays, 0),
    stableReplays: rows.reduce((n, r) => n + r.stableReplays, 0),
    transitions: rows.reduce((n, r) => n + r.transitions, 0),
    traceBytes: rows.reduce((n, r) => n + r.traceBytes, 0),
    durationsMs: {
      p50: percentile(0.5),
      p95: percentile(0.95),
      p99: percentile(0.99),
    },
  };
}
export async function runArena(
  signal: AbortSignal = new AbortController().signal,
  methods: readonly Strategy[] = strategies,
  seed = 42,
  dataset: "arena-synthetic-v1" | "address-selection-v1" = "arena-synthetic-v1",
) {
  signal.throwIfAborted();
  if (
    !["arena-synthetic-v1", "address-selection-v1"].includes(dataset) ||
    !Number.isSafeInteger(seed) ||
    seed < 0 ||
    seed > 2147483647 ||
    !methods.length ||
    methods.length > strategies.length ||
    new Set(methods).size !== methods.length ||
    !methods.every((m) => strategies.includes(m))
  )
    throw Error("Invalid benchmark settings");
  const selection = dataset === "address-selection-v1";
  const cases: readonly Family[] = selection ? ["address"] : families;
  const rows: Row[] = [];
  const start = performance.now();
  const browser = await chromium.launch({ chromiumSandbox: true });
  const coldLaunchMs = Math.round(performance.now() - start);
  try {
    for (const strategy of methods)
      for (const family of cases)
        for (const variant of variants) {
          signal.throwIfAborted();
          rows.push(
            family === "address"
              ? await fixturePair(variant, (targets) =>
                  trial(
                    (steps, inner) => replay(browser, targets, steps, inner),
                    family,
                    variant,
                    strategy,
                    seed,
                    signal,
                  ),
                )
              : await trial(
                  (steps, inner) =>
                    replayComponent(browser, family, variant, steps, inner),
                  family,
                  variant,
                  strategy,
                  seed,
                  signal,
                ),
          );
          if (browser.contexts().length)
            throw Error("Benchmark leaked browser contexts");
        }
  } finally {
    await browser.close();
  }
  return {
    version: 1,
    dataset,
    seed,
    budgets: selection ? selectionBudgets : componentBudgets,
    environment: {
      platform: platform(),
      arch: arch(),
      node: process.version,
      chromium: browser.version(),
    },
    coldLaunchMs,
    browserWallMs: Math.round(performance.now() - start),
    nodePeakKiB: process.resourceUsage().maxRSS,
    summary: Object.fromEntries(
      methods.map((m) => [m, summarize(rows.filter((r) => r.strategy === m))]),
    ),
    rows,
  };
}
type Report = Awaited<ReturnType<typeof runArena>>;
export function arenaExitCode(report: Report) {
  const total = summarize(report.rows);
  if (total.errors) return 3;
  if (total.falsePositives || total.misses || total.wrongSignatures) return 1;
  if (total.inconclusive) return 4;
  return 0;
}
export function arenaMarkdown(report: Report) {
  const { environment, seed, rows, summary } = report;
  return [
    `## Synthetic components · ${report.dataset}`,
    "",
    `Seed ${seed} on ${environment.platform} ${environment.arch}, Node ${environment.node}, Chromium ${environment.chromium}.`,
    `One browser, ${report.browserWallMs} ms including ${report.coldLaunchMs} ms to launch. Peak Node RSS ${report.nodePeakKiB} KiB.`,
    `Maximum per trial is ${report.budgets.states} paired states, ${report.budgets.transitions} transitions, depth ${report.budgets.depth} and ${report.budgets.wallSeconds} seconds.`,
    "",
    "| Strategy | Positive hits | Clean | Benign alarms | Misses | Wrong signature | Inconclusive | Errors | Stable replays | p50/p95/p99 ms |",
    "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |",
    ...Object.entries(summary).map(
      ([name, s]) =>
        `| ${name} | ${s.truePositives}/${s.positives} | ${s.clean}/${s.controls} | ${s.benignFalsePositives}/${s.benign} | ${s.misses} | ${s.wrongSignatures} | ${s.inconclusive} | ${s.errors} | ${s.stableReplays}/${s.replays} | ${s.durationsMs.p50}/${s.durationsMs.p95}/${s.durationsMs.p99} |`,
    ),
    "",
    "| Strategy | Component | Variant | Result | Stop | States | Transitions | First mismatch ms | Total ms | Trace bytes |",
    "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |",
    ...rows.map(
      (r) =>
        `| ${r.strategy} | ${r.family} | ${r.variant} | ${r.verdict} | ${r.reason} | ${r.states} | ${r.transitions} | ${r.firstMismatchMs ?? "—"} | ${r.ms} | ${r.traceBytes} |`,
    ),
    "",
  ].join("\n");
}

if (import.meta.main) {
  const abort = new AbortController();
  process.once("SIGINT", () => abort.abort());
  const report = await runArena(abort.signal);
  console.log(JSON.stringify(report));
  process.exitCode = arenaExitCode(report);
}
