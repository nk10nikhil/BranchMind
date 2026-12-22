# Local control plane

This is a synthetic single-machine environment. Only run it in a trusted developer account. It accepts the bundled address demo and rejects other revisions, user code and arbitrary URLs. It refuses to start outside local mode. It has no hosted credential flow, VM sandbox, network gateway or production identity provider.

## Run and verify

Use Go 1.27.5, PostgreSQL 18.7 server and client binaries, Node from .node-version, Bash, curl and jq. Include PostgreSQL's bin directory in PATH. The scripts also recognize unpacked tools under .tools. Run as an ordinary user from the repository root.

```sh
make bootstrap
scripts/control-test.sh
scripts/control-dev.sh
# From a second terminal while the server is running
scripts/control-smoke.sh
```

The dev command creates a disposable database and starts the API on http://127.0.0.1:8080 plus one coordinator. Use Ctrl+C to stop both and remove the temporary database. Evidence stays in the private local .branchmind directory. Never point the scripts at a live database. Every launch creates its own restricted temporary directory, starts an unprivileged local cluster on a private Unix socket without TCP and applies migrations and seeds. Local socket trust assumes all processes under this OS user are trusted. The coordinator launches only the checked-in synthetic CLI adapter. It passes PATH, HOME and the optional browser-cache path, with no inherited database settings. This model cannot provide malicious-worker containment.

[OpenAPI v1](../../services/control/api/openapi.json) describes 38 operations. The client uses credentialed fetch from http://127.0.0.1:3000 or the explicit loopback BM_WEB_ORIGIN. Mutations require an exact Origin and the X-BranchMind header set to 1. All tenant calls use X-Organization-ID. The login endpoint accepts only seeded synthetic identities. The host-only HttpOnly SameSite Strict cookie expires after 30 minutes idle or eight hours total, rotates at login and is revoked at logout. HTTP is local only.

| User | Organization | Permissions |
| --- | --- | --- |
| alice | Atlas | Owner, all local actions |
| bob | Boreal | Owner, all local actions |
| ada | Atlas | Admin, restricted [team management](members.md) |
| erin | Atlas | Engineer, summaries, evidence and execution |
| ruth | Atlas | Reviewer, summaries, evidence and [finding decisions](review.md) |
| vera | Atlas | Viewer, summaries only |

Get synthetic digest prefixes from GET /v1/revisions. POST one exact pair with an integer seed, budget in seconds and an Idempotency-Key to a project. Keys are scoped to organization, project and actor. Equal requests return the same receipt. Changed bodies return 409. Admission reserves units and persists the job, first event, outbox and audit row atomically. The budget includes queue time. Use 90 seconds for a local trial. Fetch run summaries in descending creation and ID order using nextCursor. For status, request JSON or a bounded text/event-stream response and reconnect with Last-Event-ID. Authentication and membership are checked on every reconnect. The report route serves checked JSON after verifying access, expiry and SHA-256. The synthetic revision identifiers are 40-digit prefixes of fixture digests, not Git commit identifiers.

## Data ownership

```mermaid
erDiagram
  users ||--o{ identities : maps
  users ||--o{ sessions : opens
  users ||--o{ memberships : holds
  organizations ||--o{ memberships : grants
  organizations ||--o{ projects : owns
  organizations ||--|| quotas : limits
  organizations ||--o{ audit_events : records
  projects ||--o{ policy_versions : pins
  policy_versions ||--o{ runs : governs
  runs ||--|| idempotency_keys : identifies
  runs ||--o{ run_events : appends
  runs ||--|| jobs : dispatches
  jobs ||--o{ job_attempts : fences
  job_attempts ||--o| reports : publishes
  reports ||--o| deletion_tasks : schedules
  reports ||--o| findings : verifies
  findings ||--o{ decisions : scopes
  runs ||--o{ run_links : originates
  findings |o--o{ run_links : replays
  users ||--o{ decisions : reviews
  runs ||--|| usage_reservations : reserves
  usage_reservations ||--o| usage_ledger : settles
  runs ||--o{ outbox : records
```

