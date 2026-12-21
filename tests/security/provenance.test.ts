import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import {
  mkdtempSync,
  readFileSync,
  rmSync,
  symlinkSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { buildRehearsal, verifyRehearsal } from "../../scripts/provenance.ts";

test("local evidence is bound to the exact commit, its lockfiles and an independently pinned signer", (t) => {
  const revision = execFileSync("git", ["rev-parse", "HEAD"], {
    encoding: "utf8",
  }).trim();
  const root = mkdtempSync(join(tmpdir(), "bm-evidence-"));
  t.after(() => rmSync(root, { recursive: true }));
  const first = join(root, "one");
  const second = join(root, "two");
  const a = buildRehearsal(revision, first);
  const b = buildRehearsal(revision, second);
  assert.notEqual(a.signer, b.signer);
  assert.deepEqual(a.statement, b.statement);
  assert.equal(a.statement.mode, "local-rehearsal");
  assert.ok(a.statement.inputs["package-lock.json"]);
  assert.ok(a.statement.inputs["apps/web/package-lock.json"]);
  assert.ok(a.statement.inputs["services/control/go.sum"]);
  for (const name of ["engine", "web"]) {
    const sbom = JSON.parse(
      readFileSync(join(first, `${name}.cdx.json`), "utf8"),
    );
    assert.equal(sbom.bomFormat, "CycloneDX");
    assert.ok(sbom.components.length > 0);
    assert.equal(sbom.metadata.timestamp, undefined);
  }
  const modules = JSON.parse(
    readFileSync(join(first, "control.modules.json"), "utf8"),
  );
  assert.ok(
    modules.requires.some(
      (r: { path: string; sum: string }) =>
        r.path === "github.com/jackc/pgx/v5" && r.sum.startsWith("h1:"),
    ),
  );
  const verify = () => verifyRehearsal(revision, first, a.signer);
  assert.deepEqual(verify(), a);
  assert.throws(() => buildRehearsal(revision, first));
  assert.throws(
    () => buildRehearsal("HEAD", join(root, "invalid")),
    /revision/,
  );
  assert.throws(
    () => verifyRehearsal("0".repeat(40), first, a.signer),
    /revision/,
  );
  assert.throws(() => verifyRehearsal(revision, first, b.signer), /signer/);
  assert.throws(() => verifyRehearsal(revision, second, a.signer), /signer/);
  for (const name of [
    "statement.json",
    "statement.sig",
    "web.tar",
    "engine.cdx.json",
    "control.modules.json",
  ]) {
    const file = join(first, name);
    const original = readFileSync(file);
    const altered = Buffer.from(original);
    altered[0] = altered.readUInt8(0) ^ 1;
    unlinkSync(file);
    writeFileSync(file, altered);
    assert.throws(verify, /signature|artifact/);
    writeFileSync(file, original);
  }
  unlinkSync(join(first, "engine.tar"));
  symlinkSync(join(second, "engine.tar"), join(first, "engine.tar"));
  assert.throws(verify);
});
