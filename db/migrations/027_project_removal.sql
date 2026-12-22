-- Pre-upgrade and seeded projects remain outside this local workflow even
-- after renaming. Existing roles have no UPDATE grant on this column.
ALTER TABLE projects ADD COLUMN local_removal boolean NOT NULL DEFAULT false;

-- Retain a receipt after the target is gone. Project identity is checked
-- at admission and under lock at execution, never by reusable slug alone.
CREATE TABLE project_removals (
 org_id uuid REFERENCES organizations, request_id uuid, project_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES users, project_version int NOT NULL CHECK(project_version>0),
 confirmed_slug text NOT NULL CHECK(confirmed_slug ~ '^[a-z][a-z0-9-]{0,47}$' AND confirmed_slug<>'address-demo'),
 session_proof bytea CHECK(octet_length(session_proof)=32),
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','cancelled','blocked','removed')),
 requested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 finished_at timestamptz,
 PRIMARY KEY(org_id,request_id),
 CHECK((state='pending')=(finished_at IS NULL)),
 CHECK((state='pending')=(session_proof IS NOT NULL))
);
CREATE UNIQUE INDEX one_removal ON project_removals(org_id,project_id) WHERE state='pending';
CREATE INDEX due_removal ON project_removals(requested_at) WHERE state='pending';
CREATE INDEX latest_removal ON project_removals(org_id,project_id,requested_at DESC,request_id DESC);
ALTER TABLE project_removals ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_removals FORCE ROW LEVEL SECURITY;
CREATE POLICY owner_receipt ON project_removals FOR SELECT TO bm_api USING (
 fresh_manager(org_id) AND EXISTS (SELECT FROM memberships m WHERE m.org_id=project_removals.org_id
    AND m.user_id=nullif(current_setting('bm.actor',true),'')::uuid AND m.role='owner'));
GRANT SELECT(org_id,project_id,request_id,requested_at,state) ON project_removals TO bm_api;

CREATE ROLE bm_empty_project NOLOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS
 NOCREATEDB NOCREATEROLE NOREPLICATION;
GRANT USAGE ON SCHEMA public TO bm_empty_project;
GRANT EXECUTE ON FUNCTION fresh_manager TO bm_empty_project;
GRANT SELECT,INSERT,UPDATE(state,finished_at,session_proof) ON project_removals TO bm_empty_project;
CREATE POLICY process_removal ON project_removals TO bm_empty_project USING(true);
GRANT SELECT(org_id,id,version,slug,local_removal),UPDATE(version),DELETE ON projects TO bm_empty_project;
GRANT SELECT(org_id,project_id,version),DELETE ON policy_versions TO bm_empty_project;
GRANT SELECT(org_id,project_id) ON runs,repository_bindings,idempotency_keys TO bm_empty_project;
GRANT SELECT(user_id,digest,revoked_at,authenticated_at,idle_until,expires_at),UPDATE(idle_until)
 ON sessions TO bm_empty_project;
GRANT SELECT(org_id,user_id,role),UPDATE(role) ON memberships TO bm_empty_project;
GRANT INSERT(org_id,actor_id,action,target) ON audit_events TO bm_empty_project;
-- Row lock privileges are column grants to the private function owner.
-- No runtime role may assume it. The lock policies reject actual changes.
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['projects','policy_versions','memberships','runs','repository_bindings','idempotency_keys'] LOOP
   EXECUTE format($p$CREATE POLICY removal_scope ON %I FOR SELECT TO bm_empty_project
     USING (org_id=nullif(current_setting('bm.org',true),'')::uuid)$p$,t);
 END LOOP;
END $$;
CREATE POLICY lock_project ON projects FOR UPDATE TO bm_empty_project
 USING (org_id=nullif(current_setting('bm.org',true),'')::uuid) WITH CHECK(false);
CREATE POLICY lock_actor ON memberships FOR UPDATE TO bm_empty_project
 USING (org_id=nullif(current_setting('bm.org',true),'')::uuid) WITH CHECK(false);
