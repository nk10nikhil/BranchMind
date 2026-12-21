package api

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

func TestReview(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires scripts/control-test.sh")
	}
	ctx := t.Context()
	admin := pool(t, "bm_migrate")
	db := pool(t, "bm_api")
	q := scheduler.Queue{Pool: pool(t, "bm_scheduler")}
	a, err := New(db, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	// Use dedicated, disposable accounts so this test can run in any order.
	_, err = admin.Exec(ctx, `
    INSERT INTO users(name) VALUES ('test-owner'),('test-reviewer'),('test-viewer'),('test-engineer'),('test-other');
    INSERT INTO identities SELECT 'local',name,id FROM users WHERE name LIKE 'test-%';
    INSERT INTO organizations(name) VALUES ('test-primary'),('test-foreign');
    INSERT INTO memberships SELECT o.id,u.id,CASE WHEN name_part='other' THEN 'owner' ELSE name_part END
      FROM organizations o CROSS JOIN (SELECT id,substr(name,6) name_part FROM users WHERE name LIKE 'test-%') u
      WHERE (o.name='test-primary' AND name_part<>'other') OR (o.name='test-foreign' AND name_part='other');
    INSERT INTO projects(org_id,name,slug) SELECT id,'Synthetic review','test-review' FROM organizations WHERE name LIKE 'test-%';
    INSERT INTO policy_versions(org_id,project_id,version) SELECT org_id,id,1 FROM projects WHERE slug='test-review';
    INSERT INTO quotas(org_id,max_units) SELECT id,1000 FROM organizations WHERE name LIKE 'test-%';`)
	if err != nil {
		t.Fatal(err)
	}
	owner := login(t, a, "test-owner")
	reviewer := login(t, a, "test-reviewer")
	viewer := login(t, a, "test-viewer")
	engineer := login(t, a, "test-engineer")
	other := login(t, a, "test-other")
	check(t, reviewer.intake("no", 42), 403)
	id := check(t, owner.intake("verified", 42), 202)["id"].(string)
	list := "runs/" + id + "/findings"
	if len(check(t, owner.request("GET", list, "", ""), 200)["items"].([]any)) != 0 {
		t.Fatal("finding before publication")
	}
	lease, err := q.Claim(ctx)
	if err != nil || lease.RunID != id {
		t.Fatalf("wrong lease %v", err)
	}
	evidence := scheduler.Report{ID: id, Size: 42, Finding: &scheduler.Finding{
		Rule: "selected-city", Signature: strings.Repeat("a", 64), ExpectedID: "city-202", ActualID: "city-101",
		ExpectedLabel: "Delhi", ActualLabel: "Dehradun", Confirmations: 2,
	}}
	if err := q.Publish(ctx, lease, "blocking", 5, evidence); err == nil {
		t.Fatal("invalid confirmation count persisted")
	}
	evidence.Finding.Confirmations = 3
	if err := q.Publish(ctx, lease, "blocking", 5, evidence); err != nil {
		t.Fatal(err)
	}
	retentionPath := "organizations/" + owner.org + "/retention"
	check(t, viewer.request("GET", retentionPath, "", ""), 403)
	check(t, other.request("GET", retentionPath, "", ""), 404)
	counts := check(t, owner.request("GET", retentionPath, "", ""), 200)
	if counts["unmanaged"] != float64(1) || counts["active"] != float64(0) || len(counts) != 5 {
		t.Fatal("legacy report counted as managed", counts)
	}
	checkHistory(t, owner, viewer, other, id)
	check(t, other.request("GET", list, "", ""), 404)
	check(t, viewer.request("GET", list, "", ""), 403)
	check(t, viewer.request("GET", "runs/"+id+"/report", "", ""), 403)
	t.Run("report metadata requires evidence access", func(t *testing.T) {
		for _, c := range []client{viewer, owner, engineer, reviewer} {
			detail := check(t, c.request("GET", "runs/"+id, "", ""), 200)
			history := check(t, c.request("GET", "projects/"+c.project+"/runs", "", ""), 200)["items"].([]any)
			if len(history) != 1 {
				t.Fatal("expected one run summary")
			}
			for route, summary := range map[string]map[string]any{"detail": detail, "history": history[0].(map[string]any)} {
				if summary["id"] != id || summary["verdict"] != "blocking" {
					t.Errorf("%s lost the permitted summary", route)
				}
				report, present := summary["reportId"]
				if c == viewer && present {
					t.Errorf("%s disclosed the report identifier to a viewer", route)
				}
				if c != viewer && report != evidence.ID {
					t.Errorf("%s lost the report identifier for an evidence reader", route)
				}
			}
		}
	})
	items := check(t, reviewer.request("GET", list, "", ""), 200)["items"].([]any)
	if len(items) != 1 {
		t.Fatal("missing finding")
	}
	f := items[0].(map[string]any)
	if f["runId"] != id || f["projectId"] != owner.project || f["actualId"] != "city-101" || f["status"] != "unresolved" || f["version"] != float64(0) {
		t.Fatal(f)
	}
	findingID := f["id"].(string)
	detail := "findings/" + findingID
	decisions := detail + "/decisions"
	const accept = `{"expectedVersion":0,"resolution":"accepted","reason":"Approved synthetic change","acceptForSeconds":3600}`
	for _, path := range []string{detail, decisions} {
		check(t, viewer.request("GET", path, "", ""), 403)
		check(t, other.request("GET", path, "", ""), 404)
		check(t, engineer.request("GET", path, "", ""), 200)
	}
	check(t, other.request("POST", decisions, accept, ""), 404)
	check(t, engineer.request("POST", decisions, accept, ""), 403)
	check(t, viewer.request("POST", decisions, accept, ""), 403)
	for _, body := range []string{
		strings.Replace(accept, "3600", "0", 1), strings.Replace(accept, "3600", "604801", 1),
		strings.Replace(accept, "accepted", "unresolved", 1), strings.Replace(accept, "accepted", "invalid", 1),
		strings.Replace(accept, `"expectedVersion":0,`, "", 1),
		strings.Replace(accept, "Approved synthetic change", "   ", 1),
		strings.Replace(accept, "Approved synthetic change", strings.Repeat("x", 501), 1),
		strings.Replace(accept, "Approved synthetic change", `part\npart`, 1),
		strings.Replace(accept, "}", `,"actor":"test-owner"}`, 1),
		strings.Replace(accept, "}", `,"rule":"other"}`, 1),
	} {
		check(t, reviewer.request("POST", decisions, body, ""), 400)
	}
	check(t, reviewer.request("POST", decisions, strings.Replace(accept, "0", "2", 1), ""), 409)
	concurrent := make(chan *httptest.ResponseRecorder, 2)
	for _, c := range []client{reviewer, owner} {
		go func() { concurrent <- c.request("POST", decisions, accept, "") }()
	}
	ok, conflicting := <-concurrent, <-concurrent
	if ok.Code == 409 {
		ok, conflicting = conflicting, ok
	}
	check(t, ok, 201)
	check(t, conflicting, 409)
	check(t, reviewer.request("POST", decisions, accept, ""), 409)
	latest := check(t, owner.request("GET", detail, "", ""), 200)
	if latest["version"] != float64(1) || latest["status"] != "accepted" || latest["acceptedUntil"] == nil {
		t.Fatal(latest)
	}
	if check(t, owner.request("GET", "runs/"+id, "", ""), 200)["verdict"] != "blocking" {
		t.Fatal("acceptance rewrote verdict")
	}
	// Advance only this test's decision timestamps under the migration role.
	if _, err = admin.Exec(ctx, "UPDATE decisions SET created_at=now()-interval '1 day',expires_at=now()-interval '1 second' WHERE finding_id=$1", findingID); err != nil {
		t.Fatal(err)
	}
	if got := check(t, reviewer.request("GET", detail, "", ""), 200); got["status"] != "expired" || got["version"] != float64(1) {
		t.Fatal(got)
	}
	const reopen = `{"expectedVersion":1,"resolution":"unresolved","reason":"Needs replay"}`
	check(t, reviewer.request("POST", decisions, reopen, ""), 201)
	if got := check(t, reviewer.request("GET", detail, "", ""), 200); got["status"] != "unresolved" || got["version"] != float64(2) {
		t.Fatal(got)
	}
	history := check(t, engineer.request("GET", decisions, "", ""), 200)["items"].([]any)
	if len(history) != 2 || history[0].(map[string]any)["actor"] != "test-reviewer" || history[1].(map[string]any)["reason"] != "Approved synthetic change" {
		t.Fatal(history)
	}
	if len(check(t, reviewer.request("GET", decisions+"?beforeVersion=2", "", ""), 200)["items"].([]any)) != 1 {
		t.Fatal("cursor")
	}
	check(t, reviewer.request("GET", decisions+"?beforeVersion=-1", "", ""), 400)
	var n int
	if err = admin.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE org_id=$1 AND target=$2 AND action LIKE 'finding.%'`, owner.org, findingID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("audit count %d err %v", n, err)
	}
	if err = db.QueryRow(ctx, "SELECT count(*) FROM decisions").Scan(&n); err != nil || n != 0 {
		t.Fatal("unscoped decisions")
	}
	var pg *pgconn.PgError
	if _, err = db.Exec(ctx, "DELETE FROM decisions"); !errors.As(err, &pg) || pg.Code != "42501" {
		t.Fatal("decision history mutable")
	}
	testLinkedRuns(t, id, findingID, q, owner, reviewer, viewer, engineer, other)
	checkPolicy(t, owner, engineer, viewer, other, id, findingID)
	if _, err = admin.Exec(ctx, "UPDATE reports SET expires_at=now()-interval '1 second' WHERE run_id=$1", id); err != nil {
		t.Fatal(err)
	}
	check(t, engineer.request("POST", detail+"/replay", "", "expired"), 410)
	check(t, reviewer.request("POST", decisions, fmt.Sprintf(`{"expectedVersion":%d,"resolution":"accepted","reason":"Expired","acceptForSeconds":60}`, 2), ""), 410)
}
