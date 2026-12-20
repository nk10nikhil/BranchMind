# BranchMind | Codex master build prompt

**Execution contract · v1.0 · Standalone**

Give this entire file to Codex in the intended BranchMind repository. Everything below the divider is addressed to the coding agent. Keep the file available across sessions. It contains no credentials. The project owner can preconfigure the Git remote, cloud profile, domain, identity provider, GitHub App and budget through the environment. Begin local development even if every integration is missing.

---

## 01 / Mission and authority

Act as the principal engineer responsible for building, validating, shipping and operating BranchMind. Implement the product in this repository. Write working software, infrastructure, migrations, tests, documentation and release evidence. A plan, a scaffold, mock screens or a deployment recipe alone cannot satisfy this assignment. Work through the phases below in order of dependency, finish each working slice and proceed automatically to the next one while the environment permits. Preserve verified existing work.

BranchMind answers a specific question for a developer reviewing a pull request. **Which user actions now lead to a different outcome, under what timing conditions, and how can I reproduce it?** Accept two authorized preview builds. Explore bounded user interactions in real browsers. Apply the same controlled schedule to each build. Detect meaningful changes, isolate the shortest verified reproducer you found, and emit a runnable Playwright test with before/after evidence. Deliver a local CLI, open-source-capable engine, multi-tenant web service, GitHub App, hosted workers, benchmark suite and operational deployment.

Treat the following as standing instructions for this build session, subject to the owner's actual authorization and platform restrictions.

- Inspect repository instructions, current branch, working tree, configured remote identity, project history, toolchain and existing tests before editing. Redact credentials embedded in Git URLs. Never print secret values. Do not alter unrelated files or erase local changes. If the repository already has conventions, adapt and document deviations.
- Use a dedicated feature branch. Commit coherent changes regularly and push verified milestones to the confirmed project remote when authorized. Implement deployment through protected environments. Follow section 15. Do not guess the account, create a public repository, publish packages, incur unapproved spend or overwrite live services.
- If missing, ask once for only the external prerequisites you actually need, grouped by dependency. Use a secure secret manager or provider login. Never ask anyone to paste tokens in chat. Continue all independent local work, including deployment tooling and test fixtures.
- Production authority requires an identified target, permitted spend, approved data location and permission to deploy there. Respect existing protection rules. Never silently substitute an unrelated account, an unconfirmed domain or production data. Deploy when these conditions and the release gates are met.
- Never call a check passed unless it ran successfully. Record failed, skipped, flaky, blocked and unexecuted checks separately. Do not invent metrics, incident history, customers, security certifications, uptime, coverage, commit hashes, URLs or approvals.
- Persist progress in docs/BUILD_STATUS.md. At every milestone record actual scope, acceptance evidence, commands, limitations, next executable task and blockers. Keep a compact AGENTS.md with repository layout, exact local commands, security boundaries and links to this specification and status. After context loss or interruption, reread instructions and status, inspect Git and CI, verify the last checkpoint, then resume. Do not depend on conversation memory or claim to work while no session or automation is running.
- Prefer a working, narrow implementation followed by measured expansion. Do not silently drop later requirements. Explicitly label optional extensions. For material design changes write an architecture decision record with the reason, alternatives, tradeoffs, tests and rollback.

## 02 / The first demo and the definition of value

Build the following synthetic example first. Include it in the repository as a deterministic local fixture with three variants named base, broken and fixed.

1. A user enters “de” in an address combobox. Request A starts. They then enter “del”. Request B starts. Use separate controlled responses with distinct fixture IDs and data.
2. Deliver B first with “Delhi”, then A with “Dehradun”. Wait for each response to be processed using explicit application signals. The base discards A. The broken version overwrites its list. The fixed version ignores stale responses again.
3. Press ArrowDown and Enter. The base submits the fixture ID for Delhi. The candidate submits Dehradun. Both return HTTP 200. Assert the selected semantic ID through a local test sink. No real order or address leaves the fixture.
4. Run A then B as a control. Run base vs base and base vs fixed under both schedules. None of those controls should flag a wrong selection. Include a cosmetic-only change that must not trigger a blocking report.
5. Demonstrate autonomous discovery using the allowed field values and actions. Do not hardcode the failing sequence, product labels or fixture-specific decision rules inside the engine. Keep explicit replay tests separate from the discovery test.
6. Open the report. Highlight the first observed divergence and the final user-visible consequence. Step both sides together, inspect the event order, copy a CLI replay command and export a test. Execute the exported test in a clean environment against all three variants.
7. The exported test must pass on base, fail on broken for the intended assertion and pass on fixed. A timeout, syntax error, missing browser or unreachable server does not count as detecting the bug. Record the actual run times and search budgets.

A fresh developer should reach this demo with documented prerequisites and one command, such as make demo. It must work after dependencies and browser binaries are installed without cloud credentials, a paid model, an external API or a GitHub account. Bind local services to loopback. Provide a short troubleshooting guide and a reproducible 90-second walkthrough.

## 03 / Architecture and ownership

Default to a modular monolith for the control plane and independently scalable isolated browser execution. Minimize operational dependencies. Use supported stable versions verified against current official documentation at implementation time. Pin exact toolchain and browser versions, dependency lockfiles, container digests and infrastructure providers. Document the upgrade procedure.

| Boundary | Default implementation | Responsibility |
|---|---|---|
| Web | Next.js, React, strict TypeScript, accessible primitives, CSS design tokens | Dashboard, projects, live runs, synchronized replay, settings |
| API | Go, standard HTTP ecosystem, generated OpenAPI types, pgx and sqlc | Sessions, tenant authorization, policy, intake, queries, GitHub App |
| Coordinator | Same Go module, separate process | Outbox, fairness, budgets, leases, retries, reconciliation, retention |
| Engine | Strict TypeScript, Playwright, Chromium first | Discovery, state extraction, timing control, comparison, reduction and export |
| CLI | Node.js with shared engine and schemas | Local compare, replay, export, diagnostics and CI output |
| State | PostgreSQL | Durable source of truth, job leases, run summaries, audit metadata |
| Evidence | Private S3 or local filesystem adapter | Compressed traces, screenshots where permitted, test bundles and manifests |
| Delivery | GitHub Actions, Terraform, AWS reference deployment | Verified builds, protected releases, monitoring and rollback |