CREATE POLICY remove_project ON projects FOR DELETE TO bm_empty_project USING (
 org_id=nullif(current_setting('bm.org',true),'')::uuid AND slug<>'address-demo');
CREATE POLICY remove_policy ON policy_versions FOR DELETE TO bm_empty_project USING (
 org_id=nullif(current_setting('bm.org',true),'')::uuid AND version=1);
CREATE POLICY removal_audit ON audit_events FOR INSERT TO bm_empty_project WITH CHECK (
 org_id=nullif(current_setting('bm.org',true),'')::uuid AND action IN
 ('project.removal_requested','project.removal_cancelled','project.removal_blocked','project.removed'));

CREATE FUNCTION empty_project(tenant uuid, target_id uuid, expected int, confirmed text)
 RETURNS boolean LANGUAGE sql STABLE SECURITY INVOKER
 SET search_path=pg_catalog,public,pg_temp AS $$
 SELECT confirmed<>'address-demo' AND EXISTS (
   SELECT FROM projects WHERE local_removal AND (org_id,id,version,slug)=(tenant,target_id,expected,confirmed))
 AND EXISTS (SELECT FROM policy_versions WHERE (org_id,project_id,version)=(tenant,target_id,1))
 AND NOT EXISTS (SELECT FROM policy_versions WHERE (org_id,project_id)=(tenant,target_id) AND version>1)
 AND NOT EXISTS (SELECT FROM runs WHERE (org_id,project_id)=(tenant,target_id))
 AND NOT EXISTS (SELECT FROM repository_bindings WHERE (org_id,project_id)=(tenant,target_id))
 AND NOT EXISTS (SELECT FROM idempotency_keys WHERE (org_id,project_id)=(tenant,target_id))
$$;
REVOKE ALL ON FUNCTION empty_project FROM PUBLIC;
GRANT EXECUTE ON FUNCTION empty_project TO bm_empty_project;

-- A restored copy or restarted database must never resume a previously
-- requested deletion. Bind the proof to this database and server lifetime.
CREATE FUNCTION removal_session_proof(session_digest bytea) RETURNS bytea
 LANGUAGE sql STABLE STRICT SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
 SELECT sha256(session_digest || timestamptz_send(pg_postmaster_start_time())
                || convert_to(current_database()::text,'UTF8'))
$$;
REVOKE ALL ON FUNCTION removal_session_proof FROM PUBLIC;
GRANT EXECUTE ON FUNCTION removal_session_proof TO bm_empty_project;

CREATE FUNCTION change_project_removal(tenant uuid,target_id uuid,ticket uuid,expected int,confirmed text,cancel boolean)
 RETURNS text LANGUAGE plpgsql STRICT SECURITY DEFINER SET search_path=pg_catalog,public,pg_temp AS $$
DECLARE
 actor uuid := nullif(current_setting('bm.actor',true),'')::uuid;
 prior project_removals%ROWTYPE;
BEGIN
 IF fresh_manager(tenant) IS NOT TRUE OR NOT EXISTS (
  SELECT FROM memberships WHERE org_id=tenant AND user_id=actor AND role='owner'
 ) THEN RETURN NULL; END IF;
 -- Serialize duplicate admissions, then check a matching receipt even if
 -- the project no longer exists. A retry must never reopen a closed task.
 PERFORM pg_advisory_xact_lock(hashtextextended(tenant::text||target_id::text,27));
 SELECT * INTO prior FROM project_removals WHERE org_id=tenant AND request_id=ticket FOR UPDATE;
 IF FOUND THEN
   IF (prior.project_id,prior.project_version,prior.confirmed_slug)<>(target_id,expected,confirmed)
     OR (NOT cancel AND prior.actor_id<>actor) THEN RETURN NULL; END IF;
   IF NOT cancel OR prior.state<>'pending' THEN RETURN prior.state; END IF;
   UPDATE project_removals SET state='cancelled',finished_at=clock_timestamp(),session_proof=NULL
     WHERE org_id=tenant AND request_id=ticket;
   INSERT INTO audit_events(org_id,actor_id,action,target) VALUES(tenant,actor,'project.removal_cancelled',target_id);
   RETURN 'cancelled';
 END IF;
 IF cancel OR empty_project(tenant,target_id,expected,confirmed) IS NOT TRUE THEN RETURN NULL; END IF;
 INSERT INTO project_removals(org_id,request_id,project_id,actor_id,project_version,confirmed_slug,session_proof)
 VALUES(tenant,ticket,target_id,actor,expected,confirmed,removal_session_proof(decode(current_setting('bm.role_session'),'hex')))
 ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN RETURN NULL; END IF;
 INSERT INTO audit_events(org_id,actor_id,action,target) VALUES(tenant,actor,'project.removal_requested',target_id);
 RETURN 'pending';
