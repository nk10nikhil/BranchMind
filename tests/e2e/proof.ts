import assert from "node:assert/strict";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { chromium } from "playwright";
import { defaults } from "../../packages/config/index.ts";
import { fixturePair } from "../../fixtures/combobox/pair.ts";
import { analyze } from "../../packages/replay/analyze.ts";
import { stepsOf } from "../../packages/diff/confirm.ts";
import { exportBundle } from "../../packages/codegen/index.ts";
import { prove } from "./export.ts";
const browser = await chromium.launch({ chromiumSandbox: true });
const root = await mkdtemp(join(tmpdir(), "branchmind-e2e-"));
try {
  const report = await fixturePair("broken", (t) =>
    analyze(browser, t, defaults),
  );
  const f = report.finding;
  assert.ok(f?.diff.expected);
  assert.equal(f.classification, "confirmed");
  assert.equal(f.attempts.length, 3);
  assert.equal(f.diff.divergence, 4);
  const steps = stepsOf(f.minimal);
  assert.equal(steps.length, 6);
  const path = join(root, "bundle");
  await exportBundle(path, steps, f.diff.expected.id, report.seed);
  const proof = await prove(path);
  console.log(
    JSON.stringify({
      searchMs: report.stats.searchMs,
      ms: report.ms,
      transitions: report.transitions,
      attempts: f.attempts.length,
      reductions: f.reductions,
      steps,
      proof,
    }),
  );
} finally {
  await browser.close();
  await rm(root, { force: true, recursive: true });
}
