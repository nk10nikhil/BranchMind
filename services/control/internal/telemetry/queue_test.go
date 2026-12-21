package telemetry

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
)

func TestMetricsLogRedaction(t *testing.T) {
	var dst strings.Builder
	writer := safeLog{slog.New(slog.NewJSONHandler(&dst, nil))}
	msg := []byte("synthetic_private_request")
	n, err := writer.Write(msg)
	if err != nil || n != len(msg) || !strings.Contains(dst.String(), "private metrics HTTP error") || strings.Contains(dst.String(), string(msg)) {
		t.Fatal("unsafe metrics error logging")
	}
}

func TestPrivateQueue(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx := t.Context()
	admin, err := database.Pool(ctx, "bm_migrate")
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if s, err := Listen(ctx, admin); err == nil {
		s.Close()
		t.Fatal("accepted migration credentials")
	}
	p, err := database.Pool(ctx, "bm_scheduler")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	t.Run("production disabled", func(t *testing.T) {
		t.Setenv("BM_ENV", "production")
		if s, err := Listen(ctx, p); err == nil {
			s.Close()
			t.Fatal("opened outside local mode")
		}
	})

	// Keep synthetic queue changes inside a rollback-only transaction.
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var before, after snapshot
	if err = before.read(ctx, tx); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `
    WITH seeds AS (
     INSERT INTO runs(org_id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest)
     SELECT p.org_id,p.id,m.user_id,repeat('a',40),repeat('b',40),n,90,repeat('0',64)
     FROM projects p JOIN memberships m USING(org_id)
     CROSS JOIN generate_series(1,7) n WHERE m.role='owner' AND p.slug='address-demo'
     RETURNING org_id,id,seed
    ), work AS (
     INSERT INTO jobs(org_id,run_id,available_at,deadline,attempt,lease_until,fence,done)
     SELECT org_id,id,
       now()+CASE WHEN seed=2 THEN interval '60s' ELSE interval '-35s' END,
       now()+CASE WHEN seed=3 THEN interval '-1s' ELSE interval '90s' END,
       CASE WHEN seed IN (4,5) THEN gen_random_uuid() END,
       CASE WHEN seed=4 THEN now()+interval '30s' WHEN seed=5 THEN now()-interval '1s' END,
       CASE WHEN seed=6 THEN 3 WHEN seed IN (4,5) THEN 1 ELSE 0 END, seed=7
     FROM seeds
    )
    INSERT INTO outbox(org_id,run_id,topic,delivered_at)
    SELECT org_id,id,'queued',CASE WHEN seed!=1 THEN now() END FROM seeds;
    WITH binding AS (
     INSERT INTO repository_bindings SELECT org_id,id,922,923,true FROM projects
      WHERE slug='address-demo' LIMIT 1 RETURNING *
    ), receipts AS (
     INSERT INTO webhook_receipts(org_id,project_id,delivery_id,installation_id,repository_id,payload_digest)
     SELECT org_id,project_id,gen_random_uuid(),installation_id,repository_id,sha256('fixture'::bytea)
     FROM binding RETURNING *
    )
    INSERT INTO github_outbox(org_id,delivery_id,pr_number,event_action,base_sha,head_sha)
    SELECT org_id,delivery_id,12,'opened',repeat('a',40),repeat('b',40) FROM receipts;
    SET LOCAL ROLE bm_scheduler`)
	if err != nil {
		t.Fatal(err)
	}
	if err = after.read(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if after.ready != before.ready+2 || after.oldest < 35 || after.active != before.active+2 ||
		after.expired != before.expired+4 || after.messages != before.messages+2 || after.checks != before.checks+1 {
		t.Fatalf("incorrect queue metrics before %+v after %+v", before, after)
	}

	// A terminal delivery may still have a queued job before the next
	// cancellation sweep. It should never inflate the ready count.
	if _, err = tx.Exec(ctx, `
 RESET ROLE;
 INSERT INTO github_comparisons(org_id,project_id,delivery_id,run_id,base_deployment,head_deployment,base_digest,head_digest,service_owned)
 SELECT w.org_id,w.project_id,w.delivery_id,r.id,gen_random_uuid(),gen_random_uuid(),
  'sha256:'||repeat('a',64),'sha256:'||repeat('b',64),true
 FROM webhook_receipts w JOIN runs r USING(org_id,project_id)
 JOIN jobs j ON (r.org_id,r.id)=(j.org_id,j.run_id)
 WHERE w.installation_id=922 AND r.seed=1 AND NOT j.done AND r.config_digest=repeat('0',64);
 UPDATE github_outbox g SET state='dead' FROM webhook_receipts w
 WHERE (g.org_id,g.delivery_id)=(w.org_id,w.delivery_id) AND w.installation_id=922;
 SET LOCAL ROLE bm_scheduler`); err != nil {
		t.Fatal(err)
	}
	var retired snapshot
	if err = retired.read(ctx, tx); err != nil || retired.retired != before.retired+1 || retired.ready != after.ready-1 || retired.checks != before.checks {
		t.Fatalf("retirement accounting %+v, %v", retired, err)
	}
	s, err := Listen(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for name, perm := range map[string]os.FileMode{filepath.Dir(s.Path()): 0700, s.Path(): 0600} {
		info, err := os.Stat(name)
		if err != nil || info.Mode().Perm() != perm {
			t.Fatal("unsafe permissions", err)
		}
	}
	c := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", s.Path())
		},
	}}
	r, err := c.Get("http://localhost/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil || r.StatusCode != 200 || r.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("scrape failed", r.StatusCode, err)
	}
	before.limit = p.Stat().MaxConns()
	if string(b) != before.render() || strings.ContainsAny(string(b), "{}") || strings.Count(string(b), "# TYPE ") != 9 {
		t.Fatalf("expected nine unlabelled gauges, got %q", b)
	}
	// The transaction is rolled back on exit. Deliberately hold a synthetic
	// migration lock to check the scrape budget and rule out stale healthy data.
	if _, err = tx.Exec(ctx, "RESET ROLE; LOCK TABLE jobs IN ACCESS EXCLUSIVE MODE NOWAIT"); err != nil {
		t.Fatal(err)
	}
	blocked, err := c.Get("http://localhost/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer blocked.Body.Close()
	b, err = io.ReadAll(blocked.Body)
	if err != nil || blocked.StatusCode != 503 || string(b) != "metrics unavailable\n" {
		t.Fatal("blocked scrape reported stale metrics or database details", blocked.StatusCode, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Dir(s.Path())); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("listener directory remains", err)
	}
}

func TestBackpressureAndCancellation(t *testing.T) {
	started := make(chan struct{})
	h := metrics(func(ctx context.Context) (snapshot, error) {
		close(started)
		<-ctx.Done()
		return snapshot{}, errors.New("unauthorized database details")
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", "/metrics", nil))
		done <- w
	}()
	<-started
	for _, test := range []struct {
		method, url, body string
		code              int
	}{
		{"GET", "/metrics", "", 503},
		{"GET", "/metrics?org=private", "", 404},
		{"POST", "/metrics", "", 404},
		{"GET", "/metrics", "a", 404},
		{"GET", "/other", "", 404},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(test.method, test.url, strings.NewReader(test.body)))
		if w.Code != test.code {
			t.Fatal(test, w.Code)
		}
	}
	cancel()
	w := <-done
	if w.Code != 503 || w.Body.String() != "metrics unavailable\n" {
		t.Fatal("sensitive data or invalid response", w.Body)
	}
}
