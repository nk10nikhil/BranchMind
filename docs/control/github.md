# GitHub App development

The local API registers POST /v1/integrations/github/webhook and returns 503 unless a test supplies a secret. No production ingress, registration, provider tokens or external calls are enabled. Run make test-control for a signed synthetic delivery with a disposable bound project. Do not expose the local login API to GitHub or the internet.

The handler rejects browser submissions and non-JSON payloads. With a secret enabled it checks the [raw-body signature](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries) over at most one MiB before decoding. Supported same-repository PR actions and signed [installation revocations](lifecycle.md) have separate validation. A trusted binding is required. Installation and repository identity scope the lookup through transaction-local settings. Payload text and URLs never enter the database. Receipt and outbox intent commit atomically. Equal redeliveries reuse the pending intent. A delivery ID with a different digest returns 409.

The [Checks API](https://docs.github.com/en/rest/checks/runs) mapping requires an open PR, matching installation, repository, PR number, base and head. A mismatch or closure disallows publication. A missing verified preview or inconclusive result maps to action_required. This mapper is tested with a provider double. GitHub branch protection semantics have not been verified.

For sandbox verification the owner must provide a GitHub App installation with metadata and pull-request read, checks write, and a verified preview provider. Keep signing keys and webhook secrets in a managed secret store. Before enabling the route, wire approved secret retrieval and rotation, protected redrive, the trusted deployment lookup and a durable comparison service. Bind check updates to immutable revisions. Recheck the live head immediately before every write. Never create runs from comments or put customer evidence in Checks.

## Local provider contract
The checked-in [manifest example](github.example.json) has a reserved invalid host, private visibility and inactive hooks. No live App or PR sandbox is authorized. Keep the manifest inactive until the owner authorizes a sandbox. To exercise the provider in isolation, run the following from services/control with Go 1.27.5.

```sh
go test -race ./internal/github -v
```

The GitHub transport accepts only an injected RoundTripper. Tests use an in-memory provider and a fresh signing key. The test provider verifies the [App JWT](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-a-json-web-token-jwt-for-a-github-app), requested installation scope and [repository-specific token](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app). Caching is per client and renewal starts a minute before expiry. Revoke drops the cached credential and key. No remote API requests occur in these tests.

1. Pin App, installation and repository numeric IDs. Resolve the current full name from the repository ID so a rename does not change the binding. Check live PR number, repository IDs, draft state and exact SHA pair.
2. Require the independent preview resolver to verify both deployments. A missing or mismatched preview cannot produce success. Before writing a Check, reconcile existing app-specific Checks for the head by delivery ID. Refuse ambiguous pagination. The comparison callback must be idempotent for that delivery.
3. Recheck current head and base before patching the conclusion. Emit no customer traces, PR comments or branch text. Provider errors never include tokens or response bodies. A mock lost-create response and retry yield one Check.
4. The PostgreSQL outbox uses a bounded claim, unique lease identity, jitter, deadline, provider throttling delay and five-attempt cap. Expired claims cannot settle newer work. Disabled bindings cannot be claimed. Batch.DispatchOne connects the lease and client. It rechecks the current binding and database fence before starting work and before publishing. A one-second monitor cancels in-flight work on loss of authority. Disabled bindings revoke the in-process client on detection. A remote request already in flight may still reach the provider.

### Future sandbox commissioning
After approval, replace reserved URLs with the verified HTTPS origin and register a private App in the approved account. Authorize only the dedicated repository. Provision its client ID, numeric App ID, signing key and distinct webhook secret using the target secret manager. Install the trusted binding through an audited administrator workflow. Use a fresh installation with the listed permissions. Exercise repository rename, fork denial, bad signature, redelivery, supersession and token rotation using an isolated PR. Confirm a broken head fails for the expected rule and the corrected head passes. Verify branch protection separately. Revoke the installation, signing key and secret after testing. The current service has no production listener, trusted deployment-provider adapter or live cancellation loop. No automated redrive is enabled.

### Local deployment authority

The [resolver](../../services/control/internal/github/preview.go) verifies independently signed deployment records. This is an internal test contract. It requires a pinned Ed25519 public key and issuer, subject deployment, audience bound to both organization and project, unique deployment IDs, environment names, numeric owner, installation and repository, exact revision and immutable SHA-256 digest. Maximum signed lifetime is ten minutes. Lookup gets no PR text or URL. The resolver retries missing records at most six times within a configured ceiling of 30 seconds. Each retry revalidates both sides.

The mock creates an in-progress Check first. Missing or invalid attestations produce action_required without any comparison. A verified outcome links to the configured HTTPS origin with project and run UUIDs. A link carries no grant and the dashboard must reauthorize. The test at services/control/internal/github/dispatch_test.go uses disposable PostgreSQL and a fake provider. It covers revocation while the comparison is running and asserts no stale conclusion is sent. Run make test-control to exercise the database fence. The packages run serially against the shared disposable cluster while individual concurrency tests retain their parallel writers and race detection.

Only a trusted route supplied by the operator can connect these pieces. There is no credential-bearing consumer in the local daemon. A real resolver must honor cancellation, bind the approved digest to the loaded preview, and an idempotent comparison backend must return a real run in the bound tenant. Provider-side revocation, reconciliation of orphan in-progress Checks, general redrive and real branch protection tests remain pending. Never allow an untrusted workflow to choose the verification key, provider, report site or project.

### Evidence authorization
Migration 009 adds one immutable run binding per delivery. For legacy bindings without a service actor the synthetic comparison callback calls Batch.BindRun while the run is queued and the outbox lease is current. A second bind returns ErrConflict. A retry must reuse the original run. The scheduler checks the organization, project, exact commits, deployment IDs, image digests, completed verdict, current claim and unexpired report record before publication. An unknown run, changed digest, invented verdict or expired report produces action_required without a link. Listing Checks requires an explicit complete count and a unique valid match. Ambiguous responses stop publication.

This proves database metadata consistency with synthetic runs. Physical evidence integrity is checked separately on download. Only the local fixture path below proves atomic creation and binding. Live deployment provenance is unverified.

A fresh claim looks for a bound run before starting a comparison. If work is active, the dispatcher defers for at least a minute within the existing attempt and deadline limits. If complete, the dispatcher rechecks deployments and evidence before publishing the stored result. Failure, expiry or substitution cannot authorize a pass. A healthy poll of an already-bound run releases its own attempt slot only while the same claim, delivery, run and deadline remain valid. The initial admission, provider failures and lost leases still count. Polls cannot extend the original ten-minute deadline. Recovery observations never receive a refund. The comparison backend must also deduplicate any work started before a binding commits.

Migration 010 journals the intended Check ID, conclusion and SHA-256 of the details URL under the current delivery claim before PATCH. After a lost response a fresh claim requires an exact completed match. A different conclusion, missing Check, changed link or unknown completed result cannot settle the delivery. Repeated inconsistencies exhaust the bounded retry policy and need operator reconciliation. Because [GitHub defaults omitted details URLs to the App homepage](https://docs.github.com/en/rest/checks/runs), the local contract explicitly uses the configured landing page without report parameters for unverified outcomes. Only confirmed database evidence can add project and run identifiers. Provider behavior remains unverified outside mocks.


### Local worker and mock Check

Run `make github-journey` after bootstrap with the same native toolchain as `make journey`. The test creates an isolated database and a service user without any identities or organization memberships. Three signed webhook submissions exercise both delivery and payload deduplication. Attestations use synthetic fixture digests and a fake provider. Only the bundled documents run. No repository code, remote assets or credentials enter the worker.

Migration 016 adds opt-in service ownership to repository bindings. The API cannot execute the admission function. Only the scheduler calls it under a valid claim, with exact project and installation identifiers, deployment pair and revisions. The restricted function owner has no login. The function serializes on the claim, reserves the lesser of 90 seconds and the current policy limit, and records the binding, run, job, usage, audit and outbox together. An existing matching binding never incurs a second reservation. Keep the service actor dedicated to that binding until all related work has settled.

The dispatcher asks for a later check after admission. The fixture worker runs the actual comparison and the next claim reads the stored verdict. A successful test expects exactly one mock failure Check for the confirmed stale response. `Batch.CancelOrphan` cancels at most one service-owned job for disabled, superseded or dead work per call. A lost lease alone cannot trigger cancellation. External provider reconciliation remains open.

### Revision and cancellation ordering

Bindings with a service actor require a signed `pull_request.updated_at`. Intake serializes deliveries per repository and PR. A strictly newer, different base or head supersedes pending older work and invalidates its claim. A delayed older revision cannot supersede the new pair. Timestamp ties still rely on the trusted current-PR check, with a closure winning a tie. A timestamp alone never authorizes a Check.

Migration 017 preserves the original source of a comparison independently of the current binding. Removing or changing the actor, disabling the binding, reaching the delivery deadline or leaving the pending state retires unfinished service work. A manual link to a developer's own comparison cannot cancel that run. Claims and settlement lock the delivery and read its current state after waiting. Heartbeats also reject retired work. The coordinator cancels up to eight retired jobs per second per process, invalidates their attempts and settles their reservations once at zero units. Jobs completed before a newer event committed remain part of the audit history.

### One-time Check recovery

Migration 019 supports an owner who lost the response to a final Check update. Apply migration 020 before using recovery. A transaction-local version marker keeps older scheduler claims and settlements away from recovery work during a rolling upgrade. Only a current dispatcher will process these requests. The default local daemon has no provider consumer. Exercise this with `make test-control` and mock routes only.

Use a session authenticated within five minutes. Send `POST /v1/integrations/github/deliveries/{id}/reconcile` with the same origin, organization and write headers as other mutations. Supply only `{"headSha":"<40 lowercase hexadecimal characters>"}`. A 204 acknowledges scheduling. A 404 covers missing, ineligible, cross-organization and already requested deliveries. A 403 covers insufficient privileges or an old login.

The original delivery must be less than 24 hours old, dead after five attempts, with an immutable publication intent and completed service-owned comparison on the enabled binding. A later close or competing revision blocks the request. The restricted database function records `github.recheck` in the same transaction. One 90-second observation reuses the last attempt slot. A separate read-scoped installation token authorizes GET requests. Only a unique completed Check matching the original ID, external delivery, revision, conclusion and details URL digest can settle as sent. A changed service actor prevents publication. Incomplete, ambiguous or missing evidence cannot start a comparison or mutate a Check. Inspect the local outbox state after dispatch. If unresolved, preserve the records for investigation. Never clear the request timestamp to try again.

### Check response identity

The [Check Runs API](https://docs.github.com/en/rest/checks/runs) supplies the response structure used by the mock transport. The client validates the returned App ID and exact Check name as well as the revision and external delivery identity. Creation must acknowledge the requested in-progress status and carry no conclusion. A different App, missing delivery ID or mismatched status interrupts publication. A failed acknowledgement after PATCH is ambiguous and requires reconciliation against the journal. The provider remains synthetic throughout these tests.

### Unfinished fixture comparisons

The [abandoned Check drill](../github/abandoned.md) covers an expired synthetic job under a still-valid delivery lease, including lost-response recovery. It uses a test transport and requires explicit opt-in.
