#!/usr/bin/env bash
set -euo pipefail
exec "$(dirname "$0")/control-cluster.sh" bash -euo pipefail -c '
  root="$PWD"
  (cd services/control && go build -o "$PGHOST/api" ./cmd/api && go build -o "$PGHOST/coordinator" ./cmd/coordinator)
  "$PGHOST/api" &
  api=$!
  "$PGHOST/coordinator" &
  coordinator=$!
  cleanup(){
    kill -TERM "$api" "$coordinator" 2>/dev/null || true
    wait "$api" "$coordinator" || true
  }
  trap cleanup EXIT
  trap "exit 0" INT TERM
  echo "Synthetic API at http://127.0.0.1:8080, disposable PostgreSQL. Ctrl+C to stop." >&2
  wait -n "$api" "$coordinator"
'