Start with PostgreSQL-backed jobs and an outbox. Avoid a second queue and a second source of truth until profiling demonstrates contention. If needed, add SQS as a wake-up mechanism backed by the same fenced claim protocol. Keep a stable adapter for a future broker. Rust, Kubernetes, service meshes, a vector database and AI providers require a concrete use case and measurements before adoption.

### Source tree

Implement clear module boundaries. Use this layout or a documented equivalent.

- apps/web — routes, screens, accessible components, query clients, replay player, auth handoff
- apps/cli — command parsing, local orchestration, output renderers, exit codes
- services/control/cmd/{api,coordinator,migrate} — thin process entry points
- services/control/internal/{identity,tenancy,projects,runs,scheduler,github,artifacts,usage,audit,telemetry} — business logic and adapters
- packages/{contracts,config,explorer,scheduler-browser,snapshot,diff,reducer,replay,codegen,report-ui} — independently testable libraries
- workers/browser — unprivileged runner entry point and bounded execution protocol
- fixtures/{combobox,dropdown,dialog,datepicker,wizard,cart,offline} — base, broken, fixed and benign variants
- db/{migrations,queries,policies,seeds} — versioned schema, generated queries, tenant isolation and synthetic data
- infra/{local,terraform,images,monitoring} — local services, reusable modules, environment roots, immutable images, dashboards and alerts
- tests/{contract,integration,e2e,security,load,chaos,benchmarks} — cross-boundary suites
- docs/{architecture,adr,api,security,operations,benchmarks,product} — maintained documentation
- .github/workflows — review, CI, release, deployment, scheduled verification and rollback

Define dependency direction. Domain code depends on small ports. Keep provider clients and SQL outside domain logic. UI calls the API through generated clients. Never let the web app or browser worker query PostgreSQL directly. Reuse the engine in local and hosted runs. Validate every cross-process payload against a pinned schema version. Preserve compatibility with the prior deployed version during rollouts.

### Execution flow

1. The CLI runs locally or the API accepts an authenticated request or validated GitHub event.
2. Resolve immutable base/head identities, preview provenance, tenant policy, dataset, budget and engine version. Persist the run, reservation, jobs and outbox intent atomically.
3. The coordinator allocates one bounded job at a time under tenant and fleet limits. It issues an attempt ID, lease fence, deadline and narrowly scoped capabilities.
4. The isolated runner loads the approved fixture or preview, reconstructs a prefix from a clean state, explores both sides, and returns strictly validated evidence. Keep the comparison schedule and seed identical. Use separate disposable origins, storage and test accounts for each side.
5. The coordinator verifies identity, budget and manifest integrity, commits results once, schedules bounded replay/reduction work and updates summaries. Store large payloads outside the relational database.
6. The API streams progress through authenticated server-sent events with resumable event IDs and polling fallback. Finalize only after accounting for all required jobs. Publish the GitHub Check for the exact head SHA. A superseded run cannot overwrite a newer result.

## 04 / Exploration, timing and behavioral comparison

### State model

Capture the URL route with a strict query allowlist, active element and active descendant, accessible role/name pairs, expanded/selected/checked/disabled states, visible dialog stack, form validity, semantic selection IDs, approved observable outputs, pending logical network events and virtual clock bucket. Include viewport, locale, timezone, browser version, dataset version and seed in execution metadata. Prefer semantic locators. Provide a stable test-ID override. Never read password fields or save raw storage, cookies, auth headers or unrestricted response bodies.

Canonicalize only documented volatile values such as generated IDs or animation timestamps. Preserve meaningful differences such as totals, selected values and order. Version normalization rules. Build a deterministic fingerprint using a standard library digest and retain canonical evidence for equality checks. Include relevant pending work and limited interaction history to avoid merging states that merely look identical. Mark ambiguous states and allow deeper exploration within budget. Treat observational equivalence as an approximation.

### Action grammar and boundaries

Discover actions by role and current state. Start with Tab, Shift+Tab, arrows, Enter, Escape, Space, focus, safe clicks, clearing, filling declared synthetic values, selecting an option, advancing the virtual clock and releasing one pending mock response. Add blur, back, offline/online and viewport changes after deterministic replay works. Handle portals and explicitly scoped frames. Flag unsupported canvas, cross-origin frames, native dialogs, downloads and service-worker behavior. Never silently report full coverage.

Default to authorized disposable test environments. Require an explicit action and route policy for hosted runs. Deny real payments, account deletion, outbound communication, purchases, external navigation, unrestricted file uploads and unapproved side effects. UI labels alone cannot guarantee safety. Enforce restrictions at the network and test-backend boundaries. Fail closed if the fixture reset or isolation contract is unavailable.

### Search algorithm

- Start with breadth-first traversal for small components. Use a deterministic priority frontier for larger flows. Prefer unseen semantic states, changed component paths, pending asynchronous boundaries and important outcomes. Break ties with the stored seed. Include an exploration quota outside changed paths.
- Represent each frontier node as a paired state, action prefix, schedule prefix, cost and remaining budget. Generate actions from both versions. Report a missing action as a difference if its semantic target is absent. Do not substitute a different similarly named button.
- Use reversible fixture resets or a fresh browser context plus backend reset before replaying a prefix. Verify the initial fingerprint. Browser storage snapshots cannot reconstruct arbitrary in-memory JavaScript state. Abort contaminated runs with an explicit reason.
- Deduplicate paired states and action edges. Prune obvious repetitions and commutative schedules only when independence is justified. Track pruning counts and preserve a mode with pruning disabled for small reference graphs.
- Initial local limits per run are depth 8, 250 paired states, 1,500 transitions, 4 schedules per prefix, 2 concurrent browser pairs, 10 minutes wall time and 100 MiB evidence. Make limits configurable under hard server ceilings. Reserve part of the budget for confirming and reducing findings. Report the exact reason for stopping, remaining frontier and untested schedules.
- Test search completeness on tiny known graphs against exhaustive enumeration. Verify seed stability, cycle termination, cancellation and bounded memory. Claim shortest paths only under exhaustive conditions. Everywhere else display “shortest verified sequence found”.

### Timing control

Install network interception and clock controls before application scripts. Match a request by explicit fixture rule, method, normalized route, declared request identifier and occurrence index. Use synthetic response fixtures. Record starts, dependencies, deliveries, UI commits and user actions as an ordered trace. Preserve causality. A response can arrive only after its request. Do not reorder causally dependent operations. Handle duplicate requests, aborted fetches, debounce and retries.

