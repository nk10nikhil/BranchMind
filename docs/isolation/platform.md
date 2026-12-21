# Private AWS control plane

The [platform module](../../infra/terraform/modules/platform) describes private network and service resources. The [execution VPC](README.md) remains separate. There is no peering or route between them. The module is **not approved for live deployment**. Creating RDS, the ALB and interface endpoints would incur charges even with zero ECS tasks.

## Local verification

On Ubuntu 26.04 amd64 on 2026-12-21, Terraform 1.17.3 with the pinned HashiCorp AWS 6.75.0 provider passed format checks, schema validation and seven [mocked plan tests](../../infra/terraform/platform-test/tests/plan.tftest.hcl). Run the following from the repository root with the pinned Terraform binary on PATH.

```sh
infra/terraform/platform-test/check.sh
```

The isolated test root has no live resources or backend. Its tests use plan mode with Terraform's [mock provider](https://developer.hashicorp.com/terraform/language/tests/mocking). The tests examine both environment sizes, encrypted private database settings, restricted security group edges, default maintenance response, backup protection, roles, immutable image settings and zero task starts. Invalid account and region references, one-zone placement, mutable tags and a partial digest set must be rejected. No AWS credentials, provider calls against real resources, live bill or delivery test are involved.

## Root contract

Pass a provider restricted to the approved AWS account and region. Supply `environment` as `staging` or `production`, a 12-digit `account_id`, `region`, and exactly two distinct regional `zones` in stable order. Supply the existing ACM `certificate_arn` and a monitored standard SNS `alarm_topic_arn` in the same account and region. These are identifiers only. Account guards belong in the environment root. Validate resource ownership and permissions before release.

Omit `image_digests` initially. This creates no service definitions or task definitions. A map of all three service keys (`web`, `api`, `coordinator`) with full SHA-256 digests describes dormant service definitions. Desired counts are fixed at zero. No variable starts a task. The deployed root must separately prohibit direct service scaling or RunTask while these gates remain closed. This module grants no such rights. Treat every image as unverified until the release process checks signatures, SBOMs, scan findings and provenance for the exact registry digests.

| Cost input | Staging | Production |
|---|---|---|
| RDS PostgreSQL 18.7 | db.t4g.small, one AZ | db.t4g.medium, Multi-AZ instance |
| Encrypted gp3 storage | 20 GiB | 40 GiB |
| Automated backups | 7 days | 35 days |
| ECR API, ECR registry, CloudWatch Logs endpoints | 3 interfaces, one AZ | 6 interfaces across two AZs |
| Internal ALB and S3 gateway | One each | One each |
| Private ECR repositories | 3 | 3 |
| Log groups and retention | 3 groups, 7 days | 3 groups, 30 days |
| Monitoring | 4 metric alarms, 1 dashboard | 4 metric alarms, 1 dashboard |
| Active Fargate tasks | 0 | 0 |

Also include the RDS-managed master secret, storage and request charges, data transfer, possible burst CPU credits, backup growth, image scanning, log ingestion and notifications in regional estimates. The sizes are starting assumptions. Confirm availability of the exact database version and class in both approved zones. [IAM database authentication](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/UsingWithRDS.IAMDBAuth.html) requires additional database memory. Reassess pool limits and memory before any load test. Staging's single interface endpoint AZ introduces a failure domain and cross-zone transfer.

## Allowed paths

| Source | Destination | Protection |
|---|---|---|
| External traffic | None | No public addressing, Internet gateway, NAT or inbound ALB rule |
| Internal ALB | web on 3000, API on 8080 | HTTPS target groups, private security group references, health probes on `/readyz` |
| API and coordinator | RDS on 5432 | SSL required, separate IAM database principals, verify-full client setting |
| Tasks | ECR and CloudWatch Logs on 443 | Private DNS, endpoint policies restricted to execution roles, repository and log stream permissions per role |
| Tasks | S3 on 443 | Regional prefix list, gateway policy limits GetObject to regional ECR layers |

All other application flows, including web to database and direct Internet egress, lack security group grants. VPC DNS is enabled for private endpoints. Security groups cannot independently restrict [Route 53 Resolver](https://docs.aws.amazon.com/vpc/latest/userguide/security-group-rules.html). Never use this VPC to run untrusted browsers.

The ALB uses an [AWS TLS policy](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/describe-ssl-policies.html) for TLS 1.2 and 1.3. Its HTTPS listener returns maintenance by default. The only forward rules use reserved `.invalid` hostnames to associate target groups. Host matching is not an authorization control. The ALB has no ingress and there are no tasks to receive traffic. [ALB does not verify target certificates](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/load-balancer-target-groups.html). Provide managed target certificates and verify service identity requirements before activation. Do not open ingress to a local-only service.

## Release blockers and operating checks

1. Obtain account, region, data residency, DNS, cost and deployment approval. Use encrypted locked state, protected environments and reviewed saved plans. The existing isolation-only plan guard is scoped to the execution VPC. Keep an independent allowlist and stateful-deletion guard for the platform.
2. Verify [PostgreSQL version support](https://docs.aws.amazon.com/AmazonRDS/latest/PostgreSQLReleaseNotes/postgresql-versions.html) and patch compatibility. Automatic minor changes are disabled for reproducibility. Test and schedule patched versions before enabling production. Keep deletion protection and verify monitored backup restoration with artifacts and tenant boundaries.
3. Bootstrap restricted `bm_api` and `bm_scheduler` logins separately using a controlled migration identity. Establish the [IAM database access](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/UsingWithRDS.IAMDBAuth.IAMPolicy.html), TLS trust chain, token refresh and connection pool tests. RDS manages the master credential. No task can read it. Neither the web container nor browser execution has database privileges.
4. Implement hosted OIDC, production origin validation, service TLS, explicit external integration paths, secret rotation, broker connectivity and a restricted public entry architecture. Verify endpoint restrictions against [Fargate networking](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/vpc-endpoints.html) and [ECR layer access](https://docs.aws.amazon.com/AmazonECR/latest/userguide/vpc-endpoints.html). Configure WAF and access logging before exposing traffic. Never route customer code through the control plane.
5. Exercise thresholds in staging. Three consecutive five-minute RDS alarms cover average CPU over 85%, minimum free storage below 20% and minimum freeable memory below 256 MiB. Missing RDS metrics count as breaches. Five or more target 5xx responses per minute across two intervals trigger a separate alarm. Missing ALB samples cannot establish health. SRE must verify SNS delivery, inspect database pressure and target logs, freeze promotion on sustained degradation, and return traffic to the last verified revision or maintenance. Add application, queue, cost and worker telemetry before production.
6. Only a separately reviewed release revision may introduce nonzero replicas, task-start permissions, live listeners, automatic rollback and a canary plan. Validate read-only filesystem compatibility and the readiness endpoint for all release images. No live staging or production behavior has been verified.
