import {
  contextOptions,
  Session,
} from "../../packages/scheduler-browser/session.ts";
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

test("native dialogs cannot disappear from a passing trace", async () => {
  const browser = await chromium.launch({ chromiumSandbox: true });
  try {
    await fixturePair("fixed", async (targets) => {
      const context = await browser.newContext(contextOptions);
      try {
        const page = await context.newPage();
        const session = new Session(page, targets.base, targets.data, [
          targets.documents[0],
        ]);
        await session.open(context);
        await page.evaluate(() => window.alert("test message"));
        await assert.rejects(session.frame(null), /Unsupported native dialog/);
      } finally {
        await context.close();
      }
    });
  } finally {
    await browser.close();
  }
});