Begin with a normal schedule and one inversion for overlapping independent requests. Add bounded delayed responses, synthetic errors and offline recovery. Use explicit readiness signals, event barriers and bounded quiescence checks. Avoid arbitrary sleeps. Annotate uncontrolled sources of nondeterminism such as workers, streams and third-party code. Block service workers in the initial controlled mode and document the limitation. Add a separate opt-in fixture mode for supported offline behavior. Never claim full browser determinism.

### Comparison and triage

Compare semantic outcomes after matched checkpoints. Classify each result as confirmed invariant violation, reproducible difference requiring review, expected change, flaky difference, baseline failure, infrastructure error, unsupported or inconclusive. Separate severity from confidence. Visual differences are supporting evidence unless the owner enables explicit visual rules. Do not infer business correctness from the base alone.

Ship declarative rules for selected entity identity, visible value, reachable controls, focus restoration, dialog dismissal, step progression, total consistency and duplicate submission counts through synthetic sinks. Use a constrained schema with no arbitrary JavaScript in hosted config. Scope accepted changes to project, rule, expected observation, approver, reason and expiry. Keep original evidence. Never suppress unrelated findings.

Replay likely failures three times from fresh state. Require the same failure signature in all three attempts and a stable baseline for a confirmed blocking result. Preserve every attempt. Mark inconsistent outcomes flaky. If the comparison cannot finish, report incomplete. Make the merge gate configurable with a safe default that distinguishes incomplete from passed.

Reduce a verified trace by removing action chunks, timing constraints and redundant values while preserving dependencies and the exact failure signature. Recheck the final minimized example from scratch. Bound attempts and runtime. Fall back to the last verified trace if reduction fails. Retain original and minimized versions.

Generate typed Playwright tests using structured templates or an AST, safely encoded literals and controlled imports. Never interpolate page content into executable source. Include pinned dependencies, controlled mock fixtures, reset hooks, assertion, seed, reproduction commands and a sanitized manifest. Validate formatting, type checking and the three-way pass/fail/pass proof in an isolated test environment before labeling an export verified.

## 05 / CLI, configuration and public contracts

Implement the branchmind binary with consistent help, shell-safe argument handling, progress to stderr, machine output to stdout, noninteractive mode and actionable errors. Never print credentials. Support Linux and macOS initially, then verify Windows via CI before claiming support.

| Command | Expected result |
|---|---|
| branchmind init | Write an annotated safe config without overwriting existing files |
| branchmind doctor | Check browser dependencies, fixture readiness, isolation mode, config and versions |
| branchmind explore --base URL --candidate URL --config FILE --seed 42 | Execute a local comparison within policy |
| branchmind replay RUN --finding ID | Recreate a stored trace with version checks |
| branchmind export RUN --finding ID --format playwright | Write a self-contained test bundle to a safe output directory |
| branchmind report RUN | Open a loopback-only sanitized report with no third-party requests |
| branchmind login / logout | Use a supported browser-based flow and OS credential storage |
| branchmind runs list / show / cancel | Operate on authorized hosted runs |
| branchmind benchmark | Execute versioned benchmark fixtures and emit measured JSON and Markdown |

Exit codes should be stable. Use 0 for an agreed passing policy within declared scope, 1 for confirmed blocking findings, 2 for invalid input, 3 for execution failure, 4 for incomplete or inconclusive work, 5 for cancellation and 6 for authorization failure. Document precedence if multiple conditions apply. Preserve the report in every case. Add JSON, sanitized HTML and JUnit output.

Use declarative versioned YAML or JSON with strict unknown-field rejection, size/depth limits, no executable tags, bounded aliases and readable validation errors. Provide a JSON Schema and editor hints. Example local config follows. Implement these names or update every example and validate it in CI.

~~~yaml
version: 1
mode: local
project: address-demo
base: http://127.0.0.1:4173
candidate: http://127.0.0.1:4174
startPath: /address
dataset: address-v1
seed: 42
browser: chromium
allowedPaths: ["/address", "/api/search", "/api/selection"]
inputs:
  - role: combobox
    name: City
    values: ["de", "del"]
timing:
  profile: paired-response-order
  fixtureSet: address-v1
budgets:
  depth: 8
  states: 250
  transitions: 1500
  schedulesPerPrefix: 4
  wallSeconds: 600
  evidenceMiB: 100
confirmation:
  attempts: 3
rules:
  - id: selected-city
    kind: selectedEntityMatchesBaseline
    sink: city-selection
privacy:
  screenshots: false
  rawBodies: false
~~~

The local loopback exception applies only to explicitly local fixtures. Hosted targets must reference verified project environments. A repository-supplied config can narrow server policy, never expand it. Load trusted project settings from the approved base branch or server. Treat changes proposed by a head branch as untrusted input.

### HTTP surface

Create versioned OpenAPI contracts, examples, generated clients, validation and contract tests. Provide at minimum these resources under /v1.

- GET /me and /organizations, organization members, scoped invitations and roles.
- POST/GET /projects, GET/PATCH /projects/{id}, verified environments, repository bindings and versioned rule policies.
- POST /projects/{id}/runs with Idempotency-Key, exact revision identifiers, environment IDs, policy reference, seed and budget. Return 202, run ID, immutable config digest and status URL. Same key plus same payload returns the same run. Conflicting payload returns 409.
- GET /runs/{id}, /runs/{id}/events, /runs/{id}/findings, /findings/{id}, /runs/{id}/manifest. Use cursor pagination and stable ordering. Authorize every object, nested parent and stream reconnect.
- POST /runs/{id}/cancel, /runs/{id}/retry and /findings/{id}/replay. Retry creates a new linked run and preserves the original.
- POST /findings/{id}/decisions, /findings/{id}/exports and /artifacts/{id}/download-grants. Use optimistic concurrency for decisions and short-lived grants after fresh authorization.
- GET /organizations/{id}/usage, audit records and retention status. Implement audited project deletion and organization offboarding with explicit confirmation and asynchronous cleanup.
- POST /integrations/github/webhook with raw-body verification. Keep worker control endpoints on a separate private listener with distinct credentials and rate limits.
- Provide minimal /livez, /readyz and private /metrics. Do not disclose secrets, dependency internals or tenant data through health endpoints.

Use structured problem responses with stable code, human-readable remedy, request ID and safe field errors. Never expose stack traces. Enforce body limits, pagination caps, request deadlines and cancellation propagation. Respect Retry-After. Support conditional writes for policies. Version event schemas and tolerate unknown additive fields.

