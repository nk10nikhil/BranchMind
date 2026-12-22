-- Pre-019 dispatchers treat any pending delivery as permission to write a
-- Check. Hide recovery work from their FOR UPDATE claims and settlement.
-- This is a compatibility marker for trusted schedulers, not a credential.
-- Keep the owner request and installation revocation policies unchanged.
CREATE POLICY recovery_dispatch_version ON github_outbox
 AS RESTRICTIVE FOR UPDATE TO bm_scheduler
 USING (reconcile_requested_at IS NULL OR
        current_setting('bm.github_dispatch_version',true)='2');
