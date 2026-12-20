import { mkdir, writeFile } from "node:fs/promises";
import { variants } from "../../fixtures/combobox/server.ts";
import { defaults } from "../../packages/config/index.ts";
import { demo } from "./run.ts";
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
  const output = { version: 1, dataset: defaults.dataset, seed: 42, results };
  await mkdir(".branchmind", { recursive: true });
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
    ].join("\n"),
    { flag: "wx", mode: 0o600 },
  );
  if (results.some((r) => r.verdict === "error")) process.exitCode = 3;
  return { ...output, file };
}
