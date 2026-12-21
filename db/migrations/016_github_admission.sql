-- Operator opt-in per synthetic repository. A service user has no login
-- identity and is never inferred from the PR author or a tenant owner.
ALTER TABLE repository_bindings ADD COLUMN service_actor uuid UNIQUE REFERENCES users(id);
CREATE POLICY no_manual_binding ON github_comparisons AS RESTRICTIVE FOR INSERT TO bm_scheduler
 WITH CHECK (NOT EXISTS (
   SELECT FROM webhook_receipts w JOIN repository_bindings b
    USING(org_id,project_id,installation_id,repository_id)
   WHERE (w.org_id,w.delivery_id)=(github_comparisons.org_id,github_comparisons.delivery_id)
     AND b.service_actor IS NOT NULL));

-- Keep scheduler privileges unchanged except for one fenced operation. This
-- role has no members and does not own tables. A function invocation cannot
-- select an actor, supply a verdict, edit evidence or choose a larger budget.
CREATE ROLE bm_github_admission NOLOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS
 NOCREATEDB NOCREATEROLE NOREPLICATION;
GRANT USAGE ON SCHEMA public TO bm_github_admission;
GRANT SELECT ON github_outbox,webhook_receipts,repository_bindings,policy_versions,
 github_comparisons TO bm_github_admission;
GRANT SELECT(user_id) ON identities,memberships TO bm_github_admission;
-- Reject service users associated with any tenant, even if their last
-- interactive identity was removed. Only the function owner sees these IDs.
CREATE POLICY service_user_guard ON memberships FOR SELECT TO bm_github_admission USING (true);
GRANT UPDATE(lease_until) ON github_outbox TO bm_github_admission; -- FOR UPDATE
GRANT SELECT(org_id,used,reserved,max_units),UPDATE(reserved) ON quotas TO bm_github_admission;
GRANT INSERT ON runs,run_events,jobs,usage_reservations,outbox,audit_events,
 github_comparisons TO bm_github_admission;
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['github_outbox','webhook_receipts','repository_bindings',
   'policy_versions','github_comparisons','quotas','runs','run_events','jobs',
   'usage_reservations','outbox','audit_events'] LOOP
   EXECUTE format($p$CREATE POLICY admitted_org ON %I TO bm_github_admission
     USING (org_id=nullif(current_setting('bm.org',true),'')::uuid)$p$,t);
 END LOOP;
END $$;

-- Synthetic revisions are 40-character prefixes of the bundled document
-- checksums. Never interpret these as Git commit IDs for external projects.
CREATE FUNCTION queue_github_fixture(
 tenant uuid, project uuid, delivery uuid, claim uuid, installation bigint, repo bigint,
 pr integer, base_deploy uuid, head_deploy uuid, base_sum text, head_sum text
) RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER STRICT
 SET search_path=pg_catalog,public,pg_temp
 SET "bm.org"=''
AS $$
DECLARE
 actor uuid;
 expires timestamptz;
 budget_seconds integer;
 revision integer;
 prior uuid;
 result uuid := gen_random_uuid();
 base text := substr(base_sum,8,40);
 head text := substr(head_sum,8,40);
 config text;