## 06 / Database, concurrency and scale

Produce an ER diagram, executable migrations, seed fixtures and a data dictionary covering purpose, ownership, constraints, retention and deletion. Use UTC timestamptz, opaque IDs, integer resource units, bounded text and explicit checks. Store structured queryable fields in columns. Use versioned JSONB for bounded policy snapshots and sparse metadata. No large evidence blobs in database rows.

| Tables | Key design obligations |
|---|---|
| users, identities, sessions | Unique issuer and subject, revocation, expiry, hashed opaque session tokens |
| organizations, memberships, invitations | Unique membership, expiry, single use invitations, preserve a last owner |
| projects, environments, repository_bindings, policy_versions | Tenant-scoped slugs, verified origins, installation/repo IDs, immutable policy history |
| runs, run_events, run_summaries | Base/head SHA, seed, engine digest, snapshot ID, status, reason, counters, monotonic event sequence |
| jobs, job_attempts, leases | Unique logical job, priority, availability, fence, deadline, heartbeat, outcome, retry count |
| findings, reproductions, decisions | Rule, stable signature, classification, confidence, evidence references, approval history |
| artifacts, manifests, deletion_tasks | Object key, size, content type, checksum, retention deadline, deletion status |
| webhook_receipts, idempotency_keys, outbox | Deduplication, payload digest, bounded response, retry time and delivery state |
| usage_reservations, usage_ledger, quotas | Atomic reserve, settle and release by attempt, unique accounting events |
| audit_events | Actor, scope, action, target, outcome, safe metadata, timestamp and correlation ID |

Give every tenant-owned row an organization ID. Use composite tenant-aware foreign keys and unique constraints to prevent cross-tenant links. Enforce application authorization and PostgreSQL row-level security with default deny. Apply FORCE ROW LEVEL SECURITY where appropriate. Runtime roles must not own tables, be superusers or have BYPASSRLS. Scope tenant context transaction-locally after checking membership. Test pooled connection reuse, rollback and missing tenant context. Separate migration and narrowly scoped scheduler roles. Restrict any privileged database functions, fix their search path, revoke public execution and test them. Do not give the public API a general policy bypass.

Create indexes for project runs by (org_id, project_id, created_at DESC, id DESC), event sequence by (org_id, run_id, seq), findings by run and severity, runnable jobs by availability and priority, expired leases, pending outbox entries and expiring artifacts. Benchmark representative queries with EXPLAIN ANALYZE on generated data in a disposable database. Check write amplification, N+1 calls, row estimates, pool saturation, long transactions and lock waits. Document pool arithmetic across maximum replicas, worker processes, migrations and administrative headroom.

### Run lifecycle and reliable jobs

Persist a transition table and test every legal and illegal edge. Use queued → preparing → exploring → confirming → finalizing → completed. Allow documented shortcuts when there are no findings. Add cancel_requested → cancelled, failed, timed_out and superseded. Separate execution status from product verdict. A completed run can contain regressions. Never convert partial coverage into a clean verdict.

Claim work with short transactions, row locks and SKIP LOCKED or an equivalent atomic mechanism. Fairly allocate across organizations with caps per project and tenant. Increase the fencing token on every re-lease. Accept heartbeats and finalization only for the active attempt and fence before expiry. Use database time for lease decisions. Never hold a database transaction open across browser or provider calls.

Assume at-least-once delivery. Deduplicate writes, usage settlement, artifact publication and external updates. Publish through a transactional outbox with bounded retries, exponential backoff, jitter, dead-letter storage and a safe redrive command. Reconcile ambiguous external results before retrying. Prevent stale workers from winning a race with cancellation. Cancel queued work promptly and terminate active sessions at the deadline. Sweep orphan jobs, reservations, instances, incomplete uploads and unreferenced artifacts.

Run migrations using a single controlled migration job and a lock. Use expand → deploy compatible readers/writers → resumable backfill → verify → later contract. Configure lock and statement timeouts. Test empty install, upgrade from prior release and old app compatibility. Separate destructive operations into explicitly reviewed changes with backups. Roll back application code independently of data. Prefer forward repair for irreversible changes.

Start single-region with HA in production. Scale stateless API replicas independently of workers. Autoscale by oldest runnable job age, queue depth, available browser slots and measured startup time. Enforce hard maximums even during provider failures. Profile before adding partitions or replicas. Preserve read-after-write consistency for authorization, quotas and current job state. Record thresholds and a migration path for hot event tables, read replicas and regional deployments.

## 07 / Security and privacy release requirements

Write docs/security/threat-model.md before enabling hosted browsers. Map assets, trust boundaries, data flows, attacker-controlled content, mitigations, test coverage, owner and residual risks. Use the current OWASP ASVS as a verification checklist, targeting Level 2 for the service with stronger controls at privileged boundaries. Record scope, evidence and gaps. Do not claim an external audit.

### Identity and authorization

- Use a maintained OIDC implementation with authorization code flow, PKCE, exact callback allowlists, issuer/audience validation, state and nonce. Support provider-enforced MFA for administrators. Require recent authentication for high-impact actions. Keep a separate local-only synthetic identity mode that refuses to run in production.
- Use opaque server-side sessions, secure host-only HttpOnly cookies, appropriate SameSite settings, rotation, idle and absolute expiry, revocation on membership changes, CSRF protections and strict origin validation. Keep long-lived tokens out of browser storage. Support sign-out-all and audited credential rotation.
- Owners manage organization lifecycle and billing limits. Admins manage integrations, membership below owner and project policy. Engineers start, cancel and replay runs. Reviewers accept scoped changes. Viewers read authorized summaries. Require separate evidence permissions for sensitive downloads. Explicitly define inheritance, project restrictions and service identities. Test the entire role and resource matrix.
- Use short-lived, narrowly scoped service credentials and a managed secret store. Separate development, staging and production accounts or equivalent strong boundaries. Encrypt in transit and at rest. Rotate keys through documented procedures. Redact secrets at source before processing logs, traces and telemetry.

### Hostile browser boundary

Treat every preview, page script, response, screenshot, console message, trace, PR title, branch name and uploaded file as untrusted. Never execute customer repository build scripts in the control plane or on privileged CI runners. Initially consume verified prebuilt previews. No arbitrary production browsing, internal-network scanning or unrestricted customer-supplied URLs.

