# BranchMind architecture

The current product runs a trusted synthetic workspace on Linux. The TypeScript CLI is also usable without the web app, database or Go service. Hosted execution stays disabled. Read [isolation](isolation/README.md) before changing the browser boundary.

```mermaid
flowchart LR
  User --> CLI
  User --> Web[Next.js workspace]
  Web -->|OpenAPI and local cookie| API[Go API]
  API -->|bm_api| DB[(PostgreSQL)]
  Coordinator -->|bm_scheduler| DB
  Coordinator -->|bounded job on stdin| Worker[Local Node worker]
  Worker --> Engine
  CLI --> Engine
  Engine -->|fresh paired contexts| Chromium
  Chromium -->|loopback only| Fixtures[Owned fixtures]
  Engine --> Store[(Private local evidence)]
  API -->|verify bytes after authorization| Store
  Web --> Replay[Offline replay and Playwright bundle]
  CLI --> Replay
```

## Discovery and confirmation

The [explorer](../packages/explorer) builds a bounded frontier from semantic states and legal actions. Candidate actions include releasing an outstanding response. The [browser adapter](../packages/scheduler-browser) matches the fixture contract and synchronizes observations. The [comparison](../packages/diff) identifies a changed submission even when response statuses agree. Replay and reduction use fresh state. The [exporter](../packages/codegen) serializes validated actions and expected observations into a locked executable fixture project. Unsupported actions, exhausted budgets and failed confirmation cannot establish a passing comparison.

## Local team execution

Project metadata and budget limits have independent versions. Managers reconcile conflicting drafts in the dashboard. A queued comparison pins its project, policy revision, synthetic build identifiers, seed and budget. API admissions resolve the current version under a shared transaction lock. A repeated request uses its original receipt [under the rules in the control guide](control/README.md#comparison-limits).

```mermaid
sequenceDiagram
  actor Engineer
  participant Web
  participant API
  participant DB as PostgreSQL
  participant Scheduler as Coordinator
  participant Worker as Fixture worker
  Engineer->>Web: Start a comparison
  Web->>API: Revisions, budget, seed and idempotency key
  API->>DB: Resolve session and membership in a transaction
  API->>DB: Reserve budget, create run, job, audit and outbox
  API-->>Web: Receipt, config digest and status URL
  Scheduler->>DB: Claim slot and fenced attempt
  Scheduler->>Worker: Bounded input without database credentials
  loop While worker is active
    Scheduler->>DB: Renew current lease or interrupt worker
    Web->>API: Query scoped status and events
  end
  Worker-->>Scheduler: Local report ID, verdict and units
  Scheduler->>DB: Fence, validate, settle and record report in one transaction
  Web->>API: Request manifest, then report
  API->>DB: Reauthorize each read and commit its audit record
  API-->>Web: Verified JSON bytes
  Web-->>Engineer: Check manifest and save replay
```

The coordinator reads worker output and checks semantic identity before attempting settlement. A stale fence rejects the entire settlement. Row locking and transaction boundaries are described in [control plane and ER diagram](control/README.md). The [manifest contract](control/manifest.md) protects comparisons against corruption. It cannot establish trust in a compromised storage host. [Retention](control/retention.md) is opt-in for newly managed worker JSON.

## Integration boundaries

- The [identity adapter](control/identity.md) uses synthetic providers. Only the disposable local account selector creates dashboard sessions.
- The [GitHub handler and dispatcher](control/github.md) verify webhook and deployment identity independently. PostgreSQL stores claims, atomically binds comparisons to their reservations and journals Check intent. The coordinator cancels retired service-owned runs. A provider double exercises the protocol. No live consumer has been started.
- The [private coordinator socket](operations/telemetry.md) exposes aggregate health to the local account. [Canary policy](operations/runbooks.md) consumes synthetic measurements in tests.
- The [private AWS design](isolation/platform.md) has mocked plans and zero active tasks. Real VM enforcement, managed credentials, trusted artifact signing, ingress, alerts and recovery remain release gates.
