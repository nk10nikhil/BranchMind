-- Keep the tenant key and all historical policy and run references stable.
ALTER TABLE projects ADD COLUMN version integer NOT NULL DEFAULT 1 CHECK(version>0);
GRANT UPDATE(name,slug) ON projects TO bm_api;
CREATE POLICY project_manager ON projects AS RESTRICTIVE FOR UPDATE TO bm_api
 USING (EXISTS (SELECT FROM memberships m WHERE m.org_id=projects.org_id
    AND m.role IN ('owner','admin')));
CREATE FUNCTION version_project() RETURNS trigger LANGUAGE plpgsql
 SET search_path=pg_catalog,public AS $$
BEGIN
 NEW.version:=OLD.version+1;
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION version_project() FROM PUBLIC;
CREATE TRIGGER project_edited BEFORE UPDATE OF name,slug ON projects
 FOR EACH ROW EXECUTE FUNCTION version_project();
