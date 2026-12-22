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

test("final replay requires the baseline observed on the retained path", async () => {
  const submit: Action = { kind: "key", key: "Enter" };
  const delay: Action = { kind: "tick", ms: 100 };
  function replay(steps: Action[], drift = false): Pair {
    const trace = (id: string, changed: boolean): Frame[] =>
      [null, ...steps].map((action) => {
        const submitted = action === submit;
        return {
          action,
          events: [],
          state: {
            active: submitted && changed ? "Unexpected focus" : null,
            clock: action && steps.includes(delay) ? 100 : 0,
            controls: [],
            descendant: null,
            pending: [],
            route: "/",
            count: submitted ? 1 : 0,
            selection: submitted ? { id, label: id, status: 200 } : null,
          },
        };
      });
    return { base: trace("1", drift), candidate: trace("2", false) };
  }
  const minimal = replay([submit]);
  for (const original of [minimal, replay([delay, submit])]) {
    const stable = await confirm(original, async (steps) => replay(steps), 20);
    assert.equal(stable.classification, "confirmed");
    assert.deepEqual(stable.minimal, minimal);

    // The candidate and both submitted IDs are unchanged. Only the last
    // fresh replay of the retained path has a different baseline.
    const recheck = stable.attempts.length + stable.reductions + 1;
    let visits = 0;
    const result = await confirm(
      original,
      async (steps) => replay(steps, ++visits === recheck),
      20,
    );
    assert.equal(result.classification, "flaky");
    assert.equal(result.attempts.length, 3);
    assert.deepEqual(result.minimal, original);
    assert.deepEqual(result.failedRecheck, replay([submit], true));
  }
});
