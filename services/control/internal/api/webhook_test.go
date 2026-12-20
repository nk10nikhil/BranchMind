package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/github"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPRDelivery(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires scripts/control-test.sh")
	}
	ctx := t.Context()
	a, err := New(pool(t, "bm_api"), origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	admin := pool(t, "bm_migrate")
	secret := make([]byte, 32)
	rand.Read(secret)
	const id = "e2131d01-1234-4123-8123-24ac544e98c1"
	payload := fmt.Sprintf(`{"action":"opened","number":3,"installation":{"id":9},"repository":{"id":17},"pull_request":{"base":{"repo":{"id":17},"sha":"%s"},"head":{"repo":{"id":17},"sha":"%s"}}}`, revisions.Base, revisions.Head)
	send := func(raw, signed string) int {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8080"+hookPath, strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-GitHub-Event", "pull_request")
		r.Header.Set("X-GitHub-Delivery", id)
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte(signed))
		r.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w.Code
	}
	if send(payload, payload) != 503 {
		t.Fatal("enabled by default")
	}
	a.hookSecret = secret
	if send(payload, payload) != 403 {
		t.Fatal("accepted unbound repository")
	}
	var org, project string
	if err = admin.QueryRow(ctx, "SELECT p.org_id,p.id FROM projects p JOIN organizations o ON o.id=p.org_id WHERE o.name='Atlas' AND p.slug='address-demo'").Scan(&org, &project); err != nil {
		t.Fatal(err)
	}
	if _, err = admin.Exec(ctx, "INSERT INTO repository_bindings VALUES($1,$2,9,17,true)", org, project); err != nil {
		t.Fatal(err)
	}
	fork := strings.Replace(payload, `"head":{"repo":{"id":17}`, `"head":{"repo":{"id":18}`, 1)
	if send(payload+" ", payload) != 403 || send(fork, fork) != 403 || send(strings.Repeat("a", 1<<20+1), "") != 413 {
		t.Fatal("unexpected webhook acceptance")
	}
	codes := make(chan int, 8)
	for range 8 {
		go func() { codes <- send(payload, payload) }()
	}
	for range 8 {
		if status := <-codes; status != 202 {
			t.Fatalf("wanted accepted, got %d", status)
		}
	}
	if send(payload+" ", payload+" ") != 409 {
		t.Fatal("conflicting delivery accepted")
	}
	var receipts, queued int
	if err = admin.QueryRow(ctx, "SELECT (SELECT count(*) FROM webhook_receipts),(SELECT count(*) FROM github_outbox WHERE state='pending' AND head_sha=$1)", revisions.Head).Scan(&receipts, &queued); err != nil || receipts != 1 || queued != 1 {
		t.Fatalf("receipt=%d outbox=%d err=%v", receipts, queued, err)
	}
	batch := github.Batch{Pool: pool(t, "bm_scheduler")}
	first, err := batch.Claim(ctx)
	if err != nil || first.Attempt != 1 || first.Head != revisions.Head {
		t.Fatalf("wrong claim %v", err)
	}
	if _, err = batch.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("double claim")
	}
	if _, err = admin.Exec(ctx, "UPDATE github_outbox SET lease_until=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	second, err := batch.Claim(ctx)
	if err != nil || second.Claim == first.Claim {
		t.Fatalf("no recovery %v", err)
	}
	if err = batch.Finish(ctx, first, nil); !errors.Is(err, github.ErrLost) {
		t.Fatal("stale completion accepted")
	}
	if err = batch.Finish(ctx, second, &github.Retry{After: 40 * time.Second}); err != nil {
		t.Fatal(err)
	}
	var delayed bool
	if err = admin.QueryRow(ctx, "SELECT available_at>=now()+interval '35 seconds' FROM github_outbox").Scan(&delayed); err != nil || !delayed {
		t.Fatal("lost retry-after")
	}
	if _, err = admin.Exec(ctx, "UPDATE github_outbox SET available_at=clock_timestamp()"); err != nil {
		t.Fatal(err)
	}
	if err = batch.RunOne(ctx, func(_ context.Context, w github.Work) error {
		if w.Attempt != 3 || w.ID != id || w.Project != project || w.Org != org {
			t.Fatal("incorrect retry identity")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = batch.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("duplicate publication")
	}
	if _, err = admin.Exec(ctx, "UPDATE repository_bindings SET enabled=false"); err != nil {
		t.Fatal(err)
	}
	if send(payload, payload) != 403 {
		t.Fatal("suspended binding accepted")
	}
}
