ALTER TABLE github_outbox ADD COLUMN claim_id uuid, ADD COLUMN lease_until timestamptz,
  ADD CONSTRAINT github_claim_pair CHECK ((claim_id IS NULL)=(lease_until IS NULL));
CREATE POLICY dispatch ON github_outbox TO bm_scheduler USING (true);
CREATE POLICY route_receipt ON webhook_receipts FOR SELECT TO bm_scheduler USING (true);
CREATE POLICY route_binding ON repository_bindings FOR SELECT TO bm_scheduler USING (true);
GRANT SELECT ON github_outbox,webhook_receipts,repository_bindings TO bm_scheduler;
GRANT UPDATE(claim_id,lease_until,state,attempts,available_at) ON github_outbox TO bm_scheduler;
