package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

const origin = "http://127.0.0.1:3000"

var revisions = Environments{Revisions: Revisions{Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40)}, Fixed: strings.Repeat("d", 40)}

type client struct {
	api          *API
	cookie       *http.Cookie
	org, project string
}

func (c client) request(method, path, body, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:8080/v1/"+path, strings.NewReader(body))
	r.Header.Set("Origin", origin)
	r.Header.Set("X-BranchMind", "1")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", key)
	r.Header.Set("X-Organization-ID", c.org)
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	w := httptest.NewRecorder()
	c.api.ServeHTTP(w, r)
	return w
}
func check(t *testing.T, w *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	if w.Code != status {
		t.Fatalf("want %d, got %d: %s", status, w.Code, w.Body.String())
	}
	var result map[string]any
	if status != 204 {
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}
func login(t *testing.T, a *API, name string) client {
	t.Helper()
	c := client{api: a}
	login := c.request("POST", "local/session", fmt.Sprintf(`{"user":"%s"}`, name), "")
	check(t, login, 200)
	c.cookie = login.Result().Cookies()[0]
	if !c.cookie.HttpOnly || c.cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("insecure cookie")
	}
	for _, path := range []string{"organizations", "projects"} {
		items := check(t, c.request("GET", path, "", ""), 200)["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("expected isolated %s, got %v", path, items)
		}
		id := items[0].(map[string]any)["id"].(string)
		if path == "organizations" {
			c.org = id
		} else {
			c.project = id
		}
	}
	return c
}
func pool(t *testing.T, role string) *pgxpool.Pool {
	t.Helper()
	p, err := database.Pool(t.Context(), role)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}
