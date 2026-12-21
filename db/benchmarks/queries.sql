SET statement_timeout = '5s';
SET lock_timeout = '2s';
SELECT p.org_id AS org, p.id AS project, u.id AS actor, r.id AS run, r.created_at AS stamp
FROM projects p JOIN organizations o ON p.org_id=o.id
JOIN runs r ON (r.org_id,r.project_id)=(p.org_id,p.id)
CROSS JOIN users u
WHERE o.name='Atlas' AND u.name='alice' AND p.slug='address-demo' AND r.seed=10000 \gset
BEGIN READ ONLY;
SET LOCAL ROLE bm_api;
SET LOCAL bm.actor = :'actor';
SET LOCAL bm.org = :'org';
\echo History after a deep cursor
EXPLAIN (ANALYZE,BUFFERS,COSTS,FORMAT TEXT)
SELECT r.id,r.project_id,r.status,r.verdict,r.base_sha,r.head_sha,r.seed,r.budget,r.created_at,coalesce(p.report_id,'')
FROM runs r LEFT JOIN reports p ON p.org_id=r.org_id AND p.run_id=r.id AND p.expires_at>now()
WHERE r.org_id=:'org' AND r.project_id=:'project' AND (r.created_at,r.id)<(:'stamp',:'run')
ORDER BY r.created_at DESC,r.id DESC LIMIT 26;
\echo Blocking verdict with author and UTC date
EXPLAIN (ANALYZE,BUFFERS,COSTS,FORMAT TEXT)
SELECT r.id FROM runs r WHERE r.org_id=:'org' AND r.project_id=:'project'
 AND r.verdict='blocking' AND r.actor_id=(SELECT id FROM users WHERE name='alice')
 AND r.created_at>='2026-01-01T00:00:00Z' AND r.created_at<'2026-01-02T00:00:00Z'
ORDER BY r.created_at DESC,r.id DESC LIMIT 16;
\echo Absent literal history search
EXPLAIN (ANALYZE,BUFFERS,COSTS,FORMAT TEXT)
SELECT r.id FROM runs r WHERE r.org_id=:'org' AND r.project_id=:'project'
 AND (strpos(r.id::text,'missing')>0 OR strpos(r.base_sha,'missing')>0 OR strpos(r.head_sha,'missing')>0
   OR strpos(r.seed::text,'missing')>0 OR strpos(r.status,'missing')>0 OR strpos(r.verdict,'missing')>0)
ORDER BY r.created_at DESC,r.id DESC LIMIT 16;
\echo Events after sequence two
EXPLAIN (ANALYZE,BUFFERS,COSTS,FORMAT TEXT)
SELECT seq,status,created_at FROM run_events WHERE org_id=:'org' AND run_id=:'run' AND seq>2 ORDER BY seq LIMIT 100;
ROLLBACK;
BEGIN;
SET LOCAL ROLE bm_scheduler;
\echo Recovery sweep with no active leases
EXPLAIN (ANALYZE,BUFFERS,COSTS,FORMAT TEXT)
SELECT org_id,run_id,coalesce(attempt::text,''),fence,deadline<=clock_timestamp()
FROM jobs WHERE NOT done AND (deadline<=clock_timestamp() OR lease_until<=clock_timestamp())
ORDER BY deadline,run_id LIMIT 1 FOR UPDATE SKIP LOCKED;
ROLLBACK;

BEGIN;
SET LOCAL ROLE bm_scheduler;
\echo Retired service jobs among 10000 linked deliveries and 200000 settled jobs
EXPLAIN (ANALYZE,BUFFERS,COSTS,FORMAT TEXT)
SELECT j.org_id,j.run_id FROM jobs j JOIN retired_fixture_runs USING(org_id,run_id)
 WHERE NOT j.done ORDER BY j.deadline,j.run_id LIMIT 1 FOR UPDATE OF j SKIP LOCKED;
\echo One retired comparison by run ID
EXPLAIN (ANALYZE,BUFFERS,COSTS,FORMAT TEXT)
SELECT EXISTS(SELECT FROM retired_fixture_runs WHERE org_id=:'org' AND run_id=:'run');
ROLLBACK;
