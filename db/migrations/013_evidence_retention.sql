-- Opt in newly generated JSON-only worker reports at publication. Old
-- reports have no trusted sidecar digests and must never be auto-enrolled.
CREATE TABLE deletion_tasks (
 org_id uuid,run_id uuid,
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','deleted','quarantined')),
 attempts smallint NOT NULL DEFAULT 0 CHECK(attempts BETWEEN 0 AND 3),
 available_at timestamptz NOT NULL DEFAULT statement_timestamp()+interval '7 days',
 finished_at timestamptz,
 CHECK((state='pending')=(finished_at IS NULL)),
 PRIMARY KEY(org_id,run_id), FOREIGN KEY(org_id,run_id) REFERENCES reports
);
CREATE INDEX due_deletions ON deletion_tasks(available_at) WHERE state='pending';
ALTER TABLE deletion_tasks ENABLE ROW LEVEL SECURITY;
ALTER TABLE deletion_tasks FORCE ROW LEVEL SECURITY;
CREATE POLICY retention_list ON deletion_tasks FOR SELECT TO bm_scheduler USING(true);
CREATE POLICY retention_insert ON deletion_tasks FOR INSERT TO bm_scheduler WITH CHECK(state='pending' AND attempts=0);
CREATE POLICY retention_settle ON deletion_tasks FOR UPDATE TO bm_scheduler USING(state='pending' AND available_at<=statement_timestamp()) WITH CHECK(true);
CREATE POLICY retention_directory ON deletion_tasks FOR SELECT TO bm_api USING (
 org_id=nullif(current_setting('bm.org',true),'')::uuid
 AND EXISTS(SELECT FROM memberships m WHERE m.org_id=deletion_tasks.org_id AND m.role IN ('owner','admin'))
);
GRANT SELECT ON deletion_tasks TO bm_api,bm_scheduler;
GRANT INSERT(org_id,run_id),UPDATE(state,attempts,available_at,finished_at) ON deletion_tasks TO bm_scheduler;
CREATE POLICY expired_report ON reports FOR SELECT TO bm_scheduler USING (
 expires_at<=statement_timestamp() AND EXISTS(SELECT FROM deletion_tasks t
 WHERE (t.org_id,t.run_id)=(reports.org_id,reports.run_id) AND t.state='pending')
);
GRANT SELECT(bytes) ON reports TO bm_scheduler;
