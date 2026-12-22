# Local release rehearsal

Use `make release-check` from a trusted, clean checkout of the proposed commit.
Run as an unprivileged Linux user with no cloud, GitHub or production credentials.
This command runs the committed application and tests. Use a dedicated development
machine or ephemeral runner. A local clone provides a fresh working directory and
does not sandbox executable repository content.

## Prerequisites

- Bash, Git, GNU Make and coreutils, curl, jq, GCC, Node from `.node-version`,
  npm, Go from `services/control/go.mod`, PostgreSQL 18 server and client
  binaries including `initdb` and `pg_ctl`, and Terraform 1.17.3.
  The Makefile includes tool directories under `.tools` on PATH.
- Chromium system libraries and a working Chromium sandbox. Leave loopback
  TCP ports 3000 and 8080 free. Allow private sockets and executable files
  under `/tmp`. No running PostgreSQL server is needed.
- At least eight available CPUs and about 6 GiB of available memory for
  the largest load tier. Provide headroom for the compiler, browser and
  temporary builds. Insufficient capacity fails the rehearsal.
- Access to public npm, Go, Playwright and Terraform dependencies. The
  checks share the current user's home and standard dependency caches.
  The runner uses `.tools/terraform/cache` when present and otherwise creates
  a temporary provider cache. It uses an empty Terraform CLI configuration
  and excludes the user's npm configuration and application environment.

Keep logs outside the repository. To retain both stdout and stderr in Bash, run

```bash
set -o pipefail
log="$(mktemp /tmp/bm-release-log.XXXXXXXX)"
echo "$log"
make release-check 2>&1 | tee "$log"
```

## Local checks

The runner records HEAD, rejects staged, modified or untracked files, then clones
the local Git repository without hard links into a private temporary directory.
The clone checks out the detached revision. Ignored local secrets, dependency
trees and reports stay in the source checkout.

1. Scan the committed index and run `make bootstrap` with frozen dependencies.
2. Run `make verify`, including the autonomous browser proof. Repeat
   `node tests/e2e/proof.ts` twice more. Each proof opens a fresh sandboxed
   browser and exercises the generated regression test across all three variants.
3. Validate mocked Terraform plans with backends disabled. Install and type
   check the web application, verify the OpenAPI client and build the UI.
4. Run `make test-control restore upgrade` serially with disposable PostgreSQL
   clusters. Verify local source provenance and run the native image input checks.
5. Run `make journey` three times. Each repetition exercises the two-tenant workflow, API smoke path and account invitation journey. Atlas, Boreal and invitation suites use independent fresh databases and services. The invitation suite also verifies switching organizations in a single session.
6. Run `make github-journey` with a real local worker and a mock provider.
7. Run the worker interruption drill, paired browser load tiers, clean the clone's TypeScript caches
   and check the revision and Git status in both directories again.

The first failure stops the run and identifies its stage. Review the log, fix
the cause and rerun against a clean revision. Normal exit and handled interrupts
remove the private checkout. Rerun after any artifact changes. A passing result
only covers the recorded local checks. Track Docker runtime tests, hosted worker
isolation, real identity and GitHub App validation, staging, AWS recovery and
production approval separately. This command never publishes, provisions or deploys.

## Cache cleanup

Run `make clean` with the build idle. The command validates and unlinks only
`apps/web/tsconfig.tsbuildinfo` and `apps/web/.next/cache/.tsbuildinfo`. It
requires ignored, singly linked, owner-controlled regular files matching
TypeScript build metadata. It refuses symlinked path components, tracked
files, malformed metadata and files over 32 MiB. Inspect unexpected paths
manually. Concurrent changes by the same user are outside this check.

The command keeps reports, screenshots, database data, environment files,
dependencies, toolchains, public assets and the rest of the Next.js build.
Recreate the caches with `make web-check web-build` after web installation.
Run `tests/security/clean.sh` for disposable cleanup regression tests.

## Worker interruption drill

The runner also calls `make recovery` before load testing. Use Linux with procps (ps and pgrep), procfs, PostgreSQL 18, the Go toolchain, jq and the installed sandboxed Chromium browser. The drill creates an isolated database with a single synthetic job. It verifies the coordinator's own child PID, executable, command, private working directory and browser child before stopping just that test worker. The harness stops and restarts the test coordinator, waits for database lease expiry and requires a successful second attempt, one charged ledger entry, one report, one finding and one completion notification. It checks for a lingering browser and scratch directory. It never shortens a lease.

This covers a killed local worker and restart of its supervising coordinator after the interruption. A simultaneous host crash, remote storage interruption or a compromised process requires separate isolation and recovery controls. On abnormal worker exit the coordinator repeats temporary directory cleanup over a bounded 1.25-second window to handle late Chromium profile writes. Later writes or the loss of the supervisor may leave orphan files.