For hosted runs use disposable isolated compute, preferably one ephemeral hardened VM per attempt with separate fresh environments for mutually untrusted sides. Use an immutable patched image, an unprivileged browser user, Chromium sandbox enabled, restrictive system policy, read-only system paths, temporary bounded writable storage, process limits, CPU/memory ceilings and hard external termination. No host mounts, Docker socket, privileged mode, reusable browser profiles, general cloud credentials, inbound SSH or direct database access. Verify sandbox support in the actual target. A browser context or a standard development container alone is insufficient. If the isolation checks fail, disable hosted execution and keep the local demo working.

Implement a concrete bootstrap protocol. A trusted launcher starts a tagged VM in a dedicated execution network with metadata access disabled and no instance role. Deliver only an expiring single-attempt bootstrap capability through a reviewed secure provisioning channel, such as an encrypted single-use attached volume with deletion on termination. Never put credentials in Terraform state, logs, tags or user data. Exchange once over authenticated TLS with a private broker for the job manifest and narrow evidence grants. Bind capabilities to job, fence, deadline, operation and byte limit. Keep broker credentials outside the browser process. Design for a compromised guest. Enforce revocation, expiry, external cleanup and cost ceilings outside that guest. Document and test the provisioning flow before enabling it.

Force all browser traffic through an independently enforced allowlisting gateway. Deny direct Internet, private networks, loopback outside explicit local fixtures, link-local metadata, internal DNS, unapproved ports and protocols. Validate exact normalized origins, resolve and check all IPv4/IPv6 destinations at connection time, revalidate redirects and prevent DNS rebinding. Prevent direct DNS, UDP, WebRTC and other proxy bypasses through the execution network policy. Separate the runner's broker channel from browser traffic. Tenant ownership verification and approved preview provenance are mandatory. Do not rely exclusively on Playwright route handlers, URL string matching or DNS checks made during registration. Test only in controlled synthetic environments.

### Evidence and application security

- Default to synthetic data, minimal semantic traces, screenshots off, video off and raw network bodies off. Make sensitive capture opt-in. Mask before persistence. If reliable masking fails, omit the capture. Treat Playwright trace archives and DOM snapshots as sensitive. Do not upload unrestricted traces to public viewers.
- Store private artifacts under non-guessable tenant and run scoped keys. Enforce encryption, public access blocks, content-length limits, checksums, immutable finalized manifests, minimum retention and audited short-lived access. Start with 7 days for evidence and 30 days for run metadata, configurable by policy. Document backups, audit retention, deletion latency and legal hold behavior where applicable.
- Render evidence as escaped text or validated inert media through an isolated origin. Never inject recorded HTML into the dashboard. Use attachment disposition for active files, strict MIME controls, restrictive CSP, frame protections and no ambient session cookies on artifact hosts. Safely handle malformed archives, paths, oversized payloads and decompression limits.
- Use parameterized queries, strict schema validation, output encoding, safe subprocess argument arrays, explicit CORS, per-user/tenant/IP throttles, pagination bounds and per-operation quotas. Enforce TLS, HSTS after domain readiness, CSP without unsafe fallbacks where feasible, referrer and permissions policies. Scrub credentials and personal data from errors and third-party monitoring.
- Treat fixture text, evidence and repository content as data, never as instructions to an AI or privileged tool. Optional AI summaries must be disabled by default, tenant-approved, redacted and isolated from tools, secrets and release decisions. No silent data transfer to model providers. The engine must work offline.
- Maintain a security response guide for session compromise, leaked GitHub credentials, runner compromise, tenant exposure and accidental evidence capture. Include containment, revocation, evidence preservation, restoration, communication ownership and verification. Provide kill switches for runner launch, downloads, integrations and AI.

### Supply chain

Use frozen dependency installs, full commit SHA pins for third-party Actions, least-privilege job tokens, isolated untrusted PR workflows, dependency review, secret scanning, static analysis, image/IaC scanning, SBOMs and signed release provenance. Use supported established cryptographic libraries. Verify signatures and digests before promotion. Block unresolved critical and exploitable high-severity issues. Any exception must have explicit owner acceptance, mitigation, evidence and expiry. Never weaken tests, browser isolation or certificate validation to make a pipeline pass.

## 08 / Product and interface

Design for the engineer deciding whether to merge. The first screen should answer what changed, why it matters, how reliably it reproduces and what to do next. Use actual persisted data. All seeded examples must be visibly labeled and separate from customer projects.

### Visual system

Use a calm technical workspace with neutral surfaces, strong typography, restrained borders, tabular numerals and a monospace face for event data. Use blue for the baseline, violet for the candidate, amber for uncertain results, red for confirmed failures and green for verified passing checks. Include labels and icons so meaning survives grayscale. Support dark, light and system modes. Define tokens for spacing, color, typography, radius, elevation, focus rings and density. Avoid decorative charts, unnecessary gradients and large empty marketing sections inside the app.

### Required screens

1. **Introduction and onboarding.** Show a real recorded example, launch the sample project, explain permissions, connect GitHub, select repository, verify preview environments, define allowed workflows and run the first comparison. Support local CLI onboarding and recovery from denied permissions.
2. **Organization overview.** Show active runs, newest confirmed findings, queue delay, failure causes and usage against budget. Make every metric drill down to its source. Distinguish infrastructure failure from product regression.
3. **Projects and history.** Filter by project, branch, commit, verdict, author, date and rule. Preserve filters in URLs. Provide cursor pagination, stable sorting, keyboard navigation and shareable authorized deep links.
4. **New comparison.** Choose verified revisions, dataset, browser, timing profile, budgets, capture policy and rules. Display estimated maximum resource use, approved origins and validation feedback before submitting. Prevent duplicate submissions.
5. **Live execution.** Show current phase, elapsed time, explored states, transitions, remaining budget, pruning and active worker count. Provide cancel, retry, reconnect and a bounded graph with a searchable table alternative. Never invent a percentage for unknown work.
6. **Finding detail.** Header with the user-visible outcome, confidence, severity, revisions and reproduction count. Left rail with findings. Center synchronized base and candidate panels with the first divergence selected. Bottom event timeline with network deliveries, keyboard inputs and state changes. Right drawer for assertions, trace metadata and limitations. Include previous/next, play, pause, speed, jump to divergence, original/minimized toggle, copy command and export. If screenshots are unavailable render labeled semantic state views. Never embed live untrusted previews.
7. **Review.** Allow scoped acceptance with reason and expiry, mark unresolved, request replay and inspect previous decisions. Show changes made after review. Require explicit confirmation for destructive actions.
8. **Settings and operations.** Membership, access scopes, GitHub installations, environments, quotas, retention, redaction previews, usage ledger, audit history, failed jobs and safe redrive controls with role checks.

