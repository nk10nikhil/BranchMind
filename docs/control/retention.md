# Local evidence expiration

The local API stops serving records when the database expiry passes. Migration 002 sets seven days by default. The [cleanup primitive](../../services/control/internal/local/retention.go) operates on a single synthetic report. Migration 013 and the coordinator add an opt-in schedule for synthetic worker evidence.

## Coordinator contract

1. Use a private local evidence root owned by an unprivileged process. Open it with Go’s `os.OpenRoot` from a trusted parent. Only run in local mode. Exclude other writers from the claimed directory. A private user account, local filesystem and trusted parent paths are required. Same-user races and bind mounts are outside this boundary.
2. Obtain an exclusive task for an expired report from the authorized organization and run. Confirm no hold, pending replay or unexpired reference prevents removal. Load the immutable report UUID, expiry, byte counts and SHA-256 digests recorded at publication. Use database time. Do not derive authority by scanning disk, file age, user input or an expired download link.
3. Pass that record and the open root to `local.ExpireReport`. Each nonempty report directory requires a private regular `run.json` of at most 2 MiB. Optional `report.html` and `junit.xml` files require separate trusted fingerprints and are capped at 8 MiB and 64 KiB respectively. The function refuses symlinks, hard links, unknown entries, oversized files, checksum mismatches and group or other access. It checks every file before deleting any.
4. Record the returned file count even on error. Unlinking is irreversible. Cleanup removes derived files first, JSON last, then the empty directory. An interrupted task can retry the same immutable record. An absent directory returns zero and no error. A missing JSON with surviving sidecars requires investigation. Do not log paths, hashes or report contents.
5. On policy or integrity errors stop and reconcile in a protected environment. For an I/O failure, verify ownership and storage health before bounded retries. Preserve the claim and journal until cleanup is confirmed. Logical access expiry must continue even if physical deletion fails.

## Enrollment and limits

New worker jobs persist JSON alone. The dashboard builds a replay after verifying the report against its manifest. Publishing the JSON checksum and creating a deletion task happen in the same transaction as the completed run. CLI demos still write JSON, HTML and JUnit with no enrollment. Pre-013 reports remain unmanaged. Never enroll existing report folders based on their names.

With an unprivileged, trusted synthetic workspace, use `BM_LOCAL_EXPIRY=1 make control` to enable irreversible file removal after seven days. The default is off. Every minute the local coordinator processes at most eight rows. It locks one expired task with SKIP LOCKED, skips unfinished replays and checks database time against both expiry and retry availability. It keeps the task locked during the bounded local file operation. Never point this adapter at shared or remote storage. Errors stop the current batch. Storage I/O failures have at most three attempts with jitter. Policy and integrity failures quarantine the task immediately. Completion records the terminal state, timestamp and attempt count. Interruption between unlink and commit is recoverable on the next attempt.

Owners and admins can open Report retention or GET `/v1/organizations/{id}/retention` to inspect active managed reports, expired pending work, removed files, quarantine and legacy counts. Quarantine prevents automatic retries. Inspect the private report and stored metadata separately. Preserve unexpected contents and obtain authorization before remediation. No force-delete action is provided.

The local database disappears when the dev process stops. Its cleanup schedule cannot survive that reset, and files can outlive their records. Physical deletion of orphan files, exported copies, findings, backups, legal holds, hosted storage and 30-day metadata retention need separate lifecycle controls. Logical report expiry remains independent of cleanup.

## Pause cleanup for one managed report

An owner can select a completed run and choose **Check report hold**. Confirm **Place hold** to preserve its managed JSON or **Release hold** to resume normal cleanup. Confirming release after expiry can allow immediate removal. Compare the [narrow](../verification/hold-360.png) and [wide](../verification/hold-1280.png) confirmation views. Neither operation extends the download window. Exported files and backups are independent.

Use GET and POST at `/v1/runs/{id}/retention-hold` with the organization header. POST also requires the write header, owner sign-in within five minutes, the exact `confirmRunId`, the current integer `version` and an `action` of `hold` or `release`. A stale version, duplicate action or missed deadline yields a conflict. Recheck status before retrying. Writes have a ten-request limit per account per minute in each local API process. Each accepted change advances the version and records `report.held` or `report.released` in the transaction.

Migration 025 hides held tasks from the scheduler database role, including older workers. Only pending tasks with no previous cleanup attempt can be held. A new hold must precede the cleanup deadline even if the worker is stopped, because a prior unlink could have survived a rollback. The trigger checks the clock after obtaining the row lock. Existing holds can still be released after expiry. Retention and both offboarding previews display held files as a subset of active and expired files. The dashboard discards all open retention, offboarding and audit snapshots after a local write attempt. Reopen them to see current counts. Refresh after changes in another session.

