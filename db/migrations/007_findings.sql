-- Additive migration. Older reports remain downloadable and do not acquire
-- inferred findings or approvals. Finding identity includes its immutable run,
-- report, project and policy via tenant-scoped foreign keys.
CREATE TABLE findings (
  org_id uuid, id uuid DEFAULT gen_random_uuid(), run_id uuid NOT NULL,
  rule text NOT NULL CHECK (rule = 'selected-city'),
  signature text NOT NULL CHECK (signature ~ '^[a-f0-9]{64}$'),
  confirmations smallint NOT NULL CHECK (confirmations = 3),
  expected_id text NOT NULL CHECK (expected_id ~ '^[a-z0-9_-]{1,64}$'),
  actual_id text NOT NULL CHECK (actual_id ~ '^[a-z0-9_-]{1,64}$'),
  expected_label text NOT NULL CHECK (length(expected_label) BETWEEN 1 AND 80),
  actual_label text NOT NULL CHECK (length(actual_label) BETWEEN 1 AND 80),
  PRIMARY KEY (org_id,id),
  UNIQUE (org_id,run_id,rule),
  CHECK (expected_id <> actual_id),
  FOREIGN KEY (org_id,run_id) REFERENCES reports
);

-- Primary key enforces single-writer semantics for a given prior version.
-- Never update a decision in place, including on expiration or reopening.
CREATE TABLE decisions (
  org_id uuid, finding_id uuid, version integer CHECK (version > 0),
  actor_id uuid NOT NULL REFERENCES users,
  resolution text NOT NULL CHECK (resolution IN ('accepted','unresolved')),
  reason text NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 500 AND reason !~ '[[:cntrl:]]'),
  created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
  expires_at timestamptz,
  CHECK ((resolution = 'accepted' AND expires_at IS NOT NULL
         AND expires_at > created_at AND expires_at <= created_at + interval '168 hours')
         OR (resolution = 'unresolved' AND expires_at IS NULL)),
  PRIMARY KEY (org_id,finding_id,version),
  FOREIGN KEY (org_id,finding_id) REFERENCES findings
);

ALTER TABLE findings ENABLE ROW LEVEL SECURITY;
ALTER TABLE findings FORCE ROW LEVEL SECURITY;
ALTER TABLE decisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE decisions FORCE ROW LEVEL SECURITY;
CREATE POLICY publish ON findings FOR INSERT TO bm_scheduler WITH CHECK (true);
CREATE POLICY read_evidence ON findings FOR SELECT TO bm_api USING (
  org_id = nullif(current_setting('bm.org', true),'')::uuid
  AND EXISTS (SELECT FROM memberships m WHERE m.org_id=findings.org_id
    AND m.role IN ('reviewer','engineer','admin','owner')));
CREATE POLICY read_history ON decisions FOR SELECT TO bm_api USING (
  org_id = nullif(current_setting('bm.org', true),'')::uuid
  AND EXISTS (SELECT FROM memberships m WHERE m.org_id=decisions.org_id
    AND m.role IN ('reviewer','engineer','admin','owner')));
CREATE POLICY review ON decisions FOR INSERT TO bm_api WITH CHECK (
  org_id = nullif(current_setting('bm.org',true),'')::uuid
  AND actor_id = nullif(current_setting('bm.actor',true),'')::uuid
  AND EXISTS (SELECT FROM memberships m WHERE m.org_id=decisions.org_id
    AND m.role IN ('reviewer','admin','owner')));
GRANT INSERT ON findings TO bm_scheduler;
GRANT SELECT ON findings,decisions TO bm_api;
GRANT INSERT(org_id,finding_id,version,actor_id,resolution,reason,expires_at) ON decisions TO bm_api;
