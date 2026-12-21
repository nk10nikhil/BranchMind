import { randomUUID } from "node:crypto";
import { mkdir, writeFile, lstat, readFile, realpath } from "node:fs/promises";
import { resolve } from "node:path";
import { chromium, type Browser } from "playwright";
import { fixturePair, approved } from "../../fixtures/combobox/pair.ts";
import { dataset, type Variant } from "../../fixtures/combobox/server.ts";
import { analyze, type Report } from "../../packages/replay/analyze.ts";
import { fixtureDocument } from "../../packages/scheduler-browser/session.ts";
import { render, junit } from "../../packages/report-ui/render.ts";
import { defaults, type Config } from "../../packages/config/index.ts";
import { digest } from "../../packages/diff/compare.ts";
import { manifestSchema } from "../../packages/codegen/manifest.ts";
import { stepsOf } from "../../packages/diff/confirm.ts";
export async function usingBrowser<T>(fn: (browser: Browser) => Promise<T>) {
  const b = await chromium.launch({ chromiumSandbox: true });
  try {
    return await fn(b);
  } finally {
    await b.close();
  }
}
export async function demo(
  signal?: AbortSignal,
  variant: Variant = "broken",
  c: Config = defaults,
) {
  return usingBrowser((b) =>
    fixturePair(variant, (t) => analyze(b, t, c, signal)),
  );
}
export async function explore(c: Config, signal: AbortSignal) {
  const load = (origin: string) =>
    fixtureDocument(origin, dataset.path, approved, signal);
  const documents = await Promise.all([
    load(c.base),
    load(c.candidate),
  ] as const);
  return usingBrowser((b) =>
    analyze(
      b,
      { base: c.base, candidate: c.candidate, data: dataset, documents },
      c,
      signal,
    ),
  );
}
export async function evidenceRoot() {
  const path = resolve(".branchmind");
  await mkdir(path, { recursive: true, mode: 0o700 });
  if ((await realpath(path)) !== path)
    throw Error("Unexpected evidence directory");
  return path;
}
export async function save(
  report: Report,
  output: "bundle" | "worker" = "bundle",
) {
  const id = randomUUID();
  const path = resolve(await evidenceRoot(), id);
  await mkdir(path, { mode: 0o700 });
  const put = (file: string, body: string) =>
    writeFile(resolve(path, file), body, { mode: 0o600, flag: "wx" });
  await put("run.json", JSON.stringify(report));
  if (output === "bundle") {
    await put("junit.xml", junit(report));
    await put("report.html", await render(report, id));
  }
  return { id, path, report };
}
export async function load(id: string) {
  if (!/^[a-f0-9-]{36}$/.test(id)) throw Error("Invalid run identifier");
  const path = resolve(await evidenceRoot(), id, "run.json");
  const info = await lstat(path);
  if (
    !info.isFile() ||
    info.size > 2 * 1024 * 1024 ||
    (await realpath(path)) !== path
  )
    throw Error("Invalid evidence path");
  const r: Report = JSON.parse(await readFile(path, "utf8"));
  if (
    r.version !== 1 ||
    r.engine !== "0.1.0" ||
    r.dataset !== defaults.dataset ||
    r.revisions.length !== 2
  )
    throw Error("Unsupported version");
  return r;
}
export function manifest(report: Report) {
  const f = report.finding;
  if (f?.classification !== "confirmed") throw Error("No confirmed finding");
  const documents = report.revisions.map((rev) =>
    approved.find((d) => digest(d) === rev),
  );
  if (!documents[0] || !documents[1]) throw Error("Unknown fixture build");
  return {
    ...manifestSchema.parse({
      version: 1,
      steps: stepsOf(f.minimal),
      seed: report.seed,
      expectedId: f.diff.expected?.id,
    }),
    documents: [documents[0], documents[1]] as const,
    signature: f.diff.signature,
  };
}
