# Resume • 2026-12-22

Read AGENTS.md, BranchMind-Codex-Master-Prompt.md, BUILD_STATUS.md and TEST_REPORT.md. Inspect the working tree, redacted remotes, current issues and latest CI. The contract SHA-256 is 576c359cada1534415529a5af88bfe0db46489e9d30e076b58257a5349f33c1e.

The authorized branch is [feat/branchmind-engine](https://github.com/nk10nikhil/BranchMind/tree/feat/branchmind-engine). The clean release rehearsal and [b9ffc1a CI](https://github.com/nk10nikhil/BranchMind/actions/runs/50948203248) passed all four jobs including ephemeral local image signing. This push also includes team access, organization switching and queue metrics. [8f29814 CI](https://github.com/nk10nikhil/BranchMind/actions/runs/50951210060) passed the durable broker. [8a057f8 CI](https://github.com/nk10nikhil/BranchMind/actions/runs/50952629156) passed live graphs, retention and local API limits. The clean local release rehearsal passed at 4a2c591. Latest pushed source [3affb02 CI](https://github.com/nk10nikhil/BranchMind/actions/runs/50953463390) passed all four jobs. Run `make capacity profile soak` to repeat the [measurements](PERFORMANCE.md). No deployments, public URL or live provider tests.

## Reproduce

- Use an unprivileged Linux account and the pinned toolchain in the [release guide](operations/release-check.md). The development machine has local tools in .tools. They are outside Git.
- Run `make bootstrap demo` for the first proof. Preserve the printed HTML and use the run UUID with `./branchmind export RUN --finding 1 --format playwright`.
- Use `make test-control restore upgrade` for disposable PostgreSQL and `make recovery` for interruption. Use `make github-journey` for the synthetic webhook, worker and Check drill. Migration 023 is the latest. Never modify an applied migration.
- Use `make web-install web-check web-build journey` with ports 3000 and 8080 free. To inspect the UI interactively, use `make control` and `make web` in separate terminals. Run `make release-check` from a clean commit. Use `make audit` separately.
- See [scope and limitations](KNOWN_ISSUES.md). The team dashboard has 41 API operations. The worker writes only JSON. Existing CLI bundles remain independent. Local managed file removal is off by default.

## Next executable task

Finish the synthetic identity callback and owner-only project offboarding preview, including authorization, OpenAPI and dashboard validation. See the [roadmap](ROADMAP.md) for other local work.

Feature branch pushes to the existing origin are authorized. No live GitHub App installation, sandbox repository, AWS account, deployment role, budget, domain, registry publishing or rollout is approved. Keep the GitHub transport synthetic, Terraform backend disabled and hosted execution sealed. Do not open a live integration PR. No license decision has been made.
