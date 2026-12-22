-- One bounded projection per run. The current fence controls visibility.
CREATE TABLE exploration_progress (
 org_id uuid,run_id uuid,attempt uuid NOT NULL,
 snapshot jsonb NOT NULL CHECK(jsonb_typeof(snapshot)='object' AND octet_length(snapshot::text)<=24576),
 recorded_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 PRIMARY KEY(org_id,run_id),FOREIGN KEY(org_id,run_id,attempt) REFERENCES job_attempts
);
ALTER TABLE exploration_progress ENABLE ROW LEVEL SECURITY;
ALTER TABLE exploration_progress FORCE ROW LEVEL SECURITY;
CREATE POLICY scheduler_progress ON exploration_progress TO bm_scheduler USING (true);
CREATE POLICY observe_progress ON exploration_progress FOR SELECT TO bm_api USING (
 org_id=nullif(current_setting('bm.org',true),'')::uuid
 AND EXISTS(SELECT FROM memberships m WHERE m.org_id=exploration_progress.org_id
    AND m.role IN ('owner','admin','engineer','reviewer'))
 AND recorded_at+interval '7 days'>statement_timestamp()
 AND NOT EXISTS(SELECT FROM reports p WHERE (p.org_id,p.run_id)=(exploration_progress.org_id,exploration_progress.run_id)
    AND p.expires_at<=statement_timestamp()));
GRANT SELECT ON exploration_progress TO bm_api,bm_scheduler;
GRANT INSERT(org_id,run_id,attempt,snapshot),UPDATE(attempt,snapshot,recorded_at)
 ON exploration_progress TO bm_scheduler;

CREATE INDEX progress_expiry ON exploration_progress(recorded_at);
CREATE POLICY expired_progress ON exploration_progress AS RESTRICTIVE FOR DELETE TO bm_scheduler
 USING (recorded_at<=statement_timestamp()-interval '7 days');
GRANT DELETE ON exploration_progress TO bm_scheduler;
