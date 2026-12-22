#!/usr/bin/env bash
# Always create our own disposable cluster. No database or path arguments.
set -euo pipefail
exec "$(dirname "$0")/control-cluster.sh" bash -euo pipefail <<'DRILL'
for tool in pg_dump pg_restore createdb sha256sum; do
  command -v "$tool" >/dev/null || { echo "Missing $tool" >&2; exit 2; }
done
[[ "$PGHOST" == /tmp/branchmind-db.* && "$PGDATABASE" == branchmind_local ]]
export PGUSER=bm_migrate LC_ALL=C
sql=(psql -XqAt -v ON_ERROR_STOP=1)
target=branchmind_recovery
snapshot="$(mktemp -d "$PGHOST/snapshot.XXXXXXXX")"
printf '%s\n' '{"version":1,"source":"synthetic","verdict":"pass"}' > "$snapshot/evidence.json"
checksum="$(sha256sum "$snapshot/evidence.json" | cut -d' ' -f1)"
size="$(wc -c < "$snapshot/evidence.json")"
"${sql[@]}" -v checksum="$checksum" -v size="$size" -f db/benchmarks/restore_seed.sql
"${sql[@]}" -f db/benchmarks/restore_access.sql
# Keep synthetic historical receipts, never usable bootstrap credentials.
"${sql[@]}" <<'SQL'
INSERT INTO attempt_capabilities(org_id,run_id,attempt,side,peer,max_bytes,phase,expires_at,size,checksum)
 SELECT org_id,run_id,attempt,'base',sha256('fixture peer'),1024,'closed',now(),8,sha256('evidence')
 FROM job_attempts;
INSERT INTO deletion_tasks(org_id,run_id,held,hold_version)
 SELECT org_id,run_id,true,2 FROM reports ORDER BY run_id LIMIT 1;
-- Snapshot an authorized pending deletion. The restored scheduler must
-- refuse it even while the original session would still be fresh.
INSERT INTO projects(org_id,name,slug,local_removal)
 SELECT id,'Recovery','recovery',true FROM organizations WHERE name='Atlas';
INSERT INTO policy_versions(org_id,project_id,version)
 SELECT org_id,id,1 FROM projects WHERE slug='recovery';
INSERT INTO sessions(digest,user_id,idle_until,expires_at)
 SELECT sha256(uuid_send(gen_random_uuid())),id,now()+interval '10 minutes',now()+interval '1 hour'
 FROM users WHERE name='alice';
INSERT INTO project_removals(org_id,project_id,request_id,actor_id,project_version,confirmed_slug,session_proof,requested_at)
 SELECT p.org_id,p.id,gen_random_uuid(),s.user_id,1,p.slug,removal_session_proof(s.digest),now()-interval '35 seconds'
 FROM projects p CROSS JOIN sessions s WHERE p.slug='recovery';
SQL
"${sql[@]}" -f db/benchmarks/table_hashes.sql > "$snapshot/before"

# Bash 5 provides microsecond wall timestamps. Time the dump and restoration
# separately, including integrity verification in the latter.
started="${EPOCHREALTIME/./}"
pg_dump --format=custom --file="$snapshot/db.dump" "$PGDATABASE"
(cd "$snapshot" && sha256sum db.dump evidence.json > checksums)
saved="${EPOCHREALTIME/./}"
(cd "$snapshot" && sha256sum --check --status checksums)
createdb --template=template0 "$target"
"${sql[@]}" -c "REVOKE CONNECT ON DATABASE branchmind_recovery FROM PUBLIC"
pg_restore --single-transaction --exit-on-error --dbname="$target" "$snapshot/db.dump"
restored="${EPOCHREALTIME/./}"
"${sql[@]}" -d "$target" <<'SQL'
SELECT id AS atlas FROM organizations WHERE name='Atlas' \gset
SELECT id AS sam FROM users WHERE name='sam' \gset
BEGIN;
SET LOCAL ROLE bm_scheduler;
DO $$
BEGIN
 IF process_project_removal() IS DISTINCT FROM 'blocked' THEN
   RAISE EXCEPTION 'Restored removal authorization survived';
 END IF;
