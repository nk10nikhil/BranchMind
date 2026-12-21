import { readFile } from "node:fs/promises";
import { availableParallelism } from "node:os";
import { monitorEventLoopDelay } from "node:perf_hooks";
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
    const root = "/sys/fs/cgroup" + cgroup;
    const limit = await readFile(root + "/memory.max", "utf8").catch(
      (err: NodeJS.ErrnoException) => {
        if (err.code === "ENOENT") return "max";
        throw err;
      },
    );
    if (limit.trim() !== "max") {
      const used = await readFile(root + "/memory.current", "utf8");
      mib = Math.min(mib, Math.floor((Number(limit) - Number(used)) / 1048576));
    }
  }
  return mib;
}
const cancel = new AbortController();
process.once("SIGINT", () => cancel.abort());
const signal = AbortSignal.any([cancel.signal, AbortSignal.timeout(120000)]);
const start = performance.now();
const browser = await chromium.launch({ chromiumSandbox: true });
const coldMs = Math.round(performance.now() - start);
const rows: Record<string, string | number | number[] | undefined>[] = [];
try {
  await fixturePair("broken", async (targets) => {
    for (const pairs of [1, 5, 20]) {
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
      for (let round = 0; round < 3; round++) {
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
        if (minAvailable < 1024 || errors || signal.aborted) break;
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
      });
      if (errors || samples.length !== pairs * 3) {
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
      scope: "local-scripted-inversion",
      node: process.version,
      chromium: browser.version(),
      coldMs,
      rows,
    }),
  );
}
