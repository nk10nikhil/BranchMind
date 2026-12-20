-- Small synthetic recovery fixture. One completed and one queued run per tenant.
BEGIN;
DO $$
BEGIN
  IF current_database() <> 'branchmind_local' OR current_user <> 'bm_migrate'
     OR current_setting('listen_addresses') <> '' OR EXISTS (SELECT FROM runs)
     OR (SELECT count(*) FROM organizations) <> 2 THEN
    RAISE EXCEPTION 'Expected an empty two-tenant local fixture';
  END IF;
END $$;
INSERT INTO runs(org_id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest)
SELECT p.org_id,p.id,m.user_id,repeat('1',40),repeat('2',40),i,60,repeat('a',64)
FROM projects p JOIN memberships m USING (org_id)
CROSS JOIN generate_series(1,2) i
WHERE m.role='owner' AND p.slug='address-demo';
INSERT INTO jobs(org_id,run_id,deadline,fence,done)
SELECT org_id,id,created_at+interval '60 seconds',(seed=1)::int,seed=1 FROM runs;
INSERT INTO job_attempts(org_id,run_id,attempt,fence,ended_at,outcome)
SELECT org_id,id,gen_random_uuid(),1,clock_timestamp(),'completed' FROM runs WHERE seed=1;
UPDATE runs SET status='preparing' WHERE seed=1;
UPDATE runs SET status='exploring' WHERE seed=1;
UPDATE runs SET status='finalizing' WHERE seed=1;
UPDATE runs SET status='completed',verdict='pass' WHERE seed=1;
INSERT INTO reports(org_id,run_id,attempt,report_id,sha256,bytes)
SELECT org_id,run_id,attempt,'fixture-'||run_id,decode(:'checksum','hex'),:size
FROM job_attempts;
INSERT INTO usage_reservations(org_id,run_id,units,settled_at)
SELECT org_id,id,budget,CASE WHEN seed=1 THEN clock_timestamp() END FROM runs;
INSERT INTO usage_ledger(org_id,run_id,attempt,units)
SELECT org_id,run_id,attempt,5 FROM job_attempts;
UPDATE quotas SET reserved=60, used=5;
INSERT INTO outbox(org_id,run_id,topic)
SELECT org_id,id,status FROM runs;
COMMIT;
