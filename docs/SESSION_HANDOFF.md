# Resume • 2026-12-22

Read AGENTS.md, BranchMind-Codex-Master-Prompt.md, BUILD_STATUS.md and TEST_REPORT.md. Inspect the working tree, redacted remotes, current issues and latest CI. The contract SHA-256 is 576c359cada1534415529a5af88bfe0db46489e9d30e076b58257a5349f33c1e.

The authorized branch is [feat/branchmind-engine](https://github.com/nk10nikhil/BranchMind/tree/feat/branchmind-engine). [596f137](https://github.com/nk10nikhil/BranchMind/actions/runs/51009981526) and [73a70c2](https://github.com/nk10nikhil/BranchMind/actions/runs/51011017997) passed all four CI jobs. The clean rehearsal and [636cf13 CI](https://github.com/nk10nikhil/BranchMind/actions/runs/51012629893) also passed. [9a2daf9 CI](https://github.com/nk10nikhil/BranchMind/actions/runs/51013794587) and the clean release rehearsal passed. 6918d5e and 96683ca added managed holds and the tested dashboard journey. [95f933a CI](https://github.com/nk10nikhil/BranchMind/actions/runs/51015452278) passed. The latest tested implementation through 9d55a75 adds stale inventory invalidation, replay prefix verification, overdue fixture Check handling and restricted local repository counts. [cb1dd58 CI](https://github.com/nk10nikhil/BranchMind/actions/runs/51032071515) passed four jobs. The 9d55a75 clean rehearsal reached the load test but the 20-pair tier lacked memory. 60347a4 and b4e4396 add the tested empty-project workflow. b888220 adds browser process memory measurement. The latest clean application rehearsal uses b4e4396 and the soak has a separate result. Check the remote head and the combined verification run on resume. See [TEST_REPORT.md](TEST_REPORT.md) for earlier clean runs. Run `make capacity profile soak` to repeat the [measurements](PERFORMANCE.md). No deployments, public URL or live provider tests.

## Reproduce

- Use an unprivileged Linux account and the pinned toolchain in the [release guide](operations/release-check.md). The development machine has local tools in .tools. They are outside Git.
- Run `make bootstrap demo` for the first proof. Preserve the printed HTML and use the run UUID with `./branchmind export RUN --finding 1 --format playwright`.
- Use `make test-control restore upgrade` for disposable PostgreSQL and `make recovery` for interruption. Use `make github-journey` for the synthetic webhook, worker and Check drill. Migration 027 is the latest. Never modify an applied migration.
- Use `make web-install web-check web-build journey` with ports 3000 and 8080 free. To inspect the UI interactively, use `make control` and `make web` in separate terminals. Run `make release-check` from a clean commit. Use `make audit` separately.
- See [scope and limitations](KNOWN_ISSUES.md). The team dashboard has 47 API operations. The worker writes only JSON. Existing CLI bundles remain independent. Local managed file removal is off by default.

## Next executable task

Check available memory and rerun the complete clean rehearsal with enough headroom for all three load tiers. Implement a reversible owner-authorized pause on new manual, retry, replay and integration admission to a populated project. Keep in-flight settlement and existing evidence intact. Verify rollback and cross-tenant denial before offering broader removal. See the [roadmap](ROADMAP.md) for other local work.

Feature branch pushes to the existing origin are authorized. No live GitHub App installation, sandbox repository, AWS account, deployment role, budget, domain, registry publishing or rollout is approved. Keep the GitHub transport synthetic, Terraform backend disabled and hosted execution sealed. Do not open a live integration PR. No license decision has been made.
