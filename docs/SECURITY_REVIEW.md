# Security review

Scope and unverified controls are in the [threat model](security/threat-model.md). Hosted release is blocked.

## Local checks
Chromium launched with its sandbox enabled. On Linux, smoke tests check that renderers have no effective capabilities, use seccomp and cannot gain privileges. Only the approved synthetic documents may run. Raw data remains out of generated evidence. Additional [isolation contracts](isolation/README.md) exercise bounded grants and destination policy. Hosted browser execution remains prohibited pending an independent network, hardened VM and external lifetime controls.

## 2026-12-21 local evidence

| Boundary | Check | Remaining risk |
| --- | --- | --- |
| Account and organization | API role matrix, forced RLS, membership view owner, fresh manager login, revoked second browser session | Synthetic users have no real identity assurance. Invitations are bound to existing local accounts. External delivery and account erasure remain unavailable. |
| Evidence | Viewers have no report ID, signed-in readers check expiry, exact digest and size. Browser rejected altered same-size JSON. | A compromised local account controls storage and the database. No independent signer. |
| Expiration | Seven-day logical expiry. Managed worker JSON can be removed by [local opt-in](control/retention.md). Unverified content is quarantined. | CLI bundles and orphaned storage require separate remediation. Downloaded copies are outside service control. |
| Broker | Ephemeral mutual TLS, database-backed one-use grants, session replay denial, cancelled jobs, wrong peer, expiry, role and receipt protections | Local loopback tests only. Separate broker identity, guest provisioning and immutable storage remain open. |
| Provider | Atomic reservation and binding, stale revision cancellation, synthetic signatures, claim fencing, deployment identity, mismatched Check denial, interruption and loss of responses | No live authorization, secret rotation, provider revocation or branch-protection proof. |
| Supply chain | Read-only CI with pinned actions, frozen installs, secret pattern check, module verification, dependency advisories and [offline provenance](operations/provenance.md) | Pattern checks have false negatives. Production image signing, registry verification and independent scanning are incomplete. |
| Operations | Private metrics, interrupted worker recovery, one settlement, database upgrade and restore | No remote alert delivery, cloud recovery, compromised host cleanup or real traffic rollback. |

**Release decision** remains blocked. The [test record](TEST_REPORT.md) covers synthetic control checks only. Keep the local API, worker and proof assets off public networks.

### Loopback request limits

The local API keeps a fixed one-minute window per process. It allows 600 requests including preflights, 300 authenticated requests per account and 480 scoped requests per organization. Organization accounting starts only after membership and permission checks. Sessions share an account limit. The direct socket peer has a separate budget of 60 local login requests and 120 webhook deliveries per minute. Forwarded identity headers have no effect.

Additional per-account ceilings are 10 project offboarding previews, 10 organization offboarding previews, 10 Check recovery requests, 10 project removal requests, 10 project removal cancellations, 10 report hold writes, 20 invitations, 20 membership removals, 20 role changes, 40 new runs, 40 retries, 40 replays and 60 report downloads per minute. These synthetic limits bound local work. A process restart resets the counters. A multi-instance deployment requires shared admission control, independent protection at ingress and capacity measurements. Keep persistent run reservations and one-time provider recovery independent of these limits.

## Managed JSON holds • 6918d5e

Migration 025 limits the API role to updating the hold flag and checks recent owner membership at the database boundary. A restrictive policy hides held rows from schedulers. Interrupted releases retain the prior hold, version and audit history. The trigger checks wall time again under lock to refuse a late request after a possible uncommitted unlink. Owner holds can consume storage indefinitely. Monitor capacity, keep recovery quarantined and reconcile any later holds before enabling cleanup. These controls cover synthetic local managed JSON only.

## Repository inventory and abandoned work

Migration 026 uses a dedicated role with no login, no membership for API or scheduler, no row-security bypass and no access to provider identifiers. The aggregate checks the session and owner again in the same snapshot. Direct runtime-role tests cover absent context, foreign organization, stale owner and current admin. The restore drill verifies grants and function ownership. The [abandoned Check policy](github/abandoned.md) requires an explicit local test transport. It cannot authorize a live Check.

## Empty project removal • 60347a4

Independent review identified two risks. Repeated requests could exhaust the allowance needed to cancel, and restoring a pending receipt could revive authority. A regression test reproduced the 429 during cancellation. Separate action allowances preserve cancellation capacity. Pending proofs are scoped to the original database name and server lifetime. The restore drill rejects a pending receipt on the recovery target. Both runtime roles lack direct project deletion grants.

A second owner from another tenant could neither read the receipt nor request or cancel removal with the exact IDs in the disposable test. Repeated writes returned the existing receipt. New work, disabled bindings, changed policy, rename, lost ownership, stale login, revoked session and contention all prevented removal. After a worker rollback a second poll removed the project once. Populated projects and organizations require a separate lifecycle with retention and recovery controls.
