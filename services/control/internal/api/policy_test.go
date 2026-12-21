package api

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"net/http/httptest"
	"sync"
	"testing"
)

// Exercise policy publication against the same synthetic evidence as retry
// and replay. Two independent sessions avoid serializing on a session update.
func checkPolicy(t *testing.T, owner, engineer, viewer, other client, original, finding string) {
	t.Helper()
	path := "projects/" + owner.project + "/policy"
	const update = `{"expectedVersion":1,"budgetCap":120}`
	check(t, other.request("GET", path, "", ""), 404)
	check(t, other.request("POST", path, update, ""), 404)
	for _, c := range []client{engineer, viewer} {
		check(t, c.request("POST", path, update, ""), 403)
		p := check(t, c.request("GET", path, "", ""), 200)
		if p["version"] != float64(1) || p["budgetCap"] != float64(600) {
			t.Fatal(p)
		}
	}
	for _, body := range []string{`{}`, `{"expectedVersion":1,"budgetCap":601}`, `{"expectedVersion":1,"budgetCap":0}`, `{"expectedVersion":1,"budgetCap":1.5}`, `{"expectedVersion":1,"budgetCap":10,"org":"other"}`} {
		check(t, owner.request("POST", path, body, ""), 400)
	}
	check(t, owner.request("POST", path, `{"expectedVersion":1,"budgetCap":600}`, ""), 200)
	peer := login(t, owner.api, "test-owner")
	results := make(chan *httptest.ResponseRecorder, 2)
	var wg sync.WaitGroup
	wg.Go(func() { results <- owner.request("POST", path, update, "") })
	wg.Go(func() { results <- peer.request("POST", path, `{"expectedVersion":1,"budgetCap":121}`, "") })
	wg.Wait()
	close(results)
	var cap float64
	for w := range results {
		if w.Code == 409 {
			if check(t, w, 409)["code"] != "stale_policy" {
				t.Fatal("wrong conflict")
			}
			continue
		}
		if cap != 0 {
			t.Fatal("both publications succeeded")
		}
		cap = check(t, w, 200)["budgetCap"].(float64)
	}
	p := check(t, viewer.request("GET", path, "", ""), 200)
	if (cap != 120 && cap != 121) || p["budgetCap"] != cap || p["version"] != float64(2) {
		t.Fatal(p)
	}
	events := check(t, owner.request("GET", "organizations/"+owner.org+"/audit", "", ""), 200)["items"].([]any)
	count := 0
	for _, item := range events {
		event := item.(map[string]any)
		if event["action"] == "policy.published" && event["target"] == owner.project {
			count++
		}
	}
	if count != 1 {
		t.Fatal("wrong publication audit count", count)
	}
	if check(t, owner.intake("verified", 42), 202)["id"] != original {
		t.Fatal("lost original receipt")
	}
	check(t, owner.intake("verified", 43), 409)
	if check(t, owner.intake("too-much", 42), 400)["code"] != "budget_exceeded" {
		t.Fatal("exceeded cap")
	}
	for path, key := range map[string]string{"runs/" + original + "/retry": "duplicate", "findings/" + finding + "/replay": "minimized"} {
		check(t, engineer.request("POST", path, "", key), 202)
		if check(t, engineer.request("POST", path, "", "new-link"), 409)["code"] != "stale_policy" {
			t.Fatal("reused retired policy")
		}
	}
	input := func(version string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"baseSha":"%s","headSha":"%s","budget":%.0f,"seed":42,"policyVersion":%s}`, revisions.Base, revisions.Head, cap, version)
		return engineer.request("POST", "projects/"+owner.project+"/runs", body, "compare")
	}
	for _, v := range []string{"null", "0", "-1", "1.5", "2147483648"} {
		check(t, input(v), 400)
	}
	if check(t, input("1"), 409)["code"] != "stale_policy" {
		t.Fatal("stale comparison")
	}
	receipt := check(t, input("2"), 202)
	id := receipt["id"].(string)
	run := check(t, owner.request("GET", "runs/"+id, "", ""), 200)
	if run["policyVersion"] != float64(2) || run["budget"] != cap {
		t.Fatal(run)
	}
	check(t, engineer.request("POST", "runs/"+id+"/cancel", "", ""), 200)
	child := check(t, engineer.request("POST", "runs/"+id+"/retry", "", "latest"), 202)["id"].(string)
	check(t, engineer.request("POST", "runs/"+child+"/cancel", "", ""), 200)
	check(t, owner.request("POST", path, `{"expectedVersion":2,"budgetCap":1}`, ""), 200)
	if check(t, input("2"), 202)["configDigest"] != receipt["configDigest"] {
		t.Fatal("changed receipt")
	}
	check(t, input("3"), 409)
	checkPolicyRows(t, engineer)
	if usage := check(t, owner.request("GET", "organizations/"+owner.org+"/usage", "", ""), 200); usage["reserved"] != float64(0) {
		t.Fatal(usage)
	}
}

// Verify the database independently of request validation and the API role check.
func checkPolicyRows(t *testing.T, c client) {
	t.Helper()
	ctx := t.Context()
	actor := check(t, c.request("GET", "me", "", ""), 200)["id"].(string)
	const insert = `INSERT INTO runs(org_id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest,policy_version)
 VALUES($1,$2,current_setting('bm.actor')::uuid,repeat('a',40),repeat('b',40),42,%d,repeat('a',64),%d)`
	for _, sql := range []string{
		`INSERT INTO policy_versions(org_id, project_id, version) VALUES ($1,$2,4)`,
		`UPDATE policy_versions SET budget_cap=10 WHERE org_id=$1 AND project_id=$2`,
		fmt.Sprintf(insert, 2, 3), // current revision, above limit
		fmt.Sprintf(insert, 1, 2), // valid amount, retired revision
	} {
		err := pgx.BeginFunc(ctx, c.api.db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT set_config('bm.org',$1,true),set_config('bm.actor',$2,true)", c.org, actor); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, sql, c.org, c.project)
			return err
		})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" {
			t.Fatalf("expected policy denial for %s, got %v", sql, err)
		}
	}
}
