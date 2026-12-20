# Worker isolation and infrastructure evidence

**Local contracts only. Hosted execution remains disabled.** No network listener, cloud launcher, proxy or customer preview is enabled by this code. [Threat model](../security/threat-model.md) covers the service boundary.

## Reproduce the checks

Use the root Node toolchain and frozen install. Terraform 1.17.3, jq and Bash are required for the infrastructure checks. Both roots pin the AWS provider at 6.75.0 with committed lock files. The check script uses a disabled backend and [mock providers](https://developer.hashicorp.com/terraform/language/tests/mocking). It needs provider downloads on first use. It needs no cloud credentials.

```sh
node --test workers/browser/isolation.test.ts
infra/terraform/check.sh
infra/local/with-postgres.sh --check
```

The last command checks Docker Compose configuration and requires the local database prerequisites below. For tools extracted into the repository during initial development, prepend `.tools/node/bin`, `.tools/terraform/bin` and `infra/local/.tools/compose/usr/libexec/docker/cli-plugins` to PATH. Local tool downloads are ignored by Git.

### Measured on Ubuntu 26.04 amd64, 2026-12-21

- Six Node contract tests passed with Node 26.15.1. A concurrent eight-request race had exactly one successful bootstrap. The other checks exercise mismatched scope and operation, evidence limits, expiry, cleanup, revocation, fencing, mixed DNS results, rebinding, redirects and cancellation. All DNS answers were injected locally.
- Both Terraform roots passed format and schema checks. Six mocked plans passed. The JSON plan guard accepted one synthetic initial create and rejected ten simulated unsafe plans. Terraform's AWS provider signature was verified at installation. No AWS plan, deployment, restore or live network test took place.
- Docker Compose 2.40.3 accepted the configuration. No Docker daemon was available. The role setup, migration, seed and client authentication path were exercised separately using native PostgreSQL 18.7 with SCRAM on a private Unix socket. The API role read six synthetic users. The scheduler read zero runs in a fresh cluster.

## Capability and network boundaries

`workers/browser/broker.ts` models a trusted in-process authority. A coordinator must validate tenant, attempt, side and monotonically increasing lease fence on issue and at every operation. The callback is supplied by trusted code. The guest cannot select the policy. The local store retains SHA-256 digests of random 256-bit bearer capabilities. Each side receives a different capability. A request consumes its token synchronously, including failed scope checks. The first exchange returns a copy of the manifest and one upload token. The upload consumes that grant and returns a size and SHA-256 receipt. Payloads are never stored.

Deadlines are bounded at ten minutes, each grant at 30 seconds and each upload at 100 MiB. The launcher must divide the run-wide budget across attempts and sides. The in-memory store caps issuance at 256 attempt sides, including consumed identifiers until their hard deadline. Revoke both sides on cancellation. A process restart loses this state. Before hosting, persist issuance, consumption and revocation transactionally with the scheduler fence, use database time, and replace the local receipt with checked immutable storage. There is no refresh flow for long uploads yet.

`workers/browser/egress.ts` checks an independently approved HTTPS origin and exact path on each connection. It rejects credentials, queries, port overrides, ambiguous paths and disallowed address families. Resolve all A and AAAA records at connection time. Fail the whole request if any answer is unsafe. Pin one literal address and preserve the verified hostname for TLS. Redirects require a fresh decision. The contract does not connect to any destination. Keep the special-purpose address rules current against [IANA IPv4](https://www.iana.org/assignments/iana-ipv4-special-registry/) and [IPv6](https://www.iana.org/assignments/iana-ipv6-special-registry/) and review [OWASP SSRF guidance](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html).

### Gates before any hosted launch

1. Obtain account, region, data location, domain, budget, worker ceiling and deployment approval. Require verified deployment ownership and immutable revision binding. Keep the browser out of the broker credential channel.
2. Build and verify a patched, read-only sandbox image with a non-root browser user, bounded temporary space and CPU, memory and process limits. Run each side on a separate disposable VM. Disable [instance metadata](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/configuring-instance-metadata-options.html). Grant no instance role, SSH or host access.
3. A trusted launcher must attach one encrypted, delete-on-termination provisioning volume per side and write only the short-lived bootstrap capability. Bind its grant to authenticated TLS, the specific guest and lease. Remove the provisioning device after exchange. Never use Terraform state, tags, instance user data or logs for secrets.
4. Implement an independently enforced gateway. Restrict protocol, method, path and body size, require complete bounded DNS resolution, verify TLS, and prevent direct DNS, arbitrary sockets, UDP and WebRTC. Independently verify that no fallback network path exists. Exercise failures using owned fixtures.
5. Enforce a hard fleet ceiling and expiry externally. Revoke grants, terminate both VMs, remove volumes and partial uploads, and reconcile reservations on timeout, fence loss, cancellation and worker compromise. Confirm cleanup even if the guest stops responding. Test independent kill switches and paging before enabling launches.

## Infrastructure scope

The staging and production roots declare a separate execution VPC with one or two subnets respectively. Browser subnets have an empty ACL, local-only route table, no public address assignment and no Internet gateway. The default security group has no allowed rules. DNS support and hostnames are off because [security groups cannot block the VPC resolver](https://docs.aws.amazon.com/vpc/latest/userguide/security-group-rules.html). See [DNS attributes](https://docs.aws.amazon.com/vpc/latest/userguide/AmazonDNS-concepts.html). There are currently no permitted application, broker or gateway connections. Network restrictions remain unverified on real AWS hosts.

The evidence bucket denies plaintext transport, uses server-side AES256 encryption, enforces bucket ownership, blocks public access, enables versioning and prevents routine Terraform destruction. Its [lifecycle rules](https://docs.aws.amazon.com/AmazonS3/latest/userguide/intro-lifecycle-rules.html) expire current objects after seven days, noncurrent versions after one day, and incomplete uploads after one day. Lifecycle deletion is asynchronous. Retention enforcement, legal holds, application access controls, audit trails and immutable manifests need separate implementation.

Each root requires an explicit environment, account ID, region, matching availability zones and positive monthly budget. The AWS provider restricts account IDs. The input alone cannot enforce a spending cap. No compute, database, WAF, alarms, VM image, DNS, managed TLS, release credentials or deployment pipeline are provisioned here. Costs require a regional estimate before paid work. No real account or budget is configured.

For a future approved plan, bootstrap a separately secured versioned [S3 state backend](https://developer.hashicorp.com/terraform/language/backend/s3) first. Supply the state bucket and region through protected backend configuration, enforce account ownership, restrict object and lock permissions to each deployment role and keep staging and production separate. Both roots set encryption, distinct keys and S3 lockfiles. Keep saved plans private. From a root, stream a reviewed saved plan through the following guard with shell pipe failure handling enabled.

```sh
set -o pipefail
terraform show -json "$APPROVED_PLAN" | jq -e -f ../guard.jq
```

The guard covers initial creates and unchanged resources only. Reject drift, updates, replacements, deletions and unsupported resource types. A passing guard still requires a security scan, full human review of resource attributes, deployment authorization, and verification of the exact saved artifact. No apply step is included.

## Optional local Compose database

On Linux with Docker Compose v2, a local Docker daemon, PostgreSQL 18 client, Go 1.27.5 and OpenSSL, run one trusted command against a fresh fixture database.

```sh
infra/local/with-postgres.sh psql -Xq -U bm_api -c 'SELECT current_user'
```

The wrapper runs the digest-pinned PostgreSQL 18.7 image as the local non-root UID. It uses a disposable tmpfs data directory, an owner-private socket directory, no network, a [Compose secret file](https://docs.docker.com/compose/how-tos/use-secrets/) and ephemeral SCRAM credentials. After migration and seeding, only runtime role entries remain in the client password file. The wrapper tears down its uniquely named Compose project and temporary files on exit. After an uncatchable process termination, inspect the exact orphan project and its mount paths before removing only that project's resources. Never use real data.
