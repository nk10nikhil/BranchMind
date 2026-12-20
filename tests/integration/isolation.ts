import { test } from "node:test";
import { strict as assert } from "node:assert";
import { chromium } from "playwright";
import { fixturePair } from "../../fixtures/combobox/pair.ts";
import { replay } from "../../packages/replay/pair.ts";
test("pin both builds, reject uncaused responses and dispose sibling contexts", async () => {
  const browser = await chromium.launch({ chromiumSandbox: true });
  try {
    await fixturePair("broken", async (targets) => {
      await assert.rejects(
        replay(
          browser,
          {
            ...targets,
            documents: [targets.documents[0], targets.documents[0]],
          },
          [],
        ),
      );
      assert.equal(browser.contexts().length, 0);
      await assert.rejects(
        replay(browser, targets, [{ kind: "release", id: "de#1" }]),
        /Uncaused/,
      );
      assert.equal(browser.contexts().length, 0);
    });
  } finally {
    await browser.close();
  }
});
