# Database upgrade and application rollback rehearsal

Run `scripts/upgrade.sh` as an unprivileged Linux user from the repository root. Use Go 1.27.5 with race detector support, the locked module dependencies, PostgreSQL 18 client and server binaries, Bash and GNU coreutils. The same environment used for `make test-control` supports this drill. No database argument is accepted. The script creates a private cluster without TCP, provisions two synthetic tenants, runs the upgrade test and removes the cluster. It never starts the scheduler, sends provider requests or connects to another database.

## What this proves

The initial five migration checksums and the previous API's prepared run detail query come from [5b06f53](https://github.com/nk10nikhil/BranchMind/commit/5b06f53ea49a9073d6225ec3e7e4f13c8441a51d). The test preserves an open restricted PostgreSQL connection and the old projection and scan types through all phases. It uses the current migration implementation and current API handlers. Full rollback of a prior deployed application image requires a separate staging rehearsal.

1. Seed two completed runs, two queued runs, two report references, accounting rows and two leased synthetic webhook deliveries. Read each tenant's completed run using the previous projection.
2. Apply the candidate SQL and deliberately fail the final test-only file with SQLSTATE 22012. Verify rollback of the candidate schema, new table, changed quotas and version ledger. Reuse the previous reader.
3. Hold the migration advisory lock and start two migration attempts against the candidate files. Require two actual blocked sessions in PostgreSQL before releasing the lock. Both attempts must succeed. Each SQL file must have one version row with its exact SHA-256 digest.
4. Check historical webhook and accounting rows. Sign in with each synthetic owner through the current Go API. Verify the original run and report reference, no invented historical findings and denial of another tenant's run and findings. Check the original prepared reader again.
5. Try the previous migration set against the upgraded database. Require refusal. Alter a historical migration in a temporary copy and require a checksum error. Rerun the unchanged code and confirm the old reader still sees the original rows.

The drill applies every migration present after 005. It is deliberately sensitive to incompatible changes. Retain historical SQL unchanged. Review the compatibility window, old client queries and pending job formats before updating the baseline. Any required backfill must use bounded, resumable batches with explicit verification before a later contract migration.

## When an upgrade fails

Pause rollout and new work. Capture the revision, failing migration, SQLSTATE, affected schema version and lock state without logging customer data or connection strings. Confirm whether the transaction committed using the version ledger and checksums. Investigate contention before retrying. Never force an advisory unlock, edit an applied migration or automatically reverse a data transformation.

For an uncommitted change, verify the pre-upgrade reader and repair the pending change through review. If the expansion committed, restore the last compatible application image while retaining the expanded schema. Fence incompatible worker leases first. Without a known compatible image, close intake and keep maintenance mode active. Reconcile billing, reports and outbox deliveries before resuming writes. For suspected corruption use a separate quarantined restore and compare checksums as described in [the recovery drill](../DEPLOYMENT.md). A local pass provides no evidence of live upgrade latency, production traffic cutover or cloud recovery.
