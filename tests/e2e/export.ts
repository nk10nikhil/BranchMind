import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import {
  lstat,
  mkdir,
  mkdtemp,
  readFile,
  rm,
  writeFile,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { promisify, stripVTControlCharacters } from "node:util";
import type { JSONReport } from "@playwright/test/reporter";
import { check } from "prettier";
import { dataset } from "../../fixtures/combobox/server.ts";
import { bundleFiles, exportBundle } from "../../packages/codegen/index.ts";
import { manifestSchema } from "../../packages/codegen/manifest.ts";

async function boundedSource(path: string) {
  const stat = await lstat(path);
  assert(
    stat.isFile() && stat.size <= 256 * 1024,
    "Expected a small regular file",
  );
  return readFile(path, "utf8");
}

// Execute an exact copy of the pinned bundle in a fresh directory. Never load
// a user-provided Playwright config, installation hook or extra test file.
async function isolate(dir: string, cwd: string) {
  const data = manifestSchema.parse(
    JSON.parse(await boundedSource(join(dir, "manifest.json"))),
  );
  const files = await bundleFiles(data.steps, data.expectedId, data.seed);
  for (const [name, content] of Object.entries(files)) {
    assert(
      (await boundedSource(join(dir, name))) === content,
      "Bundle does not match the current exporter",
    );
    if (name.endsWith(".ts"))
      assert(
        await check(content, { parser: "typescript" }),
        `Unformatted bundle source: ${name}`,
      );
    const file = join(cwd, name);
    await mkdir(dirname(file), { recursive: true });
    await writeFile(file, content, { flag: "wx" });
  }
  return data;
}

function verifyMatrix(report: JSONReport, expectedId: string) {
  assert.equal(report.errors.length, 0);
  assert.deepEqual(
    report.suites.flatMap((s) => s.specs.map((spec) => spec.title)),
    ["base", "broken", "fixed"],
  );
  return report.suites
    .flatMap((s) => s.specs)
    .map(({ title, tests }) => {
      assert.equal(tests.length, 1);
      const results = tests[0]?.results;
      assert(results?.length === 1);
      const result = results[0];
      assert(result);
      const selected = result.annotations.find(
        (a) => a.type === "selected",
      )?.description;
      assert(selected && dataset.records.some((item) => item.id === selected));
      if (title === "broken") {
        assert.equal(result.status, "failed");
        assert.equal(result.errors.length, 1);
        assert.notEqual(selected, expectedId);
        const reason = stripVTControlCharacters(
          result.errors[0]?.message ?? "",
        );
        assert(
          reason.startsWith("Error: Selected entity must match the baseline"),
        );
        assert(reason.includes(`Expected: ${JSON.stringify(expectedId)}`));
        assert(reason.includes(`Received: ${JSON.stringify(selected)}`));
      } else {
        assert.equal(result.status, "passed");
        assert.equal(result.errors.length, 0);
        assert.equal(selected, expectedId);
      }
      return {
        variant: title,
        status: result.status,
        selected,
        ms: result.duration,
      };
    });
}

export async function prove(dir: string) {
  const start = performance.now();
  const cwd = await mkdtemp(join(tmpdir(), "branchmind-proof-"));
  try {
    const { expectedId, seed } = await isolate(dir, cwd);
    const { HOME, PATH, PLAYWRIGHT_BROWSERS_PATH, npm_config_cache } =
      process.env;
    const options = {
      cwd,
      env: { HOME, PATH, PLAYWRIGHT_BROWSERS_PATH, npm_config_cache },
      timeout: 60000,
    };
    const run = promisify(execFile);
    await run(
      "npm",
      ["ci", "--offline", "--ignore-scripts", "--no-audit", "--no-fund"],
      options,
    );
    await run(
      process.execPath,
      ["node_modules/typescript/bin/tsc", "--noEmit"],
      options,
    );
    let output: string;
    try {
      await run(
        process.execPath,
        [
          "node_modules/@playwright/test/cli.js",
          "test",
          "regression.spec.ts",
          "--reporter=json",
          "--workers=1",
          "--retries=0",
        ],
        options,
      );
      assert.fail("Expected the broken variant to fail");
    } catch (error) {
      if (
        !(error instanceof Error) ||
        !("code" in error) ||
        error.code !== 1 ||
        !("stdout" in error) ||
        typeof error.stdout !== "string" ||
        ("killed" in error && error.killed)
      )
        throw error;
      output = error.stdout;
    }
    const matrix = verifyMatrix(JSON.parse(output), expectedId);
    return {
      seed,
      expectedId,
      matrix,
      ms: Math.round(performance.now() - start),
    };
  } finally {
    await rm(cwd, { recursive: true, force: true });
  }
}

if (import.meta.main) {
  const { scripted } = await import("../../fixtures/combobox/controls.ts");
  const tmp = await mkdtemp(join(tmpdir(), "branchmind-export-"));
  try {
    const dir = join(tmp, "reproduction");
    const steps = scripted(true);
    const expected = "city-202";
    await assert.rejects(
      bundleFiles(
        [
          {
            kind: "fill",
            role: "combobox",
            name: "unsafe",
            value: "untrusted",
          },
        ],
        expected,
        42,
      ),
      /Invalid synthetic/,
    );
    await exportBundle(dir, steps, expected, 42);
    await assert.rejects(exportBundle(dir, steps, expected, 42), {
      code: "EEXIST",
    });
    const proof = await prove(dir);
    assert.deepEqual(
      proof.matrix.map((row) => row.selected),
      ["city-202", "city-101", "city-202"],
    );
    await writeFile(join(dir, "regression.spec.ts"), "modified");
    await assert.rejects(prove(dir), /does not match/);
    console.log(JSON.stringify(proof));
  } finally {
    await rm(tmp, { recursive: true, force: true });
  }
}
