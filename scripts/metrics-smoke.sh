#!/usr/bin/env bash
set -euo pipefail
[[ "${BM_CONTROL_TEST:-}" == disposable && "$BM_ENV" == local && -O "$PGHOST" ]]
go build -o "$PGHOST/coordinator" ./cmd/coordinator
if BM_QUEUE_METRICS=invalid timeout 5 "$PGHOST/coordinator" 2>"$PGHOST/invalid"; then exit 1; fi
grep -q 'BM_QUEUE_METRICS must be' "$PGHOST/invalid"
BM_QUEUE_METRICS=1 "$PGHOST/coordinator" 2>"$PGHOST/log" &
pid=$!
trap 'if kill -0 "$pid" 2>/dev/null; then kill -TERM "$pid"; wait "$pid"; fi' EXIT
for _ in {1..100}; do
  if grep -q '"socket":' "$PGHOST/log"; then break; fi
  sleep .05
done
socket="$(jq -er 'select(.msg=="private queue metrics ready")|.socket' "$PGHOST/log")"
[[ -S "$socket" && -O "$socket" && "$socket" == /tmp/bm-metrics-*/metrics.sock ]]
curl --disable --fail --silent --show-error --max-time 3 --noproxy '*' --unix-socket "$socket" http://localhost/metrics > "$PGHOST/snapshot"
test "$(grep -c '^branchmind_[a-z_]* [0-9]*$' "$PGHOST/snapshot")" -eq 9
kill -TERM "$pid"
wait "$pid"
trap - EXIT
[[ ! -e "${socket%/*}" ]]
echo 'Coordinator metrics startup, scrape and shutdown passed.'
