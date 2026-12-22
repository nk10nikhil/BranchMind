-- A single read-only attempt may recover an ambiguous final PATCH. Intake
-- cannot set this flag, and the scheduler cannot remove it or extend time.
ALTER TABLE github_outbox ADD COLUMN reconcile_requested_at timestamptz,
 ADD CONSTRAINT bounded_reconciliation CHECK (reconcile_requested_at IS NULL OR
  (attempts IN (4,5) AND deadline=reconcile_requested_at+interval '90 seconds'));
REVOKE INSERT ON github_outbox FROM bm_api;
GRANT INSERT(org_id,delivery_id,pr_number,event_action,base_sha,head_sha,pr_updated_at,state)
 ON github_outbox TO bm_api;

CREATE ROLE bm_check_recovery NOLOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS
 NOCREATEDB NOCREATEROLE NOREPLICATION;
GRANT USAGE ON SCHEMA public TO bm_check_recovery;
GRANT EXECUTE ON FUNCTION fresh_manager TO bm_check_recovery;
GRANT SELECT(user_id,digest,idle_until,expires_at,revoked_at,authenticated_at)
 ON sessions TO bm_check_recovery;
GRANT SELECT(org_id,user_id,role) ON memberships TO bm_check_recovery;
GRANT SELECT ON github_outbox,github_comparisons,repository_bindings TO bm_check_recovery;
GRANT SELECT(org_id,delivery_id,project_id,installation_id,repository_id,received_at)
 ON webhook_receipts TO bm_check_recovery;
GRANT SELECT(org_id,delivery_id) ON check_publications TO bm_check_recovery;
GRANT SELECT(org_id,project_id,id,status,actor_id,base_sha,head_sha) ON runs TO bm_check_recovery;
GRANT UPDATE(state,attempts,available_at,deadline,reconcile_requested_at) ON github_outbox TO bm_check_recovery;
GRANT INSERT(org_id,actor_id,action,target) ON audit_events TO bm_check_recovery;
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['memberships','github_outbox','github_comparisons',
   'repository_bindings','webhook_receipts','check_publications','runs','audit_events'] LOOP
   EXECUTE format($p$CREATE POLICY recovery_scope ON %I TO bm_check_recovery
     USING (org_id=nullif(current_setting('bm.org',true),'')::uuid)$p$,t);
 END LOOP;
END $$;

CREATE FUNCTION request_check_reconciliation(delivery uuid, expected_head text)
 RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER STRICT
 SET search_path=pg_catalog,public,pg_temp AS $$
DECLARE
 tenant uuid := nullif(current_setting('bm.org',true),'')::uuid;
 actor uuid := nullif(current_setting('bm.actor',true),'')::uuid;
 installation bigint;
 repo bigint;
 pr integer;
 requested timestamptz;
BEGIN
 IF fresh_manager(tenant) IS NOT TRUE OR NOT EXISTS (
   SELECT FROM memberships WHERE org_id=tenant AND user_id=actor AND role='owner'
 ) THEN RETURN false; END IF;

 SELECT w.installation_id,w.repository_id,g.pr_number INTO installation,repo,pr
 FROM webhook_receipts w JOIN github_outbox g USING(org_id,delivery_id)
 WHERE (w.org_id,w.delivery_id)=(tenant,delivery);
 IF NOT FOUND THEN RETURN false; END IF;
 -- Same lock order and keys as webhook intake. Recheck after waiting.
 PERFORM pg_advisory_xact_lock_shared(-installation);
 PERFORM pg_advisory_xact_lock(hashtext(repo::text),pr);
 requested := clock_timestamp();
 UPDATE github_outbox g SET reconcile_requested_at=requested,available_at=requested,
   deadline=requested+interval '90 seconds',state='pending',attempts=4
 FROM webhook_receipts w JOIN repository_bindings b USING(org_id,project_id,installation_id,repository_id)
 JOIN github_comparisons c USING(org_id,project_id,delivery_id)
 JOIN check_publications p USING(org_id,delivery_id)
 JOIN runs r ON (r.org_id,r.project_id,r.id)=(c.org_id,c.project_id,c.run_id)
 WHERE (g.org_id,g.delivery_id)=(tenant,delivery) AND (w.org_id,w.delivery_id)=(tenant,delivery)
   AND g.state='dead' AND g.attempts=5 AND g.claim_id IS NULL AND g.reconcile_requested_at IS NULL
   AND g.head_sha=expected_head AND g.event_action<>'closed' AND g.pr_updated_at IS NOT NULL
   AND w.received_at>requested-interval '24 hours' AND b.enabled AND b.service_actor=r.actor_id
   AND c.service_owned AND r.status='completed' AND (r.base_sha,r.head_sha)=(g.base_sha,g.head_sha)
   AND NOT EXISTS (
     SELECT FROM github_outbox later JOIN webhook_receipts receipt USING(org_id,delivery_id)
     WHERE (later.org_id,receipt.installation_id,receipt.repository_id,later.pr_number)=(tenant,installation,repo,pr)
       AND later.delivery_id<>delivery
       AND (later.pr_updated_at IS NULL OR later.pr_updated_at>=g.pr_updated_at)
       AND (later.event_action='closed' OR (later.base_sha,later.head_sha)<>(g.base_sha,g.head_sha)));
 IF NOT FOUND THEN RETURN false; END IF;
 INSERT INTO audit_events(org_id,actor_id,action,target) VALUES(tenant,actor,'github.recheck',delivery);
 RETURN true;
END $$;
REVOKE ALL ON FUNCTION request_check_reconciliation FROM PUBLIC;
ALTER FUNCTION request_check_reconciliation OWNER TO bm_check_recovery;
GRANT EXECUTE ON FUNCTION request_check_reconciliation TO bm_api;