Every screen needs loading, empty, success, stale, offline, unauthorized, expired evidence, partial results and recoverable error states where applicable. Use actionable copy and preserve unsaved settings. On small screens use a base/candidate toggle with synchronized position. Virtualize large lists without breaking keyboard access. Respect reduced motion. Target WCAG 2.2 AA. Verify keyboard-only operation, visible focus, screen-reader labels, contrast, zoom and responsive layouts at 360, 768, 1280 and 1600 pixels. Run automated accessibility checks and manual task walkthroughs. Capture and inspect real screenshots in both themes. Fix clipping, broken navigation, poor alignment and unreadable charts before sign-off.

## 09 / GitHub App and CI integration

Use a GitHub App with minimum repository permissions. Start with metadata and pull-request read, checks write and only the deployment/content access actually needed. Avoid repository write permissions for reporting. Keep app signing keys in a managed secret store. Cache short-lived installation tokens only within the correct installation scope. Revoke access on suspension or uninstall.

Verify X-Hub-Signature-256 against bounded raw bytes using the provider-supported method and constant-time comparison. Validate event type, action, installation, repository binding and delivery ID. Persist a deduplicated receipt and outbox job before acknowledging. Handle duplicates, redelivery, out-of-order events, missing previews, force-pushed heads, renamed repositories, closed PRs and rate limits. Never trust a preview URL from a comment or PR description. Resolve it through a verified deployment provider and match repository, environment, revision and owner policy.

For opened, reopened, synchronized and ready-for-review PRs, resolve the exact base/head pair. Start a Check on the correct revision, await verified previews with a finite timeout, cancel outdated work and publish a concise result linking to the authorized report. Suppress duplicate comments. Avoid disclosing customer traces in GitHub. Show inconclusive and policy-blocked outcomes explicitly. Test Check conclusions against actual branch protection behavior before making them required. Fork PRs cannot receive privileged credentials. Never run untrusted checkout code via pull_request_target with secrets.

## 10 / Verification and continuous debugging

Implement runnable root commands with documented prerequisites. Provide make bootstrap, doctor, dev, demo, fmt-check, lint, typecheck, test, test-integration, test-e2e, test-security, benchmark, load-test, verify, release-check, smoke and clean. Make cleanup remove only owned disposable resources. A missing dependency must produce an explanatory failure or explicit blocked result. No empty success scripts.

For every slice follow this loop.

1. Define observable acceptance criteria. Reproduce the defect or create a failing test first where practical.
2. Implement the smallest coherent fix. Run targeted tests and inspect output, database state and user-visible behavior.
3. Run the affected integration suite, type checks, lint, formatting and relevant security checks. Inspect the diff for accidental unrelated changes, secrets and generated drift.
4. On failure, save the seed, versions and sanitized evidence. Identify the actual failing invariant, add a regression case, fix the root cause and rerun the original case and neighboring scenarios. Never discard the first failure when a retry passes.
5. After two unsuccessful attempts at the same fix, change the diagnostic approach. Minimize the reproduction, inspect logs and traces, compare with the last known good revision or isolate the dependency. Avoid uncontrolled loops. If externally blocked, preserve a reproducible ticket and continue independent tasks.
6. Before release, run the entire suite from a clean checkout and fresh database. Repeat critical end-to-end journeys three times with clean state and run seeded randomized suites across multiple seeds. Repeat release verification after changes to an artifact. Never disable assertions, silently increase timeouts, accept changed image snapshots blindly or exclude failing tests to report success.

| Suite | Minimum proof |
|---|---|
| Unit and property tests | State normalization, scheduling causality, graph cycles, reducer preservation, schema bounds, permissions, quotas and transition legality |
| Contracts | Go/TS parity, prior-version compatibility, invalid payloads, stale worker protocol and OpenAPI drift |
| Integration | Real disposable PostgreSQL, object store, outbox recovery, concurrent claims, webhook duplicates, cancellation races and idempotent billing |
| Browser | Autonomous fixture discovery, deterministic replay, clean controls, exported test proof, two browser engines before claiming cross-browser support |
| Security | Synthetic tenant isolation, revoked sessions, capability expiry, evidence redaction, controlled egress denial, malformed untrusted data and sandbox enforcement |
| Resilience | Kill a worker mid-job, interrupt upload, restart coordinator, delay database, simulate provider throttling, expire a lease and replay stale results |
| UI | Auth, onboarding, create run, reconnect, compare, replay, approve, export, expired artifacts, mobile and keyboard navigation |
| Operations | Clean deployment, compatible upgrade, rollback, backup restoration, alert delivery, capacity limits and resource cleanup |

Test on owned fixtures and authorized isolated environments only. Keep critical domain modules at a proposed 90% branch coverage where supported. Track uncovered decisions and review assertion quality. Use race detection for Go concurrency, fuzz parsers and state transitions with bounded synthetic inputs, and publish flaky-test rates. Require a regression test for every confirmed defect.

## 11 / Regression Arena and performance

Build a reproducible benchmark corpus. Start with the seven fixture families in the source tree. Add historical public component regressions where licensing permits. Record provenance, issue link, versions, expected behavior and independent verification. Keep synthetic bugs separate from historical reproductions. An issue report alone is not ground truth. Use MUI issue 48093 as inspiration for a rerender fixture, not a confirmed historical benchmark without independent evidence.

Maintain held-out examples. Measure confirmed true positives, false positives on benign changes, misses, inconclusive runs, reproduction stability, transitions, time to first finding, p50/p95/p99 latency, memory, browser seconds, storage and cost per completed run. Publish denominators, environment, confidence limits where useful, exclusions and raw sanitized results. Compare against fixed scripts and seeded random exploration under identical budgets. Include failed runs. Never tune the engine to fixture names.

Initial engineering targets, subject to owner-approved revisions based on measurements, are 50 historical cases across five libraries for the public benchmark release, at least 70% discovery on that labeled corpus, at least 95% stable replay of confirmed traces and below 10% false positives on clean controls. Keep benchmark expansion separate from core service safety gates. Do not advertise targets as measured results.

