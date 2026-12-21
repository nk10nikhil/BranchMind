# Offline provenance rehearsal

Run from the repository root on Linux with Git, Node 26.15.1, npm 11.21.3 and Go 1.27.5 on PATH. Use a real checkout containing the complete reviewed commit and a clean, trusted toolchain. A plain source tarball lacks the required Git objects. The tests require no cloud account, credentials, registry login, package install or network.

```sh
export PATH="$PWD/.tools/node/bin:$PWD/.tools/go/bin:$PATH"
node --test tests/security/provenance.test.ts
```

The test builds two evidence bundles in a temporary directory, proves their statements identical and verifies one with an independently supplied signer fingerprint. It rejects a branch name, wrong revision, untrusted key, overwritten destination, altered signatures, statements, archives, dependency inventories and a symlink. The test removes its private bundles on completion.

## Inspect one build

Use jq for this example. Confirm the full commit ID against the review record before running the build. The commands use HEAD for a local rehearsal. In CI take the expected full SHA from the trusted job record and check it against the checkout. Never take the expected revision or fingerprint from a downloaded bundle.

```sh
set -euo pipefail
revision="$(git rev-parse --verify HEAD)"
work="$(mktemp -d)"
node scripts/provenance.ts build "$revision" "$work/evidence" > "$work/builder.json"
pin="$(jq -er .signer "$work/builder.json")"
node scripts/provenance.ts verify "$revision" "$work/evidence" "$pin" > "$work/verified.json"
cmp "$work/builder.json" "$work/verified.json"
jq .statement "$work/verified.json"
printf 'Private rehearsal files in %s\n' "$work"
```

Keep the trusted builder output separate from the bundle. Treat source archives as private. Use a new output directory for each run and remove only your own temporary directory after inspection. A failed build can leave a partial bundle. Discard it and investigate the error before retrying.

## What the checks establish

- The builder reads allowlisted Git objects at the specified commit. Local edits, untracked files and installed dependency trees stay outside the bundle. It archives source for the engine, web, control service and infrastructure without running application code.
- Two npm CycloneDX inventories describe the full locked dependency trees, including development packages. The builder omits the random serial number and timestamp to support byte comparison. The control inventory lists direct and indirect go.mod requirements with the corresponding go.sum checksums. It rejects replacements and exclusions. The inventories describe declared inputs. Image layer contents, system libraries, compiled binary dependencies and vulnerability status require separate checks.
- The signed statement binds the revision, SHA-256 digests of eleven build inputs, four source archives and three inventories. An ephemeral Ed25519 private key exists only in the builder process. The builder returns the SHA-256 fingerprint of the public key encoded as DER SubjectPublicKeyInfo. The verifier checks this pin, verifies the detached signature and regenerates the expected bytes from the reviewed commit. It reads only fixed, bounded regular files and never extracts or executes a supplied archive.
- Any mismatch returns a nonzero exit code. Verification requires matching Git archive and npm output, so keep the tool versions consistent. Investigate differences in the toolchain, source revision and dependency lockfiles before accepting changes.

The statement is marked `local-rehearsal`. It demonstrates integrity under a caller-supplied trust pin. It cannot authenticate a production publisher or authorize deployment. Release builds still need protected builder identity, platform-specific image SBOMs and scans, signed provenance for immutable registry digests, retained attestations and independent verification against approved issuer and deployment policy.

## Image evidence

[Local packaging](images.md) extends the source statement to version 2. It uses a temporary Git archive for the build context and a separate build record for each of api, cli, coordinator, migrate, web and worker. The signed `dockerImages` map contains the local Docker ID and image configuration digest for each role. When an attested image index omits the top-level configuration digest, the verifier streams the matched image by ID from the local daemon, reads only manifest.json and requires a single digest-named configuration. These checks require a trusted local Docker daemon.

The builder accepts `build-images REVISION DIRECTORY` followed by six arguments shaped like `ROLE=sha256:LOCAL_ID@sha256:CONFIG_DIGEST`. Each hash is 64 lowercase hexadecimal digits. The verifier accepts `verify-images REVISION DIRECTORY SIGNER` with six freshly inspected arguments. The tools sort by role and reject unknown roles, duplicate entries, repeated IDs or config digests, mutable tags and partial sets. The verifier also rejects a source-only statement when image evidence is requested and vice versa.

The packaging job takes the signer pin directly from the builder process and rechecks the build records against the local images before running them. A malicious builder could invent those records. The ephemeral key is independent of any release identity. This rehearsal removes the bundle with its disposable build directory. Remote publication, release identity, registry digest verification and deployment remain separate gates.
