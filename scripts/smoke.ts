import { chromium } from "playwright";
import assert from "node:assert/strict";
const browser = await chromium.launch({
  chromiumSandbox: true,
  channel: process.env.BM_EDGE === "1" ? "msedge" : undefined,
});
try {
  const page = await browser.newPage({ serviceWorkers: "block" });
  await page.setContent("<button>Verify</button>");
  await page.getByRole("button", { name: "Verify" }).click();
  assert.equal(
    await page.evaluate(() => document.activeElement?.tagName),
    "BUTTON",
  );
  console.log("Sandboxed browser smoke OK", browser.version());
} finally {
  await browser.close();
}