END $$;
RESET ROLE;
DO $$
BEGIN
 IF NOT EXISTS (SELECT FROM projects WHERE slug='recovery') OR
    has_function_privilege('bm_api','process_project_removal()','EXECUTE') OR
    has_function_privilege('bm_scheduler','change_project_removal(uuid,uuid,uuid,integer,text,boolean)','EXECUTE') OR
    has_table_privilege('bm_scheduler','projects','DELETE') OR
    has_table_privilege('bm_api','projects','DELETE') OR
    (SELECT count(*) FROM pg_proc p JOIN pg_roles r ON p.proowner=r.oid
      WHERE p.oid IN ('public.process_project_removal'::regproc,'public.change_project_removal'::regproc)
        AND p.prosecdef AND r.rolname='bm_empty_project' AND NOT r.rolcanlogin AND NOT r.rolbypassrls
        AND NOT r.rolsuper)<>2 THEN
   RAISE EXCEPTION 'Restored removal permissions or project mismatch';
 END IF;
END $$;
ROLLBACK;
-- Prove the restored enrollment trigger honors a prior membership version.
-- Roll back the synthetic acceptance before comparing the table fingerprints.
BEGIN;
SET LOCAL ROLE bm_api;
SET LOCAL bm.org = :'atlas';
SET LOCAL bm.actor = :'sam';
UPDATE invitations SET state='accepted' WHERE recipient=:'sam' AND state='pending';
DO $$
BEGIN
 IF NOT EXISTS (SELECT FROM memberships WHERE role='viewer' AND version=8
    AND org_id=current_setting('bm.org')::uuid AND user_id=current_setting('bm.actor')::uuid) THEN
   RAISE EXCEPTION 'Restored invitation could not recover membership version';
 END IF;
END $$;
ROLLBACK;
SQL
"${sql[@]}" -c "ALTER DATABASE branchmind_recovery SET default_transaction_read_only = on"
"${sql[@]}" -d "$target" -f db/benchmarks/restore_check.sql
# Restore in the same trusted disposable cluster. Omitting ownership would
# make the membership views run as the restoring superuser and bypass RLS.
"${sql[@]}" -d "$target" <<'SQL'
BEGIN READ ONLY;
DO $$
BEGIN
 IF has_any_column_privilege('bm_api','attempt_capabilities','SELECT,INSERT,UPDATE')
  OR has_table_privilege('bm_scheduler','attempt_capabilities','DELETE')
  OR NOT EXISTS (SELECT FROM pg_class WHERE oid='public.attempt_capabilities'::regclass
    AND relrowsecurity AND relforcerowsecurity)
  OR NOT EXISTS (SELECT FROM pg_policy WHERE polrelid='public.attempt_capabilities'::regclass
    AND polname='final_receipt' AND NOT polpermissive)
  OR (SELECT count(*) FROM attempt_capabilities WHERE phase='closed' AND checksum=sha256('evidence')
    AND size=8 AND token_digest IS NULL)<>2 THEN
   RAISE EXCEPTION 'Incorrect broker grants, policies or restored receipts';
 END IF;
 IF NOT EXISTS (SELECT FROM pg_proc p JOIN pg_roles r ON p.proowner=r.oid
     WHERE p.oid='public.binding_inventory'::regproc AND p.prosecdef
     AND r.rolname='bm_binding_inventory' AND NOT r.rolcanlogin AND NOT r.rolsuper
     AND NOT r.rolbypassrls AND has_function_privilege('bm_api',p.oid,'EXECUTE')
     AND NOT has_function_privilege('bm_scheduler',p.oid,'EXECUTE')
     AND NOT has_column_privilege(r.oid,'repository_bindings','repository_id','SELECT')
     AND NOT has_column_privilege(r.oid,'repository_bindings','installation_id','SELECT')
     AND NOT has_column_privilege(r.oid,'repository_bindings','service_actor','SELECT')) THEN
   RAISE EXCEPTION 'Incorrect binding inventory owner or grants';
 END IF;
 IF NOT EXISTS (SELECT FROM pg_proc p JOIN pg_roles r ON p.proowner=r.oid
     WHERE p.oid='public.request_check_reconciliation'::regproc AND p.prosecdef
     AND r.rolname='bm_check_recovery' AND NOT r.rolcanlogin AND NOT r.rolsuper
     AND NOT r.rolbypassrls AND has_function_privilege('bm_api',p.oid,'EXECUTE')
     AND NOT has_function_privilege('bm_scheduler',p.oid,'EXECUTE'))
     OR has_column_privilege('bm_api','github_outbox','reconcile_requested_at','INSERT')
     OR has_column_privilege('bm_scheduler','github_outbox','reconcile_requested_at','UPDATE') THEN
   RAISE EXCEPTION 'Incorrect Check recovery owner or grants';
 END IF;
 IF (SELECT count(*) FROM pg_views WHERE schemaname='public'
     AND viewname IN ('member_directory','editable_members')
     AND viewowner='bm_member_directory') <> 2 THEN
   RAISE EXCEPTION 'Incorrect member directory owner';
 END IF;
 IF (SELECT count(*) FROM pg_proc p JOIN pg_roles r ON p.proowner=r.oid
     WHERE p.oid IN ('public.enroll_invitee'::regproc,'public.remember_membership'::regproc)
     AND p.prosecdef AND r.rolname='bm_team_access'
     AND NOT r.rolcanlogin AND NOT r.rolsuper AND NOT r.rolbypassrls
     AND NOT has_function_privilege('bm_api',p.oid,'EXECUTE')
     AND NOT has_function_privilege('bm_scheduler',p.oid,'EXECUTE'))<>2
     OR NOT EXISTS (SELECT FROM pg_views WHERE schemaname='public'
        AND viewname='removable_members' AND viewowner='bm_team_access') THEN
   RAISE EXCEPTION 'Unexpected team access privileges after restore';
 END IF;
 IF NOT EXISTS (SELECT FROM pg_proc p JOIN pg_roles r ON p.proowner=r.oid
     WHERE p.oid='public.queue_github_fixture'::regproc AND p.prosecdef
     AND r.rolname='bm_github_admission' AND NOT r.rolcanlogin
     AND NOT r.rolsuper AND NOT r.rolbypassrls
     AND NOT has_function_privilege('bm_api',p.oid,'EXECUTE')
     AND has_function_privilege('bm_scheduler',p.oid,'EXECUTE')) THEN
   RAISE EXCEPTION 'Incorrect fixture admission owner or grants';
 END IF;
