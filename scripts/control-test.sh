#!/usr/bin/env bash
set -euo pipefail
exec "$(dirname "$0")/control-cluster.sh" bash -euo pipefail -c '
 cd services/control
 go run ./cmd/migrate
 export BM_CONTROL_TEST=disposable
 go vet ./...
 go test -count=1 -race ./...
'
