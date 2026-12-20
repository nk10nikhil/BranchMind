-- Bootstrap pre-creates restricted bm_api and bm_scheduler logins.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
CREATE TABLE users (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text UNIQUE NOT NULL CHECK (length(name) BETWEEN 1 AND 80)
);
CREATE TABLE identities (
  issuer text NOT NULL, subject text NOT NULL, user_id uuid NOT NULL REFERENCES users,
  PRIMARY KEY (issuer,subject)
);
CREATE TABLE sessions (
  digest bytea PRIMARY KEY CHECK (octet_length(digest)=32),
  user_id uuid NOT NULL REFERENCES users,
  idle_until timestamptz NOT NULL, expires_at timestamptz NOT NULL,
  revoked_at timestamptz, CHECK (idle_until <= expires_at)
);
CREATE INDEX sessions_user ON sessions(user_id);
CREATE TABLE organizations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), name text NOT NULL UNIQUE
);
CREATE TABLE memberships (
  org_id uuid REFERENCES organizations, user_id uuid REFERENCES users,
  role text NOT NULL CHECK (role IN ('owner','admin','engineer','reviewer','viewer')),
  PRIMARY KEY(org_id,user_id)
);
CREATE INDEX memberships_actor ON memberships(user_id,org_id);
CREATE TABLE projects (
  org_id uuid REFERENCES organizations, id uuid DEFAULT gen_random_uuid(),
  slug text NOT NULL CHECK (slug ~ '^[a-z][a-z0-9-]{0,47}$'),
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  PRIMARY KEY(org_id,id), UNIQUE(org_id,slug)
);
CREATE TABLE policy_versions (
  org_id uuid, project_id uuid, version integer CHECK(version > 0),
  dataset text NOT NULL DEFAULT 'address-v1' CHECK (dataset='address-v1'),
  budget_cap integer NOT NULL DEFAULT 600 CHECK(budget_cap BETWEEN 1 AND 600),
  PRIMARY KEY(org_id,project_id,version),
  FOREIGN KEY (org_id,project_id) REFERENCES projects
);
CREATE TABLE quotas (
  org_id uuid PRIMARY KEY REFERENCES organizations, max_units bigint NOT NULL CHECK(max_units>0),
  reserved bigint NOT NULL DEFAULT 0 CHECK(reserved>=0),
  used bigint NOT NULL DEFAULT 0 CHECK(used>=0),
  slots integer NOT NULL DEFAULT 2 CHECK(slots BETWEEN 1 AND 16),
  last_claim timestamptz, CHECK (reserved+used<=max_units)
);
CREATE TABLE run_transitions (
  previous text, following text, PRIMARY KEY(previous,following)
);
INSERT INTO run_transitions VALUES
 ('queued','preparing'),('preparing','exploring'),('exploring','confirming'),
 ('exploring','finalizing'),('confirming','finalizing'),('finalizing','completed'),
 ('cancel_requested','cancelled');
INSERT INTO run_transitions
 SELECT p,s FROM unnest(ARRAY['queued','preparing','exploring','confirming','finalizing']) p
 CROSS JOIN unnest(ARRAY['cancel_requested','failed','timed_out','superseded']) s;