END $$;
REVOKE ALL ON FUNCTION change_project_removal FROM PUBLIC;
ALTER FUNCTION change_project_removal OWNER TO bm_empty_project;
GRANT EXECUTE ON FUNCTION change_project_removal TO bm_api;

CREATE FUNCTION process_project_removal() RETURNS text LANGUAGE plpgsql SECURITY DEFINER
 SET search_path=pg_catalog,public,pg_temp AS $$
DECLARE
 job project_removals%ROWTYPE;
 outcome text := 'blocked';
BEGIN
 SELECT * INTO job FROM project_removals
 WHERE state='pending' AND requested_at<=statement_timestamp()-interval '30 seconds'
 ORDER BY requested_at,org_id,request_id LIMIT 1 FOR UPDATE SKIP LOCKED;
 IF NOT FOUND THEN RETURN NULL; END IF;
 PERFORM set_config('bm.org',job.org_id::text,true);
 -- Fail closed on contention with a concurrent logout, edit or admission.
 BEGIN
   PERFORM FROM projects WHERE (org_id,id)=(job.org_id,job.project_id) FOR UPDATE NOWAIT;
   PERFORM FROM memberships WHERE org_id=job.org_id AND user_id=job.actor_id AND role='owner' FOR SHARE NOWAIT;
   IF FOUND AND empty_project(job.org_id,job.project_id,job.project_version,job.confirmed_slug) IS TRUE THEN
     PERFORM FROM sessions WHERE user_id=job.actor_id AND removal_session_proof(digest)=job.session_proof
       AND revoked_at IS NULL AND least(idle_until,expires_at)>clock_timestamp()
       AND authenticated_at>clock_timestamp()-interval '5 minutes' FOR SHARE NOWAIT;
     IF FOUND THEN
       DELETE FROM policy_versions WHERE (org_id,project_id,version)=(job.org_id,job.project_id,1);
       IF NOT FOUND THEN RAISE EXCEPTION 'Initial policy unavailable'; END IF;
       DELETE FROM projects WHERE (org_id,id,version,slug)=(job.org_id,job.project_id,job.project_version,job.confirmed_slug);
       IF NOT FOUND THEN RAISE EXCEPTION 'Target unavailable'; END IF;
       outcome := 'removed';
     END IF;
   END IF;
 EXCEPTION WHEN foreign_key_violation OR lock_not_available THEN
   outcome := 'blocked';
 END;
 UPDATE project_removals SET state=outcome,session_proof=NULL,finished_at=clock_timestamp()
   WHERE org_id=job.org_id AND request_id=job.request_id;
 INSERT INTO audit_events(org_id,actor_id,action,target) VALUES(job.org_id,job.actor_id,
   CASE WHEN outcome='removed' THEN 'project.removed' ELSE 'project.removal_blocked' END,job.project_id);
 RETURN outcome;
END $$;
REVOKE ALL ON FUNCTION process_project_removal FROM PUBLIC;
ALTER FUNCTION process_project_removal OWNER TO bm_empty_project;
GRANT EXECUTE ON FUNCTION process_project_removal TO bm_scheduler;