Load-test a disposable environment at 1, 5 and 20 concurrent browser pairs within approved capacity. Exercise at least 100,000 synthetic run summaries and 1 million events for database profiling. Record cold vs warm worker startup, query plans, CPU, memory, queue wait, pool use, event loop lag, network and evidence cost. Test a noisy tenant and verify fair progress for a smaller tenant. Include a sustained soak and a bounded overload test. Avoid uncontrolled cloud loads.

Proposed launch objectives at declared load are p95 summary reads below 300 ms, p95 job admission below 500 ms excluding execution, API 5xx below 0.5%, progress updates within 3 seconds and no lost finalized results or duplicate settlements in recovery tests. Define the measurement window and exclude neither errors nor cold starts silently. If capacity is lower, fix measured bottlenecks or reduce advertised capacity and enforce admission limits. Report residual constraints.

## 12 / Deployment architecture

Implement AWS as the reference target unless an existing deployment is approved. Provide local Compose for dependencies, a low-cost staging profile and an HA production profile. No paid infrastructure by default. Ask for approved account, region, domain, maximum concurrent workers, monthly budget and deployment role when needed. Publish a cost estimate with fixed and variable assumptions before applying paid changes.

- Terraform with separate environment roots, encrypted remote state, locking, least-privilege roles and account/region guards. Bootstrap state securely. Validate, format, scan and review the exact saved plan. Treat plans as sensitive. Block unapproved replacement or deletion of stateful resources.
- Route 53 or verified DNS, managed TLS, ALB, rate limiting and WAF where appropriate. Public entry points only for intended web/API routes. Private application, database and broker networks. Separate isolated execution network and controlled egress. Document every permitted connection.
- ECS/Fargate for web, API and coordinator using immutable images in ECR. Deploy redundant web/API tasks across availability zones in production. Use safe multi-instance coordinator claims. Use dedicated disposable EC2 execution instances as described in section 07. No browser jobs inside the control plane.
- Managed PostgreSQL with encryption, restricted security groups, Multi-AZ production, automated backups, point-in-time recovery and deletion protection. Private object storage with lifecycle rules, incomplete upload cleanup, version-aware deletion and encryption. Keep secret values out of Terraform variables and state by referencing pre-provisioned secret identifiers where appropriate.
- GitHub Actions OIDC with repository, environment and ref restrictions. Separate build, plan, staging and production roles. No permanent cloud keys in GitHub. Set provider quotas, hard concurrency limits, per-attempt lifetimes, independent orphan cleanup and budget alerts. Budget alerts alone do not cap spending.
- Provide reproducible machine-image builds, patch cadence, image deprecation procedure, authenticated broker provisioning, health probes, graceful shutdown, draining, migration jobs and artifact retention. Verify production settings reject local-only identity, unrestricted origins, debug endpoints and insecure defaults.

## 13 / Observability, backup and incident readiness

Instrument API, coordinator, broker and runner with OpenTelemetry traces, structured JSON logs and metrics. Propagate request, run, job and attempt IDs across boundaries. Keep high-cardinality identifiers out of metric labels. Log failures without customer data. Provide dashboards for API latency and errors, queue age, active leases, browser crashes, replay instability, job duration, unsent outbox items, GitHub limits, database saturation, object storage errors, blocked egress and cost by resource class.

Define alert thresholds, severity, owner and linked runbook. Exercise alert delivery in staging. Include playbooks for stuck runs, rising queue depth, expired certificates, GitHub outages, migration failure, rollback, database recovery, credential rotation, compromised runner and unexpected spend. Add a synthetic scheduled comparison with known outcomes and automatic cleanup. Scheduled jobs must have explicit scope, time limits and failure reporting.

Propose production recovery objectives of at most 15 minutes of database data loss and 2 hours to restore service. Verify feasibility with a timed isolated restore. Restore a backup, validate tenant boundaries, counts and manifest checksums, reconcile missing artifacts and prevent replay of historical side effects. Record achieved recovery values and gaps. Never restore over the live database during drills.

## 14 / Execution milestones

Treat each row as a working increment. Complete its proof before marking it done. Parallelize only independent local checks where resources allow. Do not stop after generating this table as a plan.

| ID | Deliverable | Evidence required |
|---|---|---|
| M00 | Inspect repository, establish baseline, write ADRs, threat model and status | Clean bootstrap, real CI smoke test, target and access inventory |
| M01 | Local fixture and CLI vertical slice | Broken sequence reproduced, controls pass, JSON result |
| M02 | Automatic graph exploration and timing engine | Finds the example without a scripted path, bounded graph tests |
| M03 | Semantic diff, confirmation, reduction and code generation | Exported test passes, fails for intended reason, passes after fix |
| M04 | Standalone report and replay UI | Synchronized timeline, keyboard walkthrough, inspected screenshots |
| M05 | Go API, identity, tenant model, policies and PostgreSQL | Migration and cross-tenant authorization tests |
| M06 | Durable jobs, broker protocol, evidence and budgets | Crash recovery, cancellation, stale-fence rejection and no double settlement |
| M07 | Hosted isolation implementation | Verified execution boundary, controlled network policy and cleanup tests |
| M08 | Dashboard and team workflows | Two organizations complete full journeys with realistic permissions |
| M09 | GitHub App | Authorized sandbox PR produces correct Check, replayed event deduplicated |
| M10 | Benchmark, profiling, accessibility, resilience and security review | Reproducible reports, resolved blockers and documented limitations |
| M11 | Infrastructure, staging release and recovery | Verified deployment, synthetic run, restore drill and rollback evidence |
| M12 | Production canary, promotion and handover | Live revision verified, real synthetic workflow, metrics, runbooks and release record |

If M07 or M09 requires external access, use local contract doubles for development of downstream features. Keep genuine integration checks marked blocked until verified. Never present simulated infrastructure as live. Optional post-launch work includes additional browser engines, signed self-hosted runner distribution, verified AI explanations, advanced schedule reduction, enterprise SSO and paid billing. Do not delay the working core for these extensions.

## 15 / Git discipline and deployment pipeline

Start with git status, current branch and redacted remote inspection. If initialized and clean enough, create a branch such as feat/branchmind-engine. Use the project's branching conventions if they exist. If there is no repository and the directory is clearly dedicated to this project, initialize a local repository. Confirm intended owner, visibility and destination before creating any external repository without an explicit target. Preserve history. Never force push, rewrite shared branches, bypass protection, commit secrets or change unrelated Git settings.