A hold survives a database dump and restore that includes the hold. Keep cleanup stopped during recovery until the restored state is reconciled with any changes since the backup. A local cleanup pause cannot ensure regulatory preservation or recover missing evidence.

## Verify without real data

From the repository root with the pinned Go toolchain on PATH and an unprivileged Linux account, run

```sh
cd services/control
go vet ./internal/local
go test -race -count=3 ./internal/local -run 'ExpireReport|Expiration'
```

These tests use Go temporary directories, synthetic contents and injected permission errors before and after unlink. They exercise validation, cancellation, private storage, interrupted cleanup and idempotent retries. No existing report directory or database is needed.

Run `make test-control` for the database-backed sweep in a fresh temporary directory, including a locked task, tampered file, unavailable root, retry and idempotent completion.

## Project offboarding preview

An owner who signed in within five minutes can request `GET /v1/projects/{id}/offboarding-preview` with the organization header. Each account has ten requests per minute across sessions. The snapshot covers the project version, policy versions, runs, unfinished jobs, unsettled units and the same five report categories used for organization retention. It excludes external copies, orphaned files and backups. Pending jobs can settle immediately after the read. Refresh before using the counts.

The route accepts no query, body or confirmation. It cannot cancel jobs, delete data, or authorize subsequent cleanup. The separate empty-project workflow rechecks eligibility at execution. Any project with a run is excluded.

From the dashboard select the project, then choose **Preview project offboarding** below the organization retention controls. The panel resets when the selected project or version changes. Refresh to check current counts. See the [mobile](../verification/impact-360.png) and [desktop](../verification/impact-1280.png) examples.

## Organization offboarding preview

A recently authenticated owner can request `GET /v1/organizations/{id}/offboarding-preview` with a matching organization header. The five-minute sign-in window and count-only restrictions also apply here. This scope has its own ten-read allowance per account per minute. Projects, members, owners, invitations, jobs, reservations and reports share a single PostgreSQL statement snapshot. Owners are a subset of members. Invitations exclude expired, revoked and accepted records. Grouped access counts are independent of job counts.

Both previews return `enabledBindings` and `disabledBindings` for local repository settings. Migration 026 adds a count-only function with a dedicated role. It requires a current owner session, scopes the read to the organization and optional project, and returns no row when authorization fails. Its owner cannot read installation, service actor or repository IDs. These counts cannot establish live installation access. A dashboard connected to an older API flags missing counts as unavailable.

Backups, orphan files, prior exports and legal hold decisions are outside both previews. Neither route can authorize or start offboarding. The worker's existing report expiry mechanism is independent.

Select **Preview organization offboarding** below the retention controls. The organization panel includes every project, even when the project picker is empty. Its counts can differ from a separately loaded project snapshot. See the [narrow](../verification/organization-360.png) and [wide](../verification/organization-1280.png) layouts.

## Remove an empty synthetic project

Migration 027 enables removal only for new projects created through the updated local API. Projects that predate the migration, seeded examples and projects created with the sample slug are excluded even after a rename. This workflow leaves organization membership, existing runs, evidence, billing, provider access and backups alone.

1. Sign in as an owner within five minutes. Open **Preview project offboarding**. Look for **Empty project removal** below the counts. The control requires zero runs, zero bindings including disabled ones, and only the initial policy. A preview is read-only.
2. Choose **Remove empty project**. Review the warning and type the exact slug. **Keep project** dismisses the form. **Confirm removal** submits an irreversible removal request with a 30-second grace period. See the [narrow](../verification/removal-360.png) and [wide](../verification/removal-1280.png) layouts.
3. Use **Cancel removal** to withdraw a pending request. The coordinator processes at most one request per second. Check the receipt using **Refresh removal status**. If the outcome is unknown, read the receipt before attempting another write.
4. A removed project loses its project and initial policy rows. Choose **Reload workspace**. The audit log and removal receipt remain. A blocked request preserves the project. Recheck dependencies and sign in again before starting a new request.

GET `/v1/projects/{id}/removal` returns the latest receipt, or 404 if none is visible. POST to the same route requires the organization and write headers, `action` of `request` or `cancel`, a UUID `requestId`, the matching `confirmProjectId`, exact `confirmSlug` and `expectedVersion`. Use the same request ID for retries and cancellation. A conflicting payload cannot overwrite the receipt. Requests and cancellations have separate ten-write allowances per account per minute, subject to overall account, tenant and server limits.

The coordinator rechecks owner membership, original login, project version, slug, policy, runs, idempotency records and bindings. Lock contention or foreign key conflicts block removal. A new database name or PostgreSQL restart invalidates the pending authorization. Database restore still requires quarantine and reconciliation as described in the [runbook](../operations/runbooks.md). Full organization and populated project offboarding remain unavailable.
