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

test("the signed local image set pins all six role IDs and their build configs", (t) => {
  const revision = execFileSync("git", ["rev-parse", "HEAD"], {
    encoding: "utf8",
  }).trim();
  const root = mkdtempSync(join(tmpdir(), "bm-image-test-"));
  t.after(() => rmSync(root, { recursive: true }));
  const dir = join(root, "bundle");
  const roles = ["api", "cli", "coordinator", "migrate", "web", "worker"];
  const digest = (n: number) => `sha256:${String(n).padStart(64, "0")}`;
  const images = roles.map(
    (role, i) => `${role}=${digest(i)}@${digest(10 + i)}`,
  );
  for (const invalid of [
    [],
    images.slice(1),
    images.concat(`other=${digest(30)}@${digest(31)}`),
    [`worker=${digest(0)}@${digest(10)}`, ...images.slice(1)],
    [`api=${digest(1)}@${digest(10)}`, ...images.slice(1)],
    [`api=${digest(0)}@${digest(11)}`, ...images.slice(1)],
    [`api=latest@${digest(10)}`, ...images.slice(1)],
    [`api=${digest(0)}@sha256:abcdef`, ...images.slice(1)],
    [`other=${digest(0)}@${digest(10)}`, ...images.slice(1)],
  ])
    assert.throws(() => buildRehearsal(revision, dir, invalid), /image set/);
  const proof = buildRehearsal(revision, dir, images.toReversed());
  assert.equal(proof.statement.version, 2);
  assert.deepEqual(Object.keys(proof.statement.dockerImages ?? {}), roles);
  const check = (items?: string[]) =>
    verifyRehearsal(revision, dir, proof.signer, items);
  assert.deepEqual(check(images), proof);
  assert.throws(() => check(), /artifact set/);
  assert.throws(
    () => check(images.map((entry) => entry.replace(digest(0), digest(30)))),
    /artifact set/,
  );
  assert.throws(
    () => check(images.map((entry) => entry.replace(digest(10), digest(30)))),
    /artifact set/,
  );
  assert.throws(
    () =>
      check(
        images.map((entry) =>
          entry
            .replace(/^api=/, "tmp=")
            .replace(/^web=/, "api=")
            .replace(/^tmp=/, "web="),
        ),
      ),
    /artifact set/,
  );
  assert.throws(
    () => verifyRehearsal("0".repeat(40), dir, proof.signer, images),
    /revision/,
  );
  assert.throws(
    () => verifyRehearsal(revision, dir, "0".repeat(64), images),
    /signer/,
  );
});