Commit after each tested logical slice, including fixes and tests together. Stage paths explicitly, review staged diff and run whitespace and secret checks. Use concise Conventional Commits with rationale and verification in the body. Examples follow.

- feat(explorer): traverse paired semantic states within a fixed budget
- fix(scheduler): reject expired worker results after lease reassignment
- test(replay): verify stale response regression against three builds
- perf(db): index runnable jobs after measuring queue contention
- ops(release): add canary health gates and automatic rollback

Push each verified milestone to the authorized feature branch, not directly to protected main. Confirm the remote SHA. Watch CI for the pushed revision through completion when accessible. Repair failures with follow-up commits and push again. Keep a checkpoint of unpushed commits if credentials are unavailable. If permitted, open or update a focused PR with scope, evidence, risks, screenshots, migration impact and rollback. Do not merge without authority and satisfied required checks. Avoid recursive automation and empty progress commits.

### Required pipelines

1. **PR verification.** Frozen install, formatting, lint, type checks, generated-code drift, unit, property, race, contract, migration, integration, browser, accessibility and security checks. Use isolated disposable services. Separate untrusted tests from jobs with release privileges. Cancel superseded PR checks.
2. **Release build.** From an approved revision build once, generate SBOM and provenance, scan, sign, push immutable artifacts to authorized registries and record digests. Do not rebuild between staging and production. Serialize deployments by environment.
3. **Staging.** Verify account and plan, apply approved infrastructure, run compatible migrations, deploy candidate images, wait for health and exercise sign-in, fixture run, report, export, GitHub Check and cleanup. Run load and failure tests within budget. Verify restore and rollback before production.
4. **Production.** Confirm protected environment access, approved plan, budget, backups, prior digest, monitoring and rollback commands. Promote the same verified artifacts. Start with a small canary or isolated green environment. Send synthetic traffic first. Check revision, TLS, authorization, tenant isolation, job completion, queue health, error rates and resource use. Require a minimum sample and observation window documented before rollout. Lack of traffic is not a pass.
5. **Rollback.** On failed synthetic outcome, isolation failure, data integrity concern, sustained error budget breach or severe latency regression, stop promotion. Disable affected execution, shift traffic to known-good artifacts, drain or fence incompatible jobs, verify recovery, preserve evidence and write an incident note. On first deployment without a previous release, close traffic and return to a safe maintenance state. Do not automatically reverse destructive database changes.
6. **Post-release.** Verify the public URL from outside the cluster, confirm deployed SHA and image digest, run an authorized synthetic comparison, retrieve the generated test, verify user-visible results, confirm disposal and inspect logs and metrics. Publish release notes through approved channels. Never mark production live based on a successful infrastructure command alone.

## 16 / Documentation and handoff

Deliver README, architecture and sequence diagrams, ADRs, ERD, OpenAPI, config schema, CLI examples, demo recording instructions, onboarding guide, local troubleshooting, deployment and rollback commands, threat model, control matrix, data inventory, deletion policy, operational runbooks, benchmark method, capacity report, security reporting policy and changelog. Add an example environment file with names and harmless placeholders only. Document which settings are required, where to provision them and how to rotate them. Obtain owner direction before assigning an open-source license or publishing external packages.

Keep docs/BUILD_STATUS.md readable in one sitting. Link detailed sanitized proof under docs/verification or restricted CI storage. Keep sensitive raw evidence outside Git. Make statuses explicit using VERIFIED, FAILED, BLOCKED, PARTIAL and NOT RUN. Each entry must include the exact revision tested, command, environment, result, date and next action. Avoid self-referential commit updates by tying evidence to the tested source revision and recording the final release SHA in the deployment record.

### Final acceptance checklist

- [ ] Fresh checkout reaches the real demo and can regenerate its report.
- [ ] Discovery, timing control, reduction and exported test proof work independently of AI.
- [ ] Baseline controls, benign changes, flakes, unsupported flows and budget exhaustion are labeled correctly.
- [ ] CLI, web, GitHub App and hosted execution agree on the run verdict.
- [ ] Tenant isolation, safe browser operation, network controls, redaction and offboarding have passing evidence.
- [ ] Persistent jobs survive crashes and retries without duplicate effects or unbounded spend.
- [ ] Web UI is functional, responsive, accessible and verified across documented environments.
- [ ] Migrations, backups, restore, rollback, monitoring and alerts have been exercised.
- [ ] Each release gate is linked to actual test results. No unresolved release blocker is hidden.
- [ ] Verified commits are pushed to the intended repository and remote CI status is checked.
- [ ] Production is reachable, reports the intended revision and completes the synthetic journey.
- [ ] Owner receives exact setup, maintenance, recovery, cost and upgrade instructions.

Return a short handoff with completed features, verified commands and measurements, branch and remote revision, CI and deployment URLs when real, remaining risks, unverified items and precise next steps for external blockers. If production cannot be deployed, state the highest verified environment and what remains. Continue all authorized work first.

## 17 / Reference checks and start instruction

Recheck the current primary sources before implementing provider-specific details. Record relevant versions and decisions in the repository. These references guide implementation and do not confer deployment access.

- [Playwright container and sandbox guidance](https://playwright.dev/docs/docker)
- [Playwright network controls](https://playwright.dev/docs/network) and [clock](https://playwright.dev/docs/clock)
- [PostgreSQL row security](https://www.postgresql.org/docs/current/ddl-rowsecurity.html) and [locking clauses](https://www.postgresql.org/docs/current/sql-select.html)
- [GitHub webhook verification](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries)
- [GitHub Actions secure use](https://docs.github.com/en/actions/reference/security/secure-use) and [AWS federation](https://docs.github.com/en/actions/how-tos/secure-your-work/security-harden-deployments/oidc-in-aws)
- [OWASP ASVS](https://owasp.org/www-project-application-security-verification-standard/) and [SSRF prevention guidance](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html)
- [AWS Well-Architected Framework](https://docs.aws.amazon.com/wellarchitected/latest/framework/welcome.html)
- [WCAG 2.2](https://www.w3.org/TR/WCAG22/)
- [MUI issue 48093](https://github.com/mui/material-ui/issues/48093)

**Begin now.** Inspect the repository, establish the baseline and build M01 immediately after M00. Keep working through M12 under the gates above. Your first substantive demonstration must be the stale-response defect discovered through browser interaction. Your final proof must show exactly which system was built, tested, pushed and deployed.

