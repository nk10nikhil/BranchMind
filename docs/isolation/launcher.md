# Paired worker lifecycle

**Local contract only.** [LocalLauncher](../../workers/browser/launcher.ts) calls an injected fleet adapter. The only implementation is an in-memory [test double](../../workers/browser/launcher.test.ts). These tests create no VM, disk, credential, network connection or billable resource. Hosted execution stays disabled.

## Verification

Use Node 26.15.1 with the frozen root install. Run from the repository root.

```sh
node --test workers/browser/launcher.test.ts
node --test workers/browser/isolation.test.ts
```

Ten lifecycle tests passed on Ubuntu 26.04 amd64 on 2026-12-21. They cover competing launchers, immutable input snapshots, distinct sides and grants, shared-resource rejection, partial and ambiguous allocation, cancellation, deadlines, stale fences, disposal timeouts and independent sweep recovery. Two regressions surfaced while developing the tests. Cancellation originally left grants valid until the next microtask, and a lease lookup error stopped disposal of expired tickets. Cancellation now revokes synchronously and the independent sweep continues processing known expirations while reporting any unresolved lookup.

## Contract for trusted code

1. The coordinator supplies validated immutable previews, lease identity, deadline, and the remaining evidence allocation. Validate the live tenant, job, attempt and fence before reserving, between provisioning operations, and again on every broker operation. Send lease loss through the cancellation signal while a provider call is pending.
2. The process bounds outstanding launches synchronously. The fleet adapter must separately reserve a pair atomically across all launchers, reject duplicate attempts, enforce its own approved ceiling and hold the reservation through confirmed disposal. The local upper bound of 128 pairs reflects the broker's 256-side issuance limit. It confers no deployment capacity or approval.
3. Each ticket has a random ID. Prepare two distinct guest IDs and two distinct provisioning volumes for the same ticket before issuing either grant. The policy requests a pinned image digest, separate isolated networking, encryption, delete-on-termination, a read-only root, Chromium sandboxing, unprivileged execution and finite CPU, RAM, temporary disk and process limits. Metadata, instance roles and inbound access are disabled in the requested policy.
4. Each guest gets a separate single-use bootstrap through the provisioning port. Never put the secret into a tag, user data, log or general browser environment. The pair splits at most 100 MiB of evidence between the two grants. [LocalBroker](../../workers/browser/broker.ts) bounds each grant to 30 seconds and the attempt deadline to ten minutes. The trusted coordinator owns completion and the product verdict.
5. Terminate both sides on completion, revocation, expiry or any ambiguous failure. The provider must fence subsequent creates by ticket even when a reservation reply is missing. Dispose must be idempotent and protect unrelated resources. The local supervisor waits up to two seconds for confirmation before raising a cleanup failure. Keep unconfirmed allocations charged to the fleet ceiling and alert operators.

## Recovery and release gates

Run `sweepOrphans` independently of the launcher's memory against the authoritative, deployment-scoped provider inventory. Include reservations and partially created resources. The sweep rejects ambiguous inventory, revokes grants before disposal, handles four tickets per batch and leaves live tickets untouched. An unavailable lease lookup preserves uncertain unexpired resources while still expiring overdue tickets. Freeze new launches on inventory or cleanup errors, investigate the failed ticket and rerun reconciliation. Confirm guest termination, deletion of every volume and partial upload, and reservation settlement before resuming.

Real fleet inventory, durable admission and capability storage, authenticated provisioning, enforced network and host policy, independent deadline termination outside the Node process, a scheduled sweeper, provider quotas, alert delivery and verified deletion remain release gates. The in-process timer cannot enforce a deadline during process failure. See the [remaining isolation checks](README.md) before any authorized staging exercise.
