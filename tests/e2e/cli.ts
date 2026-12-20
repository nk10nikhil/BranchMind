import { spawnSync } from "node:child_process";
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { join, resolve } from "node:path";
import { tmpdir } from "node:os";
import { fixturePair } from "../../fixtures/combobox/pair.ts";
import { promisify } from "node:util";
import { execFile } from "node:child_process";
import { configSchema, defaults } from "../../packages/config/index.ts";
test("checked-in config schema and defaults remain current", async () => {
  for (const [name, value] of Object.entries({
    "config.schema": configSchema,
    "branchmind.example": defaults,
  })) {
    assert.deepEqual(JSON.parse(await readFile(`${name}.json`, "utf8")), value);
  }
});
test("local CLI roundtrip and failure codes", async () => {
  const cwd = await mkdtemp(join(tmpdir(), "bm-cli-"));
  const cmd = resolve("branchmind");
  const cli = (status: number, ...args: string[]) => {
    const result = spawnSync(cmd, args, {
      cwd,
      encoding: "utf8",
      timeout: 30000,
    });
    assert.equal(result.status, status, result.stderr);
    return result.stdout;
  };
  try {
    cli(0, "init");
    cli(2, "init");
    cli(2, "report", "../file");
    cli(2, "explore", "--base", "https://example.org");
    const { id } = await fixturePair("broken", async (t) => {
      const fn = promisify(execFile);
      try {
        await fn(
          cmd,
          [
            "explore",
            "--base",
            t.base,
            "--candidate",
            t.candidate,
            "--seed",
            "42",
          ],
          { cwd, timeout: 30000 },
        );
      } catch (e) {
        assert(
          e instanceof Error &&
            "code" in e &&
            e.code === 1 &&
            "stdout" in e &&
            typeof e.stdout === "string",
        );
        return JSON.parse(e.stdout);
      }
      throw Error("Expected a blocking finding");
    });
    const replay = JSON.parse(cli(1, "replay", id, "--finding", "1"));
    assert.equal(replay.actual.id, "city-101");
    cli(0, "export", id, "--finding", "1", "--format", "playwright");
    cli(2, "export", id, "--finding", "1", "--format", "playwright");
    assert.match(
      await readFile(join(cwd, ".branchmind", id, "junit.xml"), "utf8"),
      /failures="1"/,
    );
  } finally {
    await rm(cwd, { force: true, recursive: true });
  }
});
