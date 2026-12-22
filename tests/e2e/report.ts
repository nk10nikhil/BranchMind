import { chromium } from "playwright";
import { AxeBuilder } from "@axe-core/playwright";
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { unzipSync } from "fflate";
import type { Report } from "../../packages/replay/analyze.ts";
import { render } from "../../packages/report-ui/render.ts";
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
  await page.goto(pathToFileURL(`${dir}/report.html`).href);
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
  for (const attempt of [1, 2, 3]) {
    await page.selectOption("#sequence", { label: `Confirmation ${attempt}` });
    assert.equal(await page.locator("#step").textContent(), "Step 4 / 6");
    assert.match(await page.locator("#assertion").innerText(), /city-101/);
  }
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
  await page.reload();
  for (const width of [1280, 768, 1600, 360]) {
    await page.setViewportSize({ width, height: 900 });
    const sizes = () =>
      page
        .locator("body, h1, #step, #timeline button, #play, #jump")
        .evaluateAll((nodes) =>
          nodes.map((node) =>
            Number.parseFloat(getComputedStyle(node).fontSize),
          ),
        );
    await page.evaluate(() =>
      document.documentElement.style.removeProperty("font-size"),
    );
    const original = await sizes();
    await page.evaluate(() => {
      document.documentElement.style.fontSize = "200%";
    });
    assert.deepEqual(
      await sizes(),
      original.map((size) => 2 * size),
    );
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      `overflow with 200% text at ${width}`,
    );
    const clipped = await page
      .locator("button, a, .toolbar, .stage, #timeline, .playback")
      .evaluateAll((nodes) =>
        nodes
          .filter(
            (n) =>
              n.scrollWidth > n.clientWidth + 1 ||
              n.scrollHeight > n.clientHeight + 1,
          )
          .map((n) => n.id || n.className),
      );
    assert.deepEqual(
      clipped,
      [],
      `clipped with 200% text at ${width}: ${clipped}`,
    );
    await page.screenshot({
      path: `${shots}/${width}-text-200.png`,
      fullPage: true,
    });
  }
  await page.emulateMedia({ reducedMotion: "reduce", forcedColors: "active" });
  await page.reload();
  const press = (key: string) => page.keyboard.press(key);
  async function tab(target: string) {
    await press("Tab");
    assert.ok(
      await page.locator(`${target}:focus-visible`).isVisible(),
      `Expected visible keyboard focus on ${target}`,
    );
    const outline = await page
      .locator(target)
      .evaluate((el) => getComputedStyle(el).outlineStyle);
    assert.notEqual(outline, "none");
  }
  await tab("#commands");
  await press("Enter");
  assert.ok(await page.getByRole("dialog", { name: "Commands" }).isVisible());
  await press("Escape");
  await tab("#theme");
  await tab("#copy");
  await tab("#export");
  await tab("#sequence");
  await press("ArrowDown");
  assert.equal(await page.locator("#sequence").inputValue(), "original");
  await press("ArrowUp");
  assert.equal(await page.locator("#sequence").inputValue(), "minimal");
  await tab("#details");
  await press("Enter");
  assert.ok(
    await page.getByRole("dialog", { name: "Run details" }).isVisible(),
  );
  await press("Escape");
  for (let i = 0; i <= 6; i++) {
    const selector = `#timeline button:nth-child(${i + 1})`;
    await tab(selector);
    await press("Enter");
    assert.equal(
      await page.locator(selector).getAttribute("aria-current"),
      "true",
    );
    assert.equal(await page.locator("#step").textContent(), `Step ${i} / 6`);
  }
  await press("ArrowLeft");
  await press("Space");
  assert.equal(await page.locator("#step").textContent(), "Step 5 / 6");
  assert.ok(
    await page
      .locator('#timeline [aria-current="true"]:focus-visible')
      .isVisible(),
  );
  await press("ArrowRight");
  await tab("#showBase");
  await press("Enter");
  assert.ok(await page.locator("#base").isVisible());
  await tab("#showCandidate");
  await press("Space");
  assert.ok(await page.locator("#candidate").isVisible());
  await tab("#prev");
  for (let i = 0; i < 6; i++) await press("Enter");
  assert.ok(await page.locator("#prev").isDisabled());
  await press("Enter");
  assert.ok(await page.locator("#prev:focus-visible").isVisible());
  assert.equal(await page.locator("#step").textContent(), "Step 0 / 6");
  await tab("#play");
  await press("Space");
  assert.equal(await page.locator("#play").textContent(), "Pause");
  await press("Space");
  assert.equal(await page.locator("#play").textContent(), "Play");
  await tab("#next");
  for (let i = 0; i < 6; i++) await press("Enter");
  assert.ok(await page.locator("#next").isDisabled());
  await press("Enter");
  assert.ok(await page.locator("#next:focus-visible").isVisible());
  assert.equal(await page.locator("#step").textContent(), "Step 6 / 6");
  await tab("#speed");
  await press("End");
  assert.equal(await page.locator("#speed").inputValue(), "2");
  await tab("#jump");
  await press("Enter");
  assert.equal(await page.locator("#step").textContent(), "Step 4 / 6");
  for (const selector of [
    '#timeline [aria-current="true"]',
    "#showCandidate",
  ]) {
    assert.equal(
      await page
        .locator(selector)
        .evaluate((el) => getComputedStyle(el).textDecorationLine),
      "underline",
    );
  }
  // Chromium's full-page capture can repaint using the default palette.
  await page.locator("#replay").scrollIntoViewIfNeeded();
  await page.screenshot({ path: `${shots}/360-forced-colors.png` });
  await page.locator("#jump").hover();
  await page.mouse.down();
  assert.deepEqual(
    await page.locator("#jump").evaluate((el) => {
      const style = getComputedStyle(el);
      return [style.transform, style.transitionDuration];
    }),
    ["none", "0s"],
  );
  await page.mouse.up();
  // Build an inconsistent report from owned fixture observations. The
  // retained sequence, a matching replay and a drifted recheck must never
  // share a highlight, event cursor or submission assertion.
  const report: Report = JSON.parse(await readFile(`${dir}/run.json`, "utf8"));
  const f = report.finding;
  assert.ok(f);
  report.classification = "flaky";
  f.classification = "flaky";
  f.failedRecheck = structuredClone(f.minimal);
  const start = f.failedRecheck.candidate[0];
  assert.ok(start);
  start.state.active = "Other";
  f.attempts[1] = { base: f.original.base, candidate: f.original.base };
  const flaky = `${shots}/inconsistent.html`;
  await writeFile(flaky, await render(report, "synthetic"));
  await page.goto(pathToFileURL(flaky).href);
  assert.equal(await page.locator("#export").isVisible(), false);
  assert.equal(
    await page.locator("h1").innerText(),
    "Results varied across replays",
  );
  assert.match(await page.locator("#summary").innerText(), /final recheck/);
  await page.selectOption("#sequence", { label: "Confirmation 2" });
  assert.equal(await page.locator("#timeline .different").count(), 0);
  assert.equal(await page.locator("#jump").isDisabled(), true);
  assert.doesNotMatch(await page.locator("#assertion").innerText(), /city-101/);
  await page.selectOption("#sequence", { label: "Final recheck" });
  assert.equal(await page.locator("#step").textContent(), "Step 0 / 6");
  assert.equal(await page.locator("#jump").isDisabled(), false);
  await page.selectOption("#sequence", "original");
  assert.equal(await page.locator("#step").textContent(), "Step 4 / 6");
  assert.deepEqual(errors, []);
  console.log(
    "Eight responsive/theme checks, axe, 200% text, forced colors, reduced motion, keyboard replay and ZIP download passed",
  );
} finally {
  await browser.close();
}
