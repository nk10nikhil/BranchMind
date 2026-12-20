import { test } from "node:test";
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { defaults } from "../../packages/config/index.ts";
import { fixturePair } from "../../fixtures/combobox/pair.ts";
import { replay } from "../../packages/replay/pair.ts";
import { search } from "../../packages/explorer/search.ts";
import { compare } from "../../packages/diff/compare.ts";
test("independent discovery reaches submitted identity mismatch", async () => {
  const browser = await chromium.launch({ chromiumSandbox: true });
  try {
    const result = await fixturePair("broken", (t) =>
      search((steps) => replay(browser, t, steps), defaults),
    );
    const { found, ...stats } = result;
    assert.ok(found);
    const diff = compare(found);
    console.log(
      JSON.stringify({
        ...stats,
        review: undefined,
        graph: stats.graph.map((g) => g.action),
        diff,
      }),
    );
    assert.equal(diff.expected?.id, "city-202");
    assert.equal(diff.actual?.id, "city-101");
    assert.equal(diff.divergence, 4);
    assert.ok(result.transitions <= defaults.budgets.transitions);
  } finally {
    await browser.close();
  }
});
