import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import test from "node:test";
import { LocalBroker } from "./broker.ts";
import {
  LocalLauncher,
  sweepOrphans,
  type Fleet,
  type Ticket,
  type Guest,
  type Pair,
} from "./launcher.ts";

function pair(): Pair {
  return {
    version: 1,
    org: randomUUID(),
    job: randomUUID(),
    attempt: randomUUID(),
    fence: 8,
    deadline: Date.now() + 60_000,
    maxBytes: 101,
    base: {
      origin: "https://base.example.test",
      revision: "a".repeat(40),
      paths: ["/app"],
    },
    candidate: {
      origin: "https://candidate.example.test",
      revision: "b".repeat(40),
      paths: ["/app"],
    },
  };
}
function reserved(p: Pair): Ticket {
  const { version, org, job, attempt, fence, deadline } = p;
  return { version, org, job, attempt, fence, deadline, id: randomUUID() };
}
function scope(p: Pair, side: Guest["side"]) {
  const { version, org, job, attempt, fence } = p;
  return { version, org, job, attempt, fence, side };
}

// Simulated provider inventory survives launcher replacement. Fake prepare and
// provision are independent of broker exchange, which tests drive explicitly.
class FakeFleet implements Fleet {
  inventory = new Map<string, Ticket>();
  retired = new Set<string>();
  guests: Guest[] = [];
  grants: string[] = [];
  done = Promise.withResolvers<void>();
  started = Promise.withResolvers<void>();
  failDispose = false;
  failPrepare = false;
  failProvision = false;
  alias: "vm" | "volume" | null = null;
  admit = Promise.resolve();
  async reserve(ticket: Ticket, limit: number) {
    await this.admit;
    if (
      this.retired.has(ticket.id) ||
      this.inventory.size >= limit ||
      [...this.inventory.values()].some((t) => t.attempt === ticket.attempt)
    )
      return false;
    this.inventory.set(ticket.id, ticket);
    return true;
  }
  async prepare(
    ticket: Ticket,
    side: Guest["side"],
    policy: Parameters<Fleet["prepare"]>[2],
  ) {
    assert.equal(policy.metadata, false);
    assert.equal(policy.instanceRole, false);
    assert.equal(policy.encryptedBootstrap, true);
    assert.equal(policy.deleteOnTermination, true);
    assert.equal(policy.chromiumSandbox, true);
    assert.equal(policy.network, "isolated");
    assert.equal(policy.privileged, false);
    assert.equal(policy.readOnlyRoot, true);
    assert.match(policy.image, /^sha256:[a-f0-9]{64}$/);
    const guest = {
      ticket: ticket.id,
      side,
      vm: this.alias === "vm" ? "shared" : randomUUID(),
      volume: this.alias === "volume" ? "shared" : randomUUID(),
    };
    this.guests.push(guest);
    if (this.failPrepare && side === "candidate")
      throw Error("ambiguous create");
    return guest;
  }
  async provision(ticket: Ticket, guest: Guest, bootstrap: string) {
    assert.equal(guest.ticket, ticket.id);
    assert(!JSON.stringify(ticket).includes(bootstrap));
    assert.equal(this.guests.length, 2);
    this.grants.push(bootstrap);
    if (this.failProvision) throw Error(bootstrap);
  }
  async wait() {
    this.started.resolve();
    return this.done.promise;
  }
  async dispose(ticket: Ticket) {
    if (this.failDispose) throw Error("interrupted termination");
    this.retired.add(ticket.id);
    this.inventory.delete(ticket.id);
  }
  async list() {
    return [...this.inventory.values()];
  }
}
function setup(active: (ticket: Ticket) => boolean = () => true) {
  const fleet = new FakeFleet();
  const broker = new LocalBroker(() => true);
  const launch = () =>
    new LocalLauncher({
      fleet,
      broker,
      active,
      maxPairs: 1,
      image: `sha256:${"1".repeat(64)}`,
    });
  return { fleet, broker, launch };
}
test("a pair uses two guests, two provisioning volumes and divided one-use grants", async () => {
  const { fleet, broker, launch } = setup();
  const p = pair(),
    copy = structuredClone(p);
  const run = launch().run(p);
  p.base.paths.push("/changed");
  p.maxBytes = 9999;
  await fleet.started.promise;
  assert.equal(fleet.inventory.size, 1);
  assert.equal(new Set(fleet.guests.map((g) => g.vm)).size, 2);
  assert.equal(new Set(fleet.guests.map((g) => g.volume)).size, 2);
  const [left, right] = fleet.grants;
  assert(left && right && left !== right);
  const base = broker.exchange(left, scope(copy, "base"));
  const candidate = broker.exchange(right, scope(copy, "candidate"));
  assert.deepEqual(base.manifest.preview, copy.base);
  assert.deepEqual(candidate.manifest.preview, copy.candidate);
  assert.equal(
    base.manifest.maxBytes + candidate.manifest.maxBytes,
    copy.maxBytes,
  );
  assert.throws(() => broker.exchange(left, scope(copy, "base")), /denied/);
  fleet.done.resolve();
  await run;
  assert.equal(fleet.inventory.size, 0);
  assert.throws(
    () =>
      broker.acknowledge(
        candidate.upload,
        scope(copy, "candidate"),
        Buffer.from("x"),
      ),
    /denied/,
  );
});

