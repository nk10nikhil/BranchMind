//go:build profile

package api

import (
	"os"
	"strings"
	"testing"
)

// Use the exact runtime projection, including role policies and expiry.
func TestProgressPlan(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Fatal("use make profile")
	}
	ctx := t.Context()
	admin := pool(t, "bm_migrate")
	var org, actor, run, project string
	if err := admin.QueryRow(ctx, `SELECT r.org_id,r.actor_id,r.id,r.project_id FROM runs r
 JOIN organizations o ON r.org_id=o.id WHERE o.name='Atlas' AND r.seed=10000
 AND (SELECT count(*) FROM exploration_progress)=10000`).Scan(&org, &actor, &run, &project); err != nil {
		t.Fatal(err)
	}
	var digest string
	if err := admin.QueryRow(ctx, `INSERT INTO sessions(digest,user_id,idle_until,expires_at)
 VALUES(sha256(uuid_send(gen_random_uuid())),$1,now()+interval '5 minutes',now()+interval '1 hour')
 RETURNING encode(digest,'hex')`, actor).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	tx, err := pool(t, "bm_api").Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('bm.org',$1,true), set_config('bm.actor',$2,true),set_config('bm.role_session',$3,true)", org, actor, digest); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE,BUFFERS,FORMAT TEXT) "+progressQuery, org, run)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if err = rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		t.Log(line)
		for _, table := range []string{"jobs ", "runs ", "run_events ", "job_attempts ", "exploration_progress "} {
			if strings.Contains(line, "Seq Scan on "+table) {
				t.Errorf("unexpected full scan on %s", table)
			}
		}
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	var result progressView
	if err = tx.QueryRow(ctx, progressQuery, org, run).Scan(&result.Status, &result.Elapsed, &result.Remaining, &result.Workers, &result.Attempt, &result.Snapshot); err != nil || result.Snapshot == nil || len(result.Snapshot.Nodes) != 8 {
		t.Fatal("missing progress", err)
	}

	checkPlan := func(t *testing.T, query string, args ...any) {
		rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE,BUFFERS,FORMAT TEXT) "+query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var plan string
			if err := rows.Scan(&plan); err != nil {
				t.Fatal(err)
			}
			t.Log(plan)
			if (strings.Contains(plan, "on jobs j ") || strings.Contains(plan, "on usage_reservations u ")) && strings.Contains(plan, "loops=100000") {
				t.Error("per-run work lookup on an entirely settled history")
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}

	}
	t.Run("OrganizationImpact", func(t *testing.T) {
		checkPlan(t, organizationImpactQuery, org)
		view, err := scanOrganizationImpact(tx.QueryRow(ctx, organizationImpactQuery, org))
		if err != nil || view != (organizationImpact{OrganizationID: org, EnabledBindings: 1, Projects: 1, Members: 5, Owners: 1, RunCount: 100000, Reports: reportCounts{Unmanaged: 5000}}) {
			t.Fatal("unexpected organization totals", view, err)
		}
	})
	t.Run("ProjectImpact", func(t *testing.T) {
		checkPlan(t, impactQuery, org, project)
		impact, err := scanImpact(tx.QueryRow(ctx, impactQuery, org, project))
		if err != nil || impact.ProjectID != project || impact.EnabledBindings != 1 || impact.DisabledBindings != 0 || impact.RunCount != 100000 || impact.UnfinishedJobs != 0 || impact.ReservedUnits != 0 || impact.Reports != (reportCounts{Unmanaged: 5000}) {
			t.Fatal("unexpected cross-project counts", impact, err)
		}
	})
}
