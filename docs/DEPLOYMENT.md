# Deployment

Local only. Keep hosted launch disabled. Require account, region, role, DNS, concurrency, cost approval and protected staging before any apply. Production requires separate approval after verified staging and recovery.

## Recovery rehearsal
Run make restore as an unprivileged user with PostgreSQL 18 tools. It creates a private disposable cluster, seeds both tenants, makes a logical archive with integrity checks, and restores to a separate database. It denies connections by API and scheduler roles, enforces read-only mode, verifies the tenant boundaries, compares table digests and matches the two synthetic report checksums. Never resume outbox side effects after a restore without reconciling delivery records. This local test provides no evidence for cloud PITR, production RPO or production RTO.

See [regional cost assumptions and commissioning requirements](operations/aws.md) and [private control plane](isolation/platform.md). Run make test-infra with the pinned Terraform toolchain and jq.
