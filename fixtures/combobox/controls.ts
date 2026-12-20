import { chromium } from "playwright";
import assert from "node:assert/strict";
import { variants } from "./server.ts";
import { fixturePair } from "./pair.ts";
import { replay } from "../../packages/replay/pair.ts";
import type { Action } from "../../packages/contracts/model.ts";
export function scripted(inverted: boolean): Action[] {
  const actions: Action[] = ["de", "del"].map((value) => ({
    kind: "fill",
    value,
    role: "combobox",
    name: "City",
  }));
  const ids = ["de#1", "del#1"];
  if (inverted) ids.reverse();
  for (const id of ids) actions.push({ kind: "release", id });
  actions.push(
    { kind: "key", key: "ArrowDown" },
    { kind: "key", key: "Enter" },
  );
  return actions;
}
export async function controls() {
  const started = performance.now();
  const browser = await chromium.launch({ chromiumSandbox: true });
  const results = [];
  try {
    for (const variant of variants) {
      for (const inverted of [false, true]) {
        const pair = await fixturePair(variant, (t) =>
          replay(browser, t, scripted(inverted)),
        );
        const baseline = pair.base.at(-1)?.state.selection;
        const observed = pair.candidate.at(-1)?.state.selection;
        const mismatch = variant === "broken" && inverted;
        assert.deepEqual(baseline, {
          id: "city-202",
          label: "Delhi",
          status: 200,
        });
        assert.deepEqual(
          observed,
          mismatch
            ? { id: "city-101", label: "Dehradun", status: 200 }
            : baseline,
        );
        assert.deepEqual(
          pair.base[4]?.state.controls.find((c) => c.role === "option")?.entity,
          baseline.id,
        );
        assert.equal(
          pair.candidate[4]?.state.controls.find((c) => c.role === "option")
            ?.entity,
          observed.id,
        );
        results.push({ variant, inverted, baseline, observed });
      }
    }
    return {
      browser: browser.version(),
      ms: Math.round(performance.now() - started),
      results,
    };
  } finally {
    await browser.close();
  }
}
if (import.meta.main) console.log(JSON.stringify(await controls()));
