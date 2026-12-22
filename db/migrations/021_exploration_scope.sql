-- Existing runs used the general editing grammar. Admission pins a new
-- optional finite transaction independently of the candidate document.
ALTER TABLE runs ADD COLUMN exploration_scope text NOT NULL DEFAULT 'general'
 CHECK (exploration_scope IN ('general','selection-v1'));

-- Old coordinators must skip unclaimed scope-specific work. Permit normal
-- expiry of queued jobs even during a rollback, and active job settlement.
CREATE POLICY scoped_claim ON jobs AS RESTRICTIVE FOR UPDATE TO bm_scheduler
 USING (current_setting('bm.selection_worker',true)='1' OR attempt IS NOT NULL
   OR deadline<=statement_timestamp() OR EXISTS (
     SELECT FROM runs r WHERE (r.org_id,r.id)=(jobs.org_id,jobs.run_id)
       AND r.exploration_scope='general'))
 WITH CHECK (true);
CREATE POLICY linked_scope ON run_links AS RESTRICTIVE FOR INSERT TO bm_api
 WITH CHECK (EXISTS (
   SELECT FROM runs child JOIN runs parent USING(org_id,exploration_scope)
    WHERE (child.org_id,child.id,parent.id)=(run_links.org_id,run_links.run_id,run_links.source_run_id)));
