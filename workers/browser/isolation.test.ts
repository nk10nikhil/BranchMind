import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import test from "node:test";
import { LocalBroker } from "./broker.ts";
import { authorizeConnection, previewPolicy } from "./egress.ts";

const preview = {
  origin: "https://preview.example.test",
  revision: "a".repeat(40),
  paths: ["/app"],
};
const url = `${preview.origin}/app`;
const signal = new AbortController().signal;

function setup() {
  const scope = {
    version: 1,
    org: randomUUID(),
    job: randomUUID(),
    attempt: randomUUID(),
    side: "base",
    fence: 7,
  } as const;
  const lease = { now: 1000, fence: scope.fence as number };
  const broker = new LocalBroker(
    (input) => input.fence === lease.fence,
    () => lease.now,
  );
  const manifest = { ...scope, deadline: 91_000, maxBytes: 8, preview };
  return { broker, scope, manifest, lease };
}

test("single-use exchange, immutable grant, receipt digest and no second issue", async () => {
  const { broker, scope, manifest } = setup();
  const token = broker.issue(manifest);
  const responses = await Promise.allSettled(
    Array.from({ length: 8 }, async () => broker.exchange(token, scope)),
  );
  const successes = responses.filter((r) => r.status === "fulfilled");
  assert.equal(successes.length, 1);
  const grant = successes[0]?.value;
  assert(grant);
  assert.deepEqual(grant.manifest, manifest);
  const receipt = broker.acknowledge(grant.upload, scope, Buffer.from("abc"));
  assert.equal(
    receipt.sha256,
    "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
  );
  assert.equal(receipt.size, 3);
  assert.throws(
    () => broker.acknowledge(grant.upload, scope, Buffer.from("abc")),
    /denied/,
  );
  assert.throws(() => broker.issue(manifest), /already issued/);
});

test("wrong operation, stale fence and cross-tenant/side scopes fail closed", () => {
  for (const change of [
    { fence: 8 },
    { org: randomUUID() },
    { job: randomUUID() },
    { side: "candidate" as const },
    { attempt: randomUUID() },
  ]) {
    const { broker, scope, manifest } = setup();
    const token = broker.issue(manifest);
    assert.throws(
      () => broker.exchange(token, { ...scope, ...change }),
      /denied/,
    );
    assert.throws(() => broker.exchange(token, scope), /denied/);
  }
  const { broker, scope, manifest } = setup();
  assert.throws(
    () => broker.acknowledge(broker.issue(manifest), scope, Buffer.from("x")),
    /denied/,
  );
});

test("scope revocation, cap enforcement and expiry after exchange", () => {
  for (const failure of ["fence", "revoke", "ttl", "limit", "deadline"]) {
    const { broker, scope, manifest, lease } = setup();
    if (failure === "deadline") manifest.deadline = 1_010;
    const grant = broker.exchange(broker.issue(manifest), scope);
    grant.manifest.maxBytes = 9000;
    if (failure === "fence") lease.fence++;
    if (failure === "ttl") lease.now += 30_000;
    if (failure === "deadline") lease.now += 10;
    if (failure === "revoke") broker.revoke(scope.attempt);
    const bytes = Buffer.alloc(failure === "limit" ? 9 : 8);
    assert.throws(
      () => broker.acknowledge(grant.upload, scope, bytes),
      failure === "limit" ? /rejected/ : /denied/,
    );
  }
});

test("expired bootstrap is swept and admission is bounded", () => {
  const { broker, manifest, lease, scope } = setup();
  const token = broker.issue(manifest);
  for (let i = 1; i < 256; i++)
    broker.issue({ ...manifest, attempt: randomUUID() });
  assert.throws(
    () => broker.issue({ ...manifest, attempt: randomUUID() }),
    /denied/,
  );
  lease.now += 30_000;
  assert.equal(broker.sweep(), 256);
  assert.throws(() => broker.exchange(token, scope), /denied/);
  lease.now = manifest.deadline;
  assert.throws(() => broker.issue(manifest), /denied/);
  broker.issue({
    ...manifest,
    attempt: randomUUID(),
    deadline: lease.now + 100,
  });
});

// No sockets or real resolvers. All address literals are inert test data.
test("every DNS answer must be routable and every redirect explicitly approved", async () => {
  for (const address of [
    "127.0.0.1",
    "169.254.169.254",
    "10.0.0.2",
    "192.168.0.1",
    "100.64.0.9",
    "172.18.0.1",
    "224.0.0.1",
    "192.0.2.1",
    "fd00:ec2::254",
    "::1",
    "fe80::1%lo",
    "::ffff:127.0.0.1",
    "64:ff9b::c000:201",
    "2001:db8::1",
    "3fff::1",
    "2002:7f00:1::",
    "invalid",
  ]) {
    await assert.rejects(
      authorizeConnection(
        preview,
        url,
        async () => ["8.8.8.8", address],
        signal,
      ),
      /denied/,
    );
  }
  for (const target of [
    `${url}?secret=bad`,
    `${url}/../app`,
    "https://other.example.test/app",
    "https://preview.example.test:444/app",
    "http://preview.example.test/app",
    "https://preview.example.test@elsewhere.test/app",
  ]) {
    await assert.rejects(
      authorizeConnection(
        preview,
        target,
        async () => assert.fail("Unexpected lookup"),
        signal,
      ),
      /denied/,
    );
  }
  for (const origin of [
    "https://localhost",
    "https://a.internal",
    "https://127.0.0.1",
    "https://[::1]",
    "https://test.example.",
    "https://example.test/path",
  ]) {
    assert(!previewPolicy.safeParse({ ...preview, origin }).success);
  }
});

test("connection pinning, re-resolution and cancellation", async () => {
  let attempts = 0;
  const resolve = async () =>
    ++attempts === 1 ? ["2606:4700:4700::1111", "8.8.8.8"] : ["127.0.0.1"];
  assert.deepEqual(await authorizeConnection(preview, url, resolve, signal), {
    address: "2606:4700:4700::1111",
    servername: "preview.example.test",
    port: 443,
    rejectUnauthorized: true,
  });
  await assert.rejects(
    authorizeConnection(preview, url, resolve, signal),
    /denied/,
  );
  const abort = new AbortController();
  await assert.rejects(
    authorizeConnection(
      preview,
      url,
      async () => {
        abort.abort();
        return ["8.8.8.8"];
      },
      abort.signal,
    ),
    { name: "AbortError" },
  );
});
