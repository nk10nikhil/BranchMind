# Deployment

Local only. Keep hosted launch disabled. Require account, region, role, DNS, concurrency, cost approval and protected staging before any apply. Production requires separate approval after verified staging and recovery.

## Recovery rehearsal
Run make restore as an unprivileged user with PostgreSQL 18 tools. It creates a private disposable cluster, seeds both tenants, makes a logical archive with integrity checks, and restores to a separate database. It denies connections by API and scheduler roles, enforces read-only mode, verifies the tenant boundaries, compares table digests and matches the two synthetic report checksums. Never resume outbox side effects after a restore without reconciling delivery records. This local test provides no evidence for cloud PITR, production RPO or production RTO.

See [regional cost assumptions and commissioning requirements](operations/aws.md) and [private control plane](isolation/platform.md). Run make test-infra with the pinned Terraform toolchain and jq.

## Local readiness checklist

1. Read [tool requirements and isolated checks](operations/release-check.md). Run `make audit` and `make release-check` on clean committed source. Inspect [upgrades](operations/upgrades.md), [private metrics](operations/telemetry.md) and recovery results.
2. Review [local image checks](operations/images.md) and [source provenance](operations/provenance.md). Docker readiness probes do not prove browser containment. There is no approved release registry or persistent signing identity.
3. Review [private AWS infrastructure](isolation/platform.md), [cost assumptions](operations/aws.md) and [promotion and rollback runbooks](operations/runbooks.md). Staging, public routing, deployment roles, worker limits, regional pricing, active alerts, restoration and canary identity are unverified. There is no deployed revision or public service URL.

Restore requires preserving object owners. In a separate cluster, bootstrap the required roles under independent control and verify the restricted membership view owner and grants before enabling access. The current drill uses a second database in the same private cluster. Never restore an untrusted archive with privileged credentials.
