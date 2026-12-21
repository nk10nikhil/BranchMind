import { test } from "node:test";
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { fixturePair } from "../../fixtures/combobox/pair.ts";
import { scripted } from "../../fixtures/combobox/controls.ts";
import { defaults } from "../../packages/config/index.ts";
import { replay } from "../../packages/replay/pair.ts";
import { search } from "../../packages/explorer/search.ts";
import { arenaExitCode, runArena } from "../../packages/benchmarks/arena.ts";
import {
  SelectionCoverage,
  selectionActions,
} from "../../packages/benchmarks/selection.ts";

test("address priority covers both causal orders, both input orders, keyboard and pointer", async () => {
  const run = await runArena(
    undefined,
    ["priority"],
    42,
    "address-selection-v1",
  );
  assert.equal(run.rows.length, 4);
  assert.equal(arenaExitCode(run), 0, JSON.stringify(run.rows));
  for (const row of run.rows) {
    assert.ok(row.states <= run.budgets.states);
    assert.ok(row.transitions <= run.budgets.transitions);
    if (row.variant === "broken") {
      assert.equal(row.verdict, "confirmed");
      assert.equal(row.stableReplays, 3);
      assert.equal(row.expected, "city-202");
      assert.equal(row.actual, "city-101");
      // Generated and reference actions have different property insertion orders.
      assert.deepEqual(row.steps, scripted(true));
      assert.ok(row.frontier?.remaining);
    } else {
      assert.equal(row.verdict, "passed");
      assert.equal(row.reason, "exhausted");
      assert.equal(row.missingTerminals, 0);
      assert.equal(row.states, 43);
      assert.equal(row.transitions, 168);
      assert.deepEqual(row.frontier, {
        remaining: 0,
        untested: 0,
        depthStops: 0,
      });
    }
  }
});

test("a 12-state limit cannot certify either selection or general editing", async () => {
  const browser = await chromium.launch({ chromiumSandbox: true });
  try {
    await fixturePair("fixed", async (targets) => {
      const execute = (
        steps: Parameters<typeof replay>[2],
        signal?: AbortSignal,
      ) => replay(browser, targets, steps, signal);
      const small = {
        ...defaults,
        budgets: { ...defaults.budgets, states: 12 },
      };
      for (const options of [{}, { grammar: selectionActions, prune: false }]) {
        const limited = await search(execute, small, options);
        assert.equal(limited.reason, "states");
        assert.ok(limited.remaining > 0);
        assert.equal(limited.states, 12);
        assert.equal(limited.found, undefined);
      }

      // One correctly observed script cannot certify the full matrix.
      const coverage = new SelectionCoverage();
      const path = scripted(true);
      const pair = await execute(path);
      coverage.observe(path, pair);
      coverage.observe(path, pair);
      assert.equal(coverage.missing, 15);
      assert.equal(coverage.baselineFailure, false);
      const receipt = pair.base.at(-1)?.state.selection;
      assert.ok(receipt);
      receipt.id = "unexpected";
      coverage.observe(path, pair);
      assert.equal(coverage.baselineFailure, true);
    });
    assert.equal(browser.contexts().length, 0);
  } finally {
    await browser.close();
  }
});
