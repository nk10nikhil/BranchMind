#!/usr/bin/env bash
# Run only against an active synthetic scripts/control-dev.sh session.
set -euo pipefail
umask 077
tmp="$(mktemp -d /tmp/branchmind-smoke.XXXXXXXX)"
trap 'rm -rf -- "$tmp"' EXIT
api=http://127.0.0.1:8080/v1
origin=${BM_WEB_ORIGIN:-http://127.0.0.1:3000}
call() {
  local path="$1"; shift
  curl --noproxy '*' --max-time 6 -fsS -H "Origin: $origin" -H 'X-BranchMind: 1' -H 'Content-Type: application/json' \
    -H "X-Organization-ID: ${org:-}" -b "$tmp/session" -c "$tmp/session" "$@" "$api/$path"
}
call local/session -d '{"user":"alice"}' >/dev/null
org="$(call organizations | jq -er '.items[0].id')"
project="$(call projects | jq -er '.items[]|select(.slug=="address-demo")|.id')"
payload="$(call revisions | jq -c '.+{seed:42,budget:90}')"
run="$(call "projects/$project/runs" -H "Idempotency-Key: smoke-$(basename "$tmp")" -d "$payload" | jq -er .id)"
for _ in $(seq 1 95); do
  result="$(call "runs/$run")"
  case "$(jq -r .status <<<"$result")" in
    completed) break;;
    cancelled|timed_out|failed) echo "$result" >&2; exit 1;;
    *) sleep 1;;
  esac
done
jq -e '.status=="completed" and .verdict=="blocking" and (.reportId|length==36)' <<<"$result"
call "runs/$run/report" > "$tmp/report"
call "runs/$run/manifest" | jq -e --argjson run "$result" --arg sha "$(sha256sum "$tmp/report" | cut -d" " -f1)" --argjson size "$(wc -c < "$tmp/report")" '
  .version==1 and .runId==$run.id and .projectId==$run.projectId and .configDigest==$run.configDigest and
  .reportId==$run.reportId and .bytes==$size and .sha256==$sha'
jq -e '.classification=="confirmed" and .finding.diff.actual.id=="city-101" and .finding.diff.expected.id=="city-202"' "$tmp/report"
call "runs/$run/events" | jq -e '[.items[].status] == ["queued","preparing","exploring","confirming","finalizing","completed"]'
call "organizations/$org/retention" | jq -e '.active>=1 and .expired==0 and .quarantined==0'
call local/session -X DELETE
echo "$result"
