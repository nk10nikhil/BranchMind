#!/usr/bin/env bash
# Interrupt one real synthetic worker, restart its coordinator and observe
# a lease expiring on the database clock. No updates to deadlines or fences.
set -euo pipefail
umask 077
[[ "$EUID" != 0 && "$BM_ENV" == local && "$PGDATABASE" == branchmind_local &&
   "$PGHOST" =~ ^/tmp/branchmind-db\.[A-Za-z0-9]{8}$ && -O "$PGHOST" && -d /proc/self ]]
root=$PWD
work="$(mktemp -d "$PGHOST/recovery.XXXXXXXX")"
db=(psql -XqAt -U bm_migrate -v ON_ERROR_STOP=1)
[[ "$("${db[@]}" -c "SELECT current_setting('listen_addresses')='' AND NOT EXISTS(SELECT FROM runs)")" == t ]]
(cd services/control && go build -o "$work/coordinator" ./cmd/coordinator)
ln -s "$root/apps" "$work/apps"
cd "$work"
pair="$(node apps/cli/worker.ts --revisions)"
"${db[@]}" -v base="$(jq -er .baseSha <<<"$pair")" -v head="$(jq -er .headSha <<<"$pair")" <<'SQL'
BEGIN;
INSERT INTO runs(org_id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest)
 SELECT p.org_id,p.id,m.user_id,:'base',:'head',42,90,repeat('1',64)
 FROM projects p JOIN memberships m USING(org_id) JOIN organizations o ON o.id=p.org_id
 WHERE o.name='Atlas' AND p.slug='address-demo' AND m.role='owner';
INSERT INTO jobs(org_id,run_id,deadline) SELECT org_id,id,now()+interval '90 seconds' FROM runs;
INSERT INTO usage_reservations(org_id,run_id,units) SELECT org_id,id,budget FROM runs;
UPDATE quotas SET reserved=90 WHERE org_id IN (SELECT org_id FROM runs);
INSERT INTO outbox(org_id,run_id,topic) SELECT org_id,id,'queued' FROM runs;
COMMIT;
SQL

mkdir -m 700 "$work/scratch"
export TMPDIR="$work/scratch"
start_coordinator() {
  ./coordinator 2>>"$work/coordinator.log" &
  coordinator=$!
}
stop_coordinator() {
  if [[ -n "${coordinator:-}" ]]; then
    kill -TERM "$coordinator"
    wait "$coordinator"
    coordinator=
  fi
}
trap stop_coordinator EXIT
start_coordinator
# Only signal the exact worker child of this test's coordinator while it
# owns an active Chromium process in this fresh private working directory.
worker=
for _ in {1..200}; do
  kill -0 "$coordinator"
  for child in $(pgrep -P "$coordinator" || true); do
    [[ "$(readlink "/proc/$child/exe")" == "$(readlink -f "$(command -v node)")" ]] || continue
    [[ "$(readlink "/proc/$child/cwd")" == "$work" ]] || continue
    [[ "$(tr '\0' ' ' < "/proc/$child/cmdline")" == "node apps/cli/worker.ts " ]] || continue
    browser="$(pgrep -P "$child" -f 'headless_shell|headless-shell' | head -1 || true)"
    [[ -n "$browser" ]] || continue
    [[ "$(ps -p "$child" -o ppid= | tr -d ' ')" == "$coordinator" ]] || continue
    [[ -n "$(find "$TMPDIR" -mindepth 1 -maxdepth 1 -type d -name 'bm-browser-*' -print -quit)" ]]
    worker="$child"
    kill -KILL "$worker"
    break 2
  done
  sleep .05
done
[[ -n "$worker" ]] || { echo 'Did not observe the test worker and browser' >&2; exit 1; }
for _ in {1..80}; do
  if grep -q 'fixture attempt interrupted' "$work/coordinator.log"; then break; fi
  sleep .05
done
grep -q 'fixture attempt interrupted' "$work/coordinator.log"
stop_coordinator
[[ -z "$(find "$TMPDIR" -mindepth 1 -print -quit)" ]] || { echo 'Browser scratch survived coordinator shutdown' >&2;exit 1; }
[[ "$("${db[@]}" -c "SELECT fence=1 AND NOT done AND lease_until>clock_timestamp() AND NOT EXISTS(SELECT FROM usage_ledger) FROM jobs")" == t ]]
start_coordinator
for _ in {1..180}; do
  kill -0 "$coordinator"
  if [[ "$("${db[@]}" -c 'SELECT done FROM jobs')" == t ]]; then break; fi
  sleep .25
done
stop_coordinator
[[ -z "$(find "$TMPDIR" -mindepth 1 -print -quit)" ]] || { echo 'Browser scratch survived coordinator shutdown' >&2;exit 1; }
[[ ! -e "/proc/$browser" || "$(ps -p "$browser" -o stat=)" == Z* ]] || { echo 'Interrupted browser is still running' >&2; exit 1; }
"${db[@]}" <<'SQL'
DO $$
BEGIN
 IF (SELECT count(*) FROM runs WHERE status='completed' AND verdict='blocking')<>1
 OR (SELECT array_agg(outcome ORDER BY fence) FROM job_attempts) IS DISTINCT FROM ARRAY['expired','completed']
 OR (SELECT count(*) FROM jobs WHERE done AND fence=2 AND attempt IS NULL)<>1
 OR (SELECT count(*) FROM usage_ledger)<>1
 OR (SELECT count(*) FROM usage_ledger u JOIN job_attempts a USING(org_id,run_id,attempt)
    JOIN quotas q USING(org_id) WHERE a.fence=2 AND q.reserved=0 AND q.used=u.units AND u.units>0)<>1
 OR (SELECT count(*) FROM reports JOIN deletion_tasks USING(org_id,run_id) WHERE state='pending')<>1
 OR (SELECT count(*) FROM findings WHERE confirmations=3)<>1
 OR (SELECT count(*) FROM outbox WHERE topic='completed')<>1 THEN
    RAISE EXCEPTION 'Recovery or single settlement failed';
 END IF;
END $$;
SQL
report="$("${db[@]}" -c 'SELECT report_id FROM reports')"
[[ "$report" =~ ^[0-9a-f-]{36}$ && -f ".branchmind/$report/run.json" ]]
[[ "$(find ".branchmind/$report" -mindepth 1 -maxdepth 1 -printf '%f')" == run.json ]]
jq -e '.classification=="confirmed" and .finding.diff.actual.id=="city-101" and .finding.diff.expected.id=="city-202"' ".branchmind/$report/run.json" >/dev/null
echo 'Worker termination, coordinator restart, real lease expiry, second-attempt proof and single settlement passed.'
