import { readFile } from "node:fs/promises";
import { availableParallelism } from "node:os";
import { monitorEventLoopDelay } from "node:perf_hooks";
import { treeMemory } from "./memory.ts";
import { chromium } from "playwright";
import { fixturePair } from "../../fixtures/combobox/pair.ts";
import { scripted } from "../../fixtures/combobox/controls.ts";
import { replay } from "../../packages/replay/pair.ts";

async function availableMiB() {
  const mem = await readFile("/proc/meminfo", "utf8");
  const match = /^MemAvailable:\s+(\d+) kB$/m.exec(mem);
  if (!match) throw Error("Load verification requires Linux MemAvailable");
  const cgroup = /0::(.+)/.exec(
    await readFile("/proc/self/cgroup", "utf8"),
  )?.[1];
  let mib = Math.floor(Number(match[1]) / 1024);
  if (cgroup && !cgroup.includes("..")) {
    const root = `/sys/fs/cgroup${cgroup}`;
    const limit = await readFile(`${root}/memory.max`, "utf8").catch(
      (err: NodeJS.ErrnoException) => {
        if (err.code === "ENOENT") return "max";
        throw err;
      },
    );
    if (limit.trim() !== "max") {
      const used = await readFile(`${root}/memory.current`, "utf8");
      mib = Math.min(mib, Math.floor((Number(limit) - Number(used)) / 1048576));
    }
  }
  return mib;
}
const soak = process.argv[2] === "--soak";
if (process.argv.length > (soak ? 3 : 2))
  throw Error("Expected only optional --soak");
const duration = soak ? 120_000 : 0;
const cancel = new AbortController();
process.once("SIGINT", () => cancel.abort());
const signal = AbortSignal.any([
  cancel.signal,
  AbortSignal.timeout(120000 + duration),
]);
const start = performance.now();
const browser = await chromium.launch({ chromiumSandbox: true });
const coldMs = Math.round(performance.now() - start);
type TreeSample = Awaited<ReturnType<typeof treeMemory>> & { batch: number };
const rows: Record<
  string,
  string | number | number[] | TreeSample[] | undefined
>[] = [];
try {
  await fixturePair("broken", async (targets) => {
    for (const pairs of soak ? [2] : [1, 5, 20]) {
      signal.throwIfAborted();
      const available = await availableMiB();
      if (
        available < 1024 + pairs * 240 ||
        (pairs > 5 && availableParallelism() < 8)
      ) {
        rows.push({
          pairs,
          available,
          blocked: "insufficient resource headroom",
        });
        process.exitCode = 4;
        continue;
      }
      const before = performance.now();
      const cpu = process.cpuUsage();
      const lag = monitorEventLoopDelay({ resolution: 10 });
      lag.enable();
      const samples: number[] = [];
      let traceBytes = 0,
        errors = 0;
      let minAvailable = available;
      const rssKiB: number[] = [];
      const memory: TreeSample[] = [];
      const maxRounds = soak ? 1200 : 3;
      for (let round = 0; round < maxRounds; round++) {
        const attempts = await Promise.allSettled(
          Array.from({ length: pairs }, async () => {
            const t = performance.now();
            try {
              const p = await replay(browser, targets, scripted(true), signal);
              const a = p.base.at(-1)?.state.selection,
                b = p.candidate.at(-1)?.state.selection;
              if (
                a?.id !== "city-202" ||
                b?.id !== "city-101" ||
                a.status !== 200 ||
                b.status !== 200
              )
                throw Error("Unexpected selection");
              traceBytes += Buffer.byteLength(JSON.stringify(p));
            } finally {
              samples.push(Math.round(performance.now() - t));
            }
          }),
        );
        errors += attempts.filter((a) => a.status === "rejected").length;
        if (browser.contexts().length) throw Error("Leaked browser context");
        minAvailable = Math.min(minAvailable, await availableMiB());
        if (round % 25 === 0) {
          rssKiB.push(Math.round(process.memoryUsage.rss() / 1024));
          if (soak) memory.push({ batch: round + 1, ...(await treeMemory()) });
        }
        if (
          minAvailable < 1024 ||
          errors ||
          signal.aborted ||
          (soak && performance.now() - before >= duration)
        )
          break;
      }
      lag.disable();
      const usage = process.cpuUsage(cpu);
      const sorted = samples.toSorted((a, b) => a - b);
      const ms = (p: number) => sorted[Math.ceil(p * sorted.length) - 1];
      rows.push({
        pairs,
        available,
        minAvailable,
        attempts: samples.length,
        errors,
        samples,
        p50: ms(0.5),
        p95: ms(0.95),
        p99: ms(0.99),
        wallMs: Math.round(performance.now() - before),
        nodeCpuMs: Math.round((usage.user + usage.system) / 1000),
        nodePeakKiB: process.resourceUsage().maxRSS,
        eventLoopP95ms: lag.percentile(95) / 1e6,
        traceBytes,
        ...(soak ? { rssKiB, memory } : {}),
      });
      if (
        errors ||
        minAvailable < 1024 ||
        signal.aborted ||
        (soak
          ? performance.now() - before < duration
          : samples.length !== pairs * 3)
      ) {
        process.exitCode = 3;
        break;
      }
    }
  });
} finally {
  await browser.close();
  console.log(
    JSON.stringify({
      version: 1,
      scope: soak ? "local-scripted-soak" : "local-scripted-inversion",
      node: process.version,
      chromium: browser.version(),
      coldMs,
      rows,
    }),
  );
}