test("strict admission within one process and across competing launchers", async () => {
  const { fleet, broker, launch } = setup();
  const launcher = launch(),
    p = pair();
  const run = launcher.run(p);
  await Promise.all(
    Array.from({ length: 8 }, () =>
      assert.rejects(launcher.run(pair()), /denied/),
    ),
  );
  await fleet.started.promise;
  await assert.rejects(launch().run(p), /denied/);
  await assert.rejects(launch().run(pair()), /denied/);
  assert.equal(fleet.inventory.size, 1);
  assert.equal(fleet.guests.length, 2);
  const token = fleet.grants[0];
  assert(token);
  broker.exchange(token, scope(p, "base"));
  fleet.done.resolve();
  await run;
  assert.equal(fleet.inventory.size, 0);
});

test("ambiguous create, shared resources and failed secret transfer always tear down the pair", async () => {
  for (const fault of ["prepare", "vm", "volume", "provision"] as const) {
    const { fleet, broker, launch } = setup();
    if (fault === "prepare") fleet.failPrepare = true;
    else if (fault === "provision") fleet.failProvision = true;
    else fleet.alias = fault;
    const p = pair();
    await assert.rejects(launch().run(p), { message: "Provisioning failed" });
    assert.equal(fleet.inventory.size, 0);
    assert.equal(fleet.retired.size, 1);
    assert.equal(fleet.grants.length, fault === "provision" ? 1 : 0);
    const token = fleet.grants[0];
    if (token)
      assert.throws(() => broker.exchange(token, scope(p, "base")), /denied/);
  }
});

test("hard deadline or explicit cancellation terminates a nonresponsive attempt", async (t) => {
  t.mock.timers.enable({ apis: ["Date", "setTimeout"], now: 5000 });
  for (const fault of ["expiry", "cancel"] as const) {
    const { fleet, broker, launch } = setup();
    const controller = new AbortController();
    const p = { ...pair(), deadline: Date.now() + 4000 };
    const run = launch().run(p, controller.signal);
    await fleet.started.promise;
    if (fault === "expiry") t.mock.timers.tick(4000);
    else controller.abort();

    const token = fleet.grants[0];
    assert(token);
    assert.throws(() => broker.exchange(token, scope(p, "base")), /denied/);
    await assert.rejects(run, fault === "expiry" ? /expired/ : /cancelled/);
    assert.equal(fleet.inventory.size, 0);
  }
});

test("an ambiguous late reservation cannot escape cancellation", async () => {
  const { fleet, launch } = setup();
  const pending = Promise.withResolvers<void>();
  fleet.admit = pending.promise;
  const controller = new AbortController();
  const run = launch().run(pair(), controller.signal);
  controller.abort();
  await assert.rejects(run, /cancelled/);
  pending.resolve();
  await Promise.resolve();
  assert.equal(fleet.inventory.size, 0);
  assert.equal(fleet.retired.size, 1);
  assert.equal(fleet.guests.length, 0);
});

