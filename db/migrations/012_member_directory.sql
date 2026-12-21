-- These security-barrier views must not run as the bootstrap superuser.
-- The local cluster is dedicated. Never adopt a pre-existing cluster role.
CREATE ROLE bm_member_directory NOLOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS
 NOCREATEDB NOCREATEROLE NOREPLICATION;

GRANT USAGE ON SCHEMA public TO bm_member_directory;
GRANT SELECT (org_id,user_id,role,version), UPDATE (role) ON memberships TO bm_member_directory;
GRANT SELECT (id,name) ON users TO bm_member_directory;
GRANT SELECT (user_id,digest,idle_until,expires_at,revoked_at,authenticated_at)
 ON sessions TO bm_member_directory;

-- Scope the underlying rows independently of the views' actor-role checks.
-- Do not change the API's actor-only membership policy or grant role membership.
CREATE POLICY directory_read ON memberships FOR SELECT TO bm_member_directory
 USING (org_id=nullif(current_setting('bm.org',true),'')::uuid
    AND nullif(current_setting('bm.actor',true),'')::uuid IS NOT NULL);
CREATE POLICY directory_edit ON memberships FOR UPDATE TO bm_member_directory
 USING (org_id=nullif(current_setting('bm.org',true),'')::uuid
    AND user_id<>nullif(current_setting('bm.actor',true),'')::uuid);

ALTER VIEW member_directory OWNER TO bm_member_directory;
ALTER VIEW editable_members OWNER TO bm_member_directory;
