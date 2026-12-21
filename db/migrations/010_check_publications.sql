-- Persist immutable intent before the remote write. No URLs or tokens stored.
CREATE TABLE check_publications (
  org_id uuid, delivery_id uuid, check_id bigint NOT NULL CHECK(check_id>0),
  conclusion text NOT NULL CHECK(conclusion IN ('success','failure','action_required','cancelled')),
  details_digest bytea NOT NULL CHECK(octet_length(details_digest)=32),
  PRIMARY KEY(org_id,delivery_id),
  FOREIGN KEY(org_id,delivery_id) REFERENCES github_outbox
);
ALTER TABLE check_publications ENABLE ROW LEVEL SECURITY;
ALTER TABLE check_publications FORCE ROW LEVEL SECURITY;
CREATE POLICY publication_access ON check_publications TO bm_scheduler USING (
  EXISTS (SELECT FROM github_outbox g JOIN webhook_receipts w USING(org_id,delivery_id)
    JOIN repository_bindings b USING(org_id,project_id,installation_id,repository_id)
    WHERE (g.org_id,g.delivery_id)=(check_publications.org_id,check_publications.delivery_id)
      AND b.enabled AND g.state='pending' AND g.deadline>statement_timestamp()
      AND g.lease_until>statement_timestamp() AND g.claim_id=nullif(current_setting('bm.claim',true),'')::uuid)
);
GRANT SELECT,INSERT ON check_publications TO bm_scheduler;
