#!/usr/bin/env bash
# Never reuse an existing PGHOST or database for the synthetic load.
set -euo pipefail
exec "$(dirname "$0")/control-cluster.sh" bash -euo pipefail -c '
  export PGUSER=bm_migrate
  psql -Xq -v ON_ERROR_STOP=1 -f db/benchmarks/populate.sql
  psql -Xq -v ON_ERROR_STOP=1 -f db/benchmarks/queries.sql
'
