-- Never resume historical delivery automatically. Validate the restored copy
-- remains quarantined even with unfinished jobs in the backup.
SELECT id AS alice FROM users WHERE name='alice' \gset
SELECT id AS bob FROM users WHERE name='bob' \gset
SELECT id AS atlas FROM organizations WHERE name='Atlas' \gset
SELECT id AS boreal FROM organizations WHERE name='Boreal' \gset
DO $$
BEGIN
  IF current_database() <> 'branchmind_recovery'
     OR current_setting('transaction_read_only') <> 'on'
     OR has_database_privilege('bm_scheduler',current_database(),'CONNECT')
     OR has_database_privilege('bm_api',current_database(),'CONNECT')
     OR (SELECT count(*) FROM runs) <> 4
     OR (SELECT count(*) FROM run_events) <> 12
     OR (SELECT count(*) FROM reports) <> 2
     OR (SELECT count(*) FROM deletion_tasks WHERE held AND hold_version=2) <> 1
     OR has_column_privilege('bm_scheduler','deletion_tasks','held','UPDATE')
     OR has_column_privilege('bm_api','deletion_tasks','hold_version','UPDATE')
     OR (SELECT count(*) FROM jobs WHERE NOT done AND attempt IS NULL) <> 2
     OR (SELECT count(*) FROM outbox WHERE delivered_at IS NULL) <> 4
     OR (SELECT count(*) FROM usage_ledger) <> 2
     OR (SELECT sum(units) FROM usage_ledger) <> 10 THEN
    RAISE EXCEPTION 'Recovery quarantine or count mismatch';
  END IF;
END $$;
BEGIN READ ONLY;
SET LOCAL ROLE bm_scheduler;
DO $$
BEGIN
  IF EXISTS (SELECT FROM deletion_tasks) THEN
    RAISE EXCEPTION 'Restored hold exposed to cleanup';
  END IF;
END $$;
ROLLBACK;
BEGIN READ ONLY;
SET LOCAL ROLE bm_api;
DO $$
BEGIN
  IF EXISTS (SELECT FROM runs) OR EXISTS (SELECT FROM reports) THEN
    RAISE EXCEPTION 'Missing context must deny access';
  END IF;
END $$;
SET LOCAL bm.actor = :'alice';
SET LOCAL bm.org = :'atlas';
DO $$
BEGIN
  IF (SELECT count(*) FROM runs) <> 2 OR (SELECT count(*) FROM reports) <> 1
     OR (SELECT count(*) FROM run_events) <> 6
     OR EXISTS (SELECT FROM runs WHERE org_id <> current_setting('bm.org')::uuid) THEN
    RAISE EXCEPTION 'Atlas boundary mismatch';
  END IF;
END $$;
SET LOCAL bm.org = :'boreal';
DO $$
BEGIN
  IF EXISTS (SELECT FROM runs) OR EXISTS (SELECT FROM reports) OR EXISTS (SELECT FROM run_events) THEN
    RAISE EXCEPTION 'Atlas actor accessed Boreal';
  END IF;
END $$;
SET LOCAL bm.actor = :'bob';
DO $$
BEGIN
  IF (SELECT count(*) FROM runs) <> 2 OR (SELECT count(*) FROM reports) <> 1
     OR (SELECT count(*) FROM run_events) <> 6
     OR EXISTS (SELECT FROM runs WHERE org_id <> current_setting('bm.org')::uuid) THEN
    RAISE EXCEPTION 'Boreal boundary mismatch';
  END IF;
END $$;
ROLLBACK;
