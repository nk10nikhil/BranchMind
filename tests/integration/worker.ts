import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { test } from "node:test";
import { fixturePair } from "../../fixtures/combobox/pair.ts";
import { usingBrowser } from "../../apps/cli/run.ts";
import { defaults } from "../../packages/config/index.ts";
import { documentFor } from "../../fixtures/combobox/server.ts";
import { digest } from "../../packages/diff/compare.ts";
import { stepsOf } from "../../packages/diff/confirm.ts";
import { analyze, type Report } from "../../packages/replay/analyze.ts";

const worker = resolve("apps/cli/worker.ts");
const base = digest(documentFor("base"));
const broken = digest(documentFor("broken"));
const fixed = digest(documentFor("fixed"));
const revisions = {
  baseSha: base.slice(0, 40),
  headSha: broken.slice(0, 40),
  fixedSha: fixed.slice(0, 40),
};
const job = {
  runId: "worker-test",
  seed: 42,
  budget: 90,
  baseSha: revisions.baseSha,
  headSha: revisions.headSha,
};
function invoke(cwd: string, input?: object) {
  return spawnSync(
    process.execPath,
    [worker, ...(input ? [] : ["--revisions"])],
    {
      cwd,
      encoding: "utf8",
      timeout: 95000,
      input: input ? `${JSON.stringify(input)}\n` : undefined,
    },
  );
}

test("worker advertises only bundled revisions and rejects unknown comparisons", async () => {
  const cwd = await mkdtemp(join(tmpdir(), "branchmind-pins-"));
  try {
    const result = invoke(cwd);
    assert.equal(result.status, 0, result.stderr);
    assert.deepEqual(JSON.parse(result.stdout), revisions);
    for (const input of [
      { ...job, headSha: revisions.baseSha },
      { ...job, headSha: "0".repeat(40) },
      { ...job, baseSha: revisions.fixedSha },
      { ...job, scope: "unknown" },
    ]) {
      const rejected = invoke(cwd, input);
      assert.equal(rejected.status, 3);
      assert.equal(rejected.stdout, "");
      assert.match(rejected.stderr, /Local fixture job rejected or failed/);
    }
  } finally {
    await rm(cwd, { recursive: true, force: true });
  }
});

test("selection coverage is opt-in and passes only a fully exhausted fixed build", async () => {
  const cwd = await mkdtemp(join(tmpdir(), "branchmind-worker-"));
  const run = async (input: object, verdict: string, head: string) => {
    const result = invoke(cwd, input);
    assert.equal(result.status, 0, result.stderr);
    const receipt = JSON.parse(result.stdout);
    assert.equal(receipt.verdict, verdict);
    assert.match(receipt.reportId, /^[0-9a-f-]{36}$/);
    const report: Report = JSON.parse(
      await readFile(
        join(cwd, ".branchmind", receipt.reportId, "run.json"),
        "utf8",
      ),
    );
    assert.deepEqual(report.revisions, [base, head]);
    return report;
  };
  try {
    const general = await run(job, "regression", broken);
    assert.equal("scope" in general, false);
    assert.equal(general.classification, "confirmed");
    assert.ok(general.finding?.diff.signature);
    const replay = {
      browser: general.browser,
      signature: general.finding.diff.signature,
      steps: stepsOf(general.finding.minimal),
    };
    const corrected = { ...job, headSha: revisions.fixedSha };
    const changed = await run({ ...corrected, replay }, "incomplete", fixed);
    assert.equal(changed.stats.reason, "signature-changed");
    assert.equal("scope" in changed, false);

    const scope = "selection-v1";
    const regression = await run({ ...job, scope }, "regression", broken);
    assert.equal(regression.scope, scope);
    assert.equal(regression.classification, "confirmed");
    assert.equal(regression.finding?.diff.signature, replay.signature);
    assert.equal(regression.finding?.attempts.length, 3);

    const pinned = await run({ ...job, scope, replay }, "regression", broken);
    assert.equal(pinned.scope, scope);
    assert.equal(pinned.stats.reason, "replayed");
    assert.equal(pinned.stats.transitions, replay.steps.length);

    const pass = await run({ ...corrected, scope }, "passed", fixed);
    assert.equal(pass.scope, scope);
    assert.equal(pass.classification, "passed");
    assert.equal(pass.stats.reason, "exhausted");
    assert.equal(pass.stats.states, 43);
    assert.equal(pass.stats.transitions, 168);
    assert.equal(pass.stats.remaining, 0);
    assert.equal(pass.stats.untested, 0);
    assert.equal(pass.stats.depthStops, 0);
    assert.equal(pass.stats.pruned, 0);
    assert.equal(pass.finding, null);
  } finally {
    await rm(cwd, { recursive: true, force: true });
  }
});

test("selection budget exhaustion cannot certify the corrected build", async () => {
  const constrained = {
    ...defaults,
    budgets: { ...defaults.budgets, states: 12 },
  };
  const report = await usingBrowser((browser) =>
    fixturePair("fixed", (targets) =>
      analyze(
        browser,
        targets,
        constrained,
        undefined,
        undefined,
        "selection-v1",
      ),
    ),
  );
  assert.equal(report.scope, "selection-v1");
  assert.equal(report.classification, "incomplete");
  assert.equal(report.stats.reason, "states");
  assert.equal(report.stats.states, 12);
  assert.ok(report.stats.remaining > 0);
});
