#!/usr/bin/env bash
# Check the Docker build inputs and local guards without contacting a daemon.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
export PATH="$PWD/.tools/node/bin:$PWD/.tools/go/bin:$PATH"
for tool in go node npm jq; do
  command -v "$tool" >/dev/null || { echo "Missing $tool" >&2; exit 1; }
done
test "$(node -v)" = "v$(cat .node-version)"
test "$(go env GOVERSION)" = "go$(awk '/^go / {print $2}' services/control/go.mod)"
test "$(jq -r '.dependencies.playwright' package.json)" = "$(jq -r '.packages["node_modules/playwright"].version' package-lock.json)"
file=infra/images/Dockerfile
for pin in "node:$(cat .node-version)-bookworm-slim" "golang:$(awk '/^go / {print $2}' services/control/go.mod)-bookworm" \
  "mcr.microsoft.com/playwright:v$(jq -r '.dependencies.playwright' package.json)-noble"; do
  grep -F "FROM $pin@sha256:" "$file" | grep -Eq '@sha256:[0-9a-f]{64} AS [a-z-]+$'
done
awk '/^FROM/ { if (!($2 in stages) && $2 !~ /@sha256:[a-f0-9]{64}$/) exit 1; stages[$4]=1 }' "$file"
test "$(grep -c '^USER 65532:65532$' "$file")" = 6
test "$(awk '!/^(#|$)/ {print;exit}' .dockerignore)" = '**'
if grep -Eq '(^ADD |^COPY \. |--no-sandbox|--privileged|--network=host)' "$file"; then
  echo 'Unsafe image instruction' >&2
  exit 1
fi
sh -n infra/images/local
bash -n scripts/images.sh
bash -n infra/images/control-smoke.sh
# Reject missing, mutable or malformed references before contacting Docker.
digest="sha256:$(printf '%064d' 1)"
for tag in latest 'sha256:bad' 'image:v1'; do
  status=0
  infra/images/control-smoke.sh bm-local-00000000000000000000 "$digest" "$tag" "$digest" 2>/dev/null || status=$?
  test "$status" -eq 2
done
# An attested manifest list has no top-level configuration hash.
hex="${digest#sha256:}"
for entry in "blobs/sha256/$hex" "$hex.json"; do
  test "$(jq -nr --arg path "$entry" '[{Config:$path}]' | jq -er -f scripts/image-config.jq)" = "$digest"
done
for bad in '[]' '[{}]' '[{},{}]' '[{"Config":"../config.json"}]' '[{"Config":"blobs/sha256/bad"}]'; do
  if jq -er -f scripts/image-config.jq <<<"$bad" 2>/dev/null; then exit 1; fi
done
reject() {
  local status=0
  env -i PATH="$PATH" "$@" >/dev/null 2>&1 || status=$?
  test "$status" -eq 78 || { echo 'Expected local runtime guard to refuse configuration' >&2; exit 1; }
}
for role in web api migrate coordinator worker cli; do
  grep -Fxq "ENTRYPOINT [\"/usr/local/bin/branchmind-local\", \"$role\"]" "$file"
  reject BM_ENV=production infra/images/local "$role"
  reject BM_ENV=staging infra/images/local "$role"
  reject infra/images/local "$role"
  reject BM_ENV=local NODE_OPTIONS='--version' infra/images/local "$role"
  reject BM_ENV=local PGHOST=fixture.invalid infra/images/local "$role"
done

tmp="$(mktemp -d /tmp/branchmind-packages.XXXXXXXX)"
trap 'rm -r -- "$tmp"' EXIT
# Rebuild the application subset in isolation. Copy matching sources only.
while read -r pattern; do
  [[ "$pattern" == '!'* ]] || continue
  while read -r path; do
    [[ "$path" != *_test.go ]] || continue
    test -f "$path" && test ! -L "$path" || { echo 'Invalid source input' >&2; exit 1; }
    cp --parents -- "$path" "$tmp/"
  done < <(compgen -G "${pattern:1}")
done < .dockerignore
cd "$tmp"
(
  cd services/control
  go mod verify
  CGO_ENABLED=0 GOTOOLCHAIN=local go build -buildvcs=false -mod=readonly -trimpath -o "$tmp/out/" ./cmd/...
)
npm ci --ignore-scripts --omit=dev --no-audit --no-fund
node apps/cli/worker.ts --revisions | jq -e '(.baseSha|length)==40 and (.headSha|length)==40 and .baseSha!=.headSha' >/dev/null
node apps/cli/main.ts --help | grep -q 'synthetic local'
node scripts/web-assets.ts
jq -e '(.template|length)>0 and .files["regression.spec.ts"]!=null' apps/web/public/replay.json >/dev/null
export NEXT_TELEMETRY_DISABLED=1
npm --prefix apps/web ci --ignore-scripts --no-audit --no-fund
npm --prefix apps/web run build
echo "Local image input and application checks passed. Run scripts/images.sh on a Docker host for actual builds."
