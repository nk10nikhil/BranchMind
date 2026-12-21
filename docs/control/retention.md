# Local evidence expiration

The local API stops serving records when the database expiry passes. Migration 002 sets seven days by default. The [cleanup primitive](../../services/control/internal/local/retention.go) operates on a single synthetic report. There is no automatic deletion schedule or general workspace cleanup command in this primitive.

## Coordinator contract

1. Use a private local evidence root owned by an unprivileged process. Open it with Go’s `os.OpenRoot` from a trusted parent. Only run in local mode. Exclude other writers from the claimed directory. A private user account, local filesystem and trusted parent paths are required. Same-user races and bind mounts are outside this boundary.
2. Obtain an exclusive task for an expired report from the authorized organization and run. Confirm no hold, pending replay or unexpired reference prevents removal. Load the immutable report UUID, expiry, byte counts and SHA-256 digests recorded at publication. Use database time. Do not derive authority by scanning disk, file age, user input or an expired download link.
3. Pass that record and the open root to `local.ExpireReport`. Each nonempty report directory requires a private regular `run.json` of at most 2 MiB. Optional `report.html` and `junit.xml` files require separate trusted fingerprints and are capped at 8 MiB and 64 KiB respectively. The function refuses symlinks, hard links, unknown entries, oversized files, checksum mismatches and group or other access. It checks every file before deleting any.
4. Record the returned file count even on error. Unlinking is irreversible. Cleanup removes derived files first, JSON last, then the empty directory. An interrupted task can retry the same immutable record. An absent directory returns zero and no error. A missing JSON with surviving sidecars requires investigation. Do not log paths, hashes or report contents.
5. On policy or integrity errors stop and reconcile in a protected environment. For an I/O failure, verify ownership and storage health before bounded retries. Preserve the claim and journal until cleanup is confirmed. Logical access expiry must continue even if physical deletion fails.

The original local worker creates JSON, HTML and JUnit while the reports table records only JSON integrity. Untracked sidecars intentionally block cleanup. Use a JSON-only worker store or record every fingerprint at trusted publication before enabling a coordinator. CLI evidence and downloaded copies remain independently owned. PostgreSQL metadata, findings, backups, legal holds, remote storage and the proposed 30-day metadata policy require separate lifecycle controls.

## Verify without real data

From the repository root with the pinned Go toolchain on PATH and an unprivileged Linux account, run

```sh
cd services/control
go vet ./internal/local
go test -race -count=3 ./internal/local -run 'ExpireReport|Expiration'
```

These tests use Go temporary directories, synthetic contents and injected permission errors before and after unlink. They exercise validation, cancellation, private storage, interrupted cleanup and idempotent retries. No existing report directory or database is needed.
