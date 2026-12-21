# Synthetic GitHub lifecycle checks

The local HTTP endpoint remains disabled without a test secret. Run `make test-control` against a fresh disposable PostgreSQL 18 cluster. The tests use local HTTP recorders, random ephemeral signing secrets and the seeded Atlas and Boreal projects. There is no GitHub App installation, live PR or remote Check in these tests.

GitHub delivers [installation events](https://docs.github.com/en/webhooks/webhook-events-and-payloads#installation) to Apps by default. Verify the signature over the exact bytes before acting. Follow [GitHub's delivery guidance](https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks) for the event type and delivery ID. Keep a distinct high-entropy webhook secret per App. Delivery headers are outside the signed body. BranchMind also checks payload shape and deduplicates byte-identical signed bodies under the same installation. Reusing an ID for different bytes within an organization returns 409.

| Event | Effect after signature and binding checks |
|---|---|
| `installation` with `suspend` or `deleted` | Requires positive installation, App and account IDs. Uses durable bindings across projects and organizations, independent of the delivered repository list. Receipts, disabled bindings, superseded pending work and cleared claim IDs commit together. |
| `pull_request` with `closed` | Requires a valid `pull_request.updated_at`. Keeps a terminal event. Invalidates active and queued work for the same installation, repository and PR at or before this timestamp. |
| Open, reopen, synchronize or ready for review | Requires an enabled same-repository binding. A timestamp missing, equal to or older than a known close cannot revive work. The dispatcher must recheck current state and both revisions. |
| Unsuspend, create or other unsupported action | Rejected. No event grants access automatically. |

Migration 006 retains the tenant and delivery primary key and the full composite foreign key on PR receipts. An installation receipt belongs to an organization and carries no individual repository or project. Runtime roles cannot update or delete receipts. Transaction-local scope and row policies limit invalidation to visible pending work. The API can disable a binding only with a matching revocation receipt. It cannot re-enable one. Transaction-scoped advisory locks serialize delivery and revocation for the same installation and order updates to a single PR. No database locks span a provider call.

## Reconciliation and remaining work

- A failed transaction rolls back all scopes. Pause dispatch on failed revocations, reconcile installation access through the trusted provider and redeliver the signed event. Check all affected bindings and active claims before resuming. Never edit existing receipts or trusts from webhook content.
- Recheck the active claim and installation before each write. Evict cached installation tokens and cancel ongoing comparisons when access changes. A revoked database claim cannot settle. The database cannot recall a request already sent to a provider.
- Re-enabling requires explicit, independently verified administrator action. A repeat suspension with byte-identical payload would deduplicate against a retained receipt. Include a verified binding generation and provider state reconciliation before supporting reactivation. Per-repository removal, external credential revocation, large-installation capacity and live payload compatibility still require separate validation.
- Existing pre-006 closed events lack the provider timestamp. Reconcile any old pending deliveries against the authoritative provider before restarting a consumer after upgrade. Keep ingress disabled until all readers support both receipt shapes.
