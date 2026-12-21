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
  let selectedRun = "";
  const review = page.getByRole("region", { name: "Finding review" });
  for (const a of ["alice", "bob", "vera", "ruth", "erin"]) {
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
      await click(selectedRun);
      await page
        .getByText("completed · blocking · 90s limit", { exact: true })
        .waitFor();
      assert.equal(await page.getByText("Download replay").count(), 0);
      assert.equal(await review.count(), 0);
    } else if (a === "ruth" || a === "erin") {
      await click(selectedRun);
      await review.getByText("alice · accepted").waitFor();
      if (a === "ruth") {
        assert.equal(await page.getByText("+ New comparison").count(), 0);
        await review
          .getByRole("combobox", { name: "Decision", exact: true })
          .selectOption("unresolved");
        await review
          .getByLabel("Reason")
          .fill("Reproduce on a corrected fixture");
        await click("Save decision");
        await review.getByText("Unresolved", { exact: true }).waitFor();
      } else {
        assert.equal(await review.getByLabel("Reason").count(), 0);
        assert.equal(await review.getByText("Save decision").count(), 0);
      }
      await review.getByText("ruth · unresolved").waitFor();
      assert.equal(await review.locator(".decision").count(), 2);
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
      const file = resolve(".branchmind/screens", `${a}.html`);
      await download.saveAs(file);
      const other = await context.newPage();
      await other.goto(pathToFileURL(file).href);
      assert.match(
        await other.locator("h1").innerText(),
        /Dehradun submitted instead of Delhi/,
      );
      await other.close();
      await review
        .getByRole("heading", { name: "Dehradun submitted instead of Delhi" })
        .waitFor();
      await review.getByText("Unresolved", { exact: true }).waitFor();
      await review.getByLabel("Accept for").selectOption("3600");
      await review
        .getByLabel("Reason")
        .fill("Review fixture data with the team");
      await click("Save decision");
      await review.getByText("Accepted", { exact: true }).waitFor();
      await review.getByText(`${a} · accepted`).waitFor();
      await page
        .getByText("completed · blocking · 90s limit", { exact: true })
        .waitFor();
      if (a === "alice") {
        selectedRun = await page.locator("tr.chosen button").innerText();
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
          .getByText("finding.accepted", { exact: true })
          .first()
          .waitFor();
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
    "Two real synthetic organization runs and downloads, cancellation, scoped review, reopening, reviewer, engineer and viewer permissions and eight dashboard layouts passed",
  );
} finally {
  await browser.close();
}