CREATE TABLE runs (
  org_id uuid, id uuid DEFAULT gen_random_uuid(), project_id uuid NOT NULL,
  policy_version int NOT NULL DEFAULT 1,
  actor_id uuid NOT NULL REFERENCES users,
  base_sha text NOT NULL CHECK(base_sha ~ '^[a-f0-9]{40}$'),
  head_sha text NOT NULL CHECK(head_sha ~ '^[a-f0-9]{40}$'),
  seed integer NOT NULL CHECK(seed>=0),
  budget integer NOT NULL CHECK (budget BETWEEN 1 AND 600),
  config_digest text NOT NULL CHECK(config_digest ~ '^[a-f0-9]{64}$'),
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  status text NOT NULL DEFAULT 'queued',
  verdict text NOT NULL DEFAULT 'incomplete' CHECK(verdict IN ('incomplete','pass','blocking','review')),
  seq bigint NOT NULL DEFAULT 1 CHECK(seq>0),
  PRIMARY KEY (org_id,id),
  FOREIGN KEY (org_id,project_id,policy_version) REFERENCES policy_versions,
  CHECK (status='completed' OR verdict='incomplete')
);
CREATE INDEX project_runs ON runs(org_id,project_id,created_at DESC,id DESC);
CREATE TABLE run_events (
  org_id uuid, run_id uuid, seq bigint, status text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY(org_id, run_id, seq), FOREIGN KEY(org_id,run_id) REFERENCES runs
);
CREATE FUNCTION check_transition() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 IF TG_OP='INSERT' THEN
    IF NEW.status <> 'queued' OR NEW.seq <> 1 THEN RAISE EXCEPTION 'invalid initial state'; END IF;
 ELSE
    IF NOT EXISTS (SELECT FROM run_transitions WHERE previous=OLD.status AND following=NEW.status)
       THEN RAISE EXCEPTION 'invalid transition'; END IF;
    NEW.seq := OLD.seq + 1;
 END IF;
 RETURN NEW;
