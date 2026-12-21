package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

func TestEvidenceManifest(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires scripts/control-test.sh")
	}
	ctx := t.Context()
	admin := pool(t, "bm_migrate")
	a, err := New(pool(t, "bm_api"), origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	q := scheduler.Queue{Pool: pool(t, "bm_scheduler")}
	// Dedicated tenants keep this exercise independent of other tests that
	// consume slots and create projects in the seeded organizations.
	_, err = admin.Exec(ctx, `
   INSERT INTO users(name) VALUES ('manifest-owner'),('manifest-reviewer'),('manifest-viewer'),('manifest-other');
   INSERT INTO identities SELECT 'local',name,id FROM users WHERE name LIKE 'manifest-%';
   INSERT INTO organizations(name) VALUES ('manifest-primary'),('manifest-foreign');
   INSERT INTO memberships SELECT o.id,u.id,CASE WHEN u.name='manifest-other' THEN 'owner' ELSE substr(u.name,10) END
     FROM organizations o CROSS JOIN users u WHERE u.name LIKE 'manifest-%'
     AND ((o.name='manifest-primary' AND u.name<>'manifest-other') OR (o.name='manifest-foreign' AND u.name='manifest-other'));
   INSERT INTO projects(org_id,name,slug) SELECT id,'Synthetic manifest','manifest-demo' FROM organizations WHERE name LIKE 'manifest-%';
   INSERT INTO policy_versions(org_id,project_id,version) SELECT org_id,id,1 FROM projects WHERE slug='manifest-demo';
   INSERT INTO quotas(org_id,max_units) SELECT id,1000 FROM organizations WHERE name LIKE 'manifest-%';`)
	if err != nil {
		t.Fatal(err)
	}
	owner := login(t, a, "manifest-owner")
	reviewer := login(t, a, "manifest-reviewer")
	viewer := login(t, a, "manifest-viewer")
	other := login(t, a, "manifest-other")
	receipt := check(t, owner.intake("manifest", 42), 202)
	id := receipt["id"].(string)
	runPath := "runs/" + id
	path := runPath + "/manifest"
	digest := receipt["configDigest"].(string)
	if len(digest) != 64 || receipt["statusUrl"] != "/v1/"+runPath {
		t.Fatal("invalid receipt")
	}
	check(t, owner.request("GET", path, "", ""), 404)
	lease, err := q.Claim(ctx)
	if err != nil || lease.RunID != id {
		t.Fatal("wrong lease", err)
	}
	// Include non-canonical whitespace and a character escaped by json.Encoder.
	payload := []byte("{ \"fixture\": \"a&b\" }\n")
	report := scheduler.Report{ID: lease.Attempt, Size: len(payload), Sum: sha256.Sum256(payload)}
	if err = q.Publish(ctx, lease, "pass", 5, report); err != nil {
		t.Fatal(err)
	}
	repeat := check(t, owner.intake("manifest", 42), 202)
	detail := check(t, owner.request("GET", runPath, "", ""), 200)
	history := check(t, owner.request("GET", "projects/"+owner.project+"/runs", "", ""), 200)["items"].([]any)
	for _, result := range []map[string]any{repeat, detail, history[0].(map[string]any)} {
		for _, k := range []string{"id", "statusUrl", "configDigest"} {
			if result[k] != receipt[k] {
				t.Fatalf("%s changed", k)
			}
		}
	}
	t.Chdir(t.TempDir())
	file := filepath.Join(".branchmind", report.ID, "run.json")
	if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	store := func(b []byte) {
		t.Helper()
		if err := os.WriteFile(file, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	store(payload)
	check(t, client{api: a}.request("GET", path, "", ""), 401)
	check(t, viewer.request("GET", path, "", ""), 403)
	check(t, other.request("GET", path, "", ""), 404)
	res := reviewer.request("GET", path, "", "")
	m := check(t, res, 200)
	expected := map[string]any{"version": float64(1), "runId": id, "projectId": owner.project, "reportId": report.ID,
		"configDigest": digest, "contentType": "application/json", "bytes": float64(len(payload)), "sha256": hex.EncodeToString(report.Sum[:])}
	if len(m) != len(expected)+1 || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("manifest scope changed")
	}
	for k, v := range expected {
		if m[k] != v {
			t.Errorf("wrong %s", k)
		}
	}
	expires, err := time.Parse(time.RFC3339Nano, m["expiresAt"].(string))
	if err != nil || !expires.After(time.Now()) {
		t.Fatal("bad expiry", err)
	}
	raw := reviewer.request("GET", runPath+"/report", "", "")
	if raw.Code != 200 || !bytes.Equal(raw.Body.Bytes(), payload) {
		t.Fatal("delivered bytes differ from manifest")
	}
	var count int
	if err = admin.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE org_id=$1 AND target=$2 AND action='manifest.requested'", owner.org, id).Scan(&count); err != nil || count != 1 {
		t.Fatal("wrong audit count", count, err)
	}

	unavailable := func(status int) {
		t.Helper()
		for _, suffix := range []string{"/manifest", "/report"} {
			w := owner.request("GET", runPath+suffix, "", "")
			check(t, w, status)
			if bytes.Contains(w.Body.Bytes(), []byte(report.ID)) || bytes.Contains(w.Body.Bytes(), []byte("fixture")) {
				t.Fatal("error disclosed evidence")
			}
		}
	}
	store(bytes.Replace(payload, []byte("a&b"), []byte("a&c"), 1))
	unavailable(410)
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	unavailable(410)
	store(payload)
	if _, err = admin.Exec(ctx, "UPDATE reports SET bytes=bytes+1 WHERE org_id=$1 AND run_id=$2", owner.org, id); err != nil {
		t.Fatal(err)
	}
	unavailable(410)
	if _, err = admin.Exec(ctx, "UPDATE reports SET bytes=bytes-1,expires_at=now() WHERE org_id=$1 AND run_id=$2", owner.org, id); err != nil {
		t.Fatal(err)
	}
	unavailable(404)
}
