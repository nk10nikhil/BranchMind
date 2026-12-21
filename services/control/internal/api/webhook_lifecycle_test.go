package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/github"
)

func TestSignedLifecycle(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires scripts/control-test.sh")
	}
	ctx := t.Context()
	db := pool(t, "bm_api")
	admin := pool(t, "bm_migrate")
	batch := github.Batch{Pool: pool(t, "bm_scheduler")}
	a, err := New(db, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	a.hookSecret = make([]byte, 32)
	rand.Read(a.hookSecret)
	if _, err = admin.Exec(ctx, `INSERT INTO repository_bindings(org_id,project_id,installation_id,repository_id,enabled)
 SELECT p.org_id,p.id,b.installation,b.repo,true FROM projects p JOIN organizations o ON o.id=p.org_id
 JOIN (VALUES ('Atlas',141,301),('Atlas',141,302),('Boreal',141,303),('Boreal',142,304)) b(name,installation,repo) ON b.name=o.name WHERE p.slug='address-demo'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), `DELETE FROM github_outbox g USING webhook_receipts w WHERE (w.org_id,w.delivery_id)=(g.org_id,g.delivery_id) AND w.installation_id IN (141,142);
  DELETE FROM webhook_receipts WHERE installation_id IN (141,142);
  DELETE FROM repository_bindings WHERE installation_id IN (141,142)`); err != nil {
			t.Error(err)
		}
	})
	send := func(seq int, kind, raw, signed string) int {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8080"+hookPath, strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-GitHub-Event", kind)
		r.Header.Set("X-GitHub-Delivery", fmt.Sprintf("0c05259f-7125-4866-9fd5-%012d", seq))
		mac := hmac.New(sha256.New, a.hookSecret)
		mac.Write([]byte(signed))
		r.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w.Code
	}
	assert := func(seq int, kind, raw string, status int) {
		t.Helper()
		if got := send(seq, kind, raw, raw); got != status {
			t.Fatalf("event %s/%d expected %d, got %d", kind, seq, status, got)
		}
	}
	pr := func(installation, repo, num int, action string, second int) string {
		return fmt.Sprintf(`{"action":"%s","number":%d,"installation":{"id":%d},"repository":{"id":%d},"pull_request":{"updated_at":"2026-12-20T00:00:%02dZ","base":{"repo":{"id":%d},"sha":"%s"},"head":{"repo":{"id":%d},"sha":"%s"}}}`, action, num, installation, repo, second, repo, revisions.Base, repo, revisions.Head)
	}
	open := pr(141, 301, 3, "opened", 1)
	closePR := pr(141, 301, 3, "closed", 3)
	assert(1, "pull_request", open, 202)
	// Delivery headers are not signed. A changed ID must not create new work.
	assert(100, "pull_request", open, 202)
	var count int
	if err = admin.QueryRow(ctx, "SELECT count(*) FROM webhook_receipts WHERE installation_id=141").Scan(&count); err != nil || count != 1 {
		t.Fatal("replayed body created a second delivery")
	}
	first, err := batch.Claim(ctx)
	if err != nil || first.Installation != 141 || first.Number != 3 {
		t.Fatalf("no first lease: %v", err)
	}
	assert(2, "pull_request", closePR, 202)
	if err = batch.Finish(ctx, first, nil); !errors.Is(err, github.ErrLost) {
		t.Fatalf("closed PR still has a lease: %v", err)
	}
	assert(3, "pull_request", pr(141, 301, 3, "synchronize", 2), 202)
	if _, err = batch.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("late synchronize reopened PR: %v", err)
	}
	assert(4, "pull_request", pr(141, 301, 3, "reopened", 5), 202)
	assert(2, "pull_request", closePR, 202)
	assert(5, "pull_request", pr(141, 301, 3, "closed", 4), 202)
	second, err := batch.Claim(ctx)
	if err != nil || second.Action != "reopened" || second.Repository != 301 {
		t.Fatalf("stale close cancelled a newer reopen: %v", err)
	}
	// A newer head invalidates a claimed revision. A late event cannot
	// replace it. The same PR number in another repository stays independent.
	push := func(repo, second int, head string) string {
		return strings.Replace(pr(141, repo, 3, "synchronize", second), revisions.Head, head, 1)
	}
	newer := strings.Repeat("c", 40)
	assert(21, "pull_request", push(301, 8, newer), 202)
	if err = batch.Finish(ctx, second, nil); !errors.Is(err, github.ErrLost) {
		t.Fatal("force push left the old claim valid", err)
	}
	assert(22, "pull_request", push(301, 6, strings.Repeat("d", 40)), 202)
	second, err = batch.Claim(ctx)
	if err != nil || second.Head != newer {
		t.Fatal("wrong head after out-of-order push", err)
	}
	if _, err = batch.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("stale push remained claimable", err)
	}
	// A newer base alone must also fence the previous comparison.
	nextBase := strings.Repeat("e", 40)
	assert(23, "pull_request", strings.Replace(push(301, 9, newer), revisions.Base, nextBase, 1), 202)
	if err = batch.Finish(ctx, second, nil); !errors.Is(err, github.ErrLost) {
		t.Fatal("new base left stale claim valid", err)
	}
	second, err = batch.Claim(ctx)
	if err != nil || second.Base != nextBase || second.Head != newer {
		t.Fatal("wrong revised base", err)
	}
	assert(6, "pull_request", pr(141, 302, 3, "opened", 1), 202)
	assert(7, "pull_request", pr(141, 303, 3, "opened", 1), 202)
	assert(8, "pull_request", pr(142, 304, 3, "opened", 1), 202)
	lifecycle := func(id int, action string) string {
		return fmt.Sprintf(`{"action":"%s","installation":{"id":%d,"app_id":19,"account":{"id":74}}}`, action, id)
	}
	suspend := lifecycle(141, "suspend")
	assert(9, "installation", lifecycle(443, "deleted"), 403)
	assert(9, "installation", lifecycle(141, "unsuspend"), 403)
	assert(9, "pull_request", suspend, 403)
	assert(9, "installation", `{"action":"deleted","installation":{"id":141}}`, 403)
	if send(9, "installation", suspend+" ", suspend) != 403 {
		t.Fatal("invalid signature")
	}
	assert(1, "installation", suspend, 409)
	// A racing intake either commits before revocation and loses its lease,
	// or observes the disabled binding and cannot insert anything.
	intake := make(chan int, 8)
	for i := range 8 {
		go func() {
			raw := pr(141, 301, 80+i, "opened", 7)
			intake <- send(80+i, "pull_request", raw, raw)
		}()
	}
	codes := make(chan int, 8)
	for range 8 {
		go func() { codes <- send(9, "installation", suspend, suspend) }()
	}
	for range 8 {
		if status := <-codes; status != 202 {
			t.Fatalf("concurrent suspension returned %d", status)
		}
	}
	for range 8 {
		if got := <-intake; got != 202 && got != 403 {
			t.Fatalf("racing intake returned %d", got)
		}
	}
	if err = batch.Finish(ctx, second, nil); !errors.Is(err, github.ErrLost) {
		t.Fatal("suspended installation accepted a stale completion")
	}
	assert(9, "installation", lifecycle(141, "deleted"), 409)
	assert(105, "installation", suspend, 202)
	assert(10, "pull_request", open, 403)
	surviving, err := batch.Claim(ctx)
	if err != nil || surviving.Installation != 142 || surviving.Repository != 304 {
		t.Fatalf("unrelated binding was affected: %v", err)
	}
	assert(11, "installation", lifecycle(142, "deleted"), 202)
	if err = batch.Finish(ctx, surviving, nil); !errors.Is(err, github.ErrLost) {
		t.Fatal("deleted installation accepted a stale completion")
	}
	if _, err = batch.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("revoked work available: %v", err)
	}
	var receipts, enabled, pending int
	if err = admin.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM webhook_receipts WHERE installation_action IS NOT NULL AND installation_id IN (141,142)),
 (SELECT count(*) FROM repository_bindings WHERE installation_id IN (141,142) AND enabled),
 (SELECT count(*) FROM github_outbox g JOIN webhook_receipts w USING(org_id,delivery_id) WHERE w.installation_id IN (141,142) AND (g.state<>'superseded' OR claim_id IS NOT NULL OR lease_until IS NOT NULL))`).Scan(&receipts, &enabled, &pending); err != nil || receipts != 3 || enabled != 0 || pending != 0 {
		t.Fatalf("receipts=%d enabled=%d pending=%d err=%v", receipts, enabled, pending, err)
	}

	var exposed bool
	if err = db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM repository_bindings)
 OR EXISTS(SELECT FROM webhook_receipts) OR EXISTS(SELECT state FROM github_outbox)
 OR has_table_privilege(current_user,'webhook_receipts','UPDATE')
 OR has_table_privilege(current_user,'webhook_receipts','DELETE')
 OR has_column_privilege(current_user,'repository_bindings','installation_id','UPDATE')`).Scan(&exposed); err != nil || exposed {
		t.Fatalf("leaked pooled scope or unsafe runtime grant: %v", err)
	}
	var org string
	if err = admin.QueryRow(ctx, "SELECT org_id FROM repository_bindings WHERE repository_id=301").Scan(&org); err != nil {
		t.Fatal(err)
	}
	if err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `SELECT set_config('bm.org',$1,true),set_config('bm.installation','141',true),
 set_config('bm.gh_action','suspend',true),set_config('bm.gh_delivery','0c05259f-7125-4866-9fd5-000000000009',true)`, org); e != nil {
			return e
		}
		tag, e := tx.Exec(ctx, "UPDATE repository_bindings SET enabled=true WHERE installation_id=141")
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 0 {
			return errors.New("runtime could reactivate disabled binding")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
