import { test } from "node:test";
import assert from "node:assert/strict";
import * as fc from "fast-check";
import { defaults, parseConfig } from "../../packages/config/index.ts";
import { search } from "../../packages/explorer/search.ts";
import type { Action, Pair, State } from "../../packages/contracts/model.ts";
import type { Choice } from "../../packages/explorer/grammar.ts";
import { local } from "../../packages/scheduler-browser/session.ts";
const state: State = {
  active: null,
  descendant: null,
  selection: null,
  count: 0,
  controls: [],
  route: "/",
  pending: [],
  clock: 0,
};
const reset = async (steps: Action[]): Promise<Pair> => {
  const trace = [null, ...steps].map((action) => ({
    action,
    state,
    events: [],
  }));
  return { base: trace, candidate: trace };
};
const grammar = (): Choice[] => [
  { weight: 1, action: { kind: "key", key: "Tab" } },
  { weight: 1, action: { kind: "key", key: "Shift+Tab" } },
];
test("exhaustive reference mode visits every binary prefix", async () => {
  for (let depth = 1; depth < 6; depth++) {
    const c = { ...defaults, budgets: { ...defaults.budgets, depth } };
    const result = await search(reset, c, {
      grammar,
      breadthFirst: true,
      prune: false,
    });
    assert.equal(result.states, 2 ** (depth + 1) - 1);
    assert.equal(result.reason, "depth");
  }
});
test("cycles converge with seeded order, enforce cancellation and clean reset", async () => {
  const one = await search(reset, defaults, { grammar });
  const two = await search(reset, defaults, { grammar });
  assert.deepEqual(one.graph, two.graph);
  assert.equal(one.states, 7);
  assert.equal(one.pruned, 8);
  assert.equal(one.reason, "exhausted");
  await assert.rejects(
    search(reset, defaults, { signal: AbortSignal.abort() }),
    /abort/i,
  );
  await assert.rejects(
    search(
      async (steps) => {
        const p = await reset(steps);
        if (steps.length && p.base[0])
          p.base[0].state = { ...state, clock: 34 };
        return p;
      },
      defaults,
      { grammar },
    ),
    /Contaminated/,
  );
});
test("randomized budget bounds", async () => {
  await fc.assert(
    fc.asyncProperty(
      fc.integer({ min: 1, max: 30 }),
      fc.integer({ min: 1, max: 40 }),
      async (states, transitions) => {
        const r = await search(
          reset,
          {
            ...defaults,
            budgets: { ...defaults.budgets, states, transitions },
          },
          { grammar, prune: false },
        );
        assert.ok(r.states <= states && r.transitions <= transitions);
        assert.ok(["states", "transitions"].includes(r.reason));
      },
    ),
    { seed: 42 },
  );
});
test("local config rejects unknown keys and non-local origins", () => {
  for (const base of [
    "http://localhost:9999",
    "http://127.0.0.1:80",
    "http://127.0.0.1:3000/",
    ["http://127.0.0.1:3000", "localhost"].join("@"),
    "https://example.org",
  ]) {
    assert.throws(() => local(base));
    assert.throws(() => parseConfig({ ...defaults, base }));
  }
  assert.throws(() =>
    parseConfig({ ...defaults, privacy: { ...defaults.privacy, video: true } }),
  );
  assert.throws(() =>
    parseConfig({ ...defaults, budgets: { ...defaults.budgets, states: 251 } }),
  );
});
test("terminal leaf cannot conceal cancellation or deadline", async () => {
  const abort = new AbortController();
  await assert.rejects(
    search(
      (steps) => {
        abort.abort();
        return reset(steps);
      },
      defaults,
      { grammar: () => [], signal: abort.signal },
    ),
    /abort/i,
  );
  const r = await search(
    async (steps, signal) => {
      await new Promise<void>((resolve) => {
        const timer = setTimeout(resolve, 1200);
        signal?.addEventListener(
          "abort",
          () => {
            clearTimeout(timer);
            resolve();
          },
          { once: true },
        );
      });
      return reset(steps);
    },
    { ...defaults, budgets: { ...defaults.budgets, wallSeconds: 1 } },
    { grammar: () => [] },
  );
  assert.equal(r.reason, "deadline");
});
test("priority search reopens a converged path with more depth remaining", async () => {
  // Both paths end with Details → Review. Priority reaches Review through
  // the detour first. At depth five only the shortcut leaves room to submit.
  const links: Record<string, string[]> = {
    "/": ["Detour", "Checkout"],
    Detour: ["Checkout"],
    Checkout: ["Details"],
    Details: ["Review"],
    Review: ["Confirm"],
    Confirm: ["Submit"],
  };
  const choices = (s: State): Choice[] =>
    (links[s.route] ?? []).map((name) => ({
      action: { kind: "click", role: "button", name },
      weight: s.route === "/" && name === "Checkout" ? 1 : 10,
    }));
  const run = async (steps: Action[]) => {
    const trace = (id: string) =>
      [null, ...steps].map((action) => {
        const route = action?.kind === "click" ? action.name : "/";
        const selection =
          route === "Submit" ? { id, label: id, status: 200 } : null;
        return { action, state: { ...state, route, selection }, events: [] };
      });
    return { base: trace("a"), candidate: trace("b") };
  };
  for (const depth of [5, 6]) {
    const config = { ...defaults, budgets: { ...defaults.budgets, depth } };
    const reference = await search(run, config, {
      grammar: choices,
      breadthFirst: true,
      prune: false,
    });
    assert.equal(reference.reason, "difference");
    const result = await search(run, config, { grammar: choices });
    assert.equal(result.reason, "difference");
    assert.ok(result.found && result.found.base.length <= depth + 1);
    if (depth === 5) {
      assert.equal(result.depthStops, 1);
      assert.deepEqual(result.found, reference.found);
    }
  }
});

