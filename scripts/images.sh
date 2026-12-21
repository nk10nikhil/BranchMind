#!/usr/bin/env bash
# Build on a disposable Linux Docker host. No pushes, cloud credentials or host ports.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
if [[ "${BM_ENV:-local}" != local || "$EUID" == 0 || "$#" -gt 1 || ( "$#" == 1 && "$1" != --browser ) ]]; then
  echo 'Run scripts/images.sh [--browser] as an unprivileged local user.' >&2
  exit 2
fi
for tool in docker git openssl jq psql go node npm tar; do
  command -v "$tool" >/dev/null || { echo "Missing $tool" >&2; exit 1; }
done
endpoint="${DOCKER_HOST:-$(docker context inspect --format '{{.Endpoints.docker.Host}}')}"
[[ "$endpoint" == unix:///* ]] || { echo 'Refusing a remote Docker daemon.' >&2; exit 1; }
docker compose version
docker version
[[ "$(docker version -f '{{.Server.Os}}/{{.Server.Arch}}')" == linux/amd64 ]] || { echo 'Linux amd64 required' >&2; exit 1; }
export GIT_NO_REPLACE_OBJECTS=1
revision="$(git rev-parse --verify HEAD)"
git diff --quiet "$revision" -- scripts/images.sh scripts/provenance.ts scripts/image-config.jq || {
  echo 'Use the reviewed image scripts from the target commit.' >&2
  exit 2
}
prefix="bm-local-$(openssl rand -hex 10)"
images=()
targets=(api cli coordinator migrate web worker)
declare -A ids
scratch="$(mktemp -d /tmp/bm-images.XXXXXXXX)"
cleanup() {
  local status=$?
  if docker container inspect "$prefix-web" >/dev/null 2>&1; then
    docker container rm -f "$prefix-web" >/dev/null || status=1
  fi
  if (( ${#images[@]} )); then docker image rm "${images[@]}" >/dev/null || status=1; fi
  rm -r -- "$scratch" || status=1
  return "$status"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
mkdir "$scratch/src"
# The private scratch root protects the checkout. Preserve read access
# inside image layers for UID 65532 when Docker COPY keeps source modes.
git archive --format=tar "$revision" | (umask 022; tar -x -C "$scratch/src")
[[ "$(stat -c %a "$scratch/src/apps/cli/worker.ts")" == 644 ]]
export DOCKER_BUILDKIT=1
run=(docker run --pull=never --rm --init --network none --read-only --cap-drop ALL
     --security-opt no-new-privileges:true --pids-limit 128 --memory 1g --cpus 2
     --tmpfs "/tmp:rw,nosuid,nodev,noexec,size=192m,mode=1777")
for target in "${targets[@]}"; do
  image="$prefix-$target"
  docker build --platform linux/amd64 --load --metadata-file "$scratch/$target.json" \
    -f "$scratch/src/infra/images/Dockerfile" --target "$target" \
    --label "org.opencontainers.image.revision=$revision" -t "$image" "$scratch/src"
  images+=("$image")
done

# Some Docker stores expose the build descriptor ID as the local ID,
# others expose the config ID. Bind both the observed ID and config.
inspect_set() {
  local target config id
  records=()
  for target in "${targets[@]}"; do
    id="$(docker image inspect "$prefix-$target" | jq -er --arg rev "$revision" --arg role "$target" \
      --slurpfile meta "$scratch/$target.json" '
      .[0] | select(.Config.User=="65532:65532" and .Os=="linux" and .Architecture=="amd64"
        and .Config.Labels["org.opencontainers.image.revision"]==$rev
        and .Config.Entrypoint==["/usr/local/bin/branchmind-local",$role]
        and (.Id==$meta[0]["containerimage.config.digest"] or .Id==$meta[0]["containerimage.digest"])) |
      .Id | select(test("^sha256:[a-f0-9]{64}$"))')"
    # A multi-platform descriptor can include an attestation manifest.
    # In that case BuildKit omits the top-level config digest. Resolve it
    # from the image already matched to the immutable build descriptor.
    if jq -e 'has("containerimage.config.digest")' "$scratch/$target.json" >/dev/null; then
      config="$(jq -er '."containerimage.config.digest" | strings | select(test("^sha256:[a-f0-9]{64}$"))' "$scratch/$target.json")"
    else
      config="$(timeout 150 docker image save --platform linux/amd64 "$id" |
        tar -xOf - manifest.json | jq -er -f scripts/image-config.jq)"
    fi
    ids[$target]="$id"
    records+=("$target=$id@$config")
  done
}
inspect_set
pin="$(node scripts/provenance.ts build-images "$revision" "$scratch/proof" "${records[@]}" | jq -er .signer)"
inspect_set
node scripts/provenance.ts verify-images "$revision" "$scratch/proof" "$pin" "${records[@]}" |
  jq -ce '{revision:.statement.revision, signer, dockerImages:.statement.dockerImages}'
for target in "${targets[@]}"; do
  image="${ids[$target]}"
  status=0
  timeout 15 "${run[@]}" -e BM_ENV=production "$image" || status=$?
  [[ "$status" == 78 ]] || { echo "Runtime guard failed on $target" >&2; exit 1; }
done
run+=(-e BM_ENV=local)
"${run[@]}" "${ids[cli]}" --help | grep -q 'synthetic local'
"${run[@]}" "${ids[worker]}" --revisions | jq -e '(.baseSha|length)==40 and (.headSha|length)==40 and .baseSha!=.headSha'
status=0
printf '%s\n' '{"target":"denied.invalid"}' | "${run[@]}" -i "${ids[worker]}" || status=$?
[[ "$status" == 3 ]] || { echo 'Unexpected worker protocol response' >&2; exit 1; }

"${run[@]}" -d --name "$prefix-web" "${ids[web]}" >/dev/null
docker exec "$prefix-web" node --input-type=module -e '
  import assert from "node:assert/strict";
  import {setTimeout as delay} from "node:timers/promises";
  const url = "http://127.0.0.1:3000/";
  let root;
  for (let i = 0; i < 40; ++i) {
    try { root = await fetch(url, {signal: AbortSignal.timeout(1500)}); break; }
    catch (e) { if (i === 39) throw e; await delay(250); }
  }
  assert.equal(root.status, 200);
  assert.match(root.headers.get("Content-Security-Policy"), /frame-ancestors .none./);
  assert.match(await root.text(), /BranchMind/i);
  const res = await fetch(url+"replay.json", {signal: AbortSignal.timeout(3000)});
  assert.equal(res.status, 200);
  assert.ok((await res.json()).files["regression.spec.ts"]);
'
docker stop --time 10 "$prefix-web" >/dev/null
(cd "$scratch/src" && infra/local/with-postgres.sh infra/images/control-smoke.sh \
  "$prefix" "${ids[api]}" "${ids[coordinator]}" "${ids[migrate]}")
echo 'Local images passed packaging, migration, API, scheduler and UI smoke.'
if [[ "${1:-}" == --browser ]]; then
  # Only on a host where the regular container policy supports Chromium's
  # own sandbox. No fallback to a weaker runtime is permitted.
  timeout 60 "${run[@]}" --shm-size 256m --entrypoint node "${ids[worker]}" /app/scripts/smoke.ts
  timeout 120 "${run[@]}" --shm-size 256m "${ids[cli]}" demo | jq -e '.classification=="confirmed" and .attempts==3'
else
  echo 'Browser launch in Docker NOT RUN. Use --browser on a compatible isolated host.'
fi
