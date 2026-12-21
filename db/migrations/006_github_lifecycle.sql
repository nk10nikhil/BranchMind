-- An installation can cover several projects and organizations. Keep a receipt
-- per affected organization without copying the provider payload or credentials.
-- PRs retain the full composite binding FK. Installation events never point
-- at a single repository. Both use the same tenant and delivery ID namespace.
ALTER TABLE webhook_receipts
 ADD FOREIGN KEY (org_id) REFERENCES organizations,
 ADD COLUMN installation_action text CHECK(installation_action IN ('suspend','deleted')),
 ALTER COLUMN project_id DROP NOT NULL,
 ALTER COLUMN repository_id DROP NOT NULL,
 ADD CONSTRAINT receipt_kind CHECK(
  installation_id>0 AND
  ((installation_action IS NULL AND project_id IS NOT NULL AND repository_id IS NOT NULL) OR
   (installation_action IS NOT NULL AND project_id IS NULL AND repository_id IS NULL))
 );
CREATE INDEX github_receipt_digest ON webhook_receipts(org_id,installation_id,payload_digest);

-- Revocation must cover even repositories omitted from the webhook body.
-- This additional scope is unavailable during normal PR intake.
CREATE POLICY lifecycle_lookup ON repository_bindings FOR SELECT TO bm_api USING (
  installation_id=nullif(current_setting('bm.installation',true),'')::bigint AND
  current_setting('bm.gh_action',true) IN ('suspend','deleted')
);
CREATE POLICY installation_event ON webhook_receipts TO bm_api USING (
  installation_action IS NOT NULL AND
  org_id=nullif(current_setting('bm.org',true),'')::uuid AND
  installation_id=nullif(current_setting('bm.installation',true),'')::bigint AND
  current_setting('bm.gh_action',true) IN ('suspend','deleted') AND
  EXISTS (SELECT FROM repository_bindings b WHERE
    (b.org_id,b.installation_id)=(webhook_receipts.org_id,webhook_receipts.installation_id))
);
CREATE POLICY disable_only ON repository_bindings FOR UPDATE TO bm_api USING (
  enabled AND org_id=nullif(current_setting('bm.org',true),'')::uuid AND
  EXISTS (SELECT FROM webhook_receipts i WHERE
    (i.org_id,i.installation_id)=(repository_bindings.org_id,repository_bindings.installation_id) AND
    i.delivery_id=nullif(current_setting('bm.gh_delivery',true),'')::uuid AND
    i.installation_action=current_setting('bm.gh_action',true))
) WITH CHECK (NOT enabled AND org_id=nullif(current_setting('bm.org',true),'')::uuid);
-- An installation receipt cannot create a PR job. Disallow writing a PR
-- receipt from the wider installation lookup scope.
CREATE POLICY receipt_scope ON webhook_receipts AS RESTRICTIVE FOR INSERT TO bm_api WITH CHECK (
  CASE WHEN installation_action IS NULL THEN
    nullif(current_setting('bm.repository',true),'')::bigint=repository_id
    AND EXISTS(SELECT FROM repository_bindings b WHERE b.enabled AND
      (b.org_id,b.project_id,b.installation_id,b.repository_id)=
      (webhook_receipts.org_id,webhook_receipts.project_id,webhook_receipts.installation_id,webhook_receipts.repository_id))
  ELSE installation_action=current_setting('bm.gh_action',true) END
);
CREATE POLICY pr_work ON github_outbox AS RESTRICTIVE FOR INSERT TO bm_api WITH CHECK (
  EXISTS (SELECT FROM webhook_receipts w WHERE w.installation_action IS NULL AND
   (w.org_id,w.delivery_id)=(github_outbox.org_id,github_outbox.delivery_id))
);
GRANT UPDATE(enabled) ON repository_bindings TO bm_api;

-- The provider timestamp, when available, keeps a late close from cancelling
-- a more recent reopen. Missing timestamps cannot supersede a recorded close.
ALTER TABLE github_outbox ADD COLUMN pr_updated_at timestamptz;
CREATE INDEX github_pr_time ON github_outbox(org_id,pr_number,pr_updated_at DESC)
 WHERE event_action='closed' OR state='pending';
CREATE INDEX github_binding_receipts ON webhook_receipts(org_id,installation_id,repository_id,delivery_id);
CREATE POLICY scoped_work ON github_outbox FOR SELECT TO bm_api USING (
  EXISTS (SELECT FROM webhook_receipts w WHERE
   (w.org_id,w.delivery_id)=(github_outbox.org_id,github_outbox.delivery_id))
);
CREATE POLICY invalidate_work ON github_outbox FOR UPDATE TO bm_api USING (
  state='pending' AND current_setting('bm.gh_action',true) IN ('suspend','deleted','closed') AND
  EXISTS (SELECT FROM webhook_receipts w WHERE
   (w.org_id,w.delivery_id)=(github_outbox.org_id,github_outbox.delivery_id))
) WITH CHECK (state='superseded' AND claim_id IS NULL AND lease_until IS NULL);
GRANT SELECT(org_id,delivery_id,pr_number,event_action,pr_updated_at,state),
 UPDATE(claim_id,lease_until,state) ON github_outbox TO bm_api;
