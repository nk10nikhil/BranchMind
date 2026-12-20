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
