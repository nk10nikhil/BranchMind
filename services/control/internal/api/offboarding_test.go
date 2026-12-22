package api

import (
	"crypto/sha256"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

func TestOffboardingPreview(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires scripts/control-test.sh")
	}
	ctx := t.Context()
	admin := pool(t, "bm_migrate")
	db := pool(t, "bm_api")
	app, err := New(db, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Private fixtures keep other tests' quotas and membership changes independent.
	var org string
	if err := admin.QueryRow(ctx, "INSERT INTO organizations(name) VALUES (gen_random_uuid()::text) RETURNING id").Scan(&org); err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO quotas(org_id,max_units) VALUES ($1,10000)", org)
	exec("INSERT INTO projects(org_id,slug,name) VALUES ($1,'preview','Preview')", org)
	exec("INSERT INTO policy_versions(org_id,project_id,version) SELECT org_id,id,1 FROM projects WHERE org_id=$1", org)
	actor := func(role string) client {
		t.Helper()
		name := role + "-" + org
		exec("INSERT INTO users(name) VALUES ($1) ON CONFLICT DO NOTHING", name)
		exec("INSERT INTO identities SELECT 'local',name,id FROM users WHERE name=$1 ON CONFLICT DO NOTHING", name)
		exec("INSERT INTO memberships(org_id,user_id,role) SELECT $1,id,$2 FROM users WHERE name=$3 ON CONFLICT DO NOTHING", org, role, name)
		return login(t, app, name)
	}
	owner := actor("owner")
	path := "projects/" + owner.project + "/offboarding-preview"
	orgPath := "organizations/" + org + "/offboarding-preview"
	check(t, client{api: app}.request("GET", orgPath, "", ""), 401)
	check(t, owner.request("GET", orgPath+"?confirm=yes", "", ""), 400)
	check(t, owner.request("GET", "organizations/00000000-0000-0000-0000-000000000000/offboarding-preview", "", ""), 404)
	check(t, client{api: app}.request("GET", path, "", ""), 401)
	var manager client
	for _, role := range []string{"admin", "engineer", "reviewer", "viewer"} {
		user := actor(role)
		if role == "admin" {
			manager = user
		}
		check(t, user.request("GET", path, "", ""), 403)
		check(t, user.request("GET", orgPath, "", ""), 403)
	}
	stale := actor("owner")
	digest := sha256.Sum256([]byte(stale.cookie.Value))
	exec("UPDATE sessions SET authenticated_at=now()-interval '5 minutes' WHERE digest=$1", digest[:])
	if check(t, stale.request("GET", path, "", ""), 403)["code"] != "recent_login_required" {
		t.Fatal("missing reauthentication")
	}
	check(t, stale.request("GET", orgPath, "", ""), 403)
	foreign := check(t, owner.request("GET", "projects/00000000-0000-0000-0000-000000000000/offboarding-preview", "", ""), 404)
	var other string
	if err := admin.QueryRow(ctx, "SELECT id FROM projects WHERE org_id<>$1 LIMIT 1", org).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if check(t, owner.request("GET", "projects/"+other+"/offboarding-preview", "", ""), 404)["code"] != foreign["code"] {
		t.Fatal("foreign project disclosed")
	}
	check(t, owner.request("GET", path+"?confirm=true", "", ""), 400)
	check(t, owner.request("GET", path, "{}", ""), 400)
	if got := owner.request("DELETE", path, "", ""); got.Code != 405 {
		t.Fatal("unexpected method", got.Code)
	}

	preview := func(project string) map[string]any {
		t.Helper()
		w := owner.request("GET", "projects/"+project+"/offboarding-preview", "", "")
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cacheable preview")
		}
		return check(t, w, 200)
	}
	empty := preview(owner.project)
	sibling := check(t, owner.request("POST", "projects", `{"name":"Other","slug":"other"}`, ""), 201)["id"].(string)
	// Both disabled and enabled local links matter during offboarding.
	var installation int64
	if err := admin.QueryRow(ctx, "SELECT coalesce(max(installation_id),710000)+1 FROM repository_bindings").Scan(&installation); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO repository_bindings(org_id,project_id,installation_id,repository_id,enabled)
 VALUES ($1,$2,$4,710001,true),($1,$2,$4,710002,false),($1,$3,$4,710003,true)`, org, owner.project, sibling, installation)
	exec(`INSERT INTO repository_bindings(org_id,project_id,installation_id,repository_id,enabled)
 SELECT org_id,id,$2,710004,true FROM projects WHERE id=$1`, other, installation)
	// Verify the database boundary independently of HTTP authorization.
	var foreignOrg string
	if err := admin.QueryRow(ctx, "SELECT org_id FROM projects WHERE id=$1", other).Scan(&foreignOrg); err != nil {
		t.Fatal(err)
	}
	for _, c := range []client{owner, manager, stale} {
		func() {
			tx, err := db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM binding_inventory($1,NULL)", org).Scan(&n); err != nil || n != 0 {
				t.Fatal("missing context", n, err)
			}
			sum := sha256.Sum256([]byte(c.cookie.Value))
			tag, err := tx.Exec(ctx, `SELECT set_config('bm.org',$1,true),set_config('bm.actor',user_id::text,true),
 set_config('bm.role_session',encode(digest,'hex'),true) FROM sessions WHERE digest=$2`, org, sum[:])
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatal("session setup", err)
			}
			var safe bool
			if err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM repository_bindings)
 AND NOT pg_has_role('bm_binding_inventory','MEMBER')
 AND NOT EXISTS (SELECT FROM binding_inventory($1,NULL))`, foreignOrg).Scan(&safe); err != nil || !safe {
				t.Fatal("binding disclosure", err)
			}
			want := 0
			if c.cookie.Value == owner.cookie.Value {
				want = 1
			}
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM binding_inventory($1,NULL)`, org).Scan(&n); err != nil || n != want {
				t.Fatal("binding access", n, err)
			}
		}()
	}
	q := scheduler.Queue{Pool: pool(t, "bm_scheduler")}
	for i, state := range []string{"active", "expired", "deleted", "quarantined", "unmanaged"} {
		id := check(t, owner.intake(fmt.Sprintf("preview-%d", i), i), 202)["id"].(string)
		lease, err := q.Claim(ctx)
		if err != nil || lease.RunID != id {
			t.Fatal("wrong lease", err)
		}
		if err := q.Publish(ctx, lease, "pass", 1, scheduler.Report{ID: lease.Attempt, Size: 2, Sum: sha256.Sum256([]byte("{}")), ManagedJSON: state != "unmanaged"}); err != nil {
			t.Fatal(err)
		}
		if state != "active" {
			exec("UPDATE reports SET expires_at=now()-interval '1 day' WHERE org_id=$1 AND run_id=$2", org, id)
		}
		if state == "deleted" || state == "quarantined" {
			exec("UPDATE deletion_tasks SET state=$3,finished_at=now() WHERE org_id=$1 AND run_id=$2", org, id, state)
		}
	}
	queued := check(t, owner.intake("preview-job", 42), 202)["id"].(string)
	expected := map[string]any{"removalEligible": false, "enabledBindings": float64(1), "disabledBindings": float64(1), "projectId": owner.project, "projectVersion": float64(1), "policyVersions": float64(1), "runCount": float64(6), "unfinishedJobs": float64(1), "reservedUnits": float64(300),
		"reports": map[string]any{"active": float64(1), "expired": float64(1), "deleted": float64(1), "quarantined": float64(1), "unmanaged": float64(1)}}
	for range 2 {
		if got := preview(owner.project); !reflect.DeepEqual(got, expected) {
			t.Fatal("wrong preview", got)
		}
	}
	if empty["enabledBindings"] != float64(0) || empty["disabledBindings"] != float64(0) {
		t.Fatal("unexpected initial counts", empty)
	}
	empty["enabledBindings"] = float64(1)
	empty["projectId"] = sibling
	empty["removalEligible"] = true
	if got := preview(sibling); !reflect.DeepEqual(got, empty) || got["runCount"] != float64(0) {
		t.Fatal("project totals leaked", got)
	}
	exec(`INSERT INTO invitations(org_id,organization,recipient,issuer,role)
        SELECT o.id,o.name,u.id,a.id,'viewer' FROM organizations o, users u, users a
        WHERE o.id=$1 AND a.name=$2 AND u.name='sam'`, org, "owner-"+org)
	// Expired invitations can remain pending until the next invitation action.
	exec(`INSERT INTO invitations(org_id,organization,recipient,issuer,role,created_at,expires_at)
 SELECT o.id,o.name,u.id,a.id,'viewer',now()-interval '25 hours',now()-interval '1 hour'
 FROM organizations o,users u,users a WHERE o.id=$1 AND a.name=$2 AND u.name='bob'`, org, "owner-"+org)
	wantOrg := map[string]any{
		"enabledBindings": float64(2), "disabledBindings": float64(1),
		"organizationId": org, "projects": float64(2), "members": float64(5),
		"owners": float64(1), "invitations": float64(1), "runCount": float64(6),
		"unfinishedJobs": float64(1), "reservedUnits": float64(300), "reports": expected["reports"],
	}
	if got := check(t, owner.request("GET", orgPath, "", ""), 200); !reflect.DeepEqual(got, wantOrg) {
		t.Fatal("wrong organization inventory", got)
	}
	exec("UPDATE repository_bindings SET enabled=false WHERE org_id=$1", org)
	wantOrg["enabledBindings"] = float64(0)
	wantOrg["disabledBindings"] = float64(3)
	exec("UPDATE invitations SET state='revoked' WHERE org_id=$1", org)
	check(t, owner.request("POST", "runs/"+queued+"/cancel", "", ""), 200)
	for _, key := range []string{"invitations", "unfinishedJobs", "reservedUnits"} {
		wantOrg[key] = float64(0)
	}
	if got := check(t, owner.request("GET", orgPath, "", ""), 200); !reflect.DeepEqual(got, wantOrg) {
		t.Fatal("stale organization inventory", got)
	}
	if got := preview(owner.project); got["unfinishedJobs"] != float64(0) || got["reservedUnits"] != float64(0) {
		t.Fatal("stale settlement", got)
	}
	check(t, owner.request("GET", path, "", ""), 429)
	for range 5 {
		check(t, owner.request("GET", orgPath, "", ""), 200)
	}
	check(t, owner.request("GET", orgPath, "", ""), 429)
}
