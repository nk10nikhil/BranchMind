# BranchMind

**Find the interaction and timing that changed a submitted value.** BranchMind controls browser response order, compares observable application states, confirms a difference three times and exports a Playwright test.

![Synthetic address comparison at the first divergence](docs/verification/1280-light.png)

## Local quickstart

Use Node 26.15.1 with npm 11.21.3, GNU Make and a non-root account with a working Chromium sandbox. Tested on Ubuntu x64. No API keys or paid services required.

```sh
make bootstrap
make doctor
make demo
```

The demo uses two ephemeral loopback servers. Open the printed HTML path directly or use the run ID with `./branchmind report RUN` and visit the loopback URL it prints. The report is self-contained. Keep the JSON and exported bundle private. Evidence lives under `.branchmind/RUN/`.

### 90-second walkthrough

1. Run the demo. The explorer discovers two overlapping searches. It releases the newer response first and waits for each application commit.
2. At step four compare Delhi on the left with Dehradun on the right. Press Right twice to select and submit. Both requests returned 200. The IDs differ.
3. Click **First divergence** to go back. Use **Sequence** to inspect each confirmation, the original and the minimized trace. A failed final recheck is available on inconsistent runs. Export the ZIP for confirmed findings. Use Ctrl+K or Command+K to find commands.
4. Run `make test-e2e` to verify the test in a temporary directory. Only a selection assertion failure on broken and passing tests on base and fixed satisfy the check. A raw run of the exported suite intentionally exits nonzero.

### CLI

```sh
./branchmind init
make dev
# In another terminal
./branchmind explore --config branchmind.json --seed 42
./branchmind replay RUN --finding 1
./branchmind export RUN --finding 1 --format playwright
./branchmind controls
make benchmark
```

Replace RUN with the printed UUID. The current local policy accepts only the bundled synthetic builds, served on separate loopback ports. See [JSON Schema](config.schema.json) and [example](branchmind.example.json). No arbitrary URLs, production data or repository scripts. Missing browsers require `make bootstrap`. For sandbox errors check OS support for Chromium namespaces. Never add a sandbox bypass. Export to a fresh directory. On port conflicts stop the other fixture process or use `make demo`.

Exit codes for comparisons are 0 for complete passing scope, 1 for a confirmed violation, 2 for input errors, 3 for execution errors, 4 for incomplete evidence and 5 for cancellation. The demo and test harness return 0 when the expected regression is verified. JSON goes to stdout and diagnostics go to stderr.

## Engineering

[Architecture](docs/ARCHITECTURE.md) · [Verification](docs/TEST_REPORT.md) · [Measurements](docs/PERFORMANCE.md) · [Tracker](docs/BUILD_STATUS.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

Run `make verify` for the local engine suite. Proof includes [mobile](docs/verification/360-dark.png), [tablet](docs/verification/768-light.png) and [wide desktop](docs/verification/1600-dark.png) views. See [seven synthetic fixture families](docs/benchmarks/arena.md) and run `make load-test` for a bounded Linux replay test. The [finite address benchmark](docs/benchmarks/arena.md#address-selection) covers 16 submission paths per clean build. General editing at 12 states remains inconclusive. Hosted execution is disabled. No production release or open-source license has been issued.

See the [local control plane guide](docs/control/README.md) for the synthetic Go API, PostgreSQL roles, coordinator, events and job recovery tests. Run `make test-control` separately with Go 1.27.5 and PostgreSQL 18 on PATH.

## Try the dashboard

![Synthetic comparison history and phase events](docs/verification/workspace.png)

Install both sets of locked dependencies with `make bootstrap web-install`. Run `make web-check web-build`, then keep `make control` and `make web` running in separate terminals. Open [the loopback workspace](http://127.0.0.1:3000). The synthetic account selector is for a trusted local machine only.

Choose Alice to open Atlas, review the project limit, start a comparison, then download the replay. Owners and admins can [set the time limit](docs/verification/policy-360-light.png) for new comparisons. Sign out and try Bob to see an independent organization. Vera can read Atlas summaries but cannot execute runs or retrieve evidence. Run `make test-web` against these services for the Atlas workflow. Use `make journey` with these ports free to exercise Atlas, Boreal and invitation workflows on separate fresh clusters. The database is disposable. Local report files persist after shutdown.

## Compare the fix

In **New comparison**, [choose the local environment](docs/verification/environment-360-light.png). The bundled broken candidate demonstrates the stale response. Select **base vs. fixed** and **Finite selection** for a [clean control report](docs/verification/fixed-report-1280-light.png). This checks distinct edits and both submission methods after all responses settle. **General editing** also explores other interactions and may exhaust its budget. A run receipt records the exact inputs, limits and configuration digest.

## Inspect a live run

Expand **Show execution graph** to inspect the latest [paired states](docs/verification/graph-1280-light.png). Move between states with the arrow keys or use the [mobile search table](docs/verification/graph-360-light.png). The [progress API](docs/control/progress.md) reports observed counts, active leases and time remaining. Viewer accounts have summary access only.

## Work with a team

Recently signed-in owners can [remove an unused local project](docs/control/retention.md#remove-an-empty-synthetic-project) with explicit confirmation and a 30-second grace period. Sample projects and projects with history stay protected.

Owners can [pause file cleanup](docs/verification/hold-1280.png) on individual managed reports. Download access still expires after seven days.

Owners can preview offboarding for [one project](docs/verification/impact-1280.png) or [the whole organization](docs/verification/organization-1280.png) within five minutes of signing in. This checks jobs, reserved units, policy versions, local repository bindings and report counts without changing the project. See [retention](docs/control/retention.md) for scope and limitations.

Use **Team access** as Alice to inspect [roles and revocation](docs/control/members.md). [Invite an existing local account](docs/verification/invite-360-light.png) or remove a member. Changes require recent sign-in and explicit confirmation. The role editor works on [mobile](docs/verification/team-360-dark.png) and [desktop](docs/verification/team-1280-dark.png). Search project history by run, revision, verdict or seed and refine the search by author, UTC date or rule. The [mobile review](docs/verification/history-360-dark.png) shows accepted findings separately from the original verdict. Downloads check [evidence integrity](docs/control/manifest.md) before producing a replay.

## Verify and operate

| Command | Scope |
| --- | --- |
| `make journey` | Fresh two-tenant and invitation browser tests and API smoke after the web build. Leave ports 3000 and 8080 free. |
| `make test-control restore upgrade` | PostgreSQL race, authorization, backup and migration tests |
| `make audit` | npm dependency advisories, Go module verification and govulncheck |
| `make test-infra` | Terraform validation and mocked plans without deployment |
| `make release-check` | [Clean-checkout rehearsal](docs/operations/release-check.md) with three proofs and three dashboard journeys |

During a local [load test](docs/PERFORMANCE.md) 78 scripted comparisons succeeded at one, five and twenty concurrent pairs. At twenty pairs, 60 observations had a p95 of 1,032 ms. This measures a short Chromium replay burst. Hosted capacity remains unknown.

For maintenance, see [metrics](docs/operations/telemetry.md), [retention](docs/control/retention.md), [deployment gates](docs/DEPLOYMENT.md), [incident runbooks](docs/operations/runbooks.md) and [AWS cost assumptions](docs/operations/aws.md). No live GitHub App, public endpoint or cloud account is required or configured.
