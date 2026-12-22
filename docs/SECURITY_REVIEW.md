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
