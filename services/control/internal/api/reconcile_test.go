package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/nk10nikhil/BranchMind/services/control/internal/github"
)

func TestCheckReconciliation(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable PostgreSQL")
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
	var org, other, project, service, id, run string
	if err = admin.QueryRow(ctx, `SELECT p.org_id,(SELECT id FROM organizations WHERE name='Boreal'),
 p.id,gen_random_uuid(),gen_random_uuid(),gen_random_uuid() FROM projects p JOIN organizations o
 ON o.id=p.org_id WHERE o.name='Atlas' AND p.slug='address-demo'`).Scan(&org, &other, &project, &service, &id, &run); err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO users VALUES($1,$2)", service, "bot-"+id)
	// Other suites inspect global delivery and job counts on this disposable cluster.
	t.Cleanup(func() {
		for _, q := range []string{
			"DELETE FROM audit_events WHERE target=$1",
			"DELETE FROM check_publications WHERE delivery_id=$1",
			"DELETE FROM github_comparisons WHERE delivery_id=$1",
			"DELETE FROM github_outbox WHERE delivery_id=$1",
			"DELETE FROM webhook_receipts WHERE delivery_id=$1",
		} {
			if _, err := admin.Exec(context.Background(), q, id); err != nil {
				t.Error(err)
			}
		}
		for _, q := range []string{"DELETE FROM run_events WHERE run_id=$1", "DELETE FROM runs WHERE id=$1"} {
			if _, err := admin.Exec(context.Background(), q, run); err != nil {
				t.Error(err)
			}
		}
		for _, q := range []string{"DELETE FROM repository_bindings WHERE service_actor=$1", "DELETE FROM users WHERE id=$1"} {
			if _, err := admin.Exec(context.Background(), q, service); err != nil {
				t.Error(err)
			}
		}
	})
	exec("INSERT INTO repository_bindings VALUES ($1,$2,31001,31002,true,$3)", org, project, service)
	exec("INSERT INTO webhook_receipts(org_id,project_id,delivery_id,installation_id,repository_id,payload_digest) VALUES($1,$2,$3,31001,31002,sha256('fixture'))", org, project, id)
	exec(`INSERT INTO github_outbox(org_id,delivery_id,pr_number,event_action,base_sha,head_sha,attempts,state,pr_updated_at)
 VALUES($1,$2,14,'opened',$3,$4,5,'dead',now())`, org, id, revisions.Base, revisions.Head)
	exec(`INSERT INTO runs(org_id,id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest)
 VALUES($1,$2,$3,$4,$5,$6,42,60,repeat('0',64))`, org, run, project, service, revisions.Base, revisions.Head)
	exec(`INSERT INTO github_comparisons VALUES($1,$2,$3,$4,gen_random_uuid(),gen_random_uuid(),
 'sha256:'||repeat('a',64),'sha256:'||repeat('b',64),true)`, org, project, id, run)

	sign := func(name, tenant string) client {
		c := client{api: app, org: tenant}
		w := c.request("POST", "local/session", fmt.Sprintf(`{"user":"%s"}`, name), "")
		check(t, w, 200)
		c.cookie = w.Result().Cookies()[0]
		return c
	}
	owner := sign("alice", org)
	path := "integrations/github/deliveries/" + id + "/reconcile"
	body := fmt.Sprintf(`{"headSha":"%s"}`, revisions.Head)
	request := func(c client) *httptest.ResponseRecorder { return c.request("POST", path, body, "") }
	check(t, request(owner), 404)
	exec("INSERT INTO check_publications VALUES ($1,$2,47,'success',sha256('details'))", org, id)
	check(t, request(owner), 404)
	for _, state := range []string{"preparing", "exploring", "finalizing", "completed"} {
		exec("UPDATE runs SET status=$1 WHERE id=$2", state, run)
	}
	check(t, request(sign("bob", other)), 404)
	check(t, request(sign("ada", org)), 403)
	check(t, request(sign("vera", org)), 403)
	stale := sign("alice", org)
	digest := sha256.Sum256([]byte(stale.cookie.Value))
	exec("UPDATE sessions SET authenticated_at=now()-interval '6 minutes' WHERE digest=$1", digest[:])
	check(t, request(stale), 403)
	check(t, owner.request("POST", path, `{"headSha":"bad"}`, ""), 400)
	check(t, owner.request("POST", path, fmt.Sprintf(`{"headSha":"%s"}`, revisions.Base), ""), 404)
	exec("UPDATE repository_bindings SET enabled=false WHERE service_actor=$1", service)
	check(t, request(owner), 404)
	exec("UPDATE repository_bindings SET enabled=true WHERE service_actor=$1", service)
	exec("UPDATE webhook_receipts SET received_at=now()-interval '25 hours' WHERE delivery_id=$1", id)
	check(t, request(owner), 404)
	exec("UPDATE webhook_receipts SET received_at=now() WHERE delivery_id=$1", id)
	exec("UPDATE github_comparisons SET service_owned=false WHERE delivery_id=$1", id)
	check(t, request(owner), 404)
	// Ten checks across multiple owner sessions share an operation limit.
	check(t, request(owner), 404)
	check(t, request(sign("alice", org)), 404)
	check(t, request(owner), 429)
	// A fresh API process must still enforce durable eligibility and deduplication.
	app, err = New(db, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	owner.api = app
	check(t, request(owner), 404)
	exec("UPDATE github_comparisons SET service_owned=true WHERE delivery_id=$1", id)
	// Independent sessions contend for one observation and one audit record.
	responses := make(chan *httptest.ResponseRecorder, 6)
	for range cap(responses) {
		c := sign("alice", org)
		go func() { responses <- request(c) }()
	}
	wins := 0
	for range cap(responses) {
		w := <-responses
		if w.Code == 204 {
			wins++
		} else {
			check(t, w, 404)
		}
	}
	var logged int
	if err = admin.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action='github.recheck' AND target=$1 AND org_id=$2", id, org).Scan(&logged); err != nil || wins != 1 || logged != 1 {
		t.Fatalf("accepted %d, audits %d: %v", wins, logged, err)
	}
	batch := github.Batch{Pool: pool(t, "bm_scheduler")}
	w, err := batch.Claim(ctx)
	if err != nil || !w.ReconcileOnly || w.ID != id || w.Attempt != 5 {
		t.Fatalf("wrong reconciliation claim %+v: %v", w, err)
	}
	if err = batch.Finish(ctx, w, github.ErrProvider); err != nil {
		t.Fatal(err)
	}
	check(t, request(owner), 404)
}
