import { test } from "node:test";
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { snapshot } from "../../packages/snapshot/read.ts";
import { contextOptions } from "../../packages/scheduler-browser/session.ts";

test("synthetic semantic controls, password exclusion and unsupported coverage", async () => {
  const browser = await chromium.launch({ chromiumSandbox: true });
  try {
    const page = await browser.newPage(contextOptions);
    const observe = () => snapshot(page, [], 0, "test");
    const sink = '<output data-sink="test"></output>';
    await page.setContent(`
 <input type="password" aria-label="private-label" value="synthetic-secret">
 <label for="apply">Apply changes</label><input id="apply" type="checkbox" checked>
 <span id="choice">Primary</span><button aria-labelledby="choice">ignored</button>
 <div aria-disabled="true"><button>Unavailable</button></div>
 <dialog open aria-label="Settings"></dialog>
 <select aria-label="Delivery"><option>First</option><option selected>Second</option></select>
 <button aria-hidden="true">Hidden</button>
 <textarea>synthetic-secret</textarea>
 <div role="group"><span>Tools</span><span contenteditable>synthetic-secret</span></div>
 ${sink}`);
    await page.locator('input[type="password"]').focus();
    const first = await observe();
    assert.equal(first.active, null);
    assert.doesNotMatch(
      JSON.stringify(first),
      /synthetic-secret|private-label|Hidden/,
    );
    const field = (name: string) => first.controls.find((c) => c.name === name);
    assert.equal(field("Apply changes")?.role, "checkbox");
    assert.equal(field("Apply changes")?.checked, "true");
    assert.equal(field("Primary")?.role, "button");
    assert.equal(field("Unavailable")?.disabled, true);
    assert.equal(field("Settings")?.role, "dialog");
    assert.equal(field("Delivery")?.role, "combobox");
    assert.equal(field("Second")?.selected, "true");
    await page.getByRole("checkbox").uncheck();
    assert.equal(
      (await observe()).controls.find((c) => c.role === "checkbox")?.checked,
      "false",
    );
    for (const [markup, reason] of [
      [sink, /ambiguous observable sink/],
      ["<canvas></canvas>", /canvas/],
      ["<iframe></iframe>", /frame/],
      ['<input type="file">', /upload/],
      ["<button>item</button>".repeat(101), /control limit/],
    ] as const) {
      await page.setContent(markup + sink);
      await assert.rejects(observe(), reason);
    }
  } finally {
    await browser.close();
  }
});
