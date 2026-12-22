//go:build githubfixture

package github

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/local"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

// Run with scripts/github-journey.sh. Build attestations independently from
// the local worker revision check. No database settings reach Node.
func TestFixtureDispatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	root := os.Getenv("BM_FIXTURE_ROOT")
	if !filepath.IsAbs(root) {
		t.Fatal("use scripts/github-journey.sh")
	}
	admin := githubPool(t, "bm_migrate")
	api := githubPool(t, "bm_api")
	batch := Batch{Pool: githubPool(t, "bm_scheduler")}
	var fresh bool
	if err := admin.QueryRow(ctx, `SELECT current_setting('listen_addresses')='' AND
 NOT EXISTS(SELECT FROM repository_bindings) AND NOT EXISTS(SELECT FROM runs)`).Scan(&fresh); err != nil || !fresh {
		t.Fatal("requires a fresh local cluster", err)
	}
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-e", `
   import { documentFor } from "./fixtures/combobox/server.ts";
   import { digest } from "./packages/diff/compare.ts";
   console.log(JSON.stringify(["base","broken"].map(v=>"sha256:"+digest(documentFor(v)))))`)
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
	raw, err := cmd.Output()
	var sums [2]string
	if err != nil || json.Unmarshal(raw, &sums) != nil {
		t.Fatal("fixture checksums", err)
	}
	t.Chdir(t.TempDir())
	if err = os.Symlink(filepath.Join(root, "apps"), "apps"); err != nil {
		t.Fatal(err)
	}
	builds, err := local.Catalog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	requireSQL(t, admin, `
 INSERT INTO users(name) VALUES('fixture-service');
 INSERT INTO repository_bindings(org_id,project_id,installation_id,repository_id,enabled,service_actor)
 SELECT p.org_id,p.id,18,23,true,u.id FROM projects p JOIN organizations o ON p.org_id=o.id
 CROSS JOIN users u WHERE o.name='Atlas' AND p.slug='address-demo' AND u.name='fixture-service'`)
	base, head := builds.Base, builds.Head
	d := webhook(t, api, 18, 23, base, head)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://reports.example.invalid"
	f := &fakeProvider{t: t, key: key, d: d}
	client, err := NewClient(f, key, "client", 18, 23, 71)
	if err != nil {
		t.Fatal(err)
	}
	var project string
	route := func(w Work) (Route, error) {
		project = w.Project
		previews := deployments(t, w.Org, w.Project, func(a *Attestation) {
			a.Digest = sums[0]
			if a.Environment == "candidate" {
				a.Digest = sums[1]
			}
		})
		return Route{Client: client, Previews: previews, ReportOrigin: origin, Compare: batch.FixtureComparison(w, sums[0], sums[1])}, nil
	}
	var retry *Retry
	if err = batch.DispatchOne(ctx, route); !errors.As(err, &retry) || f.posts != 1 || f.patches != 0 || f.state != "in_progress" {
		t.Fatal("expected one pending Check", err)
	}
	queue := scheduler.Queue{Pool: batch.Pool}
	lease, err := queue.Claim(ctx)
	if err != nil || lease.Base != base || lease.Head != head || lease.Budget != 90 || lease.Seed != 42 {
		t.Fatal("admitted wrong comparison", err)
	}
	if err = local.Execute(ctx, queue, lease); err != nil {
		t.Fatal(err)
	}
	f.details = origin + "/?project=" + project + "&run=" + lease.RunID
	// Use the persisted backoff and scheduler clock. Do not alter deadlines.
	for {
		err = batch.DispatchOne(ctx, route)
		if !errors.Is(err, pgx.ErrNoRows) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for second claim")
		case <-time.After(100 * time.Millisecond):
		}
	}
	if err != nil || f.patches != 1 || f.posts != 1 || f.state != "completed" || f.conclusion != "failure" {
		t.Fatal("expected one published regression", err)
	}
	var units, confirmations int
	if err = admin.QueryRow(ctx, `SELECT l.units,f.confirmations FROM github_outbox g JOIN github_comparisons c USING(org_id,delivery_id)
 JOIN findings f USING(org_id,run_id) JOIN usage_ledger l USING(org_id,run_id) JOIN quotas q USING(org_id)
 WHERE c.run_id=$1 AND g.state='sent' AND g.attempts=2 AND q.reserved=0 AND q.used=l.units
 AND f.expected_id='city-202' AND f.actual_id='city-101' AND (SELECT count(*) FROM runs)=1
 AND (SELECT count(*) FROM webhook_receipts)=1`, lease.RunID).Scan(&units, &confirmations); err != nil || units < 1 || confirmations != 3 {
		t.Fatal("wrong evidence or billing", err)
	}
	if _, err = batch.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("duplicate claim", err)
	}
	t.Logf("one duplicate-safe delivery, one local comparison, %d confirmations, %d units, one mock failure Check", confirmations, units)
}