test("independent sweep recovers charged slots, keeps live attempts and fences stale grants", async () => {
  const { fleet, broker, launch } = setup();
  fleet.failDispose = true;
  fleet.done.resolve();
  const p = pair();
  await assert.rejects(launch().run(p), /cleanup/i);
  assert.equal(fleet.inventory.size, 1);
  await assert.rejects(launch().run(pair()), /denied/);
  const ticket = reserved(pair());
  fleet.inventory.set(ticket.id, ticket);
  const stale = pair();
  const orphan = reserved(stale);
  const token = broker.issue({
    ...scope(stale, "base"),
    preview: stale.base,
    maxBytes: 1,
    deadline: stale.deadline,
  });
  fleet.inventory.set(orphan.id, orphan);
  const expired = reserved({ ...pair(), deadline: Date.now() - 1 });
  fleet.inventory.set(expired.id, expired);
  const active = (entry: Ticket) =>
    entry.id === ticket.id || entry.id === expired.id;
  await assert.rejects(sweepOrphans(fleet, broker, active), /cleanup/i);
  assert.throws(() => broker.exchange(token, scope(stale, "base")), /denied/);
  fleet.failDispose = false;
  assert.equal(await sweepOrphans(fleet, broker, active), 3);
  assert.deepEqual(await fleet.list(), [ticket]);
  assert.equal(await sweepOrphans(fleet, broker, active), 0);
});

test("reject malformed and oversized inputs before allocating", async () => {
  const { fleet, broker, launch } = setup();
  const launcher = launch();
  const p = pair();
  for (const change of [
    { version: 2 },
    { maxBytes: 1 },
    { maxBytes: 100 * 1024 * 1024 + 1 },
    { deadline: Date.now() - 1 },
    { deadline: Date.now() + 700000 },
    { userData: "x" },
    { base: { ...p.base, origin: "http://localhost" } },
  ]) {
    await assert.rejects(launcher.run({ ...p, ...change } as Pair), /denied/);
  }
  for (const maxPairs of [0, -1, 129, 1.5]) {
    assert.throws(
      () =>
        new LocalLauncher({
          fleet,
          broker,
          active: () => true,
          maxPairs,
          image: `sha256:${"1".repeat(64)}`,
        }),
      /denied/,
    );
  }
  assert.throws(
    () =>
      new LocalLauncher({
        fleet,
        broker,
        active: () => true,
        maxPairs: 1,
        image: "latest",
      }),
    /denied/,
  );
  assert.equal(fleet.inventory.size, 0);
  assert.equal(fleet.retired.size, 0);
});

test("authority outage cannot prevent disposal after a hard deadline", async () => {
  const { fleet, broker } = setup();
  const active = reserved(pair());
  const expired = reserved({ ...pair(), deadline: Date.now() - 1 });
  fleet.inventory.set(active.id, active);
  fleet.inventory.set(expired.id, expired);
  await assert.rejects(
    sweepOrphans(fleet, broker, () => {
      throw Error("lease store unavailable");
    }),
    /cleanup/i,
  );
  assert.deepEqual(await fleet.list(), [active]);
});

test("cleanup has an independent hard timeout even if the provider ignores abort", async (t) => {
  t.mock.timers.enable({ apis: ["Date", "setTimeout"], now: 5000 });
  const { fleet, broker, launch } = setup();
  const entered = Promise.withResolvers<void>();
  fleet.dispose = async () => {
    entered.resolve();
    return Promise.withResolvers<void>().promise;
  };
  fleet.done.resolve();
  const p = pair();
  const run = launch().run(p);
  await entered.promise;
  const token = fleet.grants[0];
  assert(token);
  assert.throws(() => broker.exchange(token, scope(p, "base")), /denied/);
  t.mock.timers.tick(2000);
  await assert.rejects(run, /cleanup/i);
  assert.equal(fleet.inventory.size, 1);
});

test("stale admission and lease loss during preparation stop before any grant", async () => {
  const { fleet, launch } = setup(
    (t) => t.fence === 8 && fleet.guests.length === 0,
  );
  await assert.rejects(launch().run({ ...pair(), fence: 7 }), /denied/);
  assert.equal(fleet.retired.size, 0);
  await assert.rejects(launch().run(pair()), /failed/);
  assert.equal(fleet.guests.length, 1);
  assert.equal(fleet.grants.length, 0);
  assert.equal(fleet.retired.size, 1);
  assert.equal(fleet.inventory.size, 0);
});
