-- A deployment pair must be bound to a queued comparison before it runs.
-- Never infer a Check's report from a URL or caller-provided verdict.
ALTER TABLE runs ADD UNIQUE (org_id,project_id,id);
ALTER TABLE webhook_receipts ADD UNIQUE (org_id,project_id,delivery_id);
CREATE TABLE github_comparisons (
  org_id uuid, project_id uuid NOT NULL, delivery_id uuid, run_id uuid NOT NULL,
  base_deployment uuid NOT NULL, head_deployment uuid NOT NULL,
  base_digest text NOT NULL CHECK(base_digest ~ '^sha256:[0-9a-f]{64}$'),
  head_digest text NOT NULL CHECK(head_digest ~ '^sha256:[0-9a-f]{64}$'),
  CHECK(base_deployment<>head_deployment),
  PRIMARY KEY(org_id,delivery_id), UNIQUE(org_id,run_id),
  FOREIGN KEY(org_id,project_id,run_id) REFERENCES runs(org_id,project_id,id),
  FOREIGN KEY(org_id,project_id,delivery_id) REFERENCES webhook_receipts(org_id,project_id,delivery_id)
);
ALTER TABLE github_comparisons ENABLE ROW LEVEL SECURITY;
ALTER TABLE github_comparisons FORCE ROW LEVEL SECURITY;
CREATE POLICY delivery_read ON github_comparisons FOR SELECT TO bm_scheduler USING (true);
CREATE POLICY delivery_bind ON github_comparisons FOR INSERT TO bm_scheduler WITH CHECK (
 EXISTS(SELECT FROM runs r JOIN github_outbox g USING(org_id)
 JOIN webhook_receipts w USING(org_id,delivery_id)
 JOIN repository_bindings b ON (b.org_id,b.project_id,b.repository_id,b.installation_id)=
 (w.org_id,w.project_id,w.repository_id,w.installation_id)
 WHERE (r.org_id,r.id,g.delivery_id)=(github_comparisons.org_id,github_comparisons.run_id,github_comparisons.delivery_id)
 AND (r.project_id,r.base_sha,r.head_sha)=(w.project_id,g.base_sha,g.head_sha)
 AND r.status='queued' AND g.state='pending' AND g.lease_until>statement_timestamp()
 AND g.claim_id=nullif(current_setting('bm.claim',true),'')::uuid AND b.enabled)
);
GRANT INSERT, SELECT ON github_comparisons TO bm_scheduler;
CREATE POLICY check_evidence ON reports FOR SELECT TO bm_scheduler USING (
 EXISTS(SELECT FROM github_comparisons c JOIN github_outbox g USING(org_id,delivery_id)
 WHERE (c.org_id,c.run_id)=(reports.org_id,reports.run_id)
 AND g.state='pending' AND g.lease_until>statement_timestamp())
);
