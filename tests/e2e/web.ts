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
  let expectedEditConflict = false;
  let absentReceipt = "";
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => {
    if (
      absentReceipt &&
      m.location().url === absentReceipt &&
      m.text().includes("404")
    )
      return;
    if (
      expectedEditConflict &&
      m.text().includes("409") &&
      m.location().url.startsWith("http://127.0.0.1:8080/v1/projects/")
    )
      return;
    if (m.type() === "error" && !m.text().includes("401"))
      errors.push(m.text().slice(0, 240));
  });
  const click = (name: string) =>
    page.getByRole("button", { name, exact: true }).click();
  await mkdir(".branchmind/screens", { recursive: true });
  await page.goto("http://127.0.0.1:3000");
  const environment = page.getByRole("radio", {
    name: "Address search · base vs. broken",
  });
  async function selectEnvironment() {
    await click("+ New comparison");
    assert.ok(
      await environment.evaluate((el) => el.matches(":required:invalid")),
    );
    await environment.focus();
    await page.keyboard.press("Space");
    assert.ok(await environment.isChecked());
  }
  const execution = page.getByRole("region", { name: "Execution progress" });
  let selectedRun = "";
  let retriedRun = "";
  const events = page.locator(".details ol");
  async function completeTimeline() {
    await events.getByText("completed", { exact: true }).waitFor();
    assert.deepEqual(await events.getByRole("listitem").allTextContents(), [
      "queued",
      "preparing",
      "exploring",
      "confirming",
      "finalizing",
      "completed",
    ]);
  }
  const review = page.getByRole("region", { name: "Finding review" });
  // Keep the two heavy workflows on separate disposable databases. Together
  // their preflights and UI actions can fill the one-minute request budget.
  const suite = process.argv[2] ?? "atlas";
  if (suite !== "atlas" && suite !== "boreal") throw Error("Unknown journey");
  for (const a of suite === "boreal"
    ? ["bob"]
    : ["alice", "vera", "ruth", "erin"]) {
    await page.getByLabel("Test identity").selectOption(a);
    await click("Open workspace →");
    await page
      .getByRole("heading", { name: "Comparisons", exact: true })
      .waitFor();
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
    await page.getByText(/Project policy v1 · 600s per run/).waitFor();
    if (a !== "alice" && a !== "bob")
      assert.equal(await page.getByText("Set run limit").count(), 0);
    if (a === "alice") {
      const target = await browser.newContext({ serviceWorkers: "block" });
      try {
        const targetPage = await target.newPage();
        await targetPage.goto("http://127.0.0.1:3000");
        await targetPage.getByLabel("Test identity").selectOption("vera");
        await targetPage
          .getByRole("button", { name: "Open workspace →" })
          .click();
        await targetPage
          .getByRole("heading", { name: "Address demo" })
          .waitFor();
        await page.setViewportSize({ width: 360, height: 800 });
        await page.getByLabel("Theme").selectOption("dark");
        await click("Team access");
        const dialog = page.getByRole("dialog", { name: "Team access" });
        const role = dialog.getByRole("combobox", {
          name: "Role for vera",
          exact: true,
        });
        await role.waitFor();
        assert.equal(await dialog.getByLabel("Role for alice").count(), 0);
        await role.selectOption("reviewer");
        await click("Cancel change");
        assert.equal(await role.inputValue(), "viewer");
        await role.selectOption("reviewer");
        await dialog.getByText(/Change vera from viewer to reviewer/).waitFor();
        assert.ok(await dialog.evaluate((e) => e.scrollWidth <= e.clientWidth));
        await page.screenshot({
          path: ".branchmind/screens/team-360-dark.png",
        });
        const result = await new AxeBuilder({ page })
          .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
          .analyze();
        assert.deepEqual(
          result.violations.map((v) => [v.id, v.nodes.map((n) => n.target)]),
          [],
        );
        await click("Confirm role change");
        await dialog
          .getByText("vera is now a reviewer.", { exact: true })
          .waitFor();
        assert.ok(
          await role.evaluate((e) => e === document.activeElement),
          "Saved role must restore focus",
        );
        await targetPage
          .getByRole("button", { name: "Refresh", exact: true })
          .click();
        await targetPage.getByLabel("Test identity").waitFor({ timeout: 5000 });
        assert.equal(
          await targetPage
            .getByRole("heading", { name: "Comparisons" })
            .count(),
          0,
        );
        await page.setViewportSize({ width: 1280, height: 900 });
        await page.screenshot({
          path: ".branchmind/screens/team-1280-dark.png",
        });
        await role.selectOption("viewer");
        await click("Confirm role change");
        await dialog
          .getByText("vera is now a viewer.", { exact: true })
          .waitFor();
        await page.keyboard.press("Escape");
        await dialog.waitFor({ state: "hidden" });
      } finally {
        await target.close();
      }
    }
    if (a === "vera") {
      assert.equal(
        await page.getByRole("region", { name: "Project offboarding" }).count(),
        0,
      );
      assert.equal(
        await page
          .getByRole("region", { name: "Organization offboarding" })
          .count(),
        0,
      );
      assert.equal(
        await page.getByRole("region", { name: "Report hold" }).count(),
        0,
      );
      assert.equal(await page.getByText("Edit project").count(), 0);
      assert.equal(await page.getByText("Team access").count(), 0);
      assert.equal(
        await page.getByRole("button", { name: "Report retention" }).count(),
        0,
      );
      assert.equal(await page.getByText("+ New comparison").count(), 0);
      const calls: string[] = [];
      await page.route("**/v1/runs/*/progress", async (route) => {
        calls.push(route.request().url());
        await route.continue();
      });
      await click(selectedRun);
      await page
        .getByText("completed · blocking · 90s limit", { exact: true })
        .waitFor();
      await completeTimeline();
      assert.equal(await execution.count(), 0);
      assert.deepEqual(calls, []);
      await page.unroute("**/v1/runs/*/progress");
      assert.equal(await page.getByText("Download replay").count(), 0);
      assert.equal(await review.count(), 0);
      assert.equal(await page.getByText("Retry run").count(), 0);
    } else if (a === "ruth" || a === "erin") {
      await click(selectedRun);
      await review.getByText("alice · accepted").waitFor();
      if (a === "ruth") {
        assert.equal(await page.getByText("Replay finding").count(), 0);
        assert.equal(await page.getByText("Retry run").count(), 0);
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
      if (a === "erin") {
        const apiOrigin = "http://127.0.0.1:8080";
        const organizations = await context.request.get(
          `${apiOrigin}/v1/organizations`,
          { maxRedirects: 0 },
        );
        assert.equal(organizations.status(), 200);
        const {
          items: [org],
        } = await organizations.json();
        const readEvidence = async () => {
          const id = new URL(page.url()).searchParams.get("run");
          assert.match(id ?? "", /^[a-f0-9-]{36}$/);
          const res = await context.request.get(
            `${apiOrigin}/v1/runs/${id}/report`,
            {
              maxRedirects: 0,
              headers: { "X-Organization-ID": org.id },
            },
          );
          assert.equal(res.status(), 200);
          return res.json();
        };
        const original = await readEvidence();
        assert.equal(original.stats.reason, "difference");
        await click("Replay finding");
        await click("Start replay");
        await page
          .getByText(`Replay of ${selectedRun}`, { exact: true })
          .waitFor();
        await page
          .getByText("completed · blocking · 90s limit", { exact: true })
          .waitFor();
        await review.getByText("Unresolved", { exact: true }).waitFor();
        assert.equal(await review.locator(".decision").count(), 0);
        const reproduced = await readEvidence();
        assert.equal(reproduced.stats.reason, "replayed");
        assert.equal(
          reproduced.stats.transitions,
          original.finding.minimal.base.length - 1,
        );
        assert.deepEqual(reproduced.finding.original, original.finding.minimal);
        assert.equal(reproduced.finding.attempts.length, 3);
        assert.equal(
          reproduced.finding.diff.signature,
          original.finding.diff.signature,
        );
        await click(selectedRun);
        await review.getByText("ruth · unresolved").waitFor();
        // Push the source past the 15-row page using real, cancelled work.
        const project = await page
          .getByLabel("Project", { exact: true })
          .inputValue();
        const headers = {
          "X-Organization-ID": org.id,
          "X-BranchMind": "1",
          Origin: "http://127.0.0.1:3000",
        };
        const revisions = await context.request.get(
          `${apiOrigin}/v1/revisions`,
          { maxRedirects: 0 },
        );
        assert.equal(revisions.status(), 200);
        const pair = await revisions.json();
        for (let i = 0; i < 15; i++) {
          const receipt = await context.request.post(
            `${apiOrigin}/v1/projects/${project}/runs`,
            {
              maxRedirects: 0,
              headers: { ...headers, "Idempotency-Key": crypto.randomUUID() },
              data: { ...pair, seed: i, budget: 90 },
            },
          );
          assert.equal(receipt.status(), 202);
          const child = await receipt.json();
          const stop = await context.request.post(
            `${apiOrigin}/v1/runs/${child.id}/cancel`,
            { maxRedirects: 0, headers },
          );
          assert.equal(stop.status(), 200);
        }
        await click("Refresh");
        await page
          .getByRole("button", { name: "Older", exact: true })
          .waitFor();
        const search = page.getByRole("search", { name: "Project history" });
        await search.getByText("More filters").click();
        await search.getByLabel("Author").fill("alice");
        await search
          .getByRole("combobox", { name: "Verdict", exact: true })
          .selectOption("blocking");
        await search
          .getByRole("combobox", { name: "Rule", exact: true })
          .selectOption("selected-city");
        await click("Search history");
        const originalRow = page
          .locator("tbody")
          .getByText(selectedRun, { exact: true });
        await originalRow.waitFor();
        assert.deepEqual(
          await page.locator("tbody tr button").allTextContents(),
          [retriedRun, selectedRun],
        );
        await page.reload();
        await originalRow.waitFor();
        assert.equal(await search.getByLabel("Author").inputValue(), "alice");
        await search.getByLabel("Search project history").fill("absent");
        await click("Search history");
        await page
          .getByText("No matching comparisons", { exact: true })
          .waitFor();
        await click("Clear filters");
        await page
          .getByRole("button", { name: "Older", exact: true })
          .waitFor();
        assert.equal(new URL(page.url()).searchParams.has("author"), false);
        await click("Older");
        await click(selectedRun);
        await review.getByText("ruth · unresolved").waitFor();
        await completeTimeline();
        // A truncated batch must never be presented as a finished timeline.
        await page.route(
          "**/v1/runs/*/events",
          async (route) => {
            const response = await route.fetch({ maxRedirects: 0 });
            const log = await response.json();
            await route.fulfill({
              response,
              json: { items: log.items.slice(0, -1) },
            });
          },
          { times: 1 },
        );
        await page.reload();
        await page
          .getByRole("heading", { name: `Run ${selectedRun}`, exact: true })
          .waitFor();
        assert.equal(
          await page
            .locator("tbody")
            .getByText(selectedRun, { exact: true })
            .count(),
          0,
        );
        await page.getByText("The timeline is incomplete.").waitFor();
        assert.equal(await events.count(), 0);
        await click("Retry timeline");
        await completeTimeline();
        await review.getByText("ruth · unresolved").waitFor();
        // Simulate a worker upgrade. An off-page receipt must keep the
        // original candidate, with retry and replay gated on exact builds.
        const replacement = "a".repeat(40);
        assert.notEqual(pair.headSha, replacement);
        await page.route(
          "**/v1/environments",
          async (route) => {
            const response = await route.fetch({ maxRedirects: 0 });
            await route.fulfill({
              response,
              json: { ...(await response.json()), headSha: replacement },
            });
          },
          { times: 1 },
        );
        await page.reload();
        await page.getByText(/The original builds are unavailable/).waitFor();
        await review.getByText("ruth · unresolved").waitFor();
        assert.equal(await page.getByText("Retry run").count(), 0);
        assert.equal(await page.getByText("Replay finding").count(), 0);
        await page.getByText("Builds and run receipt").click();
        await page.getByText(pair.headSha, { exact: true }).waitFor();
      }
    } else {
      // Hold the final event batch after the summary becomes terminal.
      const release = Promise.withResolvers<void>();
      const pattern = "**/v1/runs/*/events";
      await page.route(pattern, async (route) => {
        const response = await route.fetch({ maxRedirects: 0 });
        const log = await response.json();
        if (log.items.at(-1)?.status === "completed") {
          await release.promise;
        }
        await route.fulfill({ response });
      });
      if (a === "bob") {
        await page.getByLabel("Theme").selectOption("light");
        await page.setViewportSize({ width: 360, height: 800 });
        const delayed = Promise.withResolvers<void>();
        await page.route(
          "**/v1/projects/*/policy",
          async (route) => {
            await delayed.promise;
            await route.continue();
          },
          { times: 1 },
        );
        await click("Refresh");
        await page.getByText("Loading project policy…").waitFor();
        await page.keyboard.press("Control+k");
        const commands = page.getByRole("dialog", { name: "Commands" });
        await commands.waitFor();
        try {
          assert.ok(
            await commands
              .getByRole("button", { name: "+ New comparison" })
              .isDisabled(),
          );
        } finally {
          delayed.resolve();
        }
        await page.keyboard.press("Escape");
        await click("Set run limit");
        const cap = page.getByLabel("Project limit in seconds");
        await cap.fill("601");
        assert.ok(await cap.evaluate((e) => e.matches(":invalid")));
        await cap.fill("120");
        const peer = await context.newPage();
        async function publish(seconds: number) {
          await peer.goto(page.url());
          await peer.getByRole("button", { name: "Set run limit" }).click();
          await peer
            .getByLabel("Project limit in seconds")
            .fill(String(seconds));
          await peer.getByRole("button", { name: "Save limit" }).click();
          await peer.getByRole("dialog").waitFor({ state: "hidden" });
        }
        async function conflict(action: string, endpoint: string) {
          expectedEditConflict = true;
          const [response] = await Promise.all([
            page.waitForResponse(
              (r) =>
                r.request().method() === "POST" && r.url().endsWith(endpoint),
            ),
            click(action),
          ]);
          assert.equal(response.status(), 409);
          assert.equal((await response.json()).code, "stale_policy");
          await page
            .getByRole("alert")
            .filter({ hasText: "The project policy changed" })
            .waitFor();
          expectedEditConflict = false;
        }
        await publish(180);
        await conflict("Save limit", "/policy");
        assert.equal(await cap.inputValue(), "120");
        const dialog = page.getByRole("dialog", { name: "Set run limit" });
        assert.ok(await dialog.evaluate((e) => e.scrollWidth <= e.clientWidth));
        await page.screenshot({
          path: ".branchmind/screens/policy-360-light.png",
        });
        const result = await new AxeBuilder({ page })
          .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
          .analyze();
        assert.deepEqual(
          result.violations.map((v) => [v.id, v.nodes.map((n) => n.target)]),
          [],
        );
        await click("Save limit");
        await page.getByText(/Project policy v3 · 120s per run/).waitFor();
        await selectEnvironment();
        const comparison = page.getByRole("dialog", { name: "New comparison" });
        assert.ok(
          await comparison.evaluate((el) => el.scrollWidth <= el.clientWidth),
        );
        await page.screenshot({
          path: ".branchmind/screens/environment-360-light.png",
        });
        const mobile = await new AxeBuilder({ page })
          .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
          .analyze();
        assert.deepEqual(
          mobile.violations.map((v) => [v.id, v.nodes.map((n) => n.target)]),
          [],
        );
        await page.setViewportSize({ width: 1280, height: 900 });
        const budget = page.getByLabel("Maximum seconds");
        assert.equal(await budget.getAttribute("max"), "120");
        await budget.fill("110");
        await publish(90);
        await peer.close();
        await conflict("Start comparison", "/runs");
        assert.equal(await budget.getAttribute("max"), "90");
        assert.equal(await budget.inputValue(), "110");
        assert.ok(await budget.evaluate((e) => e.matches(":invalid")));
        await budget.fill("90");
      } else await selectEnvironment();
      assert.ok(await environment.isChecked());
      const [baseSha, headSha] = await page
        .locator(".environment code")
        .allTextContents();
      assert.ok(baseSha && headSha);
      const [admission] = await Promise.all([
        page.waitForResponse(
          (r) => r.request().method() === "POST" && r.url().endsWith("/runs"),
        ),
        click("Start comparison"),
      ]);
      assert.equal(admission.status(), 202);
      const expectedVersion = a === "bob" ? 4 : 1;
      assert.deepEqual(admission.request().postDataJSON(), {
        baseSha,
        headSha,
        policyVersion: expectedVersion,
        seed: 42,
        budget: 90,
      });
      const receipt = await admission.json();
      assert.match(receipt.configDigest, /^[0-9a-f]{64}$/);
      await page
        .getByText(`Run policy v${expectedVersion}`, { exact: true })
        .waitFor();
      await page
        .getByText("completed · blocking · 90s limit", { exact: true })
        .waitFor();
      try {
        await page
          .getByText("Updating timeline…", { exact: true })
          .waitFor({ timeout: 5000 });
        assert.equal(await events.count(), 0);
      } finally {
        release.resolve();
      }
      await completeTimeline();
      await page.unroute(pattern);
      await page.getByText("Builds and run receipt").click();
      assert.deepEqual(await page.locator(".receipt code").allTextContents(), [
        baseSha,
        headSha,
        receipt.configDigest,
        receipt.id,
      ]);
      if (a === "alice") {
        let downloads = 0;
        const seen = () => {
          downloads++;
        };
        page.on("download", seen);
        await page.route(
          "**/v1/runs/*/report",
          async (route) => {
            const response = await route.fetch({ maxRedirects: 0 });
            const body = await response.body();
            const modified = body.toString().replace("city-101", "city-999");
            assert.notEqual(modified, body.toString());
            await route.fulfill({ response, body: modified });
          },
          { times: 1 },
        );
        await click("Download replay");
        await page
          .getByText("Evidence verification failed.", { exact: false })
          .waitFor();
        assert.equal(downloads, 0);
        page.off("download", seen);
      }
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
      assert.equal(await page.locator(".details .receipt").count(), 1);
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
        const hold = page.getByRole("region", { name: "Report hold" });
        await click("Check report hold");
        await click("Place hold");
        await click("Keep current policy");
        await click("Place hold");
        await click("Confirm hold");
        await hold.getByText("Report on hold", { exact: true }).waitFor();
        await click("Hide report hold");
        for (const [show, region] of [
          ["Report retention", "Report retention"],
          ["Preview project offboarding", "Project offboarding"],
          ["Preview organization offboarding", "Organization offboarding"],
        ] as const) {
          await click(show);
          await page
            .getByRole("region", { name: region })
            .getByText(/On hold 1 · Included in active/)
            .waitFor();
        }
        await click("View audit log");
        await page.getByText("report.held", { exact: true }).waitFor();
        await click("Check report hold");
        await click("Refresh hold");
        await click("Release hold");
        await hold.getByText(/remove an expired file immediately/).waitFor();
        for (const width of [360, 1280]) {
          await page.setViewportSize({ width, height: 900 });
          await hold.screenshot({
            path: `.branchmind/screens/hold-${width}.png`,
          });
          assert.ok(
            await page.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth,
            ),
          );
          const audit = await new AxeBuilder({ page })
            .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
            .analyze();
          assert.deepEqual(
            audit.violations.map((v) => v.id),
            [],
          );
        }
        await click("Confirm release");
        await hold.getByText("Standard report retention").waitFor();
        assert.equal(
          await page.getByText(/On hold 1 · Included in active/).count(),
          0,
        );
        assert.equal(
          await page.getByText("report.held", { exact: true }).count(),
          0,
        );
        await click("Hide report hold");
        await click("View audit log");
        for (const action of ["report.held", "report.released"])
          await page.getByText(action, { exact: true }).waitFor();
        await page
          .getByText("finding.accepted", { exact: true })
          .first()
          .waitFor();
        await page
          .getByText("report.requested", { exact: true })
          .first()
          .waitFor();
        await click("Hide audit log");
        await click("Report retention");
        await page
          .getByText(
            /Active 1 · Expired and pending 0 · Removed 0 · Quarantined 0 · Unmanaged 0/,
          )
          .waitFor();
        await click("Refresh retention");
        await click("Hide retention");
        const impact = page.getByRole("region", {
          name: "Project offboarding",
        });
        const open = impact.getByRole("button", {
          name: "Preview project offboarding",
        });
        await open.focus();
        await page.keyboard.press("Enter");
        await impact.getByText("Report files", { exact: true }).waitFor();
        assert.deepEqual(
          await impact
            .getByLabel("Local repository bindings")
            .locator("dd")
            .allInnerTexts(),
          ["1", "2"],
        );
        assert.equal(
          await impact.locator("dl").last().locator("dd").first().innerText(),
          "1",
        );
        for (const width of [360, 1280]) {
          await page.setViewportSize({ width, height: 900 });
          await page
            .getByLabel("Theme")
            .selectOption(width === 360 ? "dark" : "light");
          await impact.screenshot({
            path: `.branchmind/screens/impact-${width}.png`,
          });
          assert.ok(
            await page.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth,
            ),
          );
          const result = await new AxeBuilder({ page })
            .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
            .analyze();
          assert.deepEqual(
            result.violations.map((v) => v.id),
            [],
          );
        }
        const refreshed = page.waitForResponse(
          (r) =>
            r.url().endsWith("/offboarding-preview") &&
            r.request().method() === "GET",
        );
        await click("Refresh preview");
        assert.equal((await refreshed).status(), 200);
        await click("Hide offboarding preview");
        assert.equal(await impact.locator("dl").count(), 0);
        const inventory = page.getByRole("region", {
          name: "Organization offboarding",
        });
        await click("Preview organization offboarding");
        await inventory.getByText("Open invitations").waitFor();
        assert.deepEqual(
          await inventory
            .getByLabel("Local repository bindings")
            .locator("dd")
            .allInnerTexts(),
          ["1", "2"],
        );
        assert.equal(await inventory.locator("h2").innerText(), "Atlas");
        assert.deepEqual(
          await inventory.locator("dl").nth(1).locator("dd").allInnerTexts(),
          ["5", "1", "0"],
        );
        for (const width of [360, 1280]) {
          await page.setViewportSize({ width, height: 900 });
          await inventory.screenshot({
            path: `.branchmind/screens/organization-${width}.png`,
          });
          assert.ok(
            await page.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth,
            ),
          );
          const audit = await new AxeBuilder({ page })
            .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
            .analyze();
          assert.deepEqual(
            audit.violations.map((v) => v.id),
            [],
          );
        }
        await click("Refresh organization preview");
        await click("Hide organization preview");
        await selectEnvironment();
        await click("Start comparison");
        await click("Cancel run");
        await click("Confirm cancellation");
        await page
          .getByText("cancelled · incomplete · 90s limit", { exact: true })
          .waitFor();
        const cancelled = await page.locator("tr.chosen button").innerText();
        await click("Retry run");
        await click("Start retry");
        await page
          .getByText(`Retry of ${cancelled}`, { exact: true })
          .waitFor();
        await page
          .getByText("completed · blocking · 90s limit", { exact: true })
          .waitFor();
        await review.getByText("Unresolved", { exact: true }).waitFor();
        retriedRun = await page.locator("tr.chosen button").innerText();
        await click(cancelled);
        await page
          .getByText("cancelled · incomplete · 90s limit", { exact: true })
          .waitFor();
      } else {
        // Compare the same base with the corrected fixture using finite
        // selection. The receipt must bind the scope and exact build IDs.
        const advertised = await context.request.get(
          "http://127.0.0.1:8080/v1/environments",
          { maxRedirects: 0 },
        );
        assert.equal(advertised.status(), 200);
        const builds = await advertised.json();
        assert.equal(builds.baseSha, baseSha);
        assert.equal(builds.headSha, headSha);
        assert.match(builds.fixedSha, /^[a-f0-9]{40}$/);
        assert.notEqual(builds.fixedSha, headSha);
        await selectEnvironment();
        const comparison = page.getByRole("dialog", { name: "New comparison" });
        const scope = comparison.getByLabel("Exploration scope");
        assert.equal(await scope.inputValue(), "general");
        await scope.selectOption("selection-v1");
        await comparison
          .getByRole("radio", { name: "Address search · base vs. fixed" })
          .check();
        assert.deepEqual(
          await comparison.locator(".environment code").allTextContents(),
          [baseSha, builds.fixedSha],
        );
        await comparison.getByText(/Distinct queries only/).waitFor();
        await page.screenshot({
          path: ".branchmind/screens/fixed-1280-light.png",
        });
        const [fixed] = await Promise.all([
          page.waitForResponse(
            (r) => r.request().method() === "POST" && r.url().endsWith("/runs"),
          ),
          click("Start comparison"),
        ]);
        assert.equal(fixed.status(), 202);
        assert.deepEqual(fixed.request().postDataJSON(), {
          baseSha,
          headSha: builds.fixedSha,
          policyVersion: expectedVersion,
          seed: 42,
          budget: 90,
          scope: "selection-v1",
        });
        const clean = await fixed.json();
        assert.match(clean.configDigest, /^[0-9a-f]{64}$/);
        assert.notEqual(clean.configDigest, receipt.configDigest);
        await execution
          .getByText(/1 active worker · .*s elapsed · .*s remaining/)
          .waitFor({ timeout: 12000 });
        await execution
          .getByText(/states · .* transitions/)
          .waitFor({ timeout: 12000 });
        await click("Show execution graph");
        await page
          .getByText("completed · pass · 90s limit", { exact: true })
          .waitFor({ timeout: 90000 });
        await execution
          .getByText(/completed · Attempt .* · 0 active workers/)
          .waitFor();
        await execution
          .getByText("43 states · 168 transitions · 0 pruned")
          .waitFor();
        const root = execution.getByRole("button", {
          name: "State 0, start, matched",
        });
        await root.focus();
        await page.keyboard.press("ArrowDown");
        await execution
          .getByText(/State 0 → State 1 · fill/)
          .waitFor({ timeout: 5000 });
        await page.keyboard.press("End");
        await execution.getByText(/→ State 42 ·/).waitFor();
        await page.keyboard.press("Home");
        assert.equal(await root.getAttribute("aria-pressed"), "true");
        await click("Search states");
        const table = execution.getByRole("table");
        assert.equal(await table.locator("tbody tr").count(), 10);
        await click("Next states");
        await execution.getByText("11–20 of 43").waitFor();
        const filter = execution.getByLabel("Filter states");
        await filter.fill("none");
        await execution.getByText("No matching states.").waitFor();
        await filter.fill("release");
        await table.getByText("release").first().waitFor();
        await filter.fill("42");
        assert.equal(await table.locator("tbody tr").count(), 1);
        await click("Inspect state 42");
        await execution.getByText(/→ State 42 ·/).waitFor();
        for (const width of [360, 1280]) {
          await page.setViewportSize({ width, height: 900 });
          assert.ok(
            await page.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth,
            ),
          );
          await page.waitForFunction(
            () => {
              const region = document.querySelector(".graph-viewport");
              const selected = region
                ?.querySelector('button[aria-pressed="true"]')
                ?.getBoundingClientRect();
              if (!region || !selected) return false;
              const bounds = region.getBoundingClientRect();
              return (
                selected.left >= bounds.left &&
                selected.right <= bounds.right &&
                selected.top >= bounds.top &&
                selected.bottom <= bounds.bottom
              );
            },
            undefined,
            { timeout: 3000 },
          );
          await execution.screenshot({
            path: `.branchmind/screens/graph-${width}-light.png`,
          });
          const audit = await new AxeBuilder({ page })
            .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
            .analyze();
          assert.deepEqual(
            audit.violations.map((v) => [v.id, v.nodes.map((n) => n.target)]),
            [],
          );
        }
        await click("Hide execution graph");
        await page
          .locator("tr.chosen")
          .getByText(/pass · finite selection/)
          .waitFor();
        await page.getByText("Builds and run receipt").click();
        await page
          .locator(".receipt")
          .getByText(/Finite selection · Distinct queries only/)
          .waitFor();
        assert.deepEqual(
          await page.locator(".receipt code").allTextContents(),
          [baseSha, builds.fixedSha, clean.configDigest, clean.id],
        );
        assert.equal(await review.count(), 0);
        await page.getByRole("button", { name: "Retry run" }).waitFor();
        await page.screenshot({
          fullPage: true,
          path: ".branchmind/screens/fixed-receipt-1280-light.png",
        });
        const [fixedReport] = await Promise.all([
          page.waitForEvent("download"),
          click("Download report"),
        ]);
        const fixedFile = resolve(".branchmind/screens", "fixed.html");
        await fixedReport.saveAs(fixedFile);
        const standalone = await context.newPage();
        standalone.on("pageerror", (e) => errors.push(e.message));
        standalone.on("request", (req) => {
          if (!req.url().startsWith("file:") && !req.url().startsWith("data:"))
            errors.push("Unexpected network request from standalone report");
        });
        await standalone.goto(pathToFileURL(fixedFile).href);
        assert.equal(
          await standalone.locator("h1").innerText(),
          "Finite selection passed",
        );
        assert.match(
          await standalone.locator("#summary").innerText(),
          /early submissions are excluded/,
        );
        assert.equal(await standalone.locator("#replay").isVisible(), false);
        assert.equal(await standalone.locator("#export").isVisible(), false);
        assert.equal(await standalone.locator("#edges tr").count(), 43);
        await standalone.screenshot({
          path: ".branchmind/screens/fixed-report-1280-light.png",
          fullPage: true,
        });
        assert.equal(
          await standalone.locator("#classification.good").innerText(),
          "✓ Passed",
        );
        await standalone.locator("#details").click({ timeout: 5000 });
        const metadata = await standalone.locator("#metadata").innerText();
        assert.ok(
          metadata.includes(baseSha) && metadata.includes(builds.fixedSha),
        );
        await standalone.close();
        // A malformed tree must never reach the layout algorithm.
        await page.route(
          "**/v1/runs/*/progress",
          async (route) => {
            const response = await route.fetch({ maxRedirects: 0 });
            const body = await response.json();
            body.snapshot.nodes[0].from = 0;
            await route.fulfill({ response, json: body });
          },
          { times: 1 },
        );
        await click(receipt.id.slice(0, 8));
        await execution.getByText(/Execution data is inconsistent/).waitFor();
        await click("Retry progress");
        await execution.getByText("Show execution graph").waitFor();
        await review.getByText("bob · accepted").waitFor();
        await click("Set run limit");
        await page.getByLabel("Project limit in seconds").fill("75");
        await click("Save limit");
        await page.getByText(/Run policy v4 · Policy retired/).waitFor();
        assert.equal(await page.getByText("Retry run").count(), 0);
        assert.equal(await page.getByText("Replay finding").count(), 0);
        await click("+ New comparison");
        assert.equal(
          await page.getByLabel("Maximum seconds").inputValue(),
          "75",
        );
        await page.keyboard.press("Escape");
        // An authorized run from another project must not open here.
        const run = new URL(page.url()).searchParams.get("run");
        assert.ok(run);
        await click("Add project");
        await page.getByLabel("Project name").fill("Separate project");
        await page.getByLabel("Slug").fill("separate");
        await click("Save project");
        await page.getByRole("heading", { name: "Separate project" }).waitFor();
        await page.getByText(/Project policy v1 · 600s per run/).waitFor();
        // Both editors start on the same project version.
        await click("Edit project");
        await page.getByLabel("Project name").fill("Draft version");
        const peer = await context.newPage();
        await peer.goto(page.url());
        await peer.getByRole("heading", { name: "Separate project" }).waitFor();
        await peer.getByRole("button", { name: "Edit project" }).click();
        await peer.getByLabel("Project name").fill("Other editor");
        await peer.getByRole("button", { name: "Save changes" }).click();
        await peer.getByRole("heading", { name: "Other editor" }).waitFor();
        await peer.close();
        expectedEditConflict = true;
        const [conflict] = await Promise.all([
          page.waitForResponse((r) => r.request().method() === "PATCH"),
          click("Save changes"),
        ]);
        assert.equal(conflict.status(), 409);
        await page.getByText(/Another edit was saved/).waitFor();
        expectedEditConflict = false;
        assert.equal(
          await page.getByLabel("Project name").inputValue(),
          "Draft version",
        );
        await click("Load saved version");
        assert.equal(
          await page.getByLabel("Project name").inputValue(),
          "Other editor",
        );
        await page.getByLabel("Slug").fill("separate-updated");
        await page.getByLabel("Project name").fill("Separate project");
        await click("Save changes");
        await page.getByRole("dialog").waitFor({ state: "hidden" });
        await page.reload();
        await page.getByRole("heading", { name: "Separate project" }).waitFor();
        await click("Edit project");
        assert.equal(
          await page.getByLabel("Slug").inputValue(),
          "separate-updated",
        );
        await page.keyboard.press("Escape");
        const mismatch = new URL(page.url());
        mismatch.searchParams.set("run", run);
        await page.goto(mismatch.href);
        const warning = page.getByRole("alert").filter({
          hasText: "This run is unavailable in this project.",
        });
        await warning.waitFor();
        assert.equal(await page.locator(".details").count(), 0);
        await click("Clear selection");
        await warning.waitFor({ state: "hidden" });
        assert.equal(new URL(page.url()).searchParams.has("run"), false);
        const selectedProject = new URL(page.url()).searchParams.get("project");
        assert.ok(selectedProject);
        const endpoint = `http://127.0.0.1:8080/v1/projects/${selectedProject}/removal`;
        const removal = page.getByRole("region", {
          name: "Empty project removal",
        });
        absentReceipt = endpoint;
        const firstRead = page.waitForResponse(endpoint);
        await click("Preview project offboarding");
        assert.equal((await firstRead).status(), 404);
        await click("Remove empty project");
        absentReceipt = "";
        const confirm = removal.getByRole("button", {
          name: "Confirm removal",
        });
        const slug = removal.getByLabel("Confirm project slug");
        await slug.fill("separate");
        assert.equal(await confirm.isDisabled(), true);
        await click("Keep project");
        await click("Remove empty project");
        await slug.fill("separate-updated");
        for (const width of [360, 1280]) {
          await page.setViewportSize({ width, height: 900 });
          await removal.screenshot({
            path: `.branchmind/screens/removal-${width}.png`,
          });
          assert.ok(
            await page.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth,
            ),
          );
          const audit = await new AxeBuilder({ page })
            .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
            .analyze();
          assert.deepEqual(
            audit.violations.map((v) => [v.id, v.nodes.map((n) => n.target)]),
            [],
          );
        }
        await confirm.click();
        await removal.getByText("Removal pending.").waitFor();
        await click("Hide offboarding preview");
        await click("Cancel removal");
        await click("Preview project offboarding");
        await removal.getByText("Removal cancelled.").waitFor();
        await click("Remove empty project");
        await slug.fill("separate-updated");
        await confirm.click();
        await removal.getByText("Removal pending.").waitFor();
        // Wait on persisted status. Exercise the real coordinator and full grace window.
        const due = Date.now() + 45000;
        for (;;) {
          const read = page.waitForResponse(endpoint);
          await click("Refresh removal status");
          const response = await read;
          assert.equal(response.status(), 200);
          const state = (await response.json()).state;
          if (state === "removed") break;
          assert.equal(state, "pending");
          assert.ok(Date.now() < due, "project removal did not settle");
          await new Promise((resolve) => setTimeout(resolve, 1500));
        }
        await removal.getByText("Project removed.").waitFor();
        await click("Reload workspace");
        await page
          .getByRole("heading", { name: "Address demo", exact: true })
          .first()
          .waitFor();
        assert.equal(
          await page.getByRole("option", { name: "Separate project" }).count(),
          0,
        );
        await click("View audit log");
        for (const action of [
          "project.removal_requested",
          "project.removal_cancelled",
          "project.removed",
        ])
          await page.getByText(action, { exact: true }).first().waitFor();
        await click("Hide audit log");
      }
    }
    await click("Sign out");
  }
  assert.deepEqual(errors, []);
  console.log(
    suite === "boreal"
      ? "Boreal comparison and download, corrected finite pass, live state graph and table, delayed timeline, recovery, competing project edits and policy revisions and project mismatch passed"
      : "Atlas comparison and download, build receipts after revision changes, cancellation, linked retry, pinned replay, scoped review, truncated timeline, off-page links, reviewer, engineer and viewer permissions and eight dashboard layouts passed",
  );
} finally {
  await browser.close();
}