END $$;
SELECT id AS atlas FROM organizations WHERE name='Atlas' \gset
SELECT id AS alice FROM users WHERE name='alice' \gset
SELECT id AS bob FROM users WHERE name='bob' \gset
SET LOCAL ROLE bm_api;
SET LOCAL bm.org = :'atlas';
SET LOCAL bm.actor = :'alice';
DO $$
BEGIN
 IF (SELECT count(*) FROM member_directory) <> 5 OR EXISTS (SELECT FROM editable_members)
    OR EXISTS (SELECT FROM removable_members) OR (SELECT count(*) FROM invitations)<>1 THEN
   RAISE EXCEPTION 'Membership directory or session guard mismatch';
 END IF;
END $$;
SET LOCAL bm.actor = :'bob';
DO $$
BEGIN
 IF EXISTS (SELECT FROM member_directory) OR EXISTS (SELECT FROM invitations) THEN
   RAISE EXCEPTION 'Restored directory crossed tenants';
 END IF;
END $$;
ROLLBACK;

SQL
"${sql[@]}" -d "$target" -f db/benchmarks/table_hashes.sql > "$snapshot/after"
cmp "$snapshot/before" "$snapshot/after"
# Compare both restored report references with the synthetic artifact content.
cp "$snapshot/evidence.json" "$snapshot/restored-evidence.json"
digest="$(sha256sum "$snapshot/restored-evidence.json" | cut -d' ' -f1)"
length="$(wc -c < "$snapshot/restored-evidence.json")"
matches="$("${sql[@]}" -d "$target" -c "SELECT count(*) FROM reports WHERE encode(sha256,'hex')='$digest' AND bytes=$length")"
[[ "$matches" == 2 ]] || { echo "Report checksum mismatch" >&2; exit 1; }
verified="${EPOCHREALTIME/./}"
printf 'dump_ms=%d restore_ms=%d restore_and_verify_ms=%d archive_bytes=%d tables_matched=%d reports_matched=%d\n' \
  "$(((saved-started)/1000))" "$(((restored-saved)/1000))" "$(((verified-saved)/1000))" \
  "$(wc -c < "$snapshot/db.dump")" "$(wc -l < "$snapshot/after")" "$matches"
DRILL
