-- Invitations reference local accounts, never a bearer token or email address.
-- Keep an immutable display name for the organization without exposing its
-- other metadata before the recipient joins.
CREATE TABLE invitations (
 org_id uuid REFERENCES organizations, id uuid DEFAULT gen_random_uuid(),
 organization text NOT NULL CHECK(length(organization) BETWEEN 1 AND 80),
 recipient uuid NOT NULL REFERENCES users,
 issuer uuid NOT NULL REFERENCES users CHECK(issuer<>recipient),
 role text NOT NULL CHECK(role IN ('engineer','reviewer','viewer')),
 created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 expires_at timestamptz NOT NULL DEFAULT statement_timestamp()+interval '24 hours',
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','accepted','revoked','expired')),
 PRIMARY KEY(org_id,id), UNIQUE(id),
 CHECK(expires_at>created_at AND expires_at<=created_at+interval '24 hours')
);
CREATE UNIQUE INDEX one_pending_invitation ON invitations(org_id,recipient) WHERE state='pending';
CREATE INDEX pending_recipients ON invitations(recipient,expires_at,id) WHERE state='pending';
CREATE INDEX pending_issuers ON invitations(org_id,issuer) WHERE state='pending';
ALTER TABLE invitations ENABLE ROW LEVEL SECURITY;
ALTER TABLE invitations FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT(org_id,organization,recipient,issuer,role), UPDATE(state) ON invitations TO bm_api;

CREATE FUNCTION fresh_manager(tenant uuid) RETURNS boolean LANGUAGE sql STABLE SECURITY INVOKER
 SET search_path=pg_catalog,public,pg_temp AS $$
 SELECT tenant=nullif(current_setting('bm.org',true),'')::uuid AND EXISTS (
   SELECT FROM memberships m JOIN sessions s ON s.user_id=m.user_id
   WHERE m.org_id=tenant AND m.user_id=nullif(current_setting('bm.actor',true),'')::uuid
    AND m.role IN ('owner','admin')
    AND s.digest=decode(current_setting('bm.role_session',true),'hex')
    AND s.revoked_at IS NULL AND least(s.idle_until,s.expires_at)>statement_timestamp()
    AND s.authenticated_at>statement_timestamp()-interval '5 minutes')
$$;
REVOKE ALL ON FUNCTION fresh_manager FROM PUBLIC;
GRANT EXECUTE ON FUNCTION fresh_manager TO bm_api;

CREATE POLICY invitation_read ON invitations FOR SELECT TO bm_api USING (
 recipient=nullif(current_setting('bm.actor',true),'')::uuid OR
 (org_id=nullif(current_setting('bm.org',true),'')::uuid AND EXISTS (
   SELECT FROM memberships m WHERE m.org_id=invitations.org_id AND m.role IN ('owner','admin'))));
CREATE POLICY invitation_create ON invitations FOR INSERT TO bm_api WITH CHECK (
 fresh_manager(org_id) AND issuer=nullif(current_setting('bm.actor',true),'')::uuid
 AND EXISTS (SELECT FROM organizations o WHERE o.id=invitations.org_id AND o.name=invitations.organization)
 AND EXISTS (SELECT FROM identities i WHERE i.user_id=recipient AND i.issuer='local')
 AND NOT EXISTS (SELECT FROM member_directory m WHERE (m.org_id,m.user_id)=(invitations.org_id,recipient)));
CREATE POLICY invitation_cancel ON invitations FOR UPDATE TO bm_api
 USING (state='pending' AND fresh_manager(org_id))
 WITH CHECK (fresh_manager(org_id) AND (state='revoked' OR (state='expired' AND expires_at<=statement_timestamp())));
CREATE POLICY invitation_accept ON invitations FOR UPDATE TO bm_api
 USING (state='pending' AND recipient=nullif(current_setting('bm.actor',true),'')::uuid
        AND org_id=nullif(current_setting('bm.org',true),'')::uuid)
 WITH CHECK (state='accepted' AND expires_at>statement_timestamp()
        AND recipient=nullif(current_setting('bm.actor',true),'')::uuid
        AND org_id=nullif(current_setting('bm.org',true),'')::uuid);

-- Keep the existing read / role-edit directory owner free of INSERT and
-- DELETE. Only the restricted removal view and enrollment trigger use this role.
CREATE ROLE bm_team_access NOLOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS
 NOCREATEDB NOCREATEROLE NOREPLICATION;
GRANT USAGE ON SCHEMA public TO bm_team_access;
GRANT SELECT(org_id,user_id,role,version) ON memberships TO bm_team_access;
GRANT SELECT(user_id,digest,idle_until,expires_at,revoked_at,authenticated_at)
 ON sessions TO bm_team_access;
