package api

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/local"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

func TestReportHold(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx := t.Context()
	admin := pool(t, "bm_migrate")
	db := pool(t, "bm_api")
	a, err := New(db, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	var org string
	if err := admin.QueryRow(ctx, "INSERT INTO organizations(name) VALUES(gen_random_uuid()::text) RETURNING id").Scan(&org); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO quotas(org_id,max_units) VALUES($1,10000)", org)
	exec("INSERT INTO projects(org_id,slug,name) VALUES ($1,'holds','Holds')", org)
	exec("INSERT INTO policy_versions(org_id,project_id,version) SELECT org_id,id,1 FROM projects WHERE org_id=$1", org)
	account := func(role string) client {
		name := role + "-" + org
		exec("INSERT INTO users(name) VALUES ($1)", name)
		exec("INSERT INTO identities SELECT 'local',name,id FROM users WHERE name=$1", name)
		exec("INSERT INTO memberships(org_id,user_id,role) SELECT $1,id,$2 FROM users WHERE name=$3", org, role, name)
		return login(t, a, name)
	}
	owner := account("owner")
	id := check(t, owner.intake("hold-report", 3), 202)["id"].(string)
	path := "runs/" + id + "/retention-hold"
	check(t, owner.request("GET", path, "", ""), 404)
	q := scheduler.Queue{Pool: pool(t, "bm_scheduler")}
	lease, err := q.Claim(ctx)
	if err != nil || lease.RunID != id {
		t.Fatal("claim", err)
	}
	if err := q.Publish(ctx, lease, "pass", 1, scheduler.Report{ID: id, Size: 2, Sum: sha256.Sum256([]byte("{}")), ManagedJSON: true}); err != nil {
		t.Fatal(err)
	}
	payload := func(action string, version int) string {
		return fmt.Sprintf(`{"action":"%s","version":%d,"confirmRunId":"%s"}`, action, version, id)
	}
	read := func(held bool, version int) {
		t.Helper()
		v := check(t, owner.request("GET", path, "", ""), 200)
		if len(v) != 3 || v["held"] != held || v["version"] != float64(version) || v["runId"] != id {
			t.Fatal(v)
		}
	}
	beginOwner := func() pgx.Tx {
		tx, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256([]byte(owner.cookie.Value))
		if _, err := tx.Exec(ctx, `SELECT set_config('bm.org',$1,true),
 set_config('bm.actor',user_id::text,true),set_config('bm.role_session',encode(digest,'hex'),true)
 FROM sessions WHERE digest=$2`, org, digest[:]); err != nil {
			tx.Rollback(ctx)
			t.Fatal(err)
		}
		return tx
	}
	// The statement starts in time, but the row is reached past its
	// deadline. A crashed sweeper could already have removed the bytes.
	func() {
		tx := beginOwner()
		defer tx.Rollback(ctx)
		exec("UPDATE deletion_tasks SET available_at=clock_timestamp()+interval '100 milliseconds' WHERE org_id=$1 AND run_id=$2", org, id)
		if tag, err := tx.Exec(ctx, `WITH delay AS MATERIALIZED (SELECT pg_sleep(0.15))
 UPDATE deletion_tasks SET held=true FROM delay WHERE org_id=$1 AND run_id=$2`, org, id); err != nil || tag.RowsAffected() != 0 {
			t.Fatal("accepted hold after cleanup deadline", err)
		}
	}()
	exec("UPDATE deletion_tasks SET available_at=now()+interval '7 days' WHERE org_id=$1 AND run_id=$2", org, id)
	read(false, 1)
	check(t, owner.request("GET", path+"?held=true", "", ""), 400)
	check(t, owner.request("GET", path, "{}", ""), 400)
	retention := "organizations/" + org + "/retention"
	for _, role := range []string{"admin", "viewer", "reviewer", "engineer"} {
		c := account(role)
		check(t, c.request("GET", path, "", ""), 403)
		check(t, c.request("POST", path, payload("hold", 1), ""), 403)
	}
	check(t, owner.request("POST", path, payload("erase", 1), ""), 400)
	check(t, owner.request("POST", path, `{"version":1,"action":"hold"}`, ""), 400)
	stale := login(t, a, "owner-"+org)
	hash := sha256.Sum256([]byte(stale.cookie.Value))
	exec("UPDATE sessions SET authenticated_at=now()-interval '6 minutes' WHERE digest=$1", hash[:])
	check(t, stale.request("POST", path, payload("hold", 1), ""), 403)
	peer := login(t, a, "owner-"+org)
	result := make(chan int, 2)
	for _, c := range []client{owner, peer} {
		go func() { result <- c.request("POST", path, payload("hold", 1), "").Code }()
	}
	first, second := <-result, <-result
	if !((first == 200 && second == 409) || (first == 409 && second == 200)) {
		t.Fatal(first, second)
	}
	read(true, 2)
	var project string
	if err := admin.QueryRow(ctx, "SELECT id FROM projects WHERE org_id=$1", org).Scan(&project); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{retention, "organizations/" + org + "/offboarding-preview", "projects/" + project + "/offboarding-preview"} {
		v := check(t, owner.request("GET", route, "", ""), 200)
		if route != retention {
			v = v["reports"].(map[string]any)
		}
		if v["held"] != float64(1) || v["active"] != float64(1) {
			t.Fatal(route, v)
		}
	}
	check(t, peer.request("POST", path, payload("release", 1), ""), 409)
	exec("UPDATE reports SET expires_at=now()-interval '1 minute' WHERE org_id=$1 AND run_id=$2", org, id)
	check(t, owner.request("GET", "runs/"+id+"/report", "", ""), 404)
	check(t, owner.request("POST", path, payload("release", 2), ""), 200)
	read(false, 3)
	check(t, owner.request("POST", path, payload("hold", 1), ""), 409)
	// Exercise the real cleanup implementation on a private synthetic file.
	t.Chdir(t.TempDir())
	dir := filepath.Join(".branchmind", id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "run.json")
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	check(t, owner.request("POST", path, payload("hold", 3), ""), 200)
	exec("UPDATE deletion_tasks SET available_at=now()-interval '1 minute' WHERE org_id=$1 AND run_id=$2", org, id)
	if err := local.SweepOne(ctx, q.Pool); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("held report swept", err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "{}" {
		t.Fatal("held bytes lost", err)
	}
	if tag, err := q.Pool.Exec(ctx, "UPDATE deletion_tasks SET state='deleted',finished_at=now() WHERE org_id=$1 AND run_id=$2", org, id); err != nil || tag.RowsAffected() != 0 {
		t.Fatal("scheduler bypassed hold", err)
	}
	read(true, 4)
	// Roll back a release mid-flight. Neither cleanup nor the audit trail
	// should observe a change that did not commit.
	tx := beginOwner()
	defer tx.Rollback(ctx)
	if tag, err := tx.Exec(ctx, "UPDATE deletion_tasks SET held=false WHERE org_id=$1 AND run_id=$2", org, id); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("release in transaction", err)
	}
	if err := local.SweepOne(ctx, q.Pool); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("uncommitted release allowed cleanup", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	read(true, 4)
	if v := check(t, owner.request("GET", retention, "", ""), 200); v["held"] != float64(1) || v["expired"] != float64(1) {
		t.Fatal(v)
	}
	check(t, owner.request("POST", path, payload("release", 4), ""), 200)
	if v := check(t, owner.request("GET", retention, "", ""), 200); v["held"] != nil || v["expired"] != float64(1) {
		t.Fatal(v)
	}
	check(t, owner.request("GET", path, "", ""), 404)
	check(t, owner.request("POST", path, payload("hold", 5), ""), 429)
	// A second API instance still cannot take a hold once cleanup is due.
	owner.api, err = New(db, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	check(t, owner.request("POST", path, payload("hold", 5), ""), 409)
	if err := local.SweepOne(ctx, q.Pool); err != nil {
		t.Fatal("cleanup after release", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("released file still exists", err)
	}
	var events int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE org_id=$1 AND target=$2 AND action IN ('report.held','report.released')`, org, id).Scan(&events); err != nil || events != 4 {
		t.Fatal("wrong event count", events, err)
	}
}
