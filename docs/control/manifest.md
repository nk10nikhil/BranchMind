# Local evidence manifest

Use the same signed-in synthetic account and `X-Organization-ID` header as the run. The admission receipt, run detail and project history expose the same run ID, immutable `configDigest` and relative `statusUrl`. A retry or replay has its own receipt. The configuration digest covers the dataset, project, policy version, approved revisions, seed and budget, plus the source when applicable. Keep idempotency keys private.

1. Poll the receipt's status URL until completion. A completed run can lack evidence.
2. Read `GET /v1/runs/{id}/manifest` with an owner, admin, engineer or reviewer account. Check version 1, run ID, project ID, report ID, configuration digest and expiry. The server verifies the stored JSON file on each request. The local adapter accepts up to 2 MiB.
3. Fetch `GET /v1/runs/{id}/report` with the same authorization. Compare the decoded HTTP response body's byte count and SHA-256 with the manifest's `bytes` and `sha256` before parsing. Hash the exact JSON bytes, including whitespace. Treat discrepancies as unavailable evidence. Each route authorizes independently.

The API commits an audit request record before accessing local files. No storage location, execution token or report body appears in the manifest. The server returns 403 for a viewer, 404 for an absent or already expired scoped record, and 410 if the verified bytes cannot be served. A manifest does not grant future access. The local filesystem and PostgreSQL share the trusted development account. Integrity checks do not provide independent signing or hosted artifact isolation.

Run `make test-control` to exercise tenant boundaries, evidence roles, missing files, same-length mutations, incorrect byte counts, expiry, exact HTTP bytes and the immutable receipt.
