-- Durable local protocol rehearsal. No bearer, uploaded bytes, customer
-- addresses or certificate private keys belong in the database.
CREATE TABLE attempt_capabilities (
 org_id uuid, run_id uuid, attempt uuid,
 side text CHECK(side IN ('base','candidate')),
 peer bytea NOT NULL CHECK(octet_length(peer)=32),
 max_bytes integer NOT NULL CHECK(max_bytes BETWEEN 1 AND 1048576),
 phase text NOT NULL DEFAULT 'bootstrap' CHECK(phase IN ('bootstrap','upload','closed','revoked')),
 token_digest bytea UNIQUE CHECK(octet_length(token_digest)=32),
 expires_at timestamptz NOT NULL,
 size integer CHECK(size BETWEEN 1 AND max_bytes),
 checksum bytea CHECK(octet_length(checksum)=32),
 PRIMARY KEY(org_id,run_id,attempt,side),
 UNIQUE(org_id,run_id,attempt,peer),
 FOREIGN KEY(org_id,run_id,attempt) REFERENCES job_attempts,
 CHECK ((phase IN ('bootstrap','upload'))=(token_digest IS NOT NULL)),
 CHECK ((phase='closed')=(size IS NOT NULL) AND (size IS NULL)=(checksum IS NULL))
);
ALTER TABLE attempt_capabilities ENABLE ROW LEVEL SECURITY;
ALTER TABLE attempt_capabilities FORCE ROW LEVEL SECURITY;
CREATE POLICY coordinator_only ON attempt_capabilities TO bm_scheduler USING (true);
GRANT SELECT, INSERT(org_id,run_id,attempt,side,peer,max_bytes,token_digest,expires_at),
 UPDATE(phase,token_digest,expires_at,size,checksum) ON attempt_capabilities TO bm_scheduler;
CREATE INDEX live_capabilities ON attempt_capabilities(expires_at) WHERE token_digest IS NOT NULL;

-- Serialize first issuance and pre-issuance revocation on the same attempt.
-- A revocation and the initial activation can each happen at most once.
ALTER TABLE job_attempts ADD COLUMN capability_state text NOT NULL DEFAULT 'new'
 CHECK(capability_state IN ('new','issued','revoked'));
GRANT UPDATE(capability_state) ON job_attempts TO bm_scheduler;
CREATE FUNCTION guard_attempt_grants() RETURNS trigger LANGUAGE plpgsql
 SET search_path=pg_catalog,public,pg_temp AS $$
BEGIN
 IF OLD.capability_state='revoked' OR NEW.capability_state='new'
    OR (NEW.capability_state='issued' AND (OLD.capability_state<>'new' OR OLD.ended_at IS NOT NULL))
 THEN RAISE EXCEPTION 'Invalid grant transition'; END IF;
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION guard_attempt_grants FROM PUBLIC;
CREATE TRIGGER attempt_grants BEFORE UPDATE OF capability_state ON job_attempts
 FOR EACH ROW EXECUTE FUNCTION guard_attempt_grants();

CREATE POLICY final_receipt ON attempt_capabilities AS RESTRICTIVE FOR UPDATE TO bm_scheduler
 USING (phase IN ('bootstrap','upload')) WITH CHECK (true);
CREATE POLICY active_attempt ON attempt_capabilities AS RESTRICTIVE FOR INSERT TO bm_scheduler
 WITH CHECK (EXISTS (
   SELECT FROM job_attempts a JOIN jobs j USING(org_id,run_id,attempt,fence)
   WHERE (a.org_id,a.run_id,a.attempt)=(attempt_capabilities.org_id,attempt_capabilities.run_id,attempt_capabilities.attempt)
   AND a.capability_state='issued' AND a.ended_at IS NULL AND j.lease_until>clock_timestamp()
   AND expires_at<=least(j.deadline,clock_timestamp()+interval '30 seconds')));
CREATE FUNCTION guard_capabilities() RETURNS trigger LANGUAGE plpgsql
 SET search_path=pg_catalog,public,pg_temp AS $$
BEGIN
 IF NEW.phase='revoked' OR
    (NEW.phase=OLD.phase AND OLD.phase IN ('bootstrap','upload') AND NEW.token_digest=OLD.token_digest
       AND NEW.expires_at<OLD.expires_at) OR
    (OLD.expires_at>clock_timestamp() AND
     ((OLD.phase='bootstrap' AND NEW.phase='upload' AND NEW.token_digest<>OLD.token_digest
       AND NEW.expires_at<=clock_timestamp()+interval '30 seconds')
      OR (OLD.phase='upload' AND NEW.phase='closed')))
 THEN RETURN NEW; END IF;
 RAISE EXCEPTION 'Invalid capability transition';
END $$;
REVOKE ALL ON FUNCTION guard_capabilities FROM PUBLIC;
CREATE TRIGGER grant_transition BEFORE UPDATE ON attempt_capabilities
 FOR EACH ROW EXECUTE FUNCTION guard_capabilities();
