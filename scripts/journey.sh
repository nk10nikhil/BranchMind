#!/usr/bin/env bash
# Called inside a disposable cluster wrapper. Run the trusted demo services
# from this checkout, confining synthetic reports and screenshots to scratch.
set -euo pipefail
umask 077
[[ "$EUID" != 0 && "${BM_ENV:-}" == local && "$PGDATABASE" == branchmind_local ]]
[[ "$PGHOST" =~ ^/tmp/branchmind-(db\.[A-Za-z0-9]{8}|local\.[A-Za-z0-9]{8}/socket)$ && -O "$PGHOST" ]]
args=()
case "${1:-web}" in
  web) suite=web ;;
  boreal) suite=web; args=(boreal) ;;
  access) suite=access ;;
  *) echo 'Use web, boreal or access for the browser journey.' >&2; exit 2 ;;
esac
root="$PWD"
test -f apps/web/.next/BUILD_ID || { echo 'Run make web-install web-build first' >&2; exit 2; }
node --input-type=module - <<'NODE'
import {createServer} from "node:net";
import {once} from "node:events";
for(const port of [3000,8080]){
 const server=createServer().listen(port,"127.0.0.1");
 await once(server,"listening");
 server.close();
}
NODE
tmp="$(mktemp -d /tmp/bm-journey.XXXXXXXX)"
pids=()
cleanup(){
  local status=$?
  for pid in "${pids[@]}"; do
    if kill -0 "$pid" 2>/dev/null; then kill -TERM "$pid" || status=1; fi
  done
  for pid in "${pids[@]}"; do
    wait "$pid" || { result=$?; if [[ $result != 143 ]]; then status=1; fi; }
  done
  rm -r -- "$tmp"
  return "$status"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
(cd services/control && go build -o "$tmp/" ./cmd/api ./cmd/coordinator)
# The local Node entry point runs relative to the coordinator's working directory.
ln -s "$root/apps" "$tmp/apps"
cd "$tmp"
"$tmp/api" &
pids+=("$!")
"$tmp/coordinator" &
pids+=("$!")
unset PGUSER PGHOST PGPORT PGDATABASE PGPASSFILE PGPASSWORD BM_CLUSTER
(cd "$root/apps/web" && exec node node_modules/next/dist/bin/next start -H 127.0.0.1 -p 3000) &
pids+=("$!")
for url in http://127.0.0.1:8080/readyz http://127.0.0.1:3000; do
  for n in {1..50}; do
    for pid in "${pids[@]}"; do kill -0 "$pid"; done
    if curl --noproxy '*' --max-time 2 -fs "$url" >/dev/null; then break; fi
    if [[ "$n" == 50 ]]; then echo "Loopback service failed readiness" >&2; exit 1; fi
    sleep 0.2
  done
done
timeout 180 node "$root/tests/e2e/$suite.ts" "${args[@]}"
if [[ "${1:-web}" == web ]]; then
  timeout 120 "$root/scripts/control-smoke.sh"
fi
for pid in "${pids[@]}"; do kill -0 "$pid"; done