BEGIN
 IF base_deploy=head_deploy OR base=head OR
    base_sum !~ '^sha256:[a-f0-9]{64}$' OR head_sum !~ '^sha256:[a-f0-9]{64}$' THEN
    RETURN NULL;
 END IF;
 PERFORM set_config('bm.org',tenant::text,true);
 -- Same lock order as installation revocation and policy updates.
 PERFORM pg_advisory_xact_lock_shared(-installation);
 PERFORM pg_advisory_xact_lock_shared(hashtextextended('bm.policy:'||project::text,0));
 SELECT b.service_actor, g.deadline INTO actor, expires
 FROM github_outbox g JOIN webhook_receipts w USING(org_id,delivery_id)
 JOIN repository_bindings b USING(org_id,project_id,installation_id,repository_id)
 WHERE (g.org_id,g.delivery_id,g.claim_id)=(tenant,delivery,claim)
   AND (w.project_id,w.installation_id,w.repository_id)=(project,installation,repo)
   AND (g.pr_number,g.base_sha,g.head_sha)=(pr,base,head)
   AND g.event_action<>'closed' AND g.state='pending' AND b.enabled
   AND g.lease_until>clock_timestamp() AND g.deadline>clock_timestamp()
   AND b.service_actor IS NOT NULL AND NOT EXISTS (
     SELECT FROM identities i WHERE i.user_id=b.service_actor)
   AND NOT EXISTS (SELECT FROM memberships m WHERE m.user_id=b.service_actor)
 FOR UPDATE OF g;
 IF NOT FOUND THEN RETURN NULL; END IF;

 -- Locking the outbox row serializes concurrent callers and reclaim.
 SELECT c.run_id INTO prior FROM github_comparisons c
 WHERE (c.org_id,c.delivery_id,c.base_deployment,c.head_deployment,c.base_digest,c.head_digest)
  =(tenant,delivery,base_deploy,head_deploy,base_sum,head_sum);
 IF FOUND THEN RETURN prior; END IF;
 IF EXISTS (SELECT FROM github_comparisons c WHERE (c.org_id,c.delivery_id)=(tenant,delivery))
 THEN RETURN NULL; END IF;

 SELECT p.version,least(p.budget_cap,90) INTO revision,budget_seconds FROM policy_versions p
 WHERE (p.org_id,p.project_id)=(tenant,project) ORDER BY p.version DESC LIMIT 1;
 IF NOT FOUND OR expires<=clock_timestamp()+make_interval(secs=>budget_seconds+30)
 THEN RETURN NULL; END IF;
 UPDATE quotas SET reserved=reserved+budget_seconds
 WHERE org_id=tenant AND max_units-used-reserved>=budget_seconds;
 IF NOT FOUND THEN RETURN NULL; END IF;

 config:=encode(sha256(convert_to(jsonb_build_array('github-fixture-v1','address-v1',
   project,revision,42,budget_seconds,base_deploy,head_deploy,base_sum,head_sum)::text,'UTF8')),'hex');
 INSERT INTO runs(org_id,id,project_id,actor_id,policy_version,base_sha,head_sha,seed,budget,config_digest)
   VALUES(tenant,result,project,actor,revision,base,head,42,budget_seconds,config);
 INSERT INTO github_comparisons(org_id,project_id,delivery_id,run_id,base_deployment,head_deployment,base_digest,head_digest)
   VALUES(tenant,project,delivery,result,base_deploy,head_deploy,base_sum,head_sum);
 INSERT INTO jobs(org_id,run_id,deadline)
   VALUES(tenant,result,clock_timestamp()+make_interval(secs=>budget_seconds));
 INSERT INTO usage_reservations(org_id,run_id,units) VALUES(tenant,result,budget_seconds);
 INSERT INTO outbox(org_id,run_id,topic) VALUES(tenant,result,'queued');
 INSERT INTO audit_events(org_id,actor_id,action,target) VALUES(tenant,actor,'github.queued',result);
 -- A quota lock wait or trigger must never allow an expired claim to commit.
 IF NOT EXISTS (SELECT FROM github_outbox WHERE org_id=tenant AND delivery_id=delivery
   AND lease_until>clock_timestamp() AND deadline>clock_timestamp()) THEN
   RAISE EXCEPTION 'expired GitHub lease' USING ERRCODE='BM001';
 END IF;
 RETURN result;
END $$;
REVOKE ALL ON FUNCTION queue_github_fixture FROM PUBLIC;
ALTER FUNCTION queue_github_fixture OWNER TO bm_github_admission;
GRANT EXECUTE ON FUNCTION queue_github_fixture TO bm_scheduler;
