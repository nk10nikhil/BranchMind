#!/usr/bin/env bash
# A single-use local database and scratch directory. No GitHub network calls.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
if [[ $# == 0 ]]; then
  exec scripts/control-cluster.sh scripts/github-journey.sh --in-cluster
fi
[[ $# == 1 && "$1" == --in-cluster && "$EUID" != 0 && "${BM_ENV:-}" == local &&
   "${PGDATABASE:-}" == branchmind_local && "${PGHOST:-}" =~ ^/tmp/branchmind-(db\.[A-Za-z0-9]{8}|local\.[A-Za-z0-9]{8}/socket)$ &&
   -O "$PGHOST" ]] || { echo 'Requires a disposable fixture cluster.' >&2; exit 2; }
export BM_FIXTURE_ROOT="$PWD"
cd services/control
exec go test -race -count=1 -tags githubfixture -run '^TestFixtureDispatch$' -v ./internal/github
