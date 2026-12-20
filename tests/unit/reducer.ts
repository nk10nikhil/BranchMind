import { test } from "node:test";
import assert from "node:assert/strict";
import { minimize, causal } from "../../packages/reducer/index.ts";
import { confirm } from "../../packages/diff/confirm.ts";
import type { Action, Frame, Pair } from "../../packages/contracts/model.ts";
test("removes distractors without allowing uncaused or repeated deliveries", async () => {
  const pair: Action[] = [
    { kind: "fill", role: "textbox", name: "q", value: "y" },
    { kind: "release", id: "y#1" },
  ];
  const tick: Action = { kind: "tick", ms: 10 };
  assert.ok(causal(pair));
  assert.equal(causal([...pair, ...pair.slice(1)]), false);
  assert.equal(causal(pair.slice(1)), false);
  const reduced = await minimize([tick, ...pair, tick, tick], async (t) => {
    assert.ok(causal(t));
    return t.some((x) => x.kind === "release");
  });
  assert.deepEqual(reduced.steps, pair);
});
test("three fresh confirmations require the same violation and stable baseline", async () => {
  function frame(id: string): Frame {
    return {
      action: { kind: "key", key: "Tab" },
      events: [],
      state: {
        active: null,
        clock: 0,
        controls: [],
        descendant: null,
        pending: [],
        route: "/",
        count: 1,
        selection: { id, label: id, status: 200 },
      },
    };
  }
  const p: Pair = { base: [frame("1")], candidate: [frame("2")] };
  let i = 0;
  const flaky = await confirm(
    p,
    async () => (++i === 2 ? { ...p, candidate: p.base } : p),
    100,
  );
  assert.equal(flaky.classification, "flaky");
  assert.equal(flaky.attempts.length, 3);
  assert.equal(
    (await confirm(p, async () => p, 2)).classification,
    "incomplete",
  );
  assert.equal(
    (await confirm(p, async () => p, 10)).classification,
    "confirmed",
  );
});
