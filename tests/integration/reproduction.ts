import { test } from "node:test";
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { fixturePair } from "../../fixtures/combobox/pair.ts";
import { defaults } from "../../packages/config/index.ts";
import { stepsOf } from "../../packages/diff/confirm.ts";
import { analyze } from "../../packages/replay/analyze.ts";

test("pinned reproduction runs only the minimized path and refuses to claim clean on mismatch", async () => {
  const browser = await chromium.launch({ chromiumSandbox: true });
  try {
    await fixturePair("broken", async (targets) => {
      const original = await analyze(browser, targets, defaults);
      assert.ok(original.finding?.diff.signature);
      const pinned = {
        steps: stepsOf(original.finding.minimal),
        signature: original.finding.diff.signature,
        browser: browser.version(),
      };
      const rerun = await analyze(
        browser,
        targets,
        defaults,
        undefined,
        pinned,
      );
      assert.equal(rerun.stats.reason, "replayed");
      assert.equal(rerun.stats.transitions, pinned.steps.length);
      assert.deepEqual(rerun.finding?.original, original.finding.minimal);
      assert.equal(rerun.finding?.attempts.length, 3);
      assert.equal(rerun.classification, "confirmed");
      const changed = await analyze(browser, targets, defaults, undefined, {
        ...pinned,
        signature: "0".repeat(64),
      });
      assert.equal(changed.stats.reason, "signature-changed");
      assert.equal(changed.classification, "review");
      assert.equal(changed.finding, null);
      await assert.rejects(
        analyze(browser, targets, defaults, undefined, {
          ...pinned,
          browser: "wrong",
        }),
        /Incompatible/,
      );
      await assert.rejects(
        analyze(browser, targets, defaults, undefined, {
          ...pinned,
          steps: [],
        }),
        /Incompatible/,
      );
      await assert.rejects(
        analyze(
          browser,
          targets,
          { ...defaults, budgets: { ...defaults.budgets, depth: 1 } },
          undefined,
          pinned,
        ),
        /Incompatible/,
      );
    });
    assert.equal(browser.contexts().length, 0);
  } finally {
    await browser.close();
  }
});
