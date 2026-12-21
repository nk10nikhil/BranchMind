package api

import (
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
	"strings"
	"testing"
)

func testLinkedRuns(t *testing.T, original, finding string, q scheduler.Queue, owner, reviewer, viewer, engineer, other client) {
	t.Helper()
	ctx := t.Context()
	retry := "runs/" + original + "/retry"
	replay := "findings/" + finding + "/replay"
	for _, path := range []string{retry, replay} {
		check(t, reviewer.request("POST", path, "", "attempt"), 403)
		check(t, viewer.request("POST", path, "", "attempt"), 403)
		check(t, other.request("POST", path, "", "attempt"), 404)
		check(t, owner.request("POST", path, "", ""), 400)
		check(t, owner.request("POST", path, `{"seed":99}`, "attempt"), 400)
	}
	newID := check(t, engineer.request("POST", retry, "", "duplicate"), 202)["id"].(string)
	if newID == original || check(t, engineer.request("POST", retry, "", "duplicate"), 202)["id"] != newID {
		t.Fatal("invalid retry deduplication")
	}
	check(t, engineer.request("POST", replay, "", "duplicate"), 409)
	check(t, engineer.request("POST", "runs/"+newID+"/retry", "", "running"), 409)
	if r := check(t, owner.request("GET", "runs/"+newID, "", ""), 200); r["parentRunId"] != original || r["operation"] != "retry" || r["seed"] != float64(42) || r["budget"] != float64(300) {
		t.Fatal(r)
	}
	check(t, engineer.request("POST", "runs/"+newID+"/cancel", "", ""), 200)
	replayID := check(t, engineer.request("POST", replay, "", "minimized"), 202)["id"].(string)
	if replayID == newID || replayID == original || check(t, engineer.request("POST", replay, "", "minimized"), 202)["id"] != replayID {
		t.Fatal("invalid replay deduplication")
	}
	if r := check(t, owner.request("GET", "runs/"+replayID, "", ""), 200); r["parentRunId"] != original || r["operation"] != "replay" {
		t.Fatal(r)
	}
	lease, err := q.Claim(ctx)
	if err != nil || lease.RunID != replayID || lease.Source == nil || lease.Source.ID != original || len(lease.Source.Sum) != 32 {
		t.Fatalf("wrong replay source %+v, %v", lease, err)
	}
	if err = q.Publish(ctx, lease, "pass", 2, scheduler.Report{}); err == nil {
		t.Fatal("replay silently marked clean")
	}
	check(t, engineer.request("POST", "runs/"+replayID+"/cancel", "", ""), 200)
	if check(t, owner.request("GET", "runs/"+original, "", ""), 200)["verdict"] != "blocking" {
		t.Fatal("source changed")
	}
	var n int
	err = q.Pool.QueryRow(ctx, "SELECT count(*) FROM reports WHERE report_id=$1", original).Scan(&n)
	if err != nil || n != 0 {
		t.Fatal("scheduler retained access to inactive report", err)
	}
	// Reject a worker request immediately when the fixture document changes.
	old := owner.api.revisions.Head
	owner.api.revisions.Head = strings.Repeat("c", 40)
	defer func() { owner.api.revisions.Head = old }()
	check(t, owner.request("POST", retry, "", "changed"), 409)
	check(t, owner.request("POST", replay, "", "changed"), 409)
}
