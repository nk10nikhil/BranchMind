-- Existing sessions have no reliable login timestamp. They must sign in
-- again for high-impact operations. Idle refresh never moves this column.
ALTER TABLE sessions ADD COLUMN authenticated_at timestamptz;
ALTER TABLE sessions ALTER COLUMN authenticated_at SET DEFAULT statement_timestamp();
ALTER TABLE memberships ADD COLUMN version integer NOT NULL DEFAULT 1 CHECK(version>0);

-- Preserve own_memberships. Other tenant policies rely on that table
-- exposing only the current actor, even after a directory has been read.
-- Narrow owner-rights views independently check the actor and tenant.
CREATE VIEW member_directory WITH (security_barrier=true) AS
 SELECT m.org_id,m.user_id,u.name,m.role,m.version
 FROM memberships m JOIN users u ON u.id=m.user_id
 WHERE m.org_id=nullif(current_setting('bm.org',true),'')::uuid
   AND EXISTS (SELECT FROM memberships a
     WHERE a.org_id=m.org_id AND a.user_id=nullif(current_setting('bm.actor',true),'')::uuid
       AND a.role IN ('owner','admin'));

-- Applying this predicate to both the old and new row prevents admin
-- promotion of a peer or demotion of an owner. The acting owner is never
-- editable, preserving at least one owner for every permitted change.
CREATE VIEW editable_members WITH (security_barrier=true) AS
 SELECT m.org_id,m.user_id,m.role,m.version FROM memberships m
 WHERE m.org_id=nullif(current_setting('bm.org',true),'')::uuid
   AND m.user_id<>nullif(current_setting('bm.actor',true),'')::uuid
   AND EXISTS (SELECT FROM memberships a
     JOIN sessions s ON s.user_id=a.user_id
     WHERE a.org_id=m.org_id AND a.user_id=nullif(current_setting('bm.actor',true),'')::uuid
       AND s.digest=decode(current_setting('bm.role_session',true),'hex')
       AND s.revoked_at IS NULL AND s.idle_until>statement_timestamp() AND s.expires_at>statement_timestamp()
       AND s.authenticated_at>statement_timestamp()-interval '5 minutes'
       AND (a.role='owner' OR (a.role='admin' AND m.role NOT IN ('owner','admin'))))
 WITH CASCADED CHECK OPTION;
GRANT SELECT ON member_directory,editable_members TO bm_api;
GRANT UPDATE(role) ON editable_members TO bm_api;

CREATE FUNCTION membership_changed() RETURNS trigger LANGUAGE plpgsql
 SET search_path=pg_catalog,public AS $$
BEGIN
 IF OLD.role=NEW.role THEN RAISE EXCEPTION 'role unchanged'; END IF;
 NEW.version:=OLD.version+1;
 -- Each request already locks its own session. Never wait on another
 -- manager's in-flight session, which could deadlock reciprocal changes.
 WITH locked AS (
   SELECT digest FROM sessions WHERE user_id=NEW.user_id AND revoked_at IS NULL FOR UPDATE NOWAIT
 )
 UPDATE sessions s SET revoked_at=statement_timestamp() FROM locked l WHERE s.digest=l.digest;
 INSERT INTO audit_events(org_id,actor_id,action,target)
 VALUES (NEW.org_id,nullif(current_setting('bm.actor',true),'')::uuid,
         'member.role.'||OLD.role||'.'||NEW.role,NEW.user_id);
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION membership_changed() FROM PUBLIC;
CREATE TRIGGER member_changed BEFORE UPDATE OF role ON memberships
 FOR EACH ROW EXECUTE FUNCTION membership_changed();