GRANT EXECUTE ON FUNCTION fresh_manager TO bm_team_access;
CREATE POLICY team_scope ON memberships FOR SELECT TO bm_team_access USING (
 org_id=nullif(current_setting('bm.org',true),'')::uuid AND
 nullif(current_setting('bm.actor',true),'')::uuid IS NOT NULL);

-- A removed member's version must never become valid again on rejoining.
CREATE TABLE membership_revisions (
 org_id uuid REFERENCES organizations, user_id uuid REFERENCES users,
 last_version integer NOT NULL CHECK(last_version>0), PRIMARY KEY(org_id,user_id)
);
ALTER TABLE membership_revisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE membership_revisions FORCE ROW LEVEL SECURITY;
GRANT SELECT,INSERT,UPDATE(last_version) ON membership_revisions TO bm_team_access;
CREATE POLICY rejoin_history ON membership_revisions TO bm_team_access
 USING (org_id=nullif(current_setting('bm.org',true),'')::uuid);

-- The session-checked removal view ensures even owners must
-- downgrade another owner first. The acting user can never remove themself.
GRANT DELETE, INSERT(org_id,user_id,role,version) ON memberships TO bm_team_access;
CREATE VIEW removable_members WITH (security_barrier=true) AS
 SELECT m.org_id,m.user_id,m.version FROM memberships m
 WHERE m.org_id=nullif(current_setting('bm.org',true),'')::uuid
   AND m.role<>'owner' AND m.user_id<>nullif(current_setting('bm.actor',true),'')::uuid
   AND fresh_manager(m.org_id)
   AND EXISTS (SELECT FROM memberships a WHERE a.org_id=m.org_id
    AND a.user_id=nullif(current_setting('bm.actor',true),'')::uuid
    AND (a.role='owner' OR (a.role='admin' AND m.role<>'admin')));
ALTER VIEW removable_members OWNER TO bm_team_access;
GRANT SELECT,DELETE ON removable_members TO bm_api;
CREATE POLICY directory_remove ON memberships FOR DELETE TO bm_team_access USING (
 org_id=nullif(current_setting('bm.org',true),'')::uuid AND role<>'owner'
 AND user_id<>nullif(current_setting('bm.actor',true),'')::uuid);
CREATE POLICY directory_join ON memberships FOR INSERT TO bm_team_access WITH CHECK (
 org_id=nullif(current_setting('bm.org',true),'')::uuid
 AND user_id=nullif(current_setting('bm.actor',true),'')::uuid
 AND role IN ('viewer','engineer','reviewer'));

CREATE FUNCTION enroll_invitee() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER
 SET search_path=pg_catalog,public,pg_temp AS $$
BEGIN
 IF OLD.state<>'pending' OR NEW.expires_at<=clock_timestamp()
    OR NOT EXISTS (SELECT FROM memberships WHERE org_id=NEW.org_id AND user_id=NEW.issuer
                   AND role IN ('owner','admin')) THEN
   RAISE EXCEPTION 'invitation unavailable' USING ERRCODE='BM018';
 END IF;
 INSERT INTO memberships(org_id,user_id,role,version)
 VALUES(NEW.org_id,NEW.recipient,NEW.role,1+coalesce((SELECT last_version FROM membership_revisions
   WHERE org_id=NEW.org_id AND user_id=NEW.recipient),0));
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION enroll_invitee FROM PUBLIC;
ALTER FUNCTION enroll_invitee OWNER TO bm_team_access;
CREATE TRIGGER join_team AFTER UPDATE OF state ON invitations
 FOR EACH ROW WHEN (NEW.state='accepted') EXECUTE FUNCTION enroll_invitee();

-- Revoke all outstanding grants issued by a departing manager.
GRANT SELECT,UPDATE(state) ON invitations TO bm_team_access;
CREATE POLICY issuer_grants ON invitations TO bm_team_access
 USING (org_id=nullif(current_setting('bm.org',true),'')::uuid)
 WITH CHECK (state='revoked');
CREATE FUNCTION remember_membership() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER
 SET search_path=pg_catalog,public,pg_temp AS $$
BEGIN
 IF TG_OP='DELETE' THEN
   INSERT INTO membership_revisions(org_id,user_id,last_version)
   VALUES(OLD.org_id,OLD.user_id,OLD.version)
   ON CONFLICT (org_id,user_id) DO UPDATE SET last_version=greatest(membership_revisions.last_version,EXCLUDED.last_version);
 END IF;
 IF OLD.role IN ('admin','owner') AND (TG_OP='DELETE' OR NEW.role NOT IN ('admin','owner')) THEN
   UPDATE invitations SET state='revoked'
    WHERE org_id=OLD.org_id AND issuer=OLD.user_id AND state='pending';
 END IF;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION remember_membership FROM PUBLIC;
ALTER FUNCTION remember_membership OWNER TO bm_team_access;
CREATE TRIGGER membership_exit AFTER DELETE OR UPDATE OF role ON memberships
 FOR EACH ROW EXECUTE FUNCTION remember_membership();
