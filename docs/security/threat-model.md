# Threat model • pre-hosting
| Asset and data flow | Untrusted source | Control and verification target | Owner and residual risk |
|---|---|---|---|
| Browser to fixture | Config, page and requests | Loopback only, bounded schema, controlled responses, fresh context, sandbox smoke | Engine. Local fixtures must be owned and disposable |
| Trace to report and test | DOM, labels, request data | Allowlist outputs, no raw bodies, inert text rendering, encoded literals, private storage | Product. Synthetic values may still be sensitive |
| API to database | Users, cross-tenant IDs | Server sessions, authorization, transaction-local RLS, composite keys, reuse tests | API. Hosted identity unavailable |
| Scheduler to worker | Hostile preview and guest | Disable hosted execution until image, sandbox, deny-by-default network and external termination tests pass | SRE. Browser contexts alone insufficient |
| GitHub to intake | PR content, redelivery | Verify raw signatures and binding, deduplicate receipts, withhold credentials | Integrations. Live sandbox required |

Review against [ASVS 5.0 Level 2](https://asvs.owasp.org/) and [SSRF guidance](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html) before enabling service access. No external audit.
