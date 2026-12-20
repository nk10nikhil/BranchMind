import { chromium } from "playwright";
import { AxeBuilder } from "@axe-core/playwright";
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { pathToFileURL } from "node:url";
import { resolve } from "node:path";
const browser = await chromium.launch({ chromiumSandbox: true });
try {
  const context = await browser.newContext({ serviceWorkers: "block" });
  const page = await context.newPage();
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => {
    if (m.type() === "error" && !m.text().includes("401"))
      errors.push(m.text().slice(0, 240));
  });
  const click = (name: string) =>
    page.getByRole("button", { name, exact: true }).click();
  await mkdir(".branchmind/screens", { recursive: true });
  await page.goto("http://127.0.0.1:3000");
  for (const a of ["alice", "bob", "vera"]) {
    await page.getByLabel("Test identity").selectOption(a);
    await click("Open workspace →");
    await page.getByRole("heading", { name: "Comparisons" }).waitFor();
    await page.getByRole("heading", { name: "Address demo" }).waitFor();
    assert.equal(
      await page
        .locator(".eyebrow")
        .innerText()
        .then((x) =>
          x.toLowerCase().includes(a === "bob" ? "boreal" : "atlas"),
        ),
      true,
    );
    if (a === "vera") {
      assert.equal(await page.getByText("+ New comparison").count(), 0);
      await page.locator("tbody button").first().click();
      assert.equal(await page.getByText("Download replay").count(), 0);
    } else {
      await click("+ New comparison");
      await click("Start comparison");
      await page
        .getByText("completed · blocking · 90s limit", { exact: true })
        .waitFor();
      await page.getByRole("listitem").last().waitFor();
      assert.equal(await page.getByRole("listitem").count(), 6);
      const [download] = await Promise.all([
        page.waitForEvent("download"),
        click("Download replay"),
      ]);
      const file = resolve(".branchmind/screens", a + ".html");
      await download.saveAs(file);
      const other = await context.newPage();
      await other.goto(pathToFileURL(file).href);
      assert.match(
        await other.locator("h1").innerText(),
        /Dehradun submitted instead of Delhi/,
      );
      await other.close();
      if (a === "alice") {
        for (const width of [360, 768, 1280, 1600]) {
          await page.setViewportSize({ width, height: 900 });
          for (const theme of ["dark", "light"]) {
            await page.getByLabel("Theme").selectOption(theme);
            await page.screenshot({
              fullPage: true,
              path: `.branchmind/screens/workspace-${width}-${theme}.png`,
            });
            assert.ok(
              await page.evaluate(
                () => document.documentElement.scrollWidth <= innerWidth,
              ),
            );
            const axe = await new AxeBuilder({ page })
              .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
              .analyze();
            assert.deepEqual(
              axe.violations.map((v) => [v.id, v.nodes.map((n) => n.target)]),
              [],
            );
          }
        }
        await page.keyboard.press("Control+k");
        await page.getByRole("dialog").waitFor();
        await page.keyboard.press("Escape");
        await click("View audit log");
        await page
          .getByText("report.requested", { exact: true })
          .first()
          .waitFor();
        await click("Hide audit log");
        await click("+ New comparison");
        await click("Start comparison");
        await click("Cancel run");
        await click("Confirm cancellation");
        await page
          .getByText("cancelled · incomplete · 90s limit", { exact: true })
          .waitFor();
      }
    }
    await click("Sign out");
  }
  assert.deepEqual(errors, []);
  console.log(
    "Two real synthetic organization runs and downloads, cancellation, viewer permissions and eight dashboard layouts passed",
  );
} finally {
  await browser.close();
}
