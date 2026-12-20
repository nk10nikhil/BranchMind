import { chromium } from "playwright";
import { readFile } from "node:fs/promises";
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
  if (process.platform === "linux") {
    const client = await browser.newBrowserCDPSession();
    const { processInfo } = await client.send("SystemInfo.getProcessInfo");
    const renderers = processInfo.filter((p) => p.type === "renderer");
    assert.ok(renderers.length > 0);
    for (const renderer of renderers) {
      const status = await readFile(`/proc/${renderer.id}/status`, "utf8");
      assert.match(status, /^NoNewPrivs:\s+1$/m);
      assert.match(status, /^Seccomp:\s+2$/m);
      assert.match(status, /^CapEff:\s+0+$/m);
    }
  }
  console.log("Sandboxed browser smoke OK", browser.version());
} finally {
  await browser.close();
}
