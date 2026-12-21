-- Pre-lifecycle hook rows. This private rehearsal never runs an outbox consumer.
BEGIN;
DO $$
BEGIN
  IF current_database() <> 'branchmind_local' OR current_user <> 'bm_migrate'
     OR current_setting('listen_addresses') <> ''
     OR (SELECT count(*) FROM schema_versions) <> 5
     OR (SELECT count(*) FROM reports) <> 2
     OR EXISTS (SELECT FROM repository_bindings) THEN
    RAISE EXCEPTION 'Expected disposable prior-release schema';
  END IF;
END $$;
INSERT INTO repository_bindings(org_id,project_id,installation_id,repository_id,enabled)
SELECT org_id,id,17,row_number() OVER (ORDER BY org_id),true FROM projects;
INSERT INTO webhook_receipts(org_id,project_id,delivery_id,installation_id,repository_id,payload_digest)
SELECT org_id,project_id,gen_random_uuid(),installation_id,repository_id,sha256('synthetic'::bytea)
FROM repository_bindings;
INSERT INTO github_outbox(org_id,delivery_id,pr_number,event_action,base_sha,head_sha,attempts,claim_id,lease_until)
SELECT org_id,delivery_id,19,'opened',repeat('a',40),repeat('b',40),1,gen_random_uuid(),now()+interval '2 minutes'
FROM webhook_receipts;
COMMIT;
