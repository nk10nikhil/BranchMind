# AWS commissioning and cost model

No account, region, role, domain, workers or spending have been approved. Terraform tests use mocks with the backend disabled. No infrastructure has been applied. Keep cloud spend at zero.

## Monthly planning estimate

Reference only, 2026-12-21, us-east-1, USD, on demand, 730 hours. These are separate environments. Prices exclude discounts and taxes. The [private platform](../isolation/platform.md) is optional and contains billable resources even when its ECS desired counts are zero.

| Provisioned item | Staging | Production |
|---|---:|---:|
| [PostgreSQL](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonRDS/current/us-east-1/index.json), t4g.small single AZ at $0.032/hour or t4g.medium Multi-AZ at $0.129/hour | 23.36 | 94.17 |
| PostgreSQL gp3 at $0.115 × 20 or $0.23 × 40 | 2.30 | 9.20 |
| [Internal ALB](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AWSELB/current/us-east-1/index.json) at $0.0225/hour | 16.43 | 16.43 |
| [Interface endpoints](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonVPC/current/us-east-1/index.json) at $0.01/hour per zone and service × 3 or 6 | 21.90 | 43.80 |
| [One managed secret](https://aws.amazon.com/secrets-manager/pricing/) | 0.40 | 0.40 |
| **Infrastructure subtotal before monitoring and usage** | **64.39** | **164.00** |
| Example extra [ALB consumption](https://aws.amazon.com/elasticloadbalancing/pricing/) at one average LCU | 5.84 | 5.84 |
| Example future [Linux x86 Fargate](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonECS/current/us-east-1/index.json) for 3 or 6 tasks at 0.25 vCPU and 0.5 GiB each | 27.03 | 54.06 |
| Illustrative reserve for monitoring, traffic, registry and evidence | 20 | 60 |
| Illustrative compute reserve at $0.20 per VM-hour for 100 or 500 hours | 20 | 100 |
| **Illustrative active monthly total** | **137.26** | **383.90** |

Fargate calculation uses $0.04048 per vCPU-hour and $0.004445 per GiB-hour. The VM rate and both reserves are planning assumptions. A pair uses two disposable VMs. For 1,000 comparisons of 3 minutes including startup and teardown, allow 100 VM-hours before retries. Reprice with the actual VM family, [EBS and EC2](https://aws.amazon.com/ec2/pricing/on-demand/), [CloudWatch](https://aws.amazon.com/cloudwatch/pricing/), [S3](https://aws.amazon.com/s3/pricing/), inter-zone traffic, WAF, DNS, certificates, backup growth, recovery drills, egress gateway, scanning, CPU credits and support. The estimate is neither an approved limit nor a complete production quote. Reassess after measuring peak queue demand and retention. Set budget notifications at 50%, 80% and 100% and require independent fleet, account, time and byte limits. Budget notifications alone do not stop spend.

Regional price list inputs checked Dec 21 include RDS SKUs S9H3AXMBHSKRFJTA, SCBZU9XX357QUA4D, KYVYY29G957PKY3B and J7S7KD4WFDNQWKNX, ELB 37CUWUT8GSNQEPUV and P2XGEJ8N3KU52WA8, VPC EN2N5TATXE673A3B and ECS 8CESGAFWKAJ98PME and PBZNQUSEXZUC34C9. Recheck regional offer files before seeking approval.

## Commissioning sequence

1. Validate locally with `make test-infra`. Each root in infra/terraform accepts target account_id, environment, region, zones and budget_usd_per_month. Staging execution has one zone, production two. The optional platform object requires two regional zones, certificate_arn and alarm_topic_arn. Supply image_digests only for a complete, reviewed web, api and coordinator release.
2. Obtain explicit approval for account, region, data residency, zone choice, domain, role, monthly ceiling and worker limit. Use separate staging and production accounts. Provision a private versioned encrypted state bucket per account through a separately reviewed bootstrap. Require TLS, public access blocks, cross-account denial, restricted KMS access, lockfile permissions and tested recovery of prior state. Never commit backend configuration or plan files.
3. Limit [OIDC trust](https://docs.github.com/en/actions/how-tos/secure-your-work/security-harden-deployments/oidc-in-aws) to the specific repository and protected environment, audience sts.amazonaws.com. Restrict the environment to reviewed release refs and require independent approval. Separate plan, builder, staging and production roles. No push or PR verification job receives cloud trust. Never run app code, hooks or untrusted checkout scripts with deployment credentials.
4. In a future authorized release, initialize the correct backend with its expected owner, lock and version checks. Verify caller identity against the approved account, resource scope, expiry, budget and provider locks. Review a private saved plan and its digest. The [current guard](../../infra/terraform/guard.jq) only accepts sealed execution infrastructure. It intentionally blocks control-plane deployment until a separate plan policy and release controls pass. Never bypass this gate.
5. Validate supported RDS engine and instance combinations, snapshots and restore, restricted login bootstrap, migration lock, authenticated broker, TLS readiness, WAF, DNS, monitored SNS delivery, egress and disposal before opening traffic. The private listener defaults to 503. No hosted credentials, exposed listener, VM launch or nonzero task start is present. Require a staging rehearsal with the exact approved artifacts and an independent production decision.
6. On any breach, close ingress and launch, revoke grants, fence jobs, drain, preserve evidence and restore the prior verified application artifacts. On first deployment retain maintenance. Do not revert data automatically. Test PITR into a new isolated database and reconcile side effects before reopening. See [local recovery](../DEPLOYMENT.md).
