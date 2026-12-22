-- Owner inventories must not broaden webhook intake's binding lookup or
-- expose installation, repository or service account identifiers.
CREATE ROLE bm_binding_inventory NOLOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS
 NOCREATEDB NOCREATEROLE NOREPLICATION;
GRANT USAGE ON SCHEMA public TO bm_binding_inventory;
GRANT EXECUTE ON FUNCTION fresh_manager TO bm_binding_inventory;
GRANT SELECT(user_id,digest,idle_until,expires_at,revoked_at,authenticated_at)
 ON sessions TO bm_binding_inventory;
GRANT SELECT(org_id,user_id,role) ON memberships TO bm_binding_inventory;
GRANT SELECT(org_id,project_id,enabled) ON repository_bindings TO bm_binding_inventory;
CREATE POLICY inventory_actor ON memberships FOR SELECT TO bm_binding_inventory
 USING (org_id=nullif(current_setting('bm.org',true),'')::uuid
    AND user_id=nullif(current_setting('bm.actor',true),'')::uuid);
CREATE POLICY inventory_tenant ON repository_bindings FOR SELECT TO bm_binding_inventory
 USING (org_id=nullif(current_setting('bm.org',true),'')::uuid);

-- Return no row on authorization failure. Null project requests the whole
-- organization. Keep the counts in the caller's statement snapshot.
CREATE FUNCTION binding_inventory(tenant uuid, project uuid)
 RETURNS TABLE(enabled_count bigint,disabled_count bigint)
 LANGUAGE sql STABLE SECURITY DEFINER ROWS 1
 SET search_path=pg_catalog,public,pg_temp AS $$
 SELECT count(*) FILTER(WHERE enabled),count(*) FILTER(WHERE NOT enabled)
 FROM repository_bindings
 WHERE org_id=tenant AND (project IS NULL OR project_id=project)
 HAVING fresh_manager(tenant) AND EXISTS (
   SELECT FROM memberships WHERE org_id=tenant AND role='owner'
     AND user_id=nullif(current_setting('bm.actor',true),'')::uuid)
$$;
REVOKE ALL ON FUNCTION binding_inventory FROM PUBLIC;
ALTER FUNCTION binding_inventory OWNER TO bm_binding_inventory;
GRANT EXECUTE ON FUNCTION binding_inventory TO bm_api;
