-- Receipt visibility is already restricted to the selected installation,
-- repository and organization. Allow intake to retire pending work only.
GRANT SELECT(base_sha,head_sha) ON github_outbox TO bm_api;
CREATE POLICY supersede_revision ON github_outbox FOR UPDATE TO bm_api USING (
 state='pending' AND current_setting('bm.gh_action',true) IN
    ('opened','reopened','synchronize','ready_for_review')
 AND EXISTS (
   SELECT FROM webhook_receipts prior JOIN webhook_receipts incoming
    USING (org_id,project_id,installation_id,repository_id)
   WHERE (prior.org_id,prior.delivery_id)=(github_outbox.org_id,github_outbox.delivery_id)
    AND incoming.delivery_id=nullif(current_setting('bm.gh_delivery',true),'')::uuid
    AND incoming.delivery_id<>prior.delivery_id)
) WITH CHECK (state='superseded' AND claim_id IS NULL AND lease_until IS NULL);
-- Delayed deliveries must see newer events even after their work settled.
CREATE INDEX github_revision_time ON github_outbox(org_id,pr_number,pr_updated_at DESC)
 INCLUDE (delivery_id) WHERE pr_updated_at IS NOT NULL;

-- A mutable repository binding cannot prove who originally admitted a run.
ALTER TABLE github_comparisons ADD COLUMN service_owned boolean NOT NULL DEFAULT false;
UPDATE github_comparisons c SET service_owned=true
 FROM runs r JOIN audit_events a ON (r.org_id,r.id,r.actor_id)=(a.org_id,a.target,a.actor_id)
 WHERE (c.org_id,c.run_id)=(r.org_id,r.id) AND a.action='github.queued';
ALTER TABLE github_comparisons ALTER COLUMN service_owned SET DEFAULT (current_user='bm_github_admission');
CREATE POLICY manual_origin ON github_comparisons AS RESTRICTIVE FOR INSERT TO bm_scheduler
 WITH CHECK (NOT service_owned);
CREATE POLICY fixture_origin ON github_comparisons AS RESTRICTIVE FOR INSERT TO bm_github_admission
 WITH CHECK (service_owned);

-- Shared by claim, heartbeat, settlement and the coordinator's cancellation
-- sweep. Legacy comparison links may refer to a human's independent run.
CREATE VIEW retired_fixture_runs WITH (security_invoker=true) AS
 SELECT c.org_id,c.run_id
 FROM github_comparisons c JOIN github_outbox g USING(org_id,delivery_id)
 JOIN webhook_receipts w USING(org_id,project_id,delivery_id)
 JOIN repository_bindings b USING(org_id,project_id,installation_id,repository_id)
 JOIN runs r ON (r.org_id,r.project_id,r.id)=(c.org_id,c.project_id,c.run_id)
 WHERE c.service_owned AND (NOT b.enabled OR b.service_actor IS DISTINCT FROM r.actor_id
   OR g.state<>'pending' OR g.deadline<=statement_timestamp());
GRANT SELECT ON retired_fixture_runs TO bm_scheduler;
