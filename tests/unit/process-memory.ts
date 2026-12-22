import { test } from "node:test";
import assert from "node:assert/strict";
import { treeMemory } from "../load/memory.ts";

test("process memory counts descendants once, including reparented and exited children", async () => {
  const sample = await treeMemory(async (pid) => {
    const child = process.pid + 1;
    if (pid === process.pid)
      return { rssKiB: 100, anonymousKiB: 40, children: [child, child + 1] };
    if (pid === child)
      return { rssKiB: 50, anonymousKiB: 10, children: [child + 1, child + 2] };
    if (pid === child + 1) return { rssKiB: 20, anonymousKiB: 5, children: [] };
  });
  assert.deepEqual(sample, {
    processes: 3,
    exited: 1,
    rssKiB: 170,
    anonymousKiB: 55,
  });
});
test("invalid or unbounded process trees cannot produce measurements", async () => {
  for (const [children, reason] of [
    [[-1], /Invalid/],
    [Array.from({ length: 513 }, (_, i) => i + 1), /limit/],
  ] as const) {
    await assert.rejects(
      treeMemory(async () => ({
        rssKiB: 1,
        anonymousKiB: 0,
        children: [...children],
      })),
      reason,
    );
  }
  await assert.rejects(
    treeMemory(async () => undefined),
    /Cannot sample/,
  );
});
