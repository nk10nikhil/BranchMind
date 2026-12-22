import { chromium } from "playwright";
import { AxeBuilder } from "@axe-core/playwright";
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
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
  // Keep Sam outside both teams before and after this journey. Use an
  // independent cookie jar so one browser cannot impersonate the other.
  const guest = await browser.newContext({
    serviceWorkers: "block",
    viewport: { width: 360, height: 800 },
  });
  try {
    const inbox = await guest.newPage();
    inbox.on("pageerror", (e) => errors.push(e.message));
    const inviteURL = "http://127.0.0.1:8080/v1/invitations";
    let throttled = true;
    await inbox.route(
      inviteURL,
      async (route) => {
        const res = await route.fetch();
        assert.equal(res.status(), 200);
        await route.fulfill({
          response: res,
          status: 429,
          headers: {
            "Retry-After": "60",
            "Access-Control-Expose-Headers": "Retry-After",
          },
          json: { code: "limit", remedy: "Retry later", requestId: "test" },
        });
      },
      { times: 1 },
    );
    inbox.on("console", (m) => {
      if (
        throttled &&
        m.location().url === inviteURL &&
        m.text().includes("429")
      )
        return;
      if (m.type() === "error" && !m.text().includes("401"))
        errors.push(m.text().slice(0, 240));
    });
    await inbox.goto("http://127.0.0.1:3000");
    const guestClick = (name: string) =>
      inbox.getByRole("button", { name, exact: true }).click();
    async function signInSam() {
      await inbox.getByLabel("Test identity").selectOption("sam");
      await guestClick("Open workspace →");
    }
    async function team(account: string) {
      await page.getByLabel("Test identity").selectOption(account);
      await click("Open workspace →");
      await click("Team access");
      await page.getByText("Invite a member", { exact: true }).waitFor();
    }
    async function invite(role: string) {
      await page.getByLabel("Account name").fill("sam");
      await page.getByLabel("Invitation role").selectOption(role);
      await click("Create invitation");
      await page.getByText(`sam · ${role}`, { exact: true }).waitFor();
    }
    async function exitTeam() {
      await click("Close");
      await click("Sign out");
    }
    await signInSam();
    await inbox
      .getByRole("alert")
      .filter({ hasText: /Request limit reached. Retry in 60 seconds/ })
      .waitFor();
    throttled = false;
    await guestClick("Refresh invitations");
    await inbox.getByText(/No invitations yet/).waitFor();
    assert.equal(await inbox.getByText("Comparisons").count(), 0);
    await team("ada");
    assert.equal(await page.getByLabel("Remove alice").count(), 0);
    assert.equal(await page.getByLabel("Remove ada").count(), 0);
    await page.getByText("Invite a member", { exact: true }).click();
    await invite("engineer");
    await click("Revoke invitation for sam");
    await click("Confirm revocation");
    await page.getByText("No pending invitations.").waitFor();
    await guestClick("Refresh invitations");
    await inbox.getByText(/No invitations yet/).waitFor();
    await invite("viewer");
    await guestClick("Refresh invitations");
    await inbox.getByText("Atlas · viewer", { exact: true }).waitFor();
    await inbox.screenshot({
      path: ".branchmind/screens/invite-360-light.png",
    });
    assert.ok(
      await inbox.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await guestClick("Join Atlas");
    await inbox.getByText("Atlas / sam · viewer", { exact: true }).waitFor();
    assert.equal(await inbox.getByText("+ New comparison").count(), 0);
    await exitTeam();
    await team("bob");
    await page.getByText("Invite a member", { exact: true }).click();
    await invite("engineer");
    await inbox.reload();
    await guestClick("Join Boreal");
    await inbox.getByText("Boreal / sam · engineer", { exact: true }).waitFor();
    await inbox.getByText("+ New comparison").waitFor();
    const switcher = inbox.getByLabel("Organization", { exact: true });
    const boreal = new URL(inbox.url()).searchParams.get("org");
    assert.ok(boreal);
    await switcher.selectOption({ label: "Atlas · viewer" });
    await inbox.getByText("Atlas / sam · viewer", { exact: true }).waitFor();
    assert.notEqual(new URL(inbox.url()).searchParams.get("org"), boreal);
    assert.equal(await inbox.getByText("+ New comparison").count(), 0);
    await inbox.reload();
    await inbox.getByText("Atlas / sam · viewer", { exact: true }).waitFor();
    const scan = await new AxeBuilder({ page: inbox })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
      .analyze();
    assert.deepEqual(
      scan.violations.map((v) => [v.id, v.nodes.map((n) => n.target)]),
      [],
    );
    await exitTeam();
    for (const account of ["ada", "bob"]) {
      await team(account);
      await click("Remove sam");
      await click("Cancel change");
      await click("Remove sam");
      await click("Confirm removal");
      await page.getByText(/sam no longer has access/).waitFor();
      assert.equal(await page.getByLabel("Remove sam").count(), 0);
      await exitTeam();
      await inbox.reload();
      await inbox.getByLabel("Test identity").waitFor();
      await signInSam();
      if (account === "ada") {
        await inbox
          .getByText("Boreal / sam · engineer", { exact: true })
          .waitFor();
        assert.equal(await switcher.count(), 0);
      } else await inbox.getByText(/No invitations yet/).waitFor();
    }
    await guestClick("Sign out");
  } finally {
    await guest.close();
  }
  assert.deepEqual(errors, []);
  console.log(
    "Account-bound invitations, organization switching, removal and session revocation passed",
  );
} finally {
  await browser.close();
}
