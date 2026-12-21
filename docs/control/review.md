# Review a synthetic change

Start the [local API and coordinator](README.md) and run `make web-install web-check web-build web` in another terminal. Open http://127.0.0.1:3000 and sign in as Alice. Start an address comparison, then look for the submitted city and the three confirmed replays below the event timeline. Download the replay to inspect the full evidence.

Select **Accept change**, enter a synthetic reason and choose an expiry. The original run remains blocking. Sign out and reopen the same run as Ruth. Choose **Mark unresolved**, enter a reason, and save to append a new decision. Erin can inspect both decisions and Vera can only see run summaries. Bob cannot access these Atlas records.

![Finding, outcome and review history](../verification/review-1280-light.png)

## Scope and lifetime

Migration 007 adds two append-only tables. The coordinator publishes a finding in the report and settlement transaction only after checking the selection rule, signature, original and reduced observations, and three matching fresh replays. The immutable report reference determines the run, project and policy. Each finding is specific to one rule on one run. Prior reports remain available without guessed observations. A review cannot alter a verdict, suppress another finding or carry forward to a new run. The local demo implements the selected-city rule only.

The original IDs and synthetic labels are visible to evidence readers. Separate RLS and API checks require reviewer, admin or owner access to append decisions. The actor comes from the session. Decision text remains in the organization history. Reason text must be a single line with 1–500 characters. Never enter personal data or credentials. An acceptance expires after the requested 60–604800 seconds or at evidence expiry, whichever comes first. Reopening needs no expiry. Decision history survives expiration. The disposable database disappears when the local cluster stops.

## HTTP contract

Every operation uses the local session and X-Organization-ID. Mutations also require the local Origin and X-BranchMind header. See the [OpenAPI document](../../services/control/api/openapi.json) and [generated client](../../apps/web/app/generated.d.ts).

- GET /v1/runs/{id}/findings returns verified findings. A legacy run may have none.
- GET /v1/findings/{id} returns the original observation, signature, current version and review state. The first version is zero.
- GET /v1/findings/{id}/decisions returns up to 25 newest decisions. Pass nextBeforeVersion as beforeVersion to fetch older entries.
- POST /v1/findings/{id}/decisions appends a decision and audit event atomically. Concurrent updates of the same version yield one winner. On 409 reload and reconcile the new history. A 410 on acceptance means fresh evidence is required.

```json
{
  "expectedVersion": 0,
  "resolution": "accepted",
  "reason": "Review fixture data with the team",
  "acceptForSeconds": 3600
}
```

Run `make test-control restore` for malformed evidence, role and tenant isolation, concurrent save, expiry, audit, rollback and restore checks. With both loopback processes running, `make test-web` exercises the owner, reviewer, engineer and viewer journeys and checks eight theme and viewport combinations. [Mobile review](../verification/review-360-dark.png) uses the same workflow.

## Retry and replay

Select **Retry run** for another exploration of a completed, cancelled, failed or timed-out comparison. Select **Replay finding** to execute only the saved minimized path before fresh confirmation and reduction. Both actions require the owner, admin or engineer role and explicit confirmation of the time limit. The new run links back to the source and starts with its own review history. It uses the original project's approved policy, fixture pair, seed and time limit.

Send an empty POST with a fresh Idempotency-Key to /v1/runs/{id}/retry or /v1/findings/{id}/replay. A successful 202 includes the new ID, config digest and status URL. Repeating the same eligible request with that key returns the same receipt. Changing the operation or source with a reused key returns 409. The linked run summary includes parentRunId and operation. The role, tenant, immutable revisions, project budget, queue reservation and audit checks are transactional. Migration 008 adds the tenant-scoped run_links table and restricts scheduler report metadata access to source reports with active replay leases.

Replay requires live evidence. The coordinator checks the original digest, engine, fixture, seed, rule, minimized observations and confirmations. The worker accepts only bounded, allowlisted synthetic actions and the original browser version. A different signature requires review. A replay cannot produce a passing verdict. If the source expires before submission, a new replay receives 410. Missing or changed evidence after admission causes bounded worker failure and recovery. Retry starts a new discovery and needs no old trace. No customer URLs or scripts are accepted.

Run `node --test tests/integration/reproduction.ts` for browser, signature and budget checks. The disposable database tests cover idempotency, role checks, cancellation and revocation of scheduler access. The browser journey retries a cancellation as Alice, replays her original finding as Erin, verifies separate review histories, and reopens the source.
