import { test } from "node:test";
import assert from "node:assert/strict";
import {
  runArena,
  summarize,
  arenaMarkdown,
  arenaExitCode,
} from "../../packages/benchmarks/arena.ts";
import { fixture, families } from "../../fixtures/arena/catalog.ts";
import { replayComponent } from "../../fixtures/arena/session.ts";
import { chromium } from "playwright";
import { variants } from "../../fixtures/combobox/server.ts";

test("priority search discovers all six synthetic defects with clean controls", async () => {
  const run = await runArena(undefined, ["priority"]);
  assert.equal(run.rows.length, 24);
  const totals = summarize(run.rows);
  assert.equal(
    arenaExitCode(run),
    0,
    JSON.stringify(
      run.rows.filter(
        (row) =>
          row.verdict !== (row.variant === "broken" ? "confirmed" : "passed"),
      ),
    ),
  );
  const markdown = arenaMarkdown(run);
  assert.match(markdown, /priority \| 6\/6 \| 18\/18/);
  assert.equal(
    markdown.split("\n").filter((line) => line.startsWith("| priority |"))
      .length,
    25,
  );
  // Exercise the scoring gate independently of successful observations.
  const positive = run.rows.find((r) => r.variant === "broken");
  const control = run.rows.find((r) => r.variant === "benign");
  assert.ok(positive && control);
  assert.equal(
    arenaExitCode({ ...run, rows: [{ ...positive, verdict: "passed" }] }),
    1,
  );
  assert.equal(
    arenaExitCode({ ...run, rows: [{ ...positive, actual: "unexpected" }] }),
    1,
  );
  assert.equal(
    arenaExitCode({ ...run, rows: [{ ...control, verdict: "confirmed" }] }),
    1,
  );
  assert.equal(
    arenaExitCode({
      ...run,
      rows: [{ ...control, verdict: "baseline-failure" }],
    }),
    3,
  );
  assert.equal(
    arenaExitCode({ ...run, rows: [{ ...control, verdict: "flaky" }] }),
    4,
  );
  assert.equal(totals.errors, 0);
  assert.equal(totals.inconclusive, 0);
  assert.equal(totals.truePositives, 6);
  assert.equal(totals.clean, 18);
  assert.equal(totals.falsePositives, 0);
  assert.equal(totals.stableReplays, 18);
  for (const row of run.rows) {
    assert.equal(
      row.verdict,
      row.variant === "broken" ? "confirmed" : "passed",
      JSON.stringify(row),
    );
    assert.ok(
      row.states <= run.budgets.states &&
        row.transitions <= run.budgets.transitions &&
        row.traceBytes <= run.budgets.evidenceMiB * 1048576,
    );
    if (row.variant === "broken") {
      assert.equal(row.replays, 3);
      assert.equal(row.stableReplays, 3);
      assert.ok(row.firstMismatchMs !== null);
      assert.ok(row.steps.length >= 1);
    } else assert.equal(row.reason, "exhausted");
  }
});
test("four distinct documents per family, original focus observable and offline recovery", async () => {
  for (const family of families)
    assert.equal(new Set(variants.map((v) => fixture(family, v).html)).size, 4);
  const browser = await chromium.launch({ chromiumSandbox: true });
  try {
    const dialog = await replayComponent(browser, "dialog", "broken", [
      { kind: "click", role: "button", name: "Edit details" },
      { kind: "click", role: "button", name: "Dismiss" },
    ]);
    assert.equal(dialog.base.at(-1)?.state.active, "Edit details");
    assert.notEqual(dialog.candidate.at(-1)?.state.active, "Edit details");
    const sync = await replayComponent(browser, "offline", "broken", [
      { kind: "click", role: "button", name: "Queue draft" },
    ]);
    assert.equal(sync.base[0]?.events[0], "offline");
    assert.equal(sync.candidate[1]?.events[0], "online");
    assert.equal(sync.base[1]?.state.selection?.status, 200);
    assert.equal(sync.candidate[1]?.state.selection?.status, 200);
    assert.equal(sync.base[1]?.state.selection?.id, "1");
    assert.equal(sync.candidate[1]?.state.selection?.id, "2");
    assert.equal(browser.contexts().length, 0);
  } finally {
    await browser.close();
  }
});
test("cancellation and malformed settings stop before launch", async () => {
  await assert.rejects(runArena(AbortSignal.abort()), /abort/i);
  await assert.rejects(runArena(undefined, []), /Invalid/);
  await assert.rejects(runArena(undefined, ["priority"], Infinity), /Invalid/);
});

test("disabled and hidden controls lose focus before semantic checkpoints", async () => {
  const browser = await chromium.launch({ chromiumSandbox: true });
  try {
    for (const [family, name] of [
      ["dropdown", "Route"],
      ["datepicker", "Choose date"],
      ["wizard", "Continue"],
      ["cart", "Add one"],
      ["offline", "Queue draft"],
    ] as const) {
      const { base, candidate } = await replayComponent(
        browser,
        family,
        "benign",
        [{ kind: "click", role: "button", name }],
      );
      assert.equal(base[1]?.state.active, null, family);
      assert.equal(candidate[1]?.state.active, null, family);
      assert.deepEqual(base, candidate, family);
    }
    const broken = await replayComponent(browser, "dialog", "broken", [
      { kind: "click", role: "button", name: "Edit details" },
      { kind: "click", role: "button", name: "Dismiss" },
    ]);
    for (const side of [broken.base, broken.candidate])
      assert.equal(side[1]?.state.active, "Dismiss");
    assert.equal(broken.base[2]?.state.active, "Edit details");
    assert.equal(broken.candidate[2]?.state.active, null);
    assert.equal(broken.candidate[2]?.state.selection?.id, "lost-focus");
  } finally {
    await browser.close();
  }
});