func (c client) intake(key string, n int) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"baseSha":"%s","headSha":"%s","seed":%d,"budget":300}`, revisions.Base, revisions.Head, n)
	return c.request("POST", "projects/"+c.project+"/runs", body, key)
}
func TestLocalOnly(t *testing.T) {
	t.Setenv("BM_ENV", "production")
	if _, err := New(nil, origin, revisions); err == nil {
		t.Fatal("production accepted local identity")
	}
	if _, err := database.LocalDSN("bm_api"); err == nil {
		t.Fatal("production accepted local database")
	}
}
func TestControl(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires scripts/control-test.sh")
	}
	ctx := t.Context()
	db := pool(t, "bm_api")
	admin := pool(t, "bm_migrate")
	q := scheduler.Queue{Pool: pool(t, "bm_scheduler")}
	a, err := New(db, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	check(t, client{api: a}.request("GET", "me", "", ""), 401)
	alice := login(t, a, "alice")
	bob := login(t, a, "bob")
	viewer := login(t, a, "vera")
	eng := login(t, a, "erin")
	if alice.org == bob.org || alice.project == bob.project {
		t.Fatal("tenants overlap")
	}
	check(t, viewer.intake("no", 1), 403)
	check(t, eng.request("POST", "projects", `{"name":"Unsafe","slug":"test"}`, ""), 403)
	check(t, alice.request("GET", "projects/"+bob.project, "", ""), 404)
	forged := alice
	forged.org = bob.org
	check(t, forged.request("GET", "projects", "", ""), 404)
	check(t, alice.request("POST", "projects", `{"name":"Code","slug":"new","extra":true}`, ""), 400)
	check(t, alice.request("POST", "projects", `{"name":"Code","slug":"new"}`, ""), 201)
	check(t, bob.request("POST", "projects", `{"name":"Code","slug":"new"}`, ""), 201)
	checkProjectEdits(t, alice, bob, eng)
	// Eight simultaneous submissions must reserve once.
	var wg sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 8)
	for range 8 {
		wg.Go(func() { results <- alice.intake("same", 42) })
	}
	wg.Wait()
	close(results)
	var id string
	for w := range results {
		got := check(t, w, 202)["id"].(string)
		if id != "" && id != got {
			t.Fatal("non-idempotent admission")
		}
		id = got
	}
	check(t, alice.intake("same", 43), 409)
	check(t, bob.request("GET", "runs/"+id, "", ""), 404)
	check(t, bob.request("GET", "runs/"+id+"/events", "", ""), 404)
	check(t, bob.request("POST", "runs/"+id+"/cancel", "", ""), 404)
	check(t, viewer.request("POST", "runs/"+id+"/cancel", "", ""), 403)
	check(t, viewer.request("GET", "runs/"+id+"/report", "", ""), 403)
	check(t, bob.request("GET", "runs/"+id+"/report", "", ""), 404)
	var count int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM runs").Scan(&count); err != nil || count != 0 {
		t.Fatalf("unscoped RLS: %v, count=%d", err, count)
	}
	if _, err = admin.Exec(ctx, "UPDATE runs SET status='completed' WHERE id=$1", id); err == nil {
		t.Fatal("illegal edge accepted")
	}
	var fk *pgconn.PgError
	if _, err = admin.Exec(ctx, "INSERT INTO policy_versions(org_id,project_id,version) VALUES($1,$2,2)", alice.org, bob.project); !errors.As(err, &fk) || fk.Code != "23503" {
		t.Fatal("cross-tenant FK accepted")
	}
	claims := make(chan scheduler.Lease, 6)
	empty := make(chan error, 6)
	for range 6 {
		wg.Go(func() {
			l, err := q.Claim(ctx)
			if err != nil {
				empty <- err
			} else {
				claims <- l
			}
		})
	}
	wg.Wait()
	close(claims)
	close(empty)
	for err := range empty {
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
	}
	if len(claims) != 1 {
		t.Fatalf("unexpected leases: %d", len(claims))
	}
	old := <-claims
	progressPath := "runs/" + id + "/progress"
	check(t, viewer.request("GET", progressPath, "", ""), 403)
	check(t, bob.request("GET", progressPath, "", ""), 404)
	snapshot := &scheduler.Progress{Transitions: 2, Nodes: []scheduler.Node{{From: -1, Action: "start"}, {From: 0, Action: "fill"}}}
	if err = q.HeartbeatProgress(ctx, old, snapshot); err != nil {
		t.Fatal(err)
	}
	live := check(t, alice.request("GET", progressPath, "", ""), 200)
	if live["activeWorkers"] != float64(1) || live["attempt"] != float64(1) || live["remainingMs"].(float64) <= 0 || live["snapshot"].(map[string]any)["transitions"] != float64(2) {
		t.Fatal("missing active graph", live)
	}
	if !errors.Is(q.HeartbeatProgress(ctx, old, &scheduler.Progress{Nodes: []scheduler.Node{}}), scheduler.ErrStale) {
		t.Fatal("accepted regressing progress")
	}
	if err = q.Heartbeat(ctx, old); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE jobs SET lease_until=now()-interval '1 second' WHERE run_id=$1", id)
	if !errors.Is(q.Heartbeat(ctx, old), scheduler.ErrStale) {
		t.Fatal("expired heartbeat")
	}
	if err = q.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE jobs SET available_at=now() WHERE run_id=$1", id)
	lease, err := q.Claim(ctx)
	if err != nil || lease.Fence != old.Fence+1 {
		t.Fatalf("reclaim: %v", err)
	}
	if !errors.Is(q.HeartbeatProgress(ctx, old, snapshot), scheduler.ErrStale) {
		t.Fatal("obsolete progress accepted")
	}
	claimed := check(t, alice.request("GET", progressPath, "", ""), 200)
	if claimed["snapshot"] != nil || claimed["attempt"] != float64(2) {
		t.Fatal("retry inherited an earlier graph", claimed)
	}
	if !errors.Is(q.Complete(ctx, old, "pass", 30), scheduler.ErrStale) {
		t.Fatal("stale finalization")
	}
	if err = q.Complete(ctx, lease, "pass", 301); err == nil {
		t.Fatal("overspend accepted")
	}
	if err = q.Publish(ctx, lease, "blocking", 12, scheduler.Report{Progress: snapshot}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(q.Complete(ctx, lease, "pass", 30), scheduler.ErrStale) {
		t.Fatal("duplicate settlement")
	}
	if got := check(t, alice.request("GET", "runs/"+id, "", ""), 200); got["verdict"] != "blocking" || got["status"] != "completed" {
		t.Fatal(got)
	}
	if got := check(t, alice.request("GET", "runs/"+id+"/events", "", ""), 200); len(got["items"].([]any)) != 6 {
		t.Fatal(got)
	}
	terminal := check(t, alice.request("GET", progressPath, "", ""), 200)
	if terminal["activeWorkers"] != float64(0) || terminal["remainingMs"] != float64(0) || terminal["snapshot"] == nil || terminal["status"] != "completed" {
		t.Fatal("missing terminal graph", terminal)
	}
	if tag, err := q.Pool.Exec(ctx, "DELETE FROM exploration_progress WHERE run_id=$1", id); err != nil || tag.RowsAffected() != 0 {
		t.Fatal("premature graph deletion", err)
	}
	exec("UPDATE exploration_progress SET recorded_at=now()-interval '8 days' WHERE run_id=$1", id)
	expiredView := check(t, alice.request("GET", progressPath, "", ""), 200)
	if expiredView["snapshot"] != nil || expiredView["elapsedMs"] != terminal["elapsedMs"] {
		t.Fatal("expired graph remained visible or timer advanced", expiredView)
	}
	if n, err := q.ExpireProgress(ctx); err != nil || n != 1 {
		t.Fatal("expired projection retained", n, err)
	}
	if n, err := q.ExpireProgress(ctx); err != nil || n != 0 {
		t.Fatal("graph cleanup not idempotent", n, err)
	}
	cancelID := check(t, eng.intake("cancel", 3), 202)["id"].(string)
	active, err := q.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check(t, eng.request("POST", "runs/"+cancelID+"/cancel", "", ""), 200)
	if !errors.Is(q.Complete(ctx, active, "pass", 1), scheduler.ErrStale) {
		t.Fatal("cancel defeated")
	}
	queued := check(t, eng.intake("queued", 4), 202)["id"].(string)
	check(t, eng.request("POST", "runs/"+queued+"/cancel", "", ""), 200)
	expired := check(t, eng.intake("timeout", 5), 202)["id"].(string)
	exec("UPDATE jobs SET deadline=now() WHERE run_id=$1", expired)
	if err = q.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if got := check(t, alice.request("GET", "runs/"+expired, "", ""), 200); got["status"] != "timed_out" || got["verdict"] != "incomplete" {
		t.Fatal(got)
	}
	if got := check(t, alice.request("GET", "organizations/"+alice.org+"/usage", "", ""), 200); got["reserved"] != float64(0) || got["used"] != float64(12) {
		t.Fatal(got)
	}
	listURL := "projects/" + alice.project + "/runs?limit=2"
	first := check(t, alice.request("GET", listURL, "", ""), 200)
	next := check(t, alice.request("GET", listURL+"&cursor="+first["nextCursor"].(string), "", ""), 200)
	if len(next["items"].([]any)) != 2 || next["nextCursor"] != nil {
		t.Fatal(next)
	}
	// Verify capped retry and the terminal failure's single zero-unit release.
	exhausted := check(t, eng.intake("retry_cap", 9), 202)["id"].(string)
	for attempt := 1; attempt <= 3; attempt++ {
		l, err := q.Claim(ctx)
		if err != nil || l.RunID != exhausted || int(l.Fence) != attempt {
			t.Fatalf("unexpected lease %+v: %v", l, err)
		}
		exec("UPDATE jobs SET lease_until=now()-interval '1 second' WHERE run_id=$1", exhausted)
		if err = q.Recover(ctx); err != nil {
			t.Fatal(err)
		}
		exec("UPDATE jobs SET available_at=now() WHERE run_id=$1", exhausted)
	}
	if _, err = q.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("lease retry exceeded cap")
	}
	if got := check(t, alice.request("GET", "runs/"+exhausted, "", ""), 200); got["status"] != "failed" {
		t.Fatal(got)
	}
	testEnvironments(t, eng, q)
	exec("UPDATE quotas SET max_units=used WHERE org_id=$1", alice.org)
	check(t, eng.intake("over_budget", 9), 429)
	if err = admin.QueryRow(ctx, "SELECT count(*) FROM idempotency_keys WHERE key='over_budget'").Scan(&count); err != nil || count != 0 {
		t.Fatal("quota denial retained deduplication key")
	}
	check(t, alice.request("DELETE", "local/session", "", ""), 204)
	check(t, alice.request("GET", "me", "", ""), 401)
	checkNoTenant(t, ctx, db)
}
func checkNoTenant(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
	c, err := db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `SELECT set_config('bm.org',gen_random_uuid()::text,true),set_config('bm.actor',gen_random_uuid()::text,true)`); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var empty bool
	if err = c.QueryRow(ctx, `SELECT coalesce(current_setting('bm.org',true),'')='' AND coalesce(current_setting('bm.actor',true),'')=''`).Scan(&empty); err != nil || !empty {
		t.Fatalf("connection context leaked: %v", err)
	}
}
