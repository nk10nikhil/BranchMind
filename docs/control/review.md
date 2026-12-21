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
