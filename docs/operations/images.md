# Local image verification

Use this workflow for the trusted synthetic project only. The hosted worker, production database, external listeners, provider credentials and publishing are disabled. The [Dockerfile](../../infra/images/Dockerfile) and [build context allowlist](../../.dockerignore) are shared across six targets.

| Target | Purpose | Packaging probe |
|---|---|---|
| web | Next.js build with a generated, offline replay template | Load the root page and template, inspect frame protection |
| api | Go HTTP service with local revision reader | Check readiness, deny an unsigned request, sign in as synthetic Alice, retrieve revisions, revoke the session |
| migrate | Go migration job with SQL files | Verify all migrations are unchanged on a second application |
| coordinator | Local scheduler with its bundled synthetic subprocess | Check for a separate scheduler connection from PostgreSQL |
| cli | Node CLI and Playwright browser installation | Check CLI help and optionally discover the demo |
| worker | Fixture protocol reader | Read pinned revisions, reject an unknown target and optionally verify the Chromium renderer sandbox |

## Without Docker

Run `scripts/images-check.sh` on Linux with the pinned Node and Go tools, npm, Bash, jq and access to the package caches or public registries. It checks base image pins, build instructions and the local startup guard. It copies the allowed application inputs into a new private temporary directory, verifies Go modules, compiles the services, installs locked dependencies without lifecycle scripts, checks the worker and CLI and builds the web app. Removal is confined to its own temporary directory. This is a source and configuration check. Only a Docker run can demonstrate the actual image layout, mount permissions and process startup.

## With Docker

Use a clean checkout on a disposable Linux amd64 host under a non-root account. It must have Docker Engine with BuildKit and the Compose plugin, a local Docker socket, Buildx with metadata output, tar, openssl, git, jq, Node and npm from the [rehearsal guide](provenance.md), the Go toolchain in [go.mod](../../services/control/go.mod) and the PostgreSQL 18 client on PATH. The runner requires no cloud access, registry login, project credentials or secrets. Build inputs come from public registries. Keep Docker permissions off shared development and production systems.

```sh
export PATH="/usr/lib/postgresql/18/bin:$PATH"
scripts/images.sh
```

The script builds the committed Git archive on Linux amd64. For each role it records the local image ID, checks its revision label, user and entry point and compares the ID to the config or descriptor digest from [BuildKit metadata](https://docs.docker.com/reference/cli/docker/buildx/build/#metadata-file). The [offline rehearsal](provenance.md#image-evidence) signs the six records with an ephemeral key. Verification repeats inspection and compares the exact role mapping before any smoke test. The containers start by verified image ID with pulling disabled.

A nonzero status fails verification. The script prints the source revision, signer fingerprint, local image IDs and build config digests. These IDs are unsuitable as registry manifest digests for promotion. The script removes its uniquely named images and containers. Compose removes the temporary database and private credential files. BuildKit cache and downloaded base images may remain on that daemon. Dispose of the runner after the test.

Each image defaults to UID and GID 65532 and requires explicit `BM_ENV=local`. The smoke test confirms rejection of production mode. Application containers use read-only roots, private loopback, bounded tmpfs, no host ports, process and resource limits, no added privileges and no Linux capabilities. Only the trusted Go containers run with the non-root developer UID and GID to access their own temporary Unix socket and single role file. The [PostgreSQL wrapper](../../infra/local/with-postgres.sh) provides a new SCRAM-authenticated cluster without TCP. Never supply real credentials. The web, CLI and standalone worker receive no database mounts or database variables.

The local coordinator still uses the bundled Node subprocess and shares a filesystem with it. Its packaging test exercises an empty queue. Do not submit customer jobs here. Hosted execution requires the separate broker and verified ephemeral compute boundary in [the isolation design](../isolation/README.md). Web and API probes run inside their own network namespaces. Use the native commands in the [README](../../README.md) to drive the complete local UI and a real comparison.

## Browser checks

`scripts/images.sh --browser` adds the renderer sandbox probe and a three-confirmation CLI demo under the default container restrictions. Use only on a host that supports Chromium user namespaces under its existing security policy. The default run explicitly reports the browser launch as **NOT RUN**. If the sandbox is unavailable, record the failure and use `make smoke` and `make verify` on a supported native host. Keep Chromium sandboxing, seccomp, dropped capabilities and no-new-privileges intact. The [Playwright image guidance](https://playwright.dev/docs/docker) describes browser image compatibility and sandbox requirements.

## Upgrade and rollback

1. Review each upstream release, dependency changes and vulnerabilities. Match the [Node](https://hub.docker.com/_/node) and [Go](https://hub.docker.com/_/golang) versions to their local pins. Match the [Playwright image](https://mcr.microsoft.com/en-us/product/playwright/about) to the npm lock. Verify the Linux amd64 platform entry and update each immutable registry digest. Check the separate [PostgreSQL pin](../../infra/local/compose.yaml) alongside migration changes.
2. Run both verification paths from a clean checkout. Review image contents, browser versions, isolation, startup and the full synthetic comparison before accepting an upgrade. Follow [Docker's build guidance](https://docs.docker.com/build/building/best-practices/) for digest pinning and minimal build inputs.
3. On failure keep the candidate unpublished. Retain sanitized build logs and the source revision, revert the source change through review and rerun the checks. Never downgrade a database automatically. For local recovery start a new disposable cluster. Registry publication, protected release signing, hosted task startup and production rollback remain separate release gates.
