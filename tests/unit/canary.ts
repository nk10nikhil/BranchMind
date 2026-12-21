import { test } from "node:test";
import assert from "node:assert/strict";
import {
  evaluate,
  recover,
  type Evidence,
  type Release,
  type Recovery,
} from "../../packages/release/canary.ts";
function sample(e: Evidence, index: number) {
  const entry = e.minutes[index];
  assert.ok(entry);
  return entry;
}
const image = `sha256:${"1".repeat(64)}`;
const staged: Release = {
  revision: "a".repeat(40),
  api: image,
  web: image,
  coordinator: image,
  migration: image,
  worker: image,
};
const prior = {
  ...staged,
  revision: "b".repeat(40),
  api: `sha256:${"2".repeat(64)}`,
};
const now = 1800000000000;
const healthy = (): Evidence => ({
  version: 1,
  observed: { ...staged },
  checks: {
    tls: true,
    auth: true,
    isolation: true,
    integrity: true,
    synthetic: true,
    exportedTest: true,
    cleanup: true,
  },
  minutes: Array.from({ length: 15 }, (_, i) => ({
    at: now - (14 - i) * 60000,
    requests: 100,
    errors: 0,
    jobs: 2,
    completed: 2,
    p95ReadMs: 110,
    p95AdmissionMs: 134,
    maxProgressMs: 1000,
    oldestQueueMs: 4000,
    memoryPercent: 38,
    cpuPercent: 55,
  })),
});
test("canary requires same staged digests, continuous fresh telemetry and adequate samples", () => {
  assert.equal(evaluate(staged, prior, healthy(), now).action, "eligible");
  assert.equal(
    evaluate(staged, prior, { ...healthy(), minutes: [] }, now).action,
    "hold",
  );
  const short = healthy();
  short.minutes.shift();
  assert.equal(evaluate(staged, prior, short, now).action, "hold");
  for (const change of [
    (e: Evidence) => {
      e.observed.web = prior.api;
    },
    (e: Evidence) => {
      e.observed.revision = prior.revision;
    },
    (e: Evidence) => {
      sample(e, 1).at += 60000;
    },
    (e: Evidence) => {
      for (const m of e.minutes) m.requests = 1;
    },
    (e: Evidence) => {
      for (const m of e.minutes) m.requests = 0;
    },
    (e: Evidence) => {
      sample(e, 2).completed = 1;
    },
    (e: Evidence) => {
      sample(e, 0).errors = 8;
    },
    (e: Evidence) => {
      sample(e, 3).p95ReadMs = 300;
      sample(e, 4).p95ReadMs = 300;
    },
    (e: Evidence) => {
      sample(e, 14).cpuPercent = 85;
    },
    (e: Evidence) => {
      sample(e, 14).p95AdmissionMs = 500;
    },
    (e: Evidence) => {
      sample(e, 14).maxProgressMs = 3001;
    },
    (e: Evidence) => {
      sample(e, 3).memoryPercent = NaN;
    },
  ]) {
    const e = healthy();
    change(e);
    assert.equal(evaluate(staged, prior, e, now).action, "rollback");
    assert.equal(evaluate(staged, null, e, now).action, "maintenance");
  }
  assert.equal(
    evaluate(staged, prior, healthy(), now + 120000).reason,
    "stale-metrics",
  );
});
test("every safety check can halt the first rollout immediately", () => {
  for (const key of Object.keys(
    healthy().checks,
  ) as (keyof Evidence["checks"])[]) {
    const proof = healthy();
    proof.checks[key] = false;
    proof.minutes = [];
    assert.deepEqual(evaluate(staged, null, proof, now), {
      action: "maintenance",
      reason: key,
    });
    assert.equal(evaluate(staged, staged, proof, now).action, "maintenance");
  }
});
test("automated recovery closes intake, routes the prior digest, fences jobs and checks recovery", async () => {
  const calls: string[] = [];
  const ops: Recovery = {
    async closeAdmission() {
      calls.push("close");
    },
    async route(r) {
      calls.push(r?.api ?? "maintenance");
    },
    async fence() {
      calls.push("fence");
    },
    async verify(r) {
      calls.push("verify");
      return r?.api === prior.api || !r;
    },
  };
  const proof = healthy();
  proof.checks.isolation = false;
  for (const previous of [null, prior]) {
    calls.length = 0;
    assert.equal(
      await recover(evaluate(staged, previous, proof, now), previous, ops),
      previous ? "restored" : "closed",
    );
    assert.deepEqual(calls, [
      "close",
      previous?.api ?? "maintenance",
      "fence",
      "verify",
    ]);
  }
  for (const failure of ["route", "verify", "fence", "closeAdmission"]) {
    calls.length = 0;
    await assert.rejects(
      recover(evaluate(staged, prior, proof, now), prior, {
        ...ops,
        [failure]: async () => {
          calls.push(failure);
          throw Error("sensitive provider details");
        },
      }),
      /Recovery requires intervention/,
    );
    assert.ok(calls.includes("fence"));
    assert.equal(calls.at(-1), failure === "route" ? "route" : "maintenance");
  }
  await assert.rejects(
    recover(evaluate(staged, prior, healthy(), now), prior, ops),
    /not requested/,
  );
});

test("rollback destination cannot be swapped after the decision", async () => {
  const bad = healthy();
  bad.checks.integrity = false;
  const decision = evaluate(staged, prior, bad, now);
  let routed: Release | null | undefined;
  const result = await recover(decision, staged, {
    async closeAdmission() {},
    async fence() {},
    async route(r) {
      routed = r;
    },
    async verify(r) {
      return r === null;
    },
  });
  assert.equal(result, "closed");
  assert.equal(routed, null);
});
