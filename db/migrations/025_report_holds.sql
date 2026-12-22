-- Hide held tasks from every scheduler, including binaries predating holds.
ALTER TABLE deletion_tasks
 ADD COLUMN held boolean NOT NULL DEFAULT false,
 ADD COLUMN hold_version integer NOT NULL DEFAULT 1 CHECK (hold_version > 0),
 ADD CONSTRAINT held_only_pending CHECK (NOT held OR (state='pending' AND attempts=0));

CREATE POLICY preserve_held ON deletion_tasks AS RESTRICTIVE TO bm_scheduler
 USING (NOT held) WITH CHECK (NOT held);

-- The owner can change only the hold flag. Never claim a hold on an
-- overdue task, which could already have unlinked files before a crash.
CREATE POLICY owner_hold ON deletion_tasks FOR UPDATE TO bm_api
 USING (state='pending' AND attempts=0 AND (held OR available_at>statement_timestamp())
   AND fresh_manager(org_id)
   AND EXISTS (SELECT FROM memberships m WHERE m.org_id=deletion_tasks.org_id AND m.role='owner'
     AND m.user_id=nullif(current_setting('bm.actor',true),'')::uuid))
 WITH CHECK (state='pending' AND attempts=0 AND fresh_manager(org_id)
   AND EXISTS (SELECT FROM memberships m WHERE m.org_id=deletion_tasks.org_id AND m.role='owner'
     AND m.user_id=nullif(current_setting('bm.actor',true),'')::uuid));
GRANT UPDATE(held) ON deletion_tasks TO bm_api;

CREATE FUNCTION record_report_hold() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER
 SET search_path=pg_catalog,public,pg_temp AS $$
BEGIN
 -- UPDATE may have waited for a row lock since statement_timestamp().
 -- Once the row is locked, a concurrent sweeper must skip it.
 IF OLD.held IS NOT DISTINCT FROM NEW.held
    OR (NEW.held AND OLD.available_at<=clock_timestamp()) THEN
   RETURN NULL;
 END IF;
 NEW.hold_version := OLD.hold_version + 1;
 INSERT INTO audit_events(org_id,actor_id,action,target)
 VALUES(NEW.org_id,current_setting('bm.actor')::uuid,
        CASE WHEN NEW.held THEN 'report.held' ELSE 'report.released' END,NEW.run_id);
 RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION record_report_hold() FROM PUBLIC;
CREATE TRIGGER hold_audit BEFORE UPDATE OF held ON deletion_tasks
 FOR EACH ROW EXECUTE FUNCTION record_report_hold();
