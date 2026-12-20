CREATE TABLE reports (
 org_id uuid, run_id uuid, attempt uuid NOT NULL,
 report_id text NOT NULL UNIQUE CHECK(report_id ~ '^[a-zA-Z0-9_-]{1,100}$'),
 sha256 bytea NOT NULL CHECK(octet_length(sha256)=32),
 bytes bigint NOT NULL CHECK(bytes BETWEEN 1 AND 104857600),
 expires_at timestamptz NOT NULL DEFAULT (clock_timestamp()+interval '7 days'),
 PRIMARY KEY(org_id,run_id),
 FOREIGN KEY(org_id,run_id,attempt) REFERENCES job_attempts
);
CREATE INDEX report_expiry ON reports(expires_at);
ALTER TABLE reports ENABLE ROW LEVEL SECURITY;
ALTER TABLE reports FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON reports FOR SELECT TO bm_api USING
 (org_id=nullif(current_setting('bm.org',true),'')::uuid AND EXISTS(SELECT FROM memberships m WHERE m.org_id=reports.org_id));
CREATE POLICY publish ON reports FOR INSERT TO bm_scheduler WITH CHECK (true);
GRANT INSERT ON reports TO bm_scheduler;
GRANT SELECT ON reports TO bm_api;
