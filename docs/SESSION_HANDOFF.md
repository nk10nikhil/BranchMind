# Resume • 2026-12-21

Read AGENTS.md, BranchMind-Codex-Master-Prompt.md, BUILD_STATUS.md and TEST_REPORT.md. Inspect the working tree, redacted remotes, current issues and latest CI. The contract SHA-256 is 576c359cada1534415529a5af88bfe0db46489e9d30e076b58257a5349f33c1e.

The authorized branch is [feat/branchmind-engine](https://github.com/nk10nikhil/BranchMind/tree/feat/branchmind-engine). The last combined clean release rehearsal and [four-job CI](https://github.com/nk10nikhil/BranchMind/actions/runs/50816035858) recorded here passed at 22513b0. The next source revision 3cdf372 passed three independent worker interruption drills and adds that drill to the rehearsal. Check the latest SHA and Verify run before resuming. No deployments, public URL or live provider tests.

## Reproduce

- Use an unprivileged Linux account and the pinned toolchain in the [release guide](operations/release-check.md). The development machine has local tools in .tools. They are outside Git.
- Run `make bootstrap demo` for the first proof. Preserve the printed HTML and use the run UUID with `./branchmind export RUN --finding 1 --format playwright`.
- Use `make test-control restore upgrade` for disposable PostgreSQL and `make recovery` for interruption. Migration 013 is the latest. Never modify an applied migration.
- Use `make web-install web-check web-build journey` with ports 3000 and 8080 free. To inspect the UI interactively, use `make control` and `make web` in separate terminals. Run `make release-check` from a clean commit. Use `make audit` separately.
- See [scope and limitations](KNOWN_ISSUES.md). The team dashboard has 29 API operations. The worker writes only JSON. Existing CLI bundles remain independent. Local managed file removal is off by default.

## Next executable task

Implement conditional PATCH /v1/projects/{id} for name and slug with tenant-scoped authorization, optimistic version checks, atomic audit and rollback. Add API and generated client coverage plus conflicting editor and stale access journeys. Follow the [roadmap](ROADMAP.md) for versioned policies, synthetic GitHub admission and outstanding release gates.

Feature branch pushes to the existing origin are authorized. No live GitHub App installation, sandbox repository, AWS account, deployment role, budget, domain, registry publishing or rollout is approved. Keep the GitHub transport synthetic, Terraform backend disabled and hosted execution sealed. Do not open a live integration PR. No license decision has been made.
