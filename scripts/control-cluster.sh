#!/usr/bin/env bash
# Run one command against a private, disposable database. No listening TCP socket.
set -euo pipefail
umask 077
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
export PATH="$root/.tools/node/bin:$root/.tools/go/bin:$root/.tools/pg/usr/lib/postgresql/18/bin:$PATH"
if [[ -d "$root/.tools/pg" ]]; then
 export LD_LIBRARY_PATH="$root/.tools/pg/usr/lib/x86_64-linux-gnu${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
fi
for tool in go pg_ctl initdb psql; do
 command -v "$tool" >/dev/null || { echo "Missing $tool, install Go 1.27.5 and PostgreSQL 18" >&2; exit 1; }
done
if [[ "${BM_ENV:-local}" != local ]]; then echo 'Local mode only' >&2; exit 1; fi
if [[ $# == 0 ]]; then echo 'Expected a command to run' >&2; exit 1; fi
unset PGSERVICE PGSERVICEFILE PGOPTIONS PGHOSTADDR PGPASSWORD
export BM_ENV=local PGDATABASE=branchmind_local PGPORT=5432 PGUSER=bm_migrate
tmp="$(mktemp -d /tmp/branchmind-db.XXXXXXXX)"
export PGHOST="$tmp"
cleanup(){
 if [[ -f "$tmp/data/postmaster.pid" ]]; then pg_ctl -D "$tmp/data" -m fast -w stop >/dev/null; fi
 rm -rf -- "$tmp"
}
trap cleanup EXIT
initdb -D "$tmp/data" --username=bm_migrate --auth-local=trust --auth-host=reject --encoding=UTF8 --locale=C >"$tmp/init.log"
pg_ctl -D "$tmp/data" -o "-k $tmp -c listen_addresses='' -c max_connections=40" -l "$tmp/server.log" -w start >/dev/null
psql -Xq -v ON_ERROR_STOP=1 -d postgres <<'SQL'
CREATE ROLE bm_api LOGIN NOINHERIT;
CREATE ROLE bm_scheduler LOGIN NOINHERIT;
CREATE DATABASE branchmind_local;
SQL
(cd services/control && go run ./cmd/migrate)
psql -Xq -v ON_ERROR_STOP=1 -f db/seeds/local.sql
if [[ $# == 1 && "$1" == scripts/journey.sh ]]; then
  psql -Xq -v ON_ERROR_STOP=1 -U bm_migrate -f db/seeds/journey.sql
fi
unset PGUSER
"$@"
