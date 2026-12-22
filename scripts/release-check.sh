#!/usr/bin/env bash
# A local rehearsal of a committed revision. No provider credentials required.
set -euo pipefail
umask 077
cd -P "$(dirname "$0")/.."
root="$PWD"
stage=preflight
scratch=
finish() {
  local status=$?
  cd / || status=1
  if [[ -n "$scratch" ]]; then
    # Git objects are read-only. Prevent interactive prompts on a terminal.
    rm -r -- "$scratch" </dev/null || status=1
  fi
  if (( status )); then
    echo "Local release checks stopped during $stage (exit $status)." >&2
  else
    echo "Local release checks passed for $revision."
  fi
  echo 'Pending separately: Docker runtime, hosted isolation, live GitHub App and identity, staging, recovery in AWS and production approval.'
  exit "$status"
}
trap finish EXIT
trap 'exit 130' INT TERM

if [[ $# != 0 || "$EUID" == 0 || "${BM_ENV:-local}" != local || ! -f /proc/meminfo ]]; then
  echo 'Use make release-check as an unprivileged local Linux user.' >&2
  exit 2
fi
# Never discover a missing tool in the caller's installed npm dependencies.
local_modules="$root/node_modules/.bin:"
export PATH="${PATH//"$local_modules"/}"
for tool in git node npm make go gofmt gcc jq curl timeout terraform initdb pg_ctl pg_dump pg_restore psql pgrep ps; do
  command -v "$tool" >/dev/null || { echo "Missing $tool. See docs/operations/release-check.md." >&2; exit 2; }
done
require_clean() {
  local state
  state="$(git status --porcelain=v1 --untracked-files=all)"
  if [[ -n "$state" || "$(git rev-parse HEAD)" != "$revision" ]]; then
    echo 'A clean Git checkout of the same revision is required.' >&2
    exit 2
  fi
}
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
[[ "$(git rev-parse --show-toplevel)" == "$root" ]]
revision="$(git rev-parse --verify HEAD)"
require_clean
echo "Checking local revision $revision"
scratch="$(mktemp -d /tmp/bm-release.XXXXXXXX)"
stage=checkout
git -c core.hooksPath=/dev/null clone --quiet --local --no-hardlinks --no-checkout -- "$root" "$scratch/source"
cd "$scratch/source"
git -c core.hooksPath=/dev/null checkout --quiet --detach "$revision"
require_clean

# Keep the installed toolchain and shared dependency caches. Do not forward
# arbitrary Terraform flags, application secrets or database environment.
provider_cache="$root/.tools/terraform/cache"
if [[ ! -d "$provider_cache" ]]; then
  provider_cache="$scratch/providers"
  mkdir "$provider_cache"
fi
touch "$scratch/terraform.rc"
run() {
  stage="$1"
  shift
  printf '\n== %s ==\n' "$stage"
  env -i PATH="$PATH" HOME="$HOME" LD_LIBRARY_PATH="${LD_LIBRARY_PATH:-}" LANG=C.UTF-8 \
    BM_ENV=local NEXT_TELEMETRY_DISABLED=1 CHECKPOINT_DISABLE=1 AWS_EC2_METADATA_DISABLED=true \
    TF_PLUGIN_CACHE_DIR="$provider_cache" TF_CLI_CONFIG_FILE="$scratch/terraform.rc" \
    npm_config_audit=false npm_config_fund=false npm_config_userconfig=/dev/null "$@"
}

run 'source checks' scripts/check-index.sh
run bootstrap make -j1 bootstrap
# test-e2e in verify includes the first fresh proof.
run 'verify including proof 1/3' make -j1 verify
for n in 2 3; do
  run "proof $n/3" node tests/e2e/proof.ts
done
for target in test-infra web-install web-check web-build test-control restore upgrade capacity test-provenance; do
  run "$target" make -j1 "$target"
done
run 'image inputs and native builds' scripts/images-check.sh
for n in 1 2 3; do
  run "journey $n/3" make -j1 journey
done
run github-journey make -j1 github-journey
run recovery make -j1 recovery
run load-test make -j1 load-test
run clean make -j1 clean
stage='checkout integrity'
require_clean
cd "$root"
require_clean
