#!/usr/bin/env bash
# Start an ephemeral Linux-local database and run one trusted developer command.
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
if [[ "${BM_ENV:-local}" != local || $# == 0 || $EUID == 0 ]]; then
  echo "Run as a non-root local user with a command." >&2
  exit 2
fi
export PATH="$PWD/.tools/go/bin:$PWD/.tools/pg/usr/lib/postgresql/18/bin:$PATH"
if [[ -d .tools/pg ]]; then
  export LD_LIBRARY_PATH="$PWD/.tools/pg/usr/lib/x86_64-linux-gnu${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
fi
for tool in psql go openssl; do command -v "$tool" >/dev/null; done
compose=(docker compose)
if command -v docker-compose >/dev/null; then compose=(docker-compose); fi
"${compose[@]}" version >/dev/null
unset PGUSER PGPASSWORD PGHOSTADDR PGSERVICE PGSERVICEFILE PGOPTIONS
BM_CLUSTER="$(mktemp -d /tmp/branchmind-local.XXXXXXXX)"
BM_UID="$(id -u)"
BM_GID="$(id -g)"
export BM_CLUSTER BM_UID BM_GID
export BM_ENV=local PGDATABASE=branchmind_local PGPORT=5432 PGHOST="$BM_CLUSTER/socket"
export PGPASSFILE="$BM_CLUSTER/pgpass"
compose+=(-p "bm-$(openssl rand -hex 6)" -f infra/local/compose.yaml)
started=false
cleanup() {
  local status=$?
  if [[ "$started" == true ]]; then
    "${compose[@]}" down --volumes || status=1
  fi
  rm -r -- "$BM_CLUSTER"
  return "$status"
}
trap cleanup EXIT
mkdir "$PGHOST"
openssl rand -hex 32 > "$BM_CLUSTER/migration"
if [[ "$1" == --check ]]; then "${compose[@]}" config --quiet; exit; fi
started=true
"${compose[@]}" up --wait --wait-timeout 60
printf '*:5432:branchmind_local:bm_migrate:%s\n' "$(< "$BM_CLUSTER/migration")" > "$PGPASSFILE"
api="$(openssl rand -hex 32)"
scheduler="$(openssl rand -hex 32)"
# Older runner clients lack the getenv meta-command. Feed only locally
# generated hex via stdin so secrets never appear in the process arguments.
[[ "$api" =~ ^[a-f0-9]{64}$ && "$scheduler" =~ ^[a-f0-9]{64}$ ]]
{
  printf '\\set api_password %s\n\\set scheduler_password %s\n' "$api" "$scheduler"
  cat <<'SQL'
CREATE ROLE bm_api LOGIN NOINHERIT PASSWORD :'api_password';
CREATE ROLE bm_scheduler LOGIN NOINHERIT PASSWORD :'scheduler_password';
SQL
} | psql -Xq -v ON_ERROR_STOP=1 -U bm_migrate
(cd services/control && go run ./cmd/migrate)
psql -Xq -v ON_ERROR_STOP=1 -U bm_migrate -f db/seeds/local.sql
if [[ $# == 1 && "$1" == scripts/journey.sh ]]; then
  psql -Xq -v ON_ERROR_STOP=1 -U bm_migrate -f db/seeds/journey.sql
fi
printf '*:5432:branchmind_local:bm_api:%s\n*:5432:branchmind_local:bm_scheduler:%s\n' "$api" "$scheduler" > "$PGPASSFILE"
unset api scheduler
# The fixture integration test owns setup and checks settlement directly.
# Its temporary cluster never runs a service with migration privileges.
if [[ $# == 1 && "$1" == --github-fixture ]]; then
  printf '*:5432:branchmind_local:bm_migrate:%s\n' "$(< "$BM_CLUSTER/migration")" >> "$PGPASSFILE"
  scripts/github-journey.sh --in-cluster
else
  "$@"
fi
