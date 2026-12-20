-- Bootstrap bindings must be provisioned through a trusted operator.
CREATE TABLE repository_bindings (
 org_id uuid NOT NULL, project_id uuid NOT NULL, installation_id bigint NOT NULL CHECK(installation_id>0),
 repository_id bigint NOT NULL CHECK(repository_id>0), enabled boolean NOT NULL DEFAULT false,
 PRIMARY KEY(org_id,project_id,installation_id,repository_id),
 UNIQUE(installation_id,repository_id), FOREIGN KEY(org_id,project_id) REFERENCES projects
);
CREATE TABLE webhook_receipts (
 org_id uuid, project_id uuid NOT NULL, delivery_id uuid, installation_id bigint NOT NULL, repository_id bigint NOT NULL,
 payload_digest bytea NOT NULL CHECK(octet_length(payload_digest)=32), received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,delivery_id),
 FOREIGN KEY(org_id,project_id,installation_id,repository_id) REFERENCES repository_bindings
);
CREATE TABLE github_outbox (
 org_id uuid,delivery_id uuid,pr_number integer NOT NULL CHECK(pr_number>0),
 event_action text NOT NULL CHECK(event_action IN ('opened','reopened','ready_for_review','synchronize','closed')),
 base_sha text NOT NULL CHECK(base_sha ~ '^[a-f0-9]{40}$'),head_sha text NOT NULL CHECK(head_sha ~ '^[a-f0-9]{40}$'),
 available_at timestamptz NOT NULL DEFAULT clock_timestamp(),deadline timestamptz NOT NULL DEFAULT clock_timestamp()+interval '10 minutes',
 attempts smallint NOT NULL DEFAULT 0 CHECK(attempts BETWEEN 0 AND 5),
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','sent','superseded','dead')),
 PRIMARY KEY(org_id,delivery_id),FOREIGN KEY(org_id,delivery_id) REFERENCES webhook_receipts
);
CREATE INDEX github_due ON github_outbox(available_at) WHERE state='pending';
ALTER TABLE repository_bindings ENABLE ROW LEVEL SECURITY;
ALTER TABLE repository_bindings FORCE ROW LEVEL SECURITY;
CREATE POLICY matching ON repository_bindings FOR SELECT TO bm_api USING (
 enabled AND installation_id=nullif(current_setting('bm.installation',true),'')::bigint AND
 repository_id=nullif(current_setting('bm.repository',true),'')::bigint);
ALTER TABLE webhook_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE webhook_receipts FORCE ROW LEVEL SECURITY;
CREATE POLICY received ON webhook_receipts TO bm_api USING (
 org_id=nullif(current_setting('bm.org',true),'')::uuid AND EXISTS (
 SELECT FROM repository_bindings b WHERE (b.org_id,b.project_id,b.installation_id,b.repository_id)=
 (webhook_receipts.org_id,webhook_receipts.project_id,webhook_receipts.installation_id,webhook_receipts.repository_id)));
ALTER TABLE github_outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE github_outbox FORCE ROW LEVEL SECURITY;
CREATE POLICY enqueue ON github_outbox FOR INSERT TO bm_api WITH CHECK (
 org_id=nullif(current_setting('bm.org',true),'')::uuid AND EXISTS(
 SELECT FROM webhook_receipts w WHERE (w.org_id,w.delivery_id)=(github_outbox.org_id,github_outbox.delivery_id)));
GRANT SELECT ON repository_bindings TO bm_api;
GRANT INSERT,SELECT ON webhook_receipts TO bm_api;
GRANT INSERT ON github_outbox TO bm_api;
