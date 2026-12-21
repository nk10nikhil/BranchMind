#!/usr/bin/env bash
set -euo pipefail
exec "$(dirname "$0")/control-cluster.sh" bash -euo pipefail -c '
 cd services/control
 go run ./cmd/migrate
 export BM_CONTROL_TEST=disposable
 ../../scripts/metrics-smoke.sh
 go vet ./...
 go test -p 1 -count=1 -race ./...
'
