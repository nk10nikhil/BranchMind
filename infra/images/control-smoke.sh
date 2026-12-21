#!/usr/bin/env bash
# Internal helper. infra/local/with-postgres.sh owns this private cluster.
set -euo pipefail
umask 077
[[ $# == 4 ]] || { echo 'Require a project prefix and three image IDs.' >&2; exit 2; }
prefix="$1"
declare -A ids=([api]="$2" [coordinator]="$3" [migrate]="$4")
for id in "${ids[@]}"; do
  [[ "$id" =~ ^sha256:[a-f0-9]{64}$ ]] || { echo 'Invalid local image ID.' >&2; exit 2; }
done
[[ "$prefix" =~ ^bm-local-[a-f0-9]{20}$ && "${BM_ENV:-}" == local && "$EUID" != 0 ]]
[[ "$BM_CLUSTER" =~ ^/tmp/branchmind-local\.[a-zA-Z0-9]{8}$ && -O "$BM_CLUSTER" && ! -L "$BM_CLUSTER" ]]
[[ "$PGHOST" == "$BM_CLUSTER/socket" && "$PGPASSFILE" == "$BM_CLUSTER/pgpass" ]]
# Check the role before mounting even a temporary credential.
for role in api coordinator migrate; do
  docker image inspect "${ids[$role]}" | jq -e --arg role "$role" --arg id "${ids[$role]}" '
    length==1 and .[0].Id==$id and
    .[0].Config.Entrypoint==["/usr/local/bin/branchmind-local",$role]' >/dev/null
done
cleanup() {
  local status=$?
  for role in coordinator api; do
    if docker container inspect "$prefix-$role" >/dev/null 2>&1; then
      docker container rm -f "$prefix-$role" >/dev/null || status=1
    fi
  done
  return "$status"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
# Only the trusted Go services receive the private Unix socket and one
# read-only role file. No process receives both login and migration rights.
printf '*:5432:branchmind_local:bm_migrate:%s\n' "$(<"$BM_CLUSTER/migration")" >"$BM_CLUSTER/migrate"
grep -E '^\*:5432:branchmind_local:bm_api:[0-9a-f]{64}$' "$PGPASSFILE" >"$BM_CLUSTER/api"
grep -E '^\*:5432:branchmind_local:bm_scheduler:[0-9a-f]{64}$' "$PGPASSFILE" >"$BM_CLUSTER/coordinator"
run_control() {
  local role="$1"
  shift
  docker run --pull=never --rm --init --network none --read-only --cap-drop ALL \
    --security-opt no-new-privileges:true --pids-limit 128 --memory 512m --cpus 1 \
    --tmpfs /tmp:rw,nosuid,nodev,noexec,size=64m,mode=1777 \
    --user "$(id -u):$(id -g)" --name "$prefix-$role" \
    --mount "type=bind,source=$PGHOST,target=/run/branchmind/socket,readonly" \
    --mount "type=bind,source=$BM_CLUSTER/$role,target=/run/branchmind/role,readonly" \
    -e BM_ENV=local -e PGHOST=/run/branchmind/socket -e PGDATABASE=branchmind_local \
    -e PGPASSFILE=/run/branchmind/role "$@" "${ids[$role]}"
}
# The native migration has already installed the schema. Verify image parity.
run_control migrate
run_control api -d >/dev/null
run_control coordinator -d >/dev/null
docker exec "$prefix-api" node --input-type=module -e '
  import assert from "node:assert/strict";
  import {setTimeout as delay} from "node:timers/promises";
  const url = "http://127.0.0.1:8080";
  const request = (path, opts={}) => fetch(url+path, {...opts,signal:AbortSignal.timeout(3000)});
  let ready;
  for(let i=0; i<40; ++i) {
    try { ready = await request("/readyz"); break; }
    catch(e) { if (i===39) throw e; await delay(250); }
  }
  assert.equal(ready.status, 200);
  assert.deepEqual(await ready.json(), {ok:true});
  assert.equal((await request("/v1/me")).status, 401);
  const headers = {"Origin":"http://127.0.0.1:3000","X-BranchMind":"1","Content-Type":"application/json"};
  const login = await request("/v1/local/session", {method:"POST",headers,body:JSON.stringify({user:"alice"})});
  assert.equal(login.status, 200);
  headers.cookie = login.headers.get("set-cookie").split(";")[0];
  const refs = await request("/v1/revisions", {headers});
  assert.equal(refs.status, 200);
  const {baseSha, headSha} = await refs.json();
  assert.ok(baseSha.length===40 && headSha.length===40 && baseSha!==headSha);
  assert.equal((await request("/v1/local/session",{method:"DELETE",headers})).status, 204);
  assert.equal((await request("/v1/me",{headers})).status, 401);
'
# Observe a second scheduler connection under its own login. No jobs are
# submitted to this local-only coordinator by the packaging workflow.
for i in {1..30}; do
  active="$(psql -XAtq -U bm_scheduler -v ON_ERROR_STOP=1 -c "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE usename='bm_scheduler' AND pid<>pg_backend_pid() AND datname=current_database())")"
  if [[ "$active" == t ]]; then break; fi
  if (( i == 30 )); then echo 'No scheduler connection observed' >&2; exit 1; fi
  sleep 0.25
done
docker stop --time 10 "$prefix-coordinator" "$prefix-api" >/dev/null