test("observing progress accounts for pruned edges without changing the search", async () => {
  const reference = await search(reset, defaults, { grammar });
  let visited = 0,
    pruned = 0,
    transitions = -1;
  const observed = await search(reset, defaults, {
    grammar,
    onProgress: (event) => {
      assert.ok(event.transitions > transitions);
      transitions = event.transitions;
      if (event.graph.length === visited) pruned++;
      else visited++;
      assert.equal(event.pruned, pruned);
      assert.deepEqual(event.graph, reference.graph.slice(0, visited));
    },
  });
  assert.ok(pruned > 0);
  assert.equal(observed.pruned, pruned);
  assert.equal(observed.transitions, transitions);
  assert.deepEqual(observed.graph, reference.graph);
});

test("a converged leaf cannot hide earlier replay drift on either side", async () => {
  // The first edit changes during a fresh replay, then focus converges again
  // before the leaf. Checking just the initial or parent state misses this.
  const chain = (_s: State, _inputs: unknown, history: Action[]) =>
    history.length < 3 ? grammar().slice(0, 1) : [];
  for (const side of ["base", "candidate"] as const) {
    for (const drift of ["state", "event"] as const) {
      let published = 0;
      await assert.rejects(
        search(
          async (steps) => {
            const pair = await reset(steps);
            if (steps.length === 3) {
              const trace = structuredClone(pair[side]);
              const frame = trace[1];
              assert.ok(frame);
              if (drift === "state")
                frame.state = { ...state, active: "Other" };
              else frame.events = ["commit unexpected"];
              pair[side] = trace;
            }
            return pair;
          },
          defaults,
          {
            grammar: chain,
            onProgress: ({ graph }) => {
              published = graph.length;
            },
          },
        ),
        /Contaminated replay prefix/,
      );
      assert.equal(published, 3);
    }
  }
});

test("a missing or substituted action cannot certify a branch", async () => {
  for (const side of ["base", "candidate"] as const) {
    for (const edit of ["truncate", "substitute"] as const) {
      await assert.rejects(
        search(
          async (steps) => {
            const pair = await reset(steps);
            if (steps.length) {
              const trace = structuredClone(pair[side]);
              const frame = trace.at(-1);
              assert.ok(frame);
              if (edit === "truncate") trace.pop();
              else frame.action = { kind: "key", key: "Escape" };
              pair[side] = trace;
            }
            return pair;
          },
          defaults,
          {
            grammar: (_s, _inputs, history) =>
              history.length ? [] : grammar(),
          },
        ),
        /Mismatched replay checkpoint/,
      );
    }
  }
});
