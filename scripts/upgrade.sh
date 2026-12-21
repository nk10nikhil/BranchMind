#!/usr/bin/env bash
# Rehearse an additive upgrade on a socket-only private cluster. The initial
# working directory intentionally exposes only the schema at 5b06f53.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
if [[ $# != 0 || "${BM_ENV:-local}" != local || "$EUID" == 0 ]]; then
  echo 'Use an unprivileged local user and no arguments.' >&2
  exit 2
fi
export PATH="$PWD/.tools/go/bin:$PWD/.tools/pg/usr/lib/postgresql/18/bin:$PATH"
if [[ -d .tools/pg ]]; then
  export LD_LIBRARY_PATH="$PWD/.tools/pg/usr/lib/x86_64-linux-gnu${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
fi
root="$PWD"
prior="$(mktemp -d /tmp/branchmind-upgrade.XXXXXXXX)"
trap 'rm -r -- "$prior"' EXIT
mkdir -p "$prior"/{scripts,db/{migrations,seeds},services/control/{cmd/migrate,internal/database}}
cp scripts/control-cluster.sh "$prior/scripts/"
cp db/seeds/local.sql "$prior/db/seeds/"
cp db/migrations/00[1-5]_*.sql "$prior/db/migrations/"
# Never let edits to historical SQL silently redefine the starting schema.
(cd "$prior" && sha256sum --strict --check <<'SUMS'
2bf80ff37231ee36d901df7cd67791b64a8238d76e4c26f4279c6f3d74d0bc54  db/migrations/001_control.sql
30a39e3c36e53c6a1668cd22fa376ba237812d5a758c764e1af65371940947c5  db/migrations/002_reports.sql
a5cd4763872f8e06063e47650a21de2ae4ea19dee8a032edfa2fad5e904e6c74  db/migrations/003_pending_deadlines.sql
64c3438590d2d30ccaca2da36360da7de64a35317a1e0c72a65b5eb5dd9998e0  db/migrations/004_github.sql
7f939891befd6629978d4c1fb98026a9baef59f22e428bcc6182e2a3568501b9  db/migrations/005_delivery_leases.sql
SUMS
)
cp services/control/go.{mod,sum} "$prior/services/control/"
cp services/control/cmd/migrate/main.go "$prior/services/control/cmd/migrate/"
cp services/control/internal/database/database.go "$prior/services/control/internal/database/"
"$prior/scripts/control-cluster.sh" bash -euo pipefail -s -- "$root" <<'DRILL'
[[ "$PGHOST" =~ ^/tmp/branchmind-db\.[a-zA-Z0-9]{8}$ && -O "$PGHOST" && "$PGDATABASE" == branchmind_local ]]
export BM_UPGRADE_PRIOR="$PWD/db/migrations"
cd "$1"
sample='{"version":1,"source":"upgrade","verdict":"pass"}'
checksum="$(printf %s "$sample" | sha256sum | cut -d' ' -f1)"
psql -Xq -U bm_migrate -v ON_ERROR_STOP=1 -v checksum="$checksum" -v size="${#sample}" -f db/benchmarks/restore_seed.sql
psql -Xq -U bm_migrate -v ON_ERROR_STOP=1 -f db/benchmarks/upgrade_seed.sql
cd services/control
go test -tags upgrade -race -count=1 -timeout=45s -v ./internal/database -run '^TestCompatibleUpgrade$'
DRILL
