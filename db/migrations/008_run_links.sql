-- Retries use a fresh discovery run. A replay always names one confirmed,
-- attested observation on its exact original run.
ALTER TABLE findings ADD UNIQUE (org_id, run_id, id);
CREATE TABLE run_links (
  org_id uuid, run_id uuid, source_run_id uuid NOT NULL, source_finding_id uuid,
  CHECK (run_id <> source_run_id),
  PRIMARY KEY (org_id,run_id),
  FOREIGN KEY (org_id,run_id) REFERENCES runs,
  FOREIGN KEY (org_id,source_run_id) REFERENCES runs,
  FOREIGN KEY (org_id,source_run_id,source_finding_id) REFERENCES findings(org_id,run_id,id)
);
CREATE INDEX linked_sources ON run_links(org_id,source_run_id);
ALTER TABLE run_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE run_links FORCE ROW LEVEL SECURITY;
CREATE POLICY read_links ON run_links FOR SELECT TO bm_api USING (
 org_id = nullif(current_setting('bm.org',true),'')::uuid
 AND EXISTS (SELECT FROM memberships m WHERE m.org_id=run_links.org_id));
CREATE POLICY link ON run_links FOR INSERT TO bm_api WITH CHECK (
 org_id = nullif(current_setting('bm.org',true),'')::uuid
 AND EXISTS (SELECT FROM memberships m WHERE m.org_id=run_links.org_id
    AND m.role IN ('owner','admin','engineer'))
 AND EXISTS (SELECT FROM runs child JOIN runs parent USING(org_id,project_id,policy_version,base_sha,head_sha,seed,budget)
   WHERE child.org_id=run_links.org_id AND child.id=run_links.run_id AND parent.id=run_links.source_run_id
     AND child.status='queued' AND child.actor_id=nullif(current_setting('bm.actor',true),'')::uuid
     AND parent.status IN ('completed','cancelled','failed','timed_out')));
CREATE POLICY claim ON run_links FOR SELECT TO bm_scheduler USING (true);
CREATE POLICY replay_source ON reports FOR SELECT TO bm_scheduler USING (
 EXISTS(SELECT FROM run_links l JOIN jobs j USING(org_id,run_id)
  WHERE (l.org_id,l.source_run_id)=(reports.org_id,reports.run_id)
    AND l.source_finding_id IS NOT NULL AND NOT j.done AND j.lease_until>statement_timestamp()));
GRANT SELECT, INSERT ON run_links TO bm_api;
GRANT SELECT ON run_links TO bm_scheduler;
GRANT SELECT(org_id,run_id,report_id,sha256,expires_at) ON reports TO bm_scheduler;
