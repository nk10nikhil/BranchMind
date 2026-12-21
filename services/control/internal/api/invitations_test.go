package api

import (
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestInvitations(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires a disposable cluster")
	}
	ctx := t.Context()
	admin := pool(t, "bm_migrate")
	db := pool(t, "bm_api")
	app, err := New(db, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	prefix := "access-" + token()[:10] + "-"
	var org string
	if err = admin.QueryRow(ctx, "INSERT INTO organizations(name) VALUES($1) RETURNING id", prefix).Scan(&org); err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO projects(org_id,name,slug) VALUES ($1,'Test','team')", org)
	users := map[string]string{}
	sign := func(name string) client {
		c := client{api: app, org: org}
		w := c.request("POST", "local/session", fmt.Sprintf(`{"user":"%s"}`, prefix+name), "")
		check(t, w, 200)
		c.cookie = w.Result().Cookies()[0]
		return c
	}
	for _, name := range []string{"owner", "admin", "viewer", "guest", "other"} {
		var id string
		if err := admin.QueryRow(ctx, `INSERT INTO users(name) VALUES($1) RETURNING id`, prefix+name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		users[name] = id
		exec("INSERT INTO identities VALUES ('local',$1,$2)", prefix+name, id)
		if name != "guest" && name != "other" {
			exec("INSERT INTO memberships(org_id,user_id,role) VALUES ($1,$2,$3)", org, id, name)
		}
	}
	owner, manager, viewer := sign("owner"), sign("admin"), sign("viewer")
	guest, older, other := sign("guest"), sign("guest"), sign("other")
	path := "organizations/" + org
	issue := func(c client, name, role string, status int) string {
		t.Helper()
		body := fmt.Sprintf(`{"name":"%s","role":"%s"}`, prefix+name, role)
		got := check(t, c.request("POST", path+"/invitations", body, ""), status)
		if status != 201 {
			return ""
		}
		expires, e := time.Parse(time.RFC3339Nano, got["expiresAt"].(string))
		if e != nil || time.Until(expires) < 23*time.Hour || time.Until(expires) > 24*time.Hour || got["name"] != prefix+name || got["organization"] != prefix || got["orgId"] != org || got["role"] != role || len(got) != 6 {
			t.Fatal(got)
		}
		return got["id"].(string)
	}
	list := func(c client, p string) []any {
		return check(t, c.request("GET", p, "", ""), 200)["items"].([]any)
	}
	remove := func(c client, name string, version, status int) {
		t.Helper()
		body := fmt.Sprintf(`{"userId":"%s","version":%d}`, users[name], version)
		check(t, c.request("POST", path+"/members/remove", body, ""), status)
	}
	stale := sign("admin")
	hash := sha256.Sum256([]byte(stale.cookie.Value))
	exec("UPDATE sessions SET authenticated_at=now()-interval '6 minutes' WHERE digest=$1", hash[:])
	issue(stale, "guest", "viewer", 403)
	issue(viewer, "guest", "viewer", 403)
	issue(manager, "guest", "owner", 400)
	issue(manager, "guest", "admin", 400)
	issue(owner, "viewer", "viewer", 409)
	issue(owner, "unknown", "viewer", 404)
	remove(stale, "viewer", 1, 403)
	remove(manager, "owner", 1, 403)
	remove(owner, "owner", 1, 403)
	remove(manager, "admin", 1, 403)
	remove(viewer, "admin", 1, 403)
	remove(owner, "guest", 1, 404)
	invitation := issue(manager, "guest", "reviewer", 201)
	issue(owner, "guest", "viewer", 409)
	if len(list(guest, "organizations")) != 0 || len(list(guest, "invitations")) != 1 || len(list(other, "invitations")) != 0 || len(list(owner, path+"/invitations")) != 1 {
		t.Fatal("wrong audience")
	}
	check(t, viewer.request("GET", path+"/invitations", "", ""), 403)
	accept := func(c client, id string) *httptest.ResponseRecorder {
		return c.request("POST", "invitations/"+id+"/accept", "", "")
	}
	revoke := func(c client, id string) *httptest.ResponseRecorder {
		return c.request("POST", "invitations/"+id+"/revoke", "", "")
	}
	// No database or HTTP control may promote another account by guessing
	// its invitation identifier, even if the actor is a manager elsewhere.
	var foreignOrg string
	if err = admin.QueryRow(ctx, "INSERT INTO organizations(name) VALUES($1) RETURNING id", prefix+"foreign").Scan(&foreignOrg); err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO memberships(org_id,user_id,role) VALUES ($1,$2,'owner')", foreignOrg, users["other"])
	foreign := other
	foreign.org = foreignOrg
	if len(list(foreign, "organizations/"+foreignOrg+"/invitations")) != 0 {
		t.Fatal("other tenant saw invitations")
	}
	check(t, revoke(foreign, invitation), 404)
	check(t, foreign.request("GET", path+"/invitations", "", ""), 404)
	check(t, foreign.request("POST", path+"/members/remove", `{}`, ""), 404)
	var safe bool
	if err = db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM invitations)
 AND NOT EXISTS (SELECT FROM removable_members)
 AND NOT has_table_privilege('memberships','DELETE')
 AND NOT has_any_column_privilege('memberships','INSERT')
 AND NOT has_column_privilege('invitations','role','UPDATE')
 AND NOT has_column_privilege('invitations','expires_at','UPDATE')
 AND NOT has_table_privilege('membership_revisions','SELECT')
 AND NOT has_function_privilege('enroll_invitee()','EXECUTE')
 AND NOT has_function_privilege('remember_membership()','EXECUTE')
 AND NOT pg_has_role('bm_team_access','MEMBER')
 AND NOT pg_has_role('bm_scheduler','bm_team_access','MEMBER')`).Scan(&safe); err != nil || !safe {
		t.Fatal("unsafe team access grants", err)
	}
	// Exercise write restrictions independently from HTTP validation.
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('bm.org',$1,true),set_config('bm.actor',$2,true)", org, users["owner"]); err != nil {
		t.Fatal(err)
	}
	if tag, e := tx.Exec(ctx, "DELETE FROM removable_members"); e != nil || tag.RowsAffected() != 0 {
		t.Fatal("missing recent session permitted removal", e)
	}
	if tag, e := tx.Exec(ctx, "UPDATE invitations SET state='revoked' WHERE id=$1", invitation); e != nil || tag.RowsAffected() != 0 {
		t.Fatal("missing recent session permitted revocation", e)
	}
	current := sha256.Sum256([]byte(manager.cookie.Value))
	if _, err = tx.Exec(ctx, "SELECT set_config('bm.actor',$1,true),set_config('bm.role_session',encode($2,'hex'),true)", users["admin"], current[:]); err != nil {
		t.Fatal(err)
	}
	if tag, e := tx.Exec(ctx, "DELETE FROM removable_members WHERE user_id IN ($1,$2)", users["admin"], users["owner"]); e != nil || tag.RowsAffected() != 0 {
		t.Fatal("administrator removed protected member", e)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	check(t, accept(other, invitation), 404)
	check(t, revoke(stale, invitation), 403)
	check(t, revoke(owner, invitation), 204)
	check(t, accept(guest, invitation), 404)
	check(t, revoke(owner, invitation), 404)
	invitation = issue(owner, "guest", "viewer", 201)
	exec("UPDATE invitations SET created_at=now()-interval '2 days',expires_at=now()-interval '1 day' WHERE id=$1", invitation)
	check(t, accept(guest, invitation), 404)
	invitation = issue(owner, "guest", "engineer", 201)
	check(t, guest.request("POST", "invitations/"+invitation+"/accept", `{"role":"owner"}`, ""), 400)
	check(t, accept(guest, invitation), 204)
	check(t, accept(guest, invitation), 404)
	if got := list(guest, "organizations"); len(got) != 1 || got[0].(map[string]any)["role"] != "engineer" {
		t.Fatal(got)
	}
	check(t, older.request("GET", "me", "", ""), 401)
	check(t, guest.request("GET", "projects", "", ""), 200)
	remove(owner, "guest", 2, 409)
	// No partial session revocation or membership deletion on lock contention.
	lock, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(ctx)
	if _, err = lock.Exec(ctx, "SELECT FROM sessions WHERE user_id=$1 FOR UPDATE", users["guest"]); err != nil {
		t.Fatal(err)
	}
	remove(manager, "guest", 1, 409)
	if err = lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	check(t, guest.request("GET", "projects", "", ""), 200)
	remove(manager, "guest", 1, 204)
	check(t, guest.request("GET", "me", "", ""), 401)
	guest = sign("guest")
	check(t, guest.request("GET", "projects", "", ""), 404)
	invitation = issue(owner, "guest", "viewer", 201)
	check(t, accept(guest, invitation), 204)
	remove(owner, "guest", 1, 409)
	remove(owner, "guest", 2, 204)
	invitation = issue(manager, "other", "viewer", 201)
	remove(owner, "admin", 1, 204)
	check(t, accept(other, invitation), 404)
	check(t, manager.request("GET", "me", "", ""), 401)
	var ok bool
	if err = admin.QueryRow(ctx, `SELECT count(*) FILTER (WHERE action='invitation.accepted')=2
 AND count(*) FILTER (WHERE action='invitation.revoked')=1
 AND count(*) FILTER (WHERE action='member.removed')=3
 AND count(*) FILTER (WHERE action='invitation.created')=5 FROM audit_events WHERE org_id=$1`, org).Scan(&ok); err != nil || !ok {
		t.Fatal("audit mismatch", err)
	}
	// Exactly one competing transition may consume each pending invitation.
	grant := issue(owner, "other", "reviewer", 201)
	results := make(chan *httptest.ResponseRecorder, 2)
	go func() { results <- revoke(owner, grant) }()
	go func() { results <- accept(other, grant) }()
	winner, loser := <-results, <-results
	if loser.Code == 204 {
		winner, loser = loser, winner
	}
	check(t, winner, 204)
	check(t, loser, 404)
	if err = admin.QueryRow(ctx, `SELECT (state='accepted')=EXISTS(
 SELECT FROM memberships m WHERE m.org_id=i.org_id AND m.user_id=i.recipient)
 AND state IN ('accepted','revoked')
 AND (SELECT count(*) FROM audit_events WHERE target=i.id AND action IN ('invitation.accepted','invitation.revoked'))=1
 FROM invitations i WHERE id=$1`, grant).Scan(&ok); err != nil || !ok {
		t.Fatal("non-atomic competing invitation transitions", err)
	}
}
