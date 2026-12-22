-- Use only the private cluster created by scripts/control-cluster.sh.
-- Every run traverses the real trigger path and emits five ordered events.
SET statement_timeout = '180s';
SET lock_timeout = '3s';
SET timezone = 'UTC';
DO $$
BEGIN
  IF current_database() <> 'branchmind_local' OR current_user <> 'bm_migrate'
     OR current_setting('listen_addresses') <> '' OR EXISTS (SELECT FROM runs)
     OR (SELECT count(*) FROM organizations) <> 2 THEN
    RAISE EXCEPTION 'Expected an empty two-tenant local fixture';
  END IF;
END $$;
SELECT current_setting('server_version') AS postgres,
       current_setting('max_connections') AS connection_limit,
       current_setting('shared_buffers') AS shared_buffers;
SELECT clock_timestamp() AS started, pg_current_wal_insert_lsn() AS initial_lsn \gset

INSERT INTO runs(org_id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest,created_at)
SELECT p.org_id,p.id,m.user_id,repeat('1',40),repeat('2',40),i,60,repeat('a',64),
       timestamp with time zone '2026-01-01 00:00:00+00' + (i/10) * interval '1 second'
FROM projects p JOIN memberships m USING (org_id)
CROSS JOIN generate_series(1,100000) AS i
WHERE m.role='owner' AND p.slug='address-demo';

UPDATE runs SET status='preparing';
UPDATE runs SET status='exploring';
UPDATE runs SET status='finalizing';
UPDATE runs SET status='completed', verdict=CASE WHEN seed % 20=0 THEN 'blocking' ELSE 'pass' END;

INSERT INTO jobs(org_id,run_id,available_at,deadline,fence,done)
SELECT org_id,id,created_at,created_at + interval '60 seconds',1,true FROM runs;
INSERT INTO job_attempts(org_id,run_id,attempt,fence,started_at,ended_at,outcome)
SELECT org_id,id,gen_random_uuid(),1,created_at,created_at+interval '5 seconds','completed' FROM runs;
INSERT INTO reports(org_id,run_id,attempt,report_id,sha256,bytes)
SELECT a.org_id,a.run_id,a.attempt,'fixture-' || a.run_id,sha256('synthetic'::bytea),9
FROM job_attempts a JOIN runs r ON (r.org_id,r.id)=(a.org_id,a.run_id)
WHERE r.verdict='blocking';

DO $$
BEGIN
  IF (SELECT count(*) FROM runs) <> 200000 OR (SELECT count(*) FROM run_events) <> 1000000
     OR (SELECT count(*) FROM reports) <> 10000 THEN
    RAISE EXCEPTION 'Unexpected benchmark population';
  END IF;
END $$;
SELECT round(extract(epoch FROM clock_timestamp() - :'started'::timestamptz),3) AS load_seconds,
       pg_wal_lsn_diff(pg_current_wal_insert_lsn(),:'initial_lsn') AS load_wal_bytes;
VACUUM ANALYZE runs;
VACUUM ANALYZE run_events;
VACUUM ANALYZE jobs;
VACUUM ANALYZE job_attempts;
VACUUM ANALYZE reports;
ANALYZE memberships;
SELECT relname,n_live_tup,n_dead_tup,pg_table_size(relid) AS table_bytes,pg_indexes_size(relid) AS index_bytes
FROM pg_stat_user_tables WHERE relname IN ('runs','run_events','jobs','job_attempts','reports') ORDER BY relname;

-- One in twenty completed runs originated from a synthetic service binding.
-- Use the pre-existing fixture IDs so every comparison has an actual parent.
INSERT INTO repository_bindings(org_id,project_id,installation_id,repository_id,enabled)
SELECT org_id,id,n,n,true FROM (
 SELECT org_id,id,row_number() OVER(ORDER BY org_id) AS n FROM projects
 WHERE slug='address-demo') p;
INSERT INTO webhook_receipts(org_id,project_id,delivery_id,installation_id,repository_id,payload_digest)
SELECT r.org_id,r.project_id,r.id,b.installation_id,b.repository_id,sha256(uuid_send(r.id))
 FROM runs r JOIN repository_bindings b USING(org_id,project_id) WHERE r.seed%20=0;
INSERT INTO github_outbox(org_id,delivery_id,pr_number,event_action,base_sha,head_sha,pr_updated_at,state)
SELECT r.org_id,r.id,1+(r.seed/20)%100,'synchronize',r.base_sha,r.head_sha,r.created_at,'sent'
 FROM runs r WHERE r.seed%20=0;
INSERT INTO github_comparisons(org_id,project_id,delivery_id,run_id,base_deployment,head_deployment,base_digest,head_digest,service_owned)
SELECT org_id,project_id,delivery_id,delivery_id,gen_random_uuid(),gen_random_uuid(),
 'sha256:'||repeat('1',64),'sha256:'||repeat('2',64),true FROM webhook_receipts;
ANALYZE repository_bindings;
ANALYZE webhook_receipts;
ANALYZE github_outbox;
ANALYZE github_comparisons;

-- Representative final projections. Never store user strings or network data.
INSERT INTO exploration_progress(org_id,run_id,attempt,snapshot)
 SELECT p.org_id,p.run_id,p.attempt,jsonb_build_object('transitions',75,'pruned',0,'nodes',graph.nodes)
 FROM reports p CROSS JOIN (
   SELECT jsonb_agg(jsonb_build_object('from',i-1,'action',CASE WHEN i=0 THEN 'start' ELSE 'key' END,
     'difference',i=7) ORDER BY i) AS nodes FROM generate_series(0,7) AS i
 ) graph;
VACUUM ANALYZE exploration_progress;

-- Historical reservations stay present after settlement.
INSERT INTO usage_reservations(org_id,run_id,units,settled_at)
 SELECT org_id,id,budget,created_at+interval '5 seconds' FROM runs;
VACUUM ANALYZE usage_reservations;
