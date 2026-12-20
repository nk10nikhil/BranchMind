# GitHub App development

The local API registers POST /v1/integrations/github/webhook and returns 503 unless a test supplies a secret. No production ingress, registration, provider tokens or external calls are enabled. Run make test-control for a signed synthetic delivery with a disposable bound project. Do not expose the local login API to GitHub or the internet.

The handler rejects browser submissions and non-JSON payloads. With a secret enabled it checks the [raw-body signature](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries) over at most one MiB before decoding. Only supported pull request actions for the same numeric repository are accepted. A trusted binding is required. Installation and repository identity scope the lookup through transaction-local settings. Payload text and URLs never enter the database. Receipt and outbox intent commit atomically. Equal redeliveries reuse the pending intent. A delivery ID with a different digest returns 409.

The [Checks API](https://docs.github.com/en/rest/checks/runs) mapping requires an open PR, matching installation, repository, PR number, base and head. A mismatch or closure disallows publication. A missing verified preview or inconclusive result maps to action_required. This mapper is tested with a provider double. GitHub branch protection semantics have not been verified.

For sandbox verification the owner must provide a GitHub App installation with metadata and pull-request read, checks write, and a verified preview provider. Keep signing keys and webhook secrets in a managed secret store. Before enabling the route, implement secret retrieval and rotation, installation revocation, provider revision reconciliation, outbox delivery with bounded backoff and redrive, and authoritative preview lookup. Bind check updates to immutable revisions. Recheck the live head immediately before every write. Never create runs from comments or put customer evidence in Checks.

## Local provider contract
The checked-in [manifest example](github.example.json) has a reserved invalid host, private visibility and inactive hooks. No live App or PR sandbox is authorized. Keep the manifest inactive until the owner authorizes a sandbox. To exercise the provider in isolation, run the following from services/control with Go 1.27.5.

```sh
go test -race ./internal/github -v
```

The GitHub transport accepts only an injected RoundTripper. Tests use an in-memory provider and a fresh signing key. The test provider verifies the [App JWT](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-a-json-web-token-jwt-for-a-github-app), requested installation scope and [repository-specific token](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app). Caching is per client and renewal starts a minute before expiry. Revoke drops the cached credential and key. No remote API requests occur in these tests.

1. Pin App, installation and repository numeric IDs. Resolve the current full name from the repository ID so a rename does not change the binding. Check live PR number, repository IDs, draft state and exact SHA pair.
2. Require the independent preview resolver to verify both deployments. A missing or mismatched preview cannot produce success. Before writing a Check, reconcile existing app-specific Checks for the head by delivery ID. Refuse ambiguous pagination. The comparison callback must be idempotent for that delivery.
3. Recheck current head and base before patching the conclusion. Emit no customer traces, PR comments or branch text. Provider errors never include tokens or response bodies. A mock lost-create response and retry yield one Check.
4. The PostgreSQL outbox uses a bounded claim, unique lease identity, jitter, deadline, provider throttling delay and five-attempt cap. Expired claims cannot settle newer work. Disabled bindings cannot be claimed. A live consumer must connect Batch.RunOne to the client with the approved deployment source and site-specific secret manager. Bind suspension and uninstall events to durable disablement, credential revocation and cancellation before accepting production events.

### Future sandbox commissioning
After approval, replace reserved URLs with the verified HTTPS origin and register a private App in the approved account. Authorize only the dedicated repository. Provision its client ID, numeric App ID, signing key and distinct webhook secret using the target secret manager. Install the trusted binding through an audited administrator workflow. Use a fresh installation with the listed permissions. Exercise repository rename, fork denial, bad signature, redelivery, supersession and token rotation using an isolated PR. Confirm a broken head fails for the expected rule and the corrected head passes. Verify branch protection separately. Revoke the installation, signing key and secret after testing. The current service has no production listener, trusted deployment-provider adapter or live cancellation loop. No automated redrive is enabled.
