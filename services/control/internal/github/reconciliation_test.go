package github

import (
	"os"
	"testing"
)

// Exercise a mixed fleet without running a provider. The old scheduler has
// the same database role, but cannot interpret a reconciliation request.
func TestLegacySchedulerCannotClaimRecovery(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable cluster")
	}
	ctx := t.Context()
	admin := githubPool(t, "bm_migrate")
	scheduler := githubPool(t, "bm_scheduler")
	var org, project, recovery, ordinary string
	if err := admin.QueryRow(ctx, `SELECT p.org_id,p.id,gen_random_uuid(),gen_random_uuid()
 FROM projects p JOIN organizations o ON o.id=p.org_id
 WHERE o.name='Boreal' AND p.slug='address-demo'`).Scan(&org, &project, &recovery, &ordinary); err != nil {
		t.Fatal(err)
	}
	requireSQL(t, admin, `INSERT INTO repository_bindings VALUES($1,$2,910,911,true)`, org, project)
	for _, id := range []string{recovery, ordinary} {
		requireSQL(t, admin, `INSERT INTO webhook_receipts(org_id,project_id,delivery_id,installation_id,repository_id,payload_digest)
 VALUES($1,$2,$3,910,911,sha256($4))`, org, project, id, []byte(id))
		requireSQL(t, admin, `INSERT INTO github_outbox(org_id,delivery_id,pr_number,event_action,base_sha,head_sha,pr_updated_at)
 VALUES($1,$2,41,'opened',repeat('a',40),repeat('b',40),now())`, org, id)
	}
	// The recovery is due first. A legacy worker must skip it, claim and
	// settle the ordinary delivery without blocking other eligible work.
	requireSQL(t, admin, `UPDATE github_outbox SET attempts=4,reconcile_requested_at=now(),
 deadline=now()+interval '90 seconds',available_at=now()-interval '1 minute'
 WHERE org_id=$1 AND delivery_id=$2`, org, recovery)
	var got string
	err := scheduler.QueryRow(ctx, `WITH next AS (
 SELECT g.org_id,g.delivery_id FROM github_outbox g JOIN webhook_receipts w USING(org_id,delivery_id)
 JOIN repository_bindings b USING(org_id,project_id,repository_id,installation_id)
 WHERE g.state='pending' AND g.attempts<5 AND g.deadline>clock_timestamp() AND b.enabled
   AND g.available_at<=clock_timestamp() AND (g.lease_until IS NULL OR g.lease_until<=clock_timestamp())
 ORDER BY g.available_at,g.delivery_id LIMIT 1 FOR UPDATE OF g SKIP LOCKED
 ) UPDATE github_outbox g SET attempts=attempts+1,claim_id=gen_random_uuid(),
 lease_until=least(deadline,clock_timestamp()+interval '90 seconds')
 FROM next n WHERE (n.org_id,n.delivery_id)=(g.org_id,g.delivery_id)
 RETURNING g.delivery_id`).Scan(&got)
	if err != nil || got != ordinary {
		t.Fatalf("legacy claim got %q, expected ordinary delivery %q: %v", got, ordinary, err)
	}
	legacySettle := func(id string, want int64) {
		t.Helper()
		tag, err := scheduler.Exec(ctx, `UPDATE github_outbox SET claim_id=NULL,lease_until=NULL,state='sent'
 WHERE org_id=$1 AND delivery_id=$2 AND lease_until>clock_timestamp() AND state='pending'`, org, id)
		if err != nil || tag.RowsAffected() != want {
			t.Fatalf("legacy settlement changed %d rows, expected %d: %v", tag.RowsAffected(), want, err)
		}
	}
	legacySettle(ordinary, 1)
	batch := Batch{Pool: scheduler}
	w, err := batch.Claim(ctx)
	if err != nil || w.ID != recovery || !w.ReconcileOnly {
		t.Fatal("recovery-aware scheduler lost work", err)
	}
	legacySettle(recovery, 0)
	if err := batch.Finish(ctx, w, ErrProvider); err != nil {
		t.Fatal(err)
	}
	// The version marker must leave the pool connection after settlement.
	tag, err := scheduler.Exec(ctx, `UPDATE github_outbox SET state='pending',attempts=4
 WHERE org_id=$1 AND delivery_id=$2`, org, recovery)
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatal("scheduler opt-in leaked beyond settlement", err)
	}
}