END $$;
CREATE FUNCTION append_event() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 INSERT INTO run_events(org_id,run_id,seq,status) VALUES(NEW.org_id,NEW.id,NEW.seq,NEW.status);
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION check_transition(),append_event() FROM PUBLIC;
CREATE TRIGGER transition BEFORE INSERT OR UPDATE ON runs FOR EACH ROW EXECUTE FUNCTION check_transition();
CREATE TRIGGER event AFTER INSERT OR UPDATE ON runs FOR EACH ROW EXECUTE FUNCTION append_event();
CREATE TABLE idempotency_keys (
  org_id uuid, project_id uuid, actor_id uuid REFERENCES users, key text CHECK(length(key) BETWEEN 1 AND 128),
  digest text NOT NULL CHECK(length(digest)=64), run_id uuid NOT NULL,
  PRIMARY KEY(org_id,project_id,actor_id,key),
  FOREIGN KEY(org_id,project_id) REFERENCES projects,
  FOREIGN KEY(org_id,run_id) REFERENCES runs DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE jobs (
  org_id uuid, run_id uuid, priority int NOT NULL DEFAULT 0,
  available_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  deadline timestamptz NOT NULL, fence bigint NOT NULL DEFAULT 0 CHECK(fence BETWEEN 0 AND 3),
  attempt uuid, lease_until timestamptz, done bool NOT NULL DEFAULT false,
  PRIMARY KEY(org_id,run_id), FOREIGN KEY(org_id,run_id) REFERENCES runs,
  CHECK((attempt IS NULL)=(lease_until IS NULL)), CHECK(lease_until<=deadline),
  CHECK(NOT done OR attempt IS NULL)
);
CREATE INDEX runnable ON jobs(priority DESC,available_at,org_id) WHERE NOT done AND attempt IS NULL;
CREATE INDEX expired ON jobs(lease_until) WHERE NOT done AND attempt IS NOT NULL;
CREATE TABLE job_attempts (
  org_id uuid, run_id uuid, attempt uuid, fence bigint NOT NULL,
  started_at timestamptz NOT NULL DEFAULT clock_timestamp(), ended_at timestamptz,
  outcome text CHECK(outcome IN ('completed','expired','cancelled','timed_out','failed')),
  PRIMARY KEY(org_id,run_id,attempt), UNIQUE(org_id,run_id,fence),
  FOREIGN KEY(org_id,run_id) REFERENCES jobs
);
CREATE TABLE usage_reservations (
  org_id uuid, run_id uuid, units integer NOT NULL CHECK(units>0), settled_at timestamptz,
  PRIMARY KEY(org_id,run_id), FOREIGN KEY(org_id,run_id) REFERENCES runs
);
CREATE TABLE usage_ledger (
  org_id uuid, run_id uuid, attempt uuid, units integer NOT NULL CHECK(units>=0),
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY(org_id,run_id), FOREIGN KEY(org_id,run_id) REFERENCES usage_reservations,
  FOREIGN KEY(org_id,run_id,attempt) REFERENCES job_attempts
);
CREATE TABLE outbox (
  org_id uuid, run_id uuid, topic text CHECK(topic IN ('queued','completed','cancelled','failed','timed_out')),
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(), delivered_at timestamptz,
  PRIMARY KEY(org_id,run_id,topic), FOREIGN KEY(org_id,run_id) REFERENCES runs
);
CREATE INDEX pending_messages ON outbox(created_at) WHERE delivered_at IS NULL;
CREATE TABLE audit_events (
  org_id uuid REFERENCES organizations, id uuid DEFAULT gen_random_uuid(), actor_id uuid REFERENCES users,
  action text NOT NULL CHECK(length(action) BETWEEN 1 AND 64), target uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(org_id,id)
);
CREATE INDEX audit_time ON audit_events(org_id,created_at DESC,id DESC);

-- Resolve the actor from an opaque session first, then select one membership.
ALTER TABLE memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE memberships FORCE ROW LEVEL SECURITY;
CREATE POLICY own_memberships ON memberships FOR SELECT TO bm_api
 USING (user_id=nullif(current_setting('bm.actor',true),'')::uuid);
ALTER TABLE organizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE organizations FORCE ROW LEVEL SECURITY;
CREATE POLICY visible_orgs ON organizations FOR SELECT TO bm_api
 USING (EXISTS(SELECT FROM memberships WHERE org_id=organizations.id));
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['projects','policy_versions','runs','run_events','idempotency_keys',
     'jobs','job_attempts','usage_reservations','usage_ledger','quotas','outbox','audit_events'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
    EXECUTE format($p$CREATE POLICY tenant ON %I TO bm_api USING (
      org_id = nullif(current_setting('bm.org',true),'')::uuid AND
      EXISTS (SELECT FROM memberships m WHERE m.org_id = %I.org_id))$p$,t,t);
    IF t IN ('runs','run_events','jobs','job_attempts','usage_reservations','usage_ledger','quotas','outbox') THEN
      EXECUTE format('CREATE POLICY dispatch ON %I TO bm_scheduler USING (true)',t);
    END IF;
 END LOOP;
END $$;
GRANT SELECT ON users,identities,organizations,memberships,projects,policy_versions,idempotency_keys,audit_events TO bm_api;
GRANT SELECT,INSERT,UPDATE ON sessions TO bm_api;
GRANT INSERT ON projects,policy_versions,idempotency_keys,audit_events,jobs,runs,usage_reservations TO bm_api;
GRANT SELECT ON runs,run_transitions,run_events,jobs,job_attempts,usage_reservations,usage_ledger,quotas,outbox TO bm_api,bm_scheduler;
GRANT INSERT ON run_events,usage_ledger,outbox TO bm_api,bm_scheduler;
GRANT UPDATE(status,verdict) ON runs TO bm_api,bm_scheduler;
GRANT UPDATE(reserved,used) ON quotas TO bm_api,bm_scheduler;
GRANT UPDATE(settled_at) ON usage_reservations TO bm_api,bm_scheduler;
GRANT UPDATE(attempt,lease_until,done) ON jobs TO bm_api,bm_scheduler;
GRANT UPDATE(ended_at,outcome) ON job_attempts TO bm_api,bm_scheduler;
GRANT UPDATE(fence,available_at) ON jobs TO bm_scheduler;
GRANT UPDATE(last_claim) ON quotas TO bm_scheduler;
GRANT INSERT ON job_attempts TO bm_scheduler;
