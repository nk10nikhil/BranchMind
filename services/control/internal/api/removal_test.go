package api

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

func TestProjectRemoval(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx := t.Context()
	admin := pool(t, "bm_migrate")
	q := scheduler.Queue{Pool: pool(t, "bm_scheduler")}
	a, err := New(pool(t, "bm_api"), origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	// A second owner in another organization must not observe, submit,
	// or cancel this request even with the exact project and request IDs.
	var outsiderName string
	if err := admin.QueryRow(ctx, `WITH o AS (INSERT INTO organizations(name) VALUES(gen_random_uuid()::text) RETURNING id),
 u AS (INSERT INTO users(name) VALUES(gen_random_uuid()::text) RETURNING id,name),
 p AS (INSERT INTO projects(org_id,name,slug) SELECT id,'Outside','outside' FROM o),
 m AS (INSERT INTO memberships(org_id,user_id,role) SELECT o.id,u.id,'owner' FROM o,u)
 INSERT INTO identities SELECT 'local',name,id FROM u RETURNING subject`).Scan(&outsiderName); err != nil {
		t.Fatal(err)
	}
	outsider := login(t, a, outsiderName)
	for _, scenario := range []string{"remove", "cancel", "binding", "policy", "rename", "revocation", "role", "run", "locked", "stale", "rollback"} {
		t.Run(scenario, func(t *testing.T) {
			var org, ticket, second, run string
			if err := admin.QueryRow(ctx, `INSERT INTO organizations(name) VALUES(gen_random_uuid()::text)
 RETURNING id,gen_random_uuid(),gen_random_uuid()`).Scan(&org, &ticket, &second); err != nil {
				t.Fatal(err)
			}
			exec := func(sql string, args ...any) {
				t.Helper()
				if tag, err := admin.Exec(ctx, sql, args...); err != nil || tag.RowsAffected() != 1 {
					t.Fatal("setup failed", tag, err)
				}
			}
			exec("INSERT INTO quotas(org_id,max_units) VALUES($1,10000)", org)
			exec("INSERT INTO projects(org_id,name,slug) VALUES($1,'Legacy','legacy')", org)
			exec("INSERT INTO policy_versions(org_id,project_id,version) SELECT org_id,id,1 FROM projects WHERE org_id=$1", org)
			account := func(role string) client {
				name := role + "-" + org
				exec("INSERT INTO users(name) VALUES($1)", name)
				exec("INSERT INTO identities SELECT 'local',name,id FROM users WHERE name=$1", name)
				exec("INSERT INTO memberships(org_id,user_id,role) SELECT $1,id,$2 FROM users WHERE name=$3", org, role, name)
				return login(t, a, name)
			}
			owner, manager := account("owner"), account("admin")
			id := check(t, owner.request("POST", "projects", `{"name":"Empty","slug":"empty"}`, ""), 201)["id"].(string)
			path := "projects/" + id + "/removal"
			payload := fmt.Sprintf(`{"action":"request","confirmProjectId":"%s","confirmSlug":"empty","expectedVersion":1,"requestId":"%s"}`, id, ticket)
			post := func(body string, status int) any {
				t.Helper()
				return check(t, owner.request("POST", path, body, ""), status)["state"]
			}
			check(t, owner.request("GET", path, "", ""), 404)
			check(t, manager.request("POST", path, payload, ""), 403)
			check(t, manager.request("GET", path, "", ""), 403)
			if scenario == "stale" {
				sum := sha256.Sum256([]byte(owner.cookie.Value))
				exec("UPDATE sessions SET authenticated_at=now()-interval '6 minutes' WHERE digest=$1", sum[:])
				post(payload, 403)
				return
			}
			legacy := strings.NewReplacer(id, owner.project, "empty", "legacy").Replace(payload)
			check(t, owner.request("POST", "projects/"+owner.project+"/removal", legacy, ""), 409)
			post(strings.Replace(payload, id, owner.project, 1), 400)
			post(strings.Replace(payload, "empty", "wrong", 1), 409)
			for range 2 {
				if post(payload, 200) != "pending" {
					t.Fatal("missing pending receipt")
				}
			}
			post(strings.Replace(payload, ticket, second, 1), 409)
			if scenario == "remove" {
				check(t, outsider.request("GET", path, "", ""), 404)
				check(t, outsider.request("POST", path, payload, ""), 409)
				check(t, outsider.request("POST", path, strings.Replace(payload, "request", "cancel", 1), ""), 409)
			}
			if got, err := q.ProcessRemoval(ctx); err != nil || got != "" {
				t.Fatal("grace period", got, err)
			}
			want := "blocked"
			switch scenario {
			case "cancel":
				want = "cancelled"
				// Saturating the request allowance cannot consume cancellation capacity.
				for range 11 {
					w := owner.request("POST", path, payload, "")
					if w.Code == 429 {
						break
					}
					check(t, w, 200)
				}
				post(payload, 429)
				for range 2 {
					if post(strings.Replace(payload, "request", "cancel", 1), 200) != want {
						t.Fatal("cancel failed")
					}
				}
			case "binding":
				exec(`INSERT INTO repository_bindings(org_id,project_id,installation_id,repository_id,enabled)
 SELECT $1,$2,coalesce(max(installation_id),710000)+1,710005,false FROM repository_bindings`, org, id)
			case "policy":
				exec("INSERT INTO policy_versions(org_id,project_id,version) VALUES($1,$2,2)", org, id)
			case "rename":
				exec("UPDATE projects SET slug='changed' WHERE org_id=$1 AND id=$2", org, id)
			case "revocation":
				sum := sha256.Sum256([]byte(owner.cookie.Value))
				exec("UPDATE sessions SET revoked_at=now() WHERE digest=$1", sum[:])
			case "role":
				exec("UPDATE memberships SET role='engineer' WHERE org_id=$1 AND role='owner'", org)
			case "run":
				owner.project = id
				run = check(t, owner.intake("during-removal", 1), 202)["id"].(string)
			case "locked":
				tx, err := admin.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				if _, err := tx.Exec(ctx, "SELECT 1 FROM projects WHERE id=$1 FOR UPDATE", id); err != nil {
					t.Fatal(err)
				}
			default:
				want = "removed"
			}
			exec("UPDATE project_removals SET requested_at=now()-interval '31 seconds' WHERE org_id=$1", org)
			if scenario == "rollback" {
				tx, err := q.Pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				var outcome string
				if err := tx.QueryRow(ctx, "SELECT process_project_removal()").Scan(&outcome); err != nil || outcome != "removed" {
					t.Fatal(outcome, err)
				}
				if got, err := q.ProcessRemoval(ctx); err != nil || got != "" {
					t.Fatal("second worker", got, err)
				}
				if err := tx.Rollback(ctx); err != nil {
					t.Fatal(err)
				}
				check(t, owner.request("GET", "projects/"+id, "", ""), 200)
			}
			outcome, err := q.ProcessRemoval(ctx)
			if err != nil || (want == "cancelled" && outcome != "") || (want != "cancelled" && outcome != want) {
				t.Fatal("settlement", want, outcome, err)
			}
			if got, err := q.ProcessRemoval(ctx); err != nil || got != "" {
				t.Fatal("duplicate", got, err)
			}
			var ok bool
			if err := admin.QueryRow(ctx, `SELECT state=$3 AND session_proof IS NULL
 AND (EXISTS(SELECT FROM projects WHERE org_id=$1 AND id=$2))=($3<>'removed')
 AND (EXISTS(SELECT FROM policy_versions WHERE org_id=$1 AND project_id=$2 AND version=1))=($3<>'removed')
 AND (SELECT count(*) FROM audit_events WHERE org_id=$1 AND target=$2 AND action LIKE 'project.remov%')=2
 FROM project_removals WHERE org_id=$1 AND project_id=$2`, org, id, want).Scan(&ok); err != nil || !ok {
				t.Fatal("receipt, project, policy or audit", err)
			}
			if scenario != "role" && scenario != "revocation" {
				latest := check(t, owner.request("GET", path, "", ""), 200)
				if len(latest) != 3 || latest["state"] != want || latest["requestId"] != ticket || (scenario != "cancel" && post(payload, 200) != want) {
					t.Fatal("terminal receipt", latest)
				}
			}
			if scenario == "run" {
				check(t, owner.request("POST", "runs/"+run+"/cancel", "", ""), 200)
			}
		})
	}
}
