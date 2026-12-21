-- Published policies are immutable. Existing runs retain their exact revision.
CREATE POLICY publish_policy ON policy_versions AS RESTRICTIVE FOR INSERT TO bm_api
 WITH CHECK (EXISTS (SELECT FROM memberships m WHERE m.org_id=policy_versions.org_id
    AND m.role IN ('owner','admin')));
CREATE POLICY configured_budget ON runs AS RESTRICTIVE FOR INSERT TO bm_api
 WITH CHECK (EXISTS (
   SELECT FROM policy_versions p
   WHERE (p.org_id,p.project_id,p.version)=(runs.org_id,runs.project_id,runs.policy_version)
    AND runs.budget<=p.budget_cap
    AND NOT EXISTS (SELECT FROM policy_versions newer
      WHERE (newer.org_id,newer.project_id)=(p.org_id,p.project_id)
        AND newer.version>p.version)));
