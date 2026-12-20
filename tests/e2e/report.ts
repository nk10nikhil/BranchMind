import { chromium } from "playwright";
import { AxeBuilder } from "@axe-core/playwright";
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { mkdir, readFile } from "node:fs/promises";
import { unzipSync } from "fflate";
import { save, demo } from "../../apps/cli/run.ts";
const dir = process.argv[2] ?? (await save(await demo())).path;
const browser = await chromium.launch({ chromiumSandbox: true });
const shots = ".branchmind/screens";
const errors: string[] = [];
try {
  await mkdir(shots, { recursive: true });
  const context = await browser.newContext({
    acceptDownloads: true,
    serviceWorkers: "block",
  });
  const page = await context.newPage();
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => {
    if (m.type() === "error") errors.push(m.text().slice(0, 300));
  });
  page.on("request", (req) => {
    if (!req.url().startsWith("file:") && !req.url().startsWith("data:"))
      errors.push("External request");
  });
  await page.goto(pathToFileURL(dir + "/report.html").href);
  assert.deepEqual(errors, []);
  assert.match(
    await page.locator("h1").innerText(),
    /Dehradun submitted instead of Delhi/,
  );
  const findings = new Set<string>();
  for (const width of [1280, 360, 768, 1600]) {
    await page.setViewportSize({ width, height: 900 });
    for (const theme of ["light", "dark"]) {
      await page.selectOption("#theme", theme);
      await page.screenshot({
        path: `${shots}/${width}-${theme}.png`,
        fullPage: true,
      });
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        `overflow at ${width}`,
      );
      const result = await new AxeBuilder({ page })
        .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"])
        .analyze();
      for (const v of result.violations)
        for (const n of v.nodes)
          findings.add(`${v.id} ${n.target} ${n.failureSummary}`);
    }
    if (width === 360) {
      await page.click("#showCandidate");
      assert.equal(await page.locator("#base").isVisible(), false);
      await page.click("#showBase");
    }
  }
  assert.deepEqual([...findings], []);
  await page.locator("#jump").focus();
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowRight");
  assert.match(await page.locator("#step").innerText(), /6 \/ 6/);
  assert.match(
    await page.locator("#candidate").innerText(),
    /Submitted · Dehradun/,
  );
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("Control+k");
  assert.ok(await page.locator("#palette").isVisible());
  await page.keyboard.press("Escape");
  await page.click("#jump");
  assert.match(await page.locator("#step").innerText(), /4 \/ 6/);
  await page.selectOption("#sequence", "original");
  await page.selectOption("#speed", "2");
  await page.click("#play");
  await page.waitForFunction(
    () => document.getElementById("step")?.textContent === "Step 6 / 6",
  );
  await page.click("#details");
  assert.match(await page.locator("#metadata").innerText(), /Chromium/);
  await page.keyboard.press("Escape");
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page.click("#export"),
  ]);
  const files = unzipSync(await readFile(await download.path()));
  assert.ok(files["regression.spec.ts"] && files["manifest.json"]);
  assert.deepEqual(errors, []);
  console.log(
    "Eight responsive/theme checks, axe, keyboard replay and ZIP download passed",
  );
} finally {
  await browser.close();
}
