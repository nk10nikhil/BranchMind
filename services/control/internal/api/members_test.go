package api

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestMembers(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx := t.Context()
	db := pool(t, "bm_api")
	seed := pool(t, "bm_migrate")
	app, err := New(db, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	// Keep role changes and revocations independent of other tests.
	prefix := "management-" + token()[:10] + "-"
	var org string
	if err = seed.QueryRow(ctx, "INSERT INTO organizations(name) VALUES($1) RETURNING id", prefix).Scan(&org); err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Exec(ctx, "INSERT INTO projects(org_id,slug,name) VALUES($1,'sample','Synthetic')", org); err != nil {
		t.Fatal(err)
	}
	users := map[string]string{}
	for _, role := range []string{"owner", "admin", "engineer", "reviewer", "viewer"} {
		var id string
		err = seed.QueryRow(ctx, `WITH u AS (INSERT INTO users(name) VALUES ($1) RETURNING id,name),
		 i AS (INSERT INTO identities SELECT 'local',name,id FROM u)
		 INSERT INTO memberships(org_id,user_id,role) SELECT $2,id,$3 FROM u RETURNING user_id`, prefix+role, org, role).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		users[role] = id
	}
	owner, admin := login(t, app, prefix+"owner"), login(t, app, prefix+"admin")
	viewer, otherSession := login(t, app, prefix+"viewer"), login(t, app, prefix+"viewer")
	// Give the foreign actor its own isolated project even if another
	// scenario has already expanded the seeded Boreal organization.
	if _, err = seed.Exec(ctx, `WITH o AS (INSERT INTO organizations(name) VALUES ($1) RETURNING id),
        u AS (INSERT INTO users(name) VALUES ($1) RETURNING id,name),
        i AS (INSERT INTO identities SELECT 'local',name,id FROM u),
        m AS (INSERT INTO memberships(org_id,user_id,role) SELECT o.id,u.id,'owner' FROM o CROSS JOIN u)
        INSERT INTO projects(org_id,slug,name) SELECT id,'foreign','Foreign demo' FROM o`, prefix+"foreign"); err != nil {
		t.Fatal(err)
	}
	other := login(t, app, prefix+"foreign")
	otherID := check(t, other.request("GET", "me", "", ""), 200)["id"].(string)
	path := "organizations/" + org + "/members"
	edit := func(c client, user, role string, v int) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"userId": user, "role": role, "version": v})
		return c.request("POST", path+"/role", string(raw), "")
	}
	for _, c := range []client{viewer, login(t, app, prefix+"engineer"), login(t, app, prefix+"reviewer")} {
		check(t, c.request("GET", path, "", ""), 403)
		check(t, edit(c, users["admin"], "viewer", 1), 403)
	}
	check(t, other.request("GET", path, "", ""), 404)
	check(t, edit(other, users["viewer"], "admin", 1), 404)
	check(t, edit(owner, otherID, "viewer", 1), 404)
	other.org = org
	check(t, other.request("GET", path, "", ""), 404)
	for _, q := range []string{"limit=0", "limit=101", "limit=2&limit=3", "cursor=bad", "cursor="} {
		check(t, admin.request("GET", path+"?"+q, "", ""), 400)
	}
	got := map[string]bool{}
	url := path + "?limit=2"
	for i := 0; i < 3; i++ {
		page := check(t, admin.request("GET", url, "", ""), 200)
		items := page["items"].([]any)
		if len(items) != min(2, 5-2*i) {
			t.Fatal("incorrect page size")
		}
		for _, item := range items {
			m := item.(map[string]any)
			role := m["role"].(string)
			if len(m) != 4 || users[role] != m["userId"] || m["name"] != prefix+role || m["version"] != float64(1) || got[role] {
				t.Fatal("duplicate, foreign or invalid member")
			}
			got[role] = true
		}
		cursor, present := page["nextCursor"].(string)
		if present != (i < 2) {
			t.Fatal("incorrect page cursor")
		}
		url = path + "?limit=2&cursor=" + cursor
	}
	if len(got) != 5 {
		t.Fatal("missing team member")
	}
	for _, body := range []string{`{}`, `{"role":"owner","version":1,"userId":"x"}`, `{"role":"admin","extra":true}`} {
		check(t, owner.request("POST", path+"/role", body, ""), 400)
	}
	check(t, edit(owner, users["owner"], "viewer", 1), 403)
	check(t, edit(admin, users["admin"], "viewer", 1), 403)
	check(t, edit(admin, users["owner"], "viewer", 1), 403)
	check(t, edit(admin, users["viewer"], "owner", 1), 403)
	check(t, edit(admin, users["viewer"], "admin", 1), 403)
	check(t, edit(owner, users["viewer"], "root", 1), 400)
	check(t, edit(owner, users["viewer"], "engineer", 0), 400)
	check(t, edit(owner, users["viewer"], "viewer", 1), 409)

	stale := login(t, app, prefix+"owner")
	digest := sha256.Sum256([]byte(stale.cookie.Value))
	if _, err = seed.Exec(ctx, "UPDATE sessions SET authenticated_at=now()-interval '6 minutes' WHERE digest=$1", digest[:]); err != nil {
		t.Fatal(err)
	}
	if result := check(t, edit(stale, users["admin"], "viewer", 1), 403); result["code"] != "recent_login_required" {
		t.Fatal("did not require recent login")
	}

	// A busy session must not leave partial changes or expired credentials.
	lock, err := seed.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(ctx)
	if _, err = lock.Exec(ctx, "SELECT FROM sessions WHERE user_id=$1 FOR UPDATE", users["viewer"]); err != nil {
		t.Fatal(err)
	}
	check(t, edit(owner, users["viewer"], "reviewer", 1), 409)
	if err = lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	check(t, viewer.request("GET", "me", "", ""), 200)

	var wg sync.WaitGroup
	writes := make(chan *httptest.ResponseRecorder, 2)
	for _, c := range []client{owner, admin} {
		wg.Go(func() { writes <- edit(c, users["viewer"], "reviewer", 1) })
	}
	wg.Wait()
	close(writes)
	committed := 0
	for w := range writes {
		if w.Code == 409 {
			continue
		}
		m := check(t, w, 200)
		if m["userId"] != users["viewer"] || m["role"] != "reviewer" || m["version"] != float64(2) || m["name"] != prefix+"viewer" {
			t.Fatal("wrong updated member")
		}
		committed++
	}
	if committed != 1 {
		t.Fatal("expected exactly one role change")
	}
	check(t, edit(owner, users["viewer"], "engineer", 1), 409)
	check(t, viewer.request("GET", "me", "", ""), 401)
	check(t, otherSession.request("GET", "me", "", ""), 401)
	refresh := login(t, app, prefix+"viewer")
	if result := check(t, refresh.request("GET", "organizations", "", ""), 200)["items"].([]any)[0].(map[string]any); result["role"] != "reviewer" {
		t.Fatal("new session retained old role")
	}
	var auditCount int
	err = seed.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE org_id=$1 AND target=$2
	    AND action='member.role.viewer.reviewer' AND actor_id IN ($3,$4)`, org, users["viewer"], users["admin"], users["owner"]).Scan(&auditCount)
	if err != nil || auditCount != 1 {
		t.Fatal("role audit was not atomic", err)
	}
	check(t, edit(owner, users["viewer"], "admin", 2), 200)
	check(t, edit(admin, users["viewer"], "viewer", 3), 403)
	check(t, edit(owner, users["viewer"], "owner", 3), 200)
	check(t, edit(owner, users["viewer"], "viewer", 4), 200)

	// Check database guards separately from HTTP permission checks.
	var count int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM member_directory").Scan(&count); err != nil || count != 0 {
		t.Fatal("unscoped directory visible", err)
	}
	for _, actor := range []string{"viewer", "owner", "admin"} {
		err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if _, e := tx.Exec(ctx, "SELECT set_config('bm.actor',$1,true),set_config('bm.org',$2,true)", users[actor], org); e != nil {
				return e
			}
			var direct, visible, editable int
			e := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM memberships),(SELECT count(*) FROM member_directory),(SELECT count(*) FROM editable_members)`).Scan(&direct, &visible, &editable)
			if e != nil {
				return e
			}
			if direct != 1 || editable != 0 || (actor == "viewer" && visible != 0) || (actor != "viewer" && visible != 5) {
				return fmt.Errorf("unexpected grant for %s", actor)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// The database rejects prohibited promotions even when directly
	// addressing the checked view with a real administrator's session.
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		session := sha256.Sum256([]byte(admin.cookie.Value))
		if _, e := tx.Exec(ctx, `SELECT set_config('bm.actor',$1,true),
          set_config('bm.org',$2,true),set_config('bm.role_session',encode($3,'hex'),true)`, users["admin"], org, session[:]); e != nil {
			return e
		}
		var total int
		if e := tx.QueryRow(ctx, "SELECT count(*) FROM editable_members").Scan(&total); e != nil || total != 3 {
			t.Fatal("admin can edit only non-privileged peers", e)
		}
		_, e := tx.Exec(ctx, "UPDATE editable_members SET role='admin' WHERE user_id=$1", users["reviewer"])
		if e == nil {
			return errors.New("promotion unexpectedly succeeded")
		} // Roll back even on failed assertions.
		return e
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "44000" {
		t.Fatal("checked view failed to enforce role ceiling", err)
	}
	if _, err = db.Exec(ctx, "UPDATE memberships SET role='owner' WHERE false"); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatal("direct role change allowed", err)
	}
}
