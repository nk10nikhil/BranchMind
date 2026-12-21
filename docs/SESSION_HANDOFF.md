# Resume • 2026-12-21

Read AGENTS.md, BranchMind-Codex-Master-Prompt.md, BUILD_STATUS.md and TEST_REPORT.md. Inspect the working tree, redacted remotes, current issues and latest CI. The contract SHA-256 is 576c359cada1534415529a5af88bfe0db46489e9d30e076b58257a5349f33c1e.

The authorized branch is [feat/branchmind-engine](https://github.com/nk10nikhil/BranchMind/tree/feat/branchmind-engine). The last combined clean release rehearsal and [four-job CI](https://github.com/nk10nikhil/BranchMind/actions/runs/50868424328) recorded here passed at 065b03b. That push included project metadata and budget controls, finite selection coverage, atomic fixture admission, a mock Check and packaging. The next source revision 2d75db3 passed migration, restore, policy and cancellation tests and both native recovery drills. Check the latest SHA and Verify run before resuming. No deployments, public URL or live provider tests.

## Reproduce

- Use an unprivileged Linux account and the pinned toolchain in the [release guide](operations/release-check.md). The development machine has local tools in .tools. They are outside Git.
- Run `make bootstrap demo` for the first proof. Preserve the printed HTML and use the run UUID with `./branchmind export RUN --finding 1 --format playwright`.
- Use `make test-control restore upgrade` for disposable PostgreSQL and `make recovery` for interruption. Use `make github-journey` for the synthetic webhook, worker and Check drill. Migration 017 is the latest. Never modify an applied migration.
- Use `make web-install web-check web-build journey` with ports 3000 and 8080 free. To inspect the UI interactively, use `make control` and `make web` in separate terminals. Run `make release-check` from a clean commit. Use `make audit` separately.
- See [scope and limitations](KNOWN_ISSUES.md). The team dashboard has 32 API operations. The worker writes only JSON. Existing CLI bundles remain independent. Local managed file removal is off by default.

## Next executable task

Verify the image inventory against a clean checkout and inspect the packaging CI job. Next, implement expiring, role-scoped synthetic invitations and membership removal with last-owner protection, session revocation and tenant-scoped audit. Extend the member directory journey. See the [roadmap](ROADMAP.md) for other local work.

Feature branch pushes to the existing origin are authorized. No live GitHub App installation, sandbox repository, AWS account, deployment role, budget, domain, registry publishing or rollout is approved. Keep the GitHub transport synthetic, Terraform backend disabled and hosted execution sealed. Do not open a live integration PR. No license decision has been made.
