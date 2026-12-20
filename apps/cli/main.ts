#!/usr/bin/env node
import { parseArgs } from "node:util";
import { createServer } from "node:http";
import { writeFile } from "node:fs/promises";
import { once } from "node:events";
import { join } from "node:path";
import { controls } from "../../fixtures/combobox/controls.ts";
import { dataset, serve } from "../../fixtures/combobox/server.ts";
import { defaults, config, parseConfig } from "../../packages/config/index.ts";
import { compare } from "../../packages/diff/compare.ts";
import { replay } from "../../packages/replay/pair.ts";
import { exportBundle } from "../../packages/codegen/index.ts";
import { render } from "../../packages/report-ui/render.ts";
import { demo, explore, save, usingBrowser, manifest, load } from "./run.ts";
const help = `BranchMind • synthetic local comparisons
  branchmind init | doctor | controls | fixtures | demo
  branchmind explore --config branchmind.json [--base URL --candidate URL --seed 42]
  branchmind report RUN
  branchmind replay RUN --finding 1
  branchmind export RUN --finding 1 --format playwright [--out NEW_DIRECTORY]
  branchmind benchmark
Use only the approved local fixture builds. See README.md for exit codes.`;
const interrupt = new AbortController();
process.once("SIGINT", () => interrupt.abort());
const signal = interrupt.signal;
const emit = (value: unknown) => console.log(JSON.stringify(value));
const strings = { type: "string" } as const;
let code = 2;
async function main() {
  const { values, positionals } = parseArgs({
    allowPositionals: true,
    options: {
      help: { type: "boolean", short: "h" },
      base: strings,
      candidate: strings,
      config: strings,
      seed: strings,
      finding: strings,
      format: strings,
      out: strings,
    },
  });
  const [cmd, id] = positionals;
  if (values.help || !cmd) {
    console.log(help);
    return;
  }
  const options: Record<string, string[]> = {
    explore: ["config", "base", "candidate", "seed"],
    doctor: ["config"],
    replay: ["finding"],
    export: ["finding", "format", "out"],
  };
  if (
    positionals.length !==
      (["report", "replay", "export"].includes(cmd) ? 2 : 1) ||
    Object.keys(values).some((k) => !(options[cmd] ?? []).includes(k))
  )
    throw Error("Invalid arguments");
  if (cmd === "init") {
    await writeFile(
      "branchmind.json",
      `${JSON.stringify(defaults, null, 2)}\n`,
      { flag: "wx", mode: 0o600 },
    );
    return emit({ config: "branchmind.json", schema: "config.schema.json" });
  }
  if (cmd === "fixtures") {
    code = 3;
    const base = await serve("base", 4173);
    try {
      const candidate = await serve("broken", 4174);
      try {
        emit({ base: base.origin, candidate: candidate.origin });
        await once(signal, "abort");
      } finally {
        await candidate.close();
      }
    } finally {
      await base.close();
    }
    return;
  }
  if (cmd === "doctor") {
    const cfg = values.config ? await config(values.config) : defaults;
    code = 3;
    return emit(
      await usingBrowser(async (b) => ({
        node: process.version,
        browser: b.version(),
        isolation: "local synthetic only",
        sandbox: true,
        project: cfg.project,
        ready:
          (
            await demo(signal, "broken", {
              ...cfg,
              budgets: { ...defaults.budgets, states: 1 },
            })
          ).stats.states === 1,
      })),
    );
  }
  if (cmd === "controls") {
    code = 3;
    return emit(await controls());
  }
  if (cmd === "benchmark") {
    code = 3;
    const { benchmark } = await import("./benchmark.ts");
    return emit(await benchmark(signal));
  }
  if (cmd === "demo" || cmd === "explore") {
    const file =
      cmd === "demo"
        ? defaults
        : await config(values.config ?? "branchmind.json");
    const c = parseConfig({
      ...file,
      base: values.base ?? file.base,
      candidate: values.candidate ?? file.candidate,
      seed: values.seed === undefined ? file.seed : Number(values.seed),
    });
    code = 3;
    console.error("Exploring isolated Chromium contexts…");
    const saved = await save(
      cmd === "demo" ? await demo(signal) : await explore(c, signal),
    );
    const { report: r, path, id } = saved;
    emit({
      id,
      path,
      classification: r.classification,
      stats: r.stats,
      ms: r.ms,
      diff: r.finding?.diff,
      attempts: r.finding?.attempts.length,
    });
    if (cmd === "demo") {
      if (r.classification !== "confirmed")
        throw Error("Demo did not reproduce");
      console.error(`Open ${join(path, "report.html")}`);
    } else
      process.exitCode =
        r.classification === "confirmed"
          ? 1
          : r.classification === "passed"
            ? 0
            : 4;
    return;
  }
  if (!id) throw Error("Missing run ID");
  const report = await load(id);
  if (cmd === "report") {
    const html = await render(report, id);
    const server = createServer((req, res) => {
      if (
        req.headers.host !== new URL(url).host ||
        req.method !== "GET" ||
        req.url !== "/"
      ) {
        res.writeHead(404).end();
        return;
      }
      res
        .writeHead(200, {
          "content-type": "text/html; charset=utf-8",
          "x-frame-options": "DENY",
          "cache-control": "no-store",
          "x-content-type-options": "nosniff",
        })
        .end(html);
    });
    server.listen(0, "127.0.0.1");
    await once(server, "listening");
    const addr = server.address();
    if (!addr || typeof addr === "string") throw Error("Loopback failed");
    const url = `http://127.0.0.1:${addr.port}/`;
    emit({ url });
    await once(signal, "abort");
    server.closeAllConnections();
    server.close();
    return;
  }
  if (values.finding !== "1") throw Error("Expected --finding 1");
  const m = manifest(report);
  if (cmd === "export" && values.format === "playwright") {
    const dir = values.out ?? `branchmind-test-${id}`;
    await exportBundle(dir, m.steps, m.expectedId, m.seed);
    return emit({ dir });
  }
  if (cmd === "replay") {
    code = 3;
    const a = await serve("base"),
      b = await serve("broken");
    try {
      const diff = await usingBrowser(async (browser) => {
        if (browser.version() !== report.browser)
          throw Error("Incompatible browser");
        return compare(
          await replay(
            browser,
            {
              base: a.origin,
              candidate: b.origin,
              documents: m.documents,
              data: dataset,
            },
            m.steps,
            signal,
          ),
        );
      });
      emit(diff);
      process.exitCode = diff.signature === m.signature ? 1 : 4;
    } finally {
      await Promise.all([a.close(), b.close()]);
    }
    return;
  }
  throw Error("Unknown command");
}
try {
  await main();
} catch (error) {
  const cancelled = signal.aborted;
  const deadline = error instanceof Error && error.name === "TimeoutError";
  process.exitCode = cancelled ? 5 : deadline ? 4 : code;
  console.error(
    cancelled
      ? "Cancelled"
      : deadline
        ? "Deadline exceeded. Comparison incomplete."
        : code === 2
          ? "Invalid arguments, configuration or evidence. Check --help, file paths and overwrite protection."
          : "Execution failed. Check local fixtures, sandbox and browser with branchmind doctor.",
  );
}
