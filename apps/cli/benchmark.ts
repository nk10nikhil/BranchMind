import { writeFile } from "node:fs/promises";
import { defaults } from "../../packages/config/index.ts";
import {
  arenaMarkdown,
  runArena,
  arenaExitCode,
} from "../../packages/benchmarks/arena.ts";
import { evidenceRoot } from "./run.ts";
export async function benchmark(signal: AbortSignal) {
  const address = await runArena(
    signal,
    undefined,
    defaults.seed,
    "address-selection-v1",
  );
  const results = address.rows
    .filter((row) => row.strategy === "priority")
    .map((row) => ({
      variant: row.variant,
      expected: row.variant === "broken",
      verdict: row.verdict,
      ms: row.ms,
      transitions: row.transitions,
      states: row.states,
      bytes: row.traceBytes,
      browser: address.environment.chromium,
      reason: row.reason,
    }));
  const arena = await runArena(signal);
  const output = {
    version: 3,
    dataset: defaults.dataset,
    seed: defaults.seed,
    results,
    address,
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
      "",
      "Address selection covers distinct edits, causal deliveries and one keyboard or pointer submission after responses settle. The unrestricted editing grammar remains outside this benchmark.",
      "",
      arenaMarkdown(address),
      arenaMarkdown(arena),
    ].join("\n"),
    { flag: "wx", mode: 0o600 },
  );
  const codes = [arenaExitCode(address), arenaExitCode(arena)];
  process.exitCode = codes.includes(3)
    ? 3
    : codes.includes(1)
      ? 1
      : codes.includes(4)
        ? 4
        : 0;
  return { ...output, file };
}
