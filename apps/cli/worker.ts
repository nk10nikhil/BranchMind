import { z } from "zod";
import { documentFor } from "../../fixtures/combobox/server.ts";
import { digest } from "../../packages/diff/compare.ts";
import { defaults } from "../../packages/config/index.ts";
import type { Progress } from "../../packages/explorer/search.ts";
import { analyze } from "../../packages/replay/analyze.ts";
import { fixturePair } from "../../fixtures/combobox/pair.ts";
import { actionSchema } from "../../packages/codegen/manifest.ts";
import { save, usingBrowser } from "./run.ts";
const revisions = {
  baseSha: digest(documentFor("base")).slice(0, 40),
  headSha: digest(documentFor("broken")).slice(0, 40),
  fixedSha: digest(documentFor("fixed")).slice(0, 40),
};
const job = z.strictObject({
  runId: z.string().regex(/^[a-zA-Z0-9_-]{1,100}$/),
  seed: z.int().min(0).max(2147483647),
  budget: z.int().min(1).max(600),
  baseSha: z.literal(revisions.baseSha),
  headSha: z.literal([revisions.headSha, revisions.fixedSha]),
  scope: z.literal("selection-v1").optional(),
  replay: z
    .strictObject({
      browser: z.string().min(1).max(64),
      signature: z.string().regex(/^[a-f0-9]{64}$/),
      steps: z.array(actionSchema).min(1).max(defaults.budgets.depth),
    })
    .optional(),
});
function progressWriter() {
  let next = 0,
    previous = -1,
    sent = 0;
  return ({ graph, transitions, pruned }: Progress, final = false) => {
    // Reserve the last two lines for the final snapshot and job receipt.
    if (
      transitions === previous ||
      (!final && (sent >= 1203 || performance.now() < next))
    )
      return;
    if (graph.length > 250 || transitions > 1500)
      throw Error("Progress budget exceeded");
    const nodes = graph.map(({ from, action, difference }) => ({
      from,
      action: action?.kind ?? "start",
      difference,
    }));
    console.log(JSON.stringify({ transitions, pruned, nodes }));
    sent++;
    previous = transitions;
    next = performance.now() + 500;
  };
}
async function main() {
  if (process.argv[2] === "--revisions") return revisions;
  let line = "";
  for await (const chunk of process.stdin) {
    line += chunk;
    if (Buffer.byteLength(line) > 4096) throw Error("Job too large");
    if (line.includes("\n")) break;
  }
  const { seed, budget, headSha, replay, scope } = job.parse(JSON.parse(line));
  const variant = headSha === revisions.fixedSha ? "fixed" : "broken";
  const start = performance.now();
  const config = {
    ...defaults,
    seed,
    budgets: { ...defaults.budgets, wallSeconds: budget },
  };
  const progress =
    process.env.BM_PROGRESS === "1" ? progressWriter() : undefined;
  const { id, report } = await save(
    await usingBrowser((browser) =>
      fixturePair(variant, (targets) =>
        analyze(browser, targets, config, undefined, replay, scope, progress),
      ),
    ),
    "worker",
  );
  const units = Math.ceil((performance.now() - start) / 1000);
  if (units > budget) throw Error("Deadline exceeded");
  progress?.(
    {
      graph: report.stats.graph,
      transitions: report.transitions,
      pruned: report.stats.pruned,
    },
    true,
  );
  return {
    reportId: id,
    verdict:
      report.classification === "confirmed"
        ? "regression"
        : report.classification === "passed"
          ? "passed"
          : "incomplete",
    units,
  };
}
try {
  console.log(JSON.stringify(await main()));
} catch {
  console.error("Local fixture job rejected or failed");
  process.exitCode = 3;
}
