import { z } from "zod";

// Policy only. No provider credentials, SDK or remote deployment path.
const digest = z.string().regex(/^sha256:[0-9a-f]{64}$/);
const release = z.strictObject({
  revision: z.string().regex(/^[0-9a-f]{40}$/),
  web: digest,
  api: digest,
  coordinator: digest,
  worker: digest,
  migration: digest,
});
export type Release = z.infer<typeof release>;
const checks = z.strictObject({
  tls: z.boolean(),
  auth: z.boolean(),
  isolation: z.boolean(),
  integrity: z.boolean(),
  synthetic: z.boolean(),
  exportedTest: z.boolean(),
  cleanup: z.boolean(),
});
const count = z.int().min(0).max(100000000);
const ms = z.number().min(0).max(3600000);
const minute = z.strictObject({
  at: z.int().positive(),
  requests: count,
  errors: count,
  jobs: count,
  completed: count,
  p95ReadMs: ms,
  p95AdmissionMs: ms,
  maxProgressMs: ms,
  oldestQueueMs: ms,
  memoryPercent: z.number().min(0).max(100),
  cpuPercent: z.number().min(0).max(100),
});
const proof = z.strictObject({
  version: z.literal(1),
  observed: release,
  checks,
  minutes: z.array(minute).max(15),
});
export type Evidence = z.infer<typeof proof>;
type Decision = {
  action: "hold" | "eligible" | "rollback" | "maintenance";
  reason: string;
  fallback?: Release;
};
function same(a: Release, b: Release) {
  return (Object.keys(a) as (keyof Release)[]).every((k) => a[k] === b[k]);
}
// The caller supplies trusted, verified releases separately from observations.
// Times are UTC minute-end timestamps in milliseconds.
export function evaluate(
  staged: Release,
  prior: Release | null,
  observations: unknown,
  now = Date.now(),
): Decision {
  const target = release.safeParse(staged);
  const last = release.safeParse(prior);
  const input = proof.safeParse(observations);
  const stop = (reason: string): Decision => ({
    action:
      last.success && target.success && !same(last.data, target.data)
        ? "rollback"
        : "maintenance",
    reason,
    ...(last.success && target.success && !same(last.data, target.data)
      ? { fallback: last.data }
      : {}),
  });
  if (
    !target.success ||
    (prior !== null && !last.success) ||
    !input.success ||
    !Number.isSafeInteger(now) ||
    now <= 0
  )
    return stop("invalid-evidence");
  const { observed, checks, minutes } = input.data;
  if (!same(target.data, observed)) return stop("release-mismatch");
  for (const [name, ok] of Object.entries(checks)) if (!ok) return stop(name);
  let requests = 0,
    errors = 0,
    completed = 0,
    previous = 0,
    breaches = 0;
  for (const point of minutes) {
    if (
      point.at % 60000 !== 0 ||
      point.at > now ||
      (previous && point.at - previous !== 60000) ||
      point.errors > point.requests ||
      point.completed > point.jobs
    )
      return stop("invalid-sample");
    previous = point.at;
    requests += point.requests;
    errors += point.errors;
    completed += point.completed;
    const bad =
      (point.errors * 200 >= point.requests && point.requests > 0) ||
      point.p95ReadMs >= 300 ||
      point.p95AdmissionMs >= 500 ||
      point.maxProgressMs > 3000 ||
      point.memoryPercent >= 85 ||
      point.cpuPercent >= 85 ||
      point.oldestQueueMs > 30000;
    breaches = bad ? breaches + 1 : 0;
    if (breaches >= 2) return stop("consecutive-breaches");
  }
  if (previous && now - previous >= 120000) return stop("stale-metrics");
  if (minutes.length < 15)
    return { action: "hold", reason: "observation-window" };
  if (
    requests < 1000 ||
    completed < 20 ||
    minutes.some((m) => m.requests === 0)
  )
    return stop("insufficient-traffic");
  if (
    errors * 200 >= requests ||
    breaches ||
    minutes.some((m) => m.jobs !== m.completed)
  )
    return stop("unhealthy-window");
  return { action: "eligible", reason: "review-required" };
}

export interface Recovery {
  closeAdmission(): Promise<void>;
  route(release: Release | null): Promise<void>;
  fence(): Promise<void>;
  verify(release: Release | null): Promise<boolean>;
}
// A failed recovery must remain closed. Never reverse schema migrations.
export async function recover(
  decision: Decision,
  prior: Release | null,
  ops: Recovery,
) {
  if (decision.action !== "rollback" && decision.action !== "maintenance")
    throw Error("Recovery not requested");
  const verified = release.safeParse(prior);
  const destination =
    decision.action === "rollback" &&
    verified.success &&
    decision.fallback &&
    same(verified.data, decision.fallback)
      ? verified.data
      : null;
  const failures: string[] = [];
  async function attempt(name: string, op: () => Promise<void>) {
    try {
      await op();
    } catch {
      failures.push(name);
    }
  }
  await attempt("admission", () => ops.closeAdmission());
  await attempt("routing", () =>
    ops.route(failures.length ? null : destination),
  );
  await attempt("fence", () => ops.fence());
  if (!failures.length)
    await attempt("verification", async () => {
      if (!(await ops.verify(destination))) throw Error();
    });
  if (failures.length) {
    await attempt("maintenance", () => ops.route(null));
    throw Error(`Recovery requires intervention (${failures.join(", ")})`);
  }
  return destination ? "restored" : "closed";
}