- The API and scheduler each cap their pgx pool at eight connections. Two processes consume at most 16 of the local 40 slots. Migration and administration share the remaining 24. Runtime logins cannot own public tables, bypass RLS or act as superusers. The API resolves the actor from a hashed opaque session, verifies membership under RLS, then sets the organization within the same transaction. Tenant references use composite keys. Scheduler grants cover dispatch and settlement and exclude sessions.
- The migration runner serializes with a transaction advisory lock and checks numbered SQL file hashes. Changes are additive. Do not edit an applied file. Add a forward migration and test both fresh and repeated installs. Only the disposable bootstrap owns the local superuser.
- Each job embeds its current lease. Claim uses a short transaction with an admission lock, per-organization rotation, row locking and SKIP LOCKED. Limits are four across replicas, two per seeded organization and one per project. Each coordinator executes one attempt at a time. A 15-second lease, one-second heartbeat, immutable deadline, attempt UUID and monotonically increasing fence guard publication. Recovery applies jitter and stops after three claims. Cancellation fences immediately. Finalization records events, evidence metadata, accounting and outbox state together. The usage ledger charges only successful final attempts, rounded up to whole seconds. Cancellation, expiry and failure release reservations at zero units. Costs of failed attempts are unmetered in this demo.
- The local report adapter accepts at most 2 MiB of JSON. Report access expires at seven days. Managed JSON files support [opt-in expiration](retention.md). Orphan reconciliation and 30-day metadata retention are pending. Session, audit and run rows disappear when the disposable cluster stops. Outbox records have no external delivery consumer yet.

## Evidence and limits

On 2026-12-21, Ubuntu 26.04 amd64, scripts/control-test.sh passed vet and race-enabled tests against PostgreSQL 18.7 after fresh and repeated migrations 001–003. Tests cover anonymous access, role rules, origin and CSRF rejection, two tenants, composite foreign keys, rollback and connection reuse, eight concurrent admissions, six concurrent claims, expiry, retries, stale results, cancellation, duplicate settlement, over-budget rollback, opaque cursor traversal and all documented HTTP route registrations. The initial dev invocation lacked the local Node bin directory. The launcher now includes it. scripts/control-smoke.sh then verified a live local API submission, browser execution, one blocking verdict, the Delhi and Dehradun IDs, six ordered events and logout.

This is partial M05–06 evidence. The remaining work includes approved OIDC and HTTPS, email delivery, custom policies, project restrictions, independent hosted broker enforcement, signed artifact grants, complete outbox recovery, durable deployment, automatic deletion, audit retention, shared throttling, cross-version clients and hostile-worker isolation. The local limiter includes [per-account, tenant and operation limits](../SECURITY_REVIEW.md) within a 600-request process ceiling. A local-only HTTP contract and synthetic security tests do not verify production readiness.

### Project history
The run list applies filters before pagination. Submit Search history to match a literal substring of a revision, run ID, status, verdict or seed. More filters accepts the exact synthetic account name, verdict, UTC creation day and, for evidence readers, a rule with an unexpired report. A query such as `?author=alice&verdict=blocking&rule=selected-city&limit=15` uses descending creation time and ID. Keep the filters unchanged when sending nextCursor. Dashboard links preserve filters. URLs may enter browser history, so never put sensitive text into a filter. Local fixtures have immutable revisions and no branch name.

## Project names and slugs

Owners and admins can PATCH `/v1/projects/{id}` with `expectedVersion` and a name, a slug or both. Save the returned version for the next edit. A changed project increments its version and produces an audit entry in the same transaction. An unchanged submission keeps both intact. A 409 with `stale_project` asks the editor to reconcile the saved fields with the draft. A 409 with `slug_taken` requires a different slug within that organization. Links and existing runs use the stable project UUID.

## Comparison limits

All members can read `GET /v1/projects/{id}/policy`. Owners and admins can use **Set run limit** or POST `{"expectedVersion":1,"budgetCap":90}` to the same path. Limits are 1–600 seconds per run including queue time. Saving a changed value creates an immutable revision and one audit entry. Existing jobs keep their deadlines. A stale edit returns HTTP 409 and preserves the draft for review.

Send the displayed `policyVersion` on a new comparison. Older clients may omit it to select the current revision at admission. A new retry or replay against a retired policy returns `stale_policy`. Start a fresh comparison after reviewing the new limit. Repeating a previously accepted request with the same key returns its original receipt even if the limit has fallen. A different seed, budget, source or explicitly conflicting policy version requires a new key. Evidence permissions and expiration still apply.

A shared transaction lock per project lets concurrent submissions proceed together. Publication takes the exclusive lock, then reads the latest revision before inserting. The database checks the cap and revision on run insertion. The digest includes the resolved version using the original v1 encoding.
