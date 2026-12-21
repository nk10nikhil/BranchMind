import { writeFile } from "node:fs/promises";
import { variants } from "../../fixtures/combobox/server.ts";
import { defaults } from "../../packages/config/index.ts";
import {
  arenaMarkdown,
  runArena,
  arenaExitCode,
} from "../../packages/benchmarks/arena.ts";
import { demo, evidenceRoot } from "./run.ts";
export async function benchmark(signal: AbortSignal) {
  const results = [];
  for (const variant of variants) {
    const start = performance.now();
    try {
      const r = await demo(signal, variant, {
        ...defaults,
        budgets: { ...defaults.budgets, states: 12 },
      });
      results.push({
        variant,
        expected: variant === "broken",
        verdict: r.classification,
        ms: Math.round(performance.now() - start),
        transitions: r.transitions,
        states: r.stats.states,
        bytes: Buffer.byteLength(JSON.stringify(r)),
        browser: r.browser,
        reason: r.stats.reason,
      });
    } catch {
      signal.throwIfAborted();
      results.push({
        variant,
        verdict: "error",
        ms: Math.round(performance.now() - start),
      });
    }
  }
  const arena = await runArena(signal);
  const output = {
    version: 2,
    dataset: defaults.dataset,
    seed: 42,
    results,
    arena,
  };
  await evidenceRoot();
  const file = `.branchmind/benchmark-${Date.now()}`;
  await writeFile(`${file}.json`, JSON.stringify(output, null, 2), {
    mode: 0o600,
    flag: "wx",
  });
  await writeFile(
    `${file}.md`,
    [
      "# Synthetic comparison",
      "| Build | Verdict | ms |",
      "|---|---|---|",
      ...results.map((r) => `| ${r.variant} | ${r.verdict} | ${r.ms} |`),
      "",
      arenaMarkdown(arena),
    ].join("\n"),
    { flag: "wx", mode: 0o600 },
  );
  const code = arenaExitCode(arena);
  if (code === 3 || results.some((r) => r.verdict === "error"))
    process.exitCode = 3;
  else if (
    code === 1 ||
    results.some(
      (r) =>
        (r.verdict === "confirmed" && !r.expected) ||
        (r.verdict === "passed" && r.expected),
    )
  )
    process.exitCode = 1;
  else if (
    code === 4 ||
    results.some((r) => !["confirmed", "passed"].includes(r.verdict))
  )
    process.exitCode = 4;
  return { ...output, file };
}
