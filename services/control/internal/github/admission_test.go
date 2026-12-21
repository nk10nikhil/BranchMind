package github

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

func githubPool(t *testing.T, role string) *pgxpool.Pool {
	t.Helper()
	p, err := database.Pool(t.Context(), role)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func requireSQL(t *testing.T, db *pgxpool.Pool, stmt string, args ...any) {
	t.Helper()
	if _, err := db.Exec(t.Context(), stmt, args...); err != nil {
		t.Fatal(err)
	}
}

func webhook(t *testing.T, db *pgxpool.Pool, installation, repo int64, base, head string) Delivery {
	t.Helper()
	raw := []byte(fmt.Sprintf(`{"action":"opened","number":4,"installation":{"id":%d},"repository":{"id":%d},"pull_request":{"updated_at":"2026-12-20T00:00:01Z","head":{"repo":{"id":%d},"sha":"%s"},"base":{"repo":{"id":%d},"sha":"%s"}}}`, installation, repo, repo, head, repo, base))
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	m := hmac.New(sha256.New, secret)
	m.Write(raw)
	sig := fmt.Sprintf("sha256=%x", m.Sum(nil))
	var result Delivery
	for _, id := range []string{firstID, firstID, secondID} {
		d, err := Verify(secret, id, "pull_request", sig, raw)
		if err != nil {
			t.Fatal(err)
		}
		if err = d.Save(t.Context(), db); err != nil {
			t.Fatal(err)
		}
		if id == firstID {
			result = d
		}
	}
	return result
}

func TestAtomicAdmission(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable cluster")
	}
	ctx := t.Context()
	admin := githubPool(t, "bm_migrate")
	api := githubPool(t, "bm_api")
	b := Batch{Pool: githubPool(t, "bm_scheduler")}
	requireSQL(t, admin, `
 INSERT INTO users(name) VALUES ('admission-service');
 INSERT INTO organizations(name) VALUES ('Admission');
 INSERT INTO projects(org_id,name,slug) SELECT id,'Atomic','atomic' FROM organizations WHERE name='Admission';
 INSERT INTO policy_versions(org_id,project_id,version,budget_cap)
 SELECT org_id,id,v,cap FROM projects CROSS JOIN (VALUES(1,600),(2,58)) p(v,cap) WHERE slug='atomic';
 INSERT INTO quotas(org_id,max_units) SELECT org_id,57 FROM projects WHERE slug='atomic';
 INSERT INTO repository_bindings SELECT org_id,id,191,192,true FROM projects WHERE slug='atomic'`)
	base, head := strings.Repeat("a", 64), strings.Repeat("b", 64)
	d := webhook(t, api, 191, 192, base[:40], head[:40])
	w, err := b.Claim(ctx)
	if err != nil || w.ID != d.ID {
		t.Fatal("claim", err)
	}
	a := Preview{191, 192, d.Base, true, "sha256:" + base, firstID}
	h := Preview{191, 192, d.Head, true, "sha256:" + head, secondID}
	compare := func(w Work, a, h Preview) error {
		_, err := b.FixtureComparison(w, "sha256:"+base, "sha256:"+head)(ctx, d, a, h)
		return err
	}
	denied := func(w Work, a, h Preview) {
		t.Helper()
		if err := compare(w, a, h); !errors.Is(err, ErrDenied) {
			t.Fatal("unexpected admission", err)
		}
	}
	denied(w, a, h) // No service actor.
	requireSQL(t, admin, "UPDATE repository_bindings SET service_actor=(SELECT id FROM users WHERE name='alice') WHERE installation_id=191")
	requireSQL(t, admin, "UPDATE quotas SET max_units=500 WHERE org_id=$1", w.Org)
	denied(w, a, h) // A service cannot impersonate a user.
	requireSQL(t, admin, "INSERT INTO users(name) VALUES ('member-without-login')")
	requireSQL(t, admin, "INSERT INTO memberships SELECT $1,id,'engineer' FROM users WHERE name='member-without-login'", w.Org)
	requireSQL(t, admin, "UPDATE repository_bindings SET service_actor=(SELECT id FROM users WHERE name='member-without-login') WHERE installation_id=191")
	denied(w, a, h)
	requireSQL(t, admin, "UPDATE quotas SET max_units=57 WHERE org_id=$1", w.Org)
	requireSQL(t, admin, "UPDATE repository_bindings SET service_actor=(SELECT id FROM users WHERE name='admission-service') WHERE installation_id=191")
	missing := d
	missing.updatedAt = nil
	if err := missing.Save(ctx, api); !errors.Is(err, ErrDenied) {
		t.Fatal("service receipt without timestamp", err)
	}
	denied(w, a, h) // Quota is below the current policy budget.
	requireSQL(t, admin, "UPDATE quotas SET max_units=500 WHERE org_id=$1", w.Org)
	bad := w
	bad.Claim = secondID
	denied(bad, a, h)
	bad = w
	bad.Project = secondID
	denied(bad, a, h)
	bad = w
	bad.Org = secondID
	denied(bad, a, h)
	forged := a
	forged.Digest = "sha256:" + base[:63] + "b"
	denied(w, forged, h)
	var pgErr *pgconn.PgError
	args := []any{w.Org, w.Project, d.ID, w.Claim, d.Installation, d.Repository, d.Number, a.Deployment, h.Deployment, a.Digest, h.Digest}
	if _, err = api.Exec(ctx, queueFixture, args...); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatal("API execution privilege", err)
	}
	if _, err = b.Pool.Exec(ctx, "INSERT INTO runs DEFAULT VALUES"); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatal("scheduler admission bypass", err)
	}
	// Inject a fault at the last write. Neither job nor quota may escape.
	requireSQL(t, admin, "ALTER TABLE audit_events ADD CONSTRAINT admission_fault CHECK (action<>'github.queued') NOT VALID")
	if err = compare(w, a, h); !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "admission_fault" {
		t.Fatal("injected rollback failed", err)
	}
	requireSQL(t, admin, "ALTER TABLE audit_events DROP CONSTRAINT admission_fault")
	var ok bool
	if err = admin.QueryRow(ctx, "SELECT reserved=0 AND NOT EXISTS(SELECT FROM runs WHERE org_id=$1) FROM quotas WHERE org_id=$1", w.Org).Scan(&ok); err != nil || !ok {
		t.Fatal("partially committed admission", err)
	}
	if err = admin.QueryRow(ctx, `SELECT NOT r.rolcanlogin AND NOT r.rolbypassrls AND NOT r.rolsuper AND p.prosecdef
  AND NOT pg_has_role('bm_scheduler',r.oid,'MEMBER') AND NOT pg_has_role('bm_api',r.oid,'MEMBER')
  FROM pg_proc p JOIN pg_roles r ON p.proowner=r.oid
  WHERE p.oid='public.queue_github_fixture'::regproc AND r.rolname='bm_github_admission'`).Scan(&ok); err != nil || !ok {
		t.Fatal("unsafe admission function owner", err)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			var retry *Retry
			if err := compare(w, a, h); !errors.As(err, &retry) || retry.After <= 0 {
				t.Error("concurrent retry", err)
			}
		})
	}
	wg.Wait()
	var runID string
	if err = admin.QueryRow(ctx, "SELECT run_id FROM github_comparisons WHERE org_id=$1 AND delivery_id=$2", w.Org, w.ID).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if err = b.BindRun(ctx, w, runID, a, h); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatal("legacy binding bypass", err)
	}
	forged = a
	forged.Deployment = "e54e1895-d699-4364-85f8-45994102d948"
	denied(w, forged, h)
	if err = admin.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(r.policy_version=2 AND r.budget=58 AND
   q.reserved=58 AND u.units=58 AND o.topic='queued' AND e.action='github.queued' AND
   j.deadline>clock_timestamp() AND r.actor_id=e.actor_id)
 FROM runs r JOIN quotas q USING(org_id) JOIN github_comparisons c ON (r.org_id,r.id)=(c.org_id,c.run_id)
 JOIN jobs j ON (r.org_id,r.id)=(j.org_id,j.run_id)
 JOIN usage_reservations u ON (r.org_id,r.id)=(u.org_id,u.run_id)
 JOIN outbox o ON (r.org_id,r.id)=(o.org_id,o.run_id)
 JOIN audit_events e ON (r.org_id,r.id)=(e.org_id,e.target)
 WHERE r.org_id=$1`, w.Org).Scan(&ok); err != nil || !ok {
		t.Fatal("admission violated invariants", err)
	}
	if err = b.CancelOrphan(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("active comparison cancelled", err)
	}
	q := scheduler.Queue{Pool: b.Pool}
	// Temporarily disable only the isolated test binding. A queued job
	// cannot start while orphan recovery is still pending.
	requireSQL(t, admin, "UPDATE repository_bindings SET enabled=false WHERE installation_id=191")
	if _, err := q.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("started disabled work", err)
	}
	requireSQL(t, admin, "UPDATE repository_bindings SET enabled=true WHERE installation_id=191")
	// The actor attached to a repository can rotate while its job is queued.
	requireSQL(t, admin, "UPDATE repository_bindings SET service_actor=NULL WHERE installation_id=191")
	if _, err := q.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("started work after service actor removal", err)
	}
	requireSQL(t, admin, "UPDATE repository_bindings SET service_actor=(SELECT id FROM users WHERE name='admission-service') WHERE installation_id=191")
	// A claim that was eligible when it began must recheck after waiting
	// for a competing outbox writer. Use an isolated operator transaction
	// to simulate a terminal Check while the job is still queued.
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "UPDATE github_outbox SET state='sent' WHERE org_id=$1 AND delivery_id=$2", w.Org, w.ID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { _, err := q.Claim(ctx); result <- err }()
	until := time.Now().Add(time.Second)
	for {
		select {
		case err := <-result:
			t.Fatal("claim raced past outbox writer", err)
		default:
		}
		var waiting bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE pg_backend_pid()=ANY(pg_blocking_pids(pid)))").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(until) {
			t.Fatal("no waiting claim")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-result; !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("started work after terminal Check", err)
	}
	requireSQL(t, admin, "UPDATE github_outbox SET state='pending' WHERE org_id=$1 AND delivery_id=$2", w.Org, w.ID)
	l, err := q.Claim(ctx)
	if err != nil || l.OrgID != w.Org {
		t.Fatal("cannot claim admitted job", err)
	}
	if err = b.Finish(ctx, w, ErrDenied); err != nil {
		t.Fatal(err)
	}
	denied(w, a, h)
	// No worker may finalize even between revocation and the next sweep.
	if err = q.Heartbeat(ctx, l); !errors.Is(err, scheduler.ErrStale) {
		t.Fatal("retired lease renewed before sweep", err)
	}
	if err = q.Complete(ctx, l, "pass", 1); !errors.Is(err, scheduler.ErrStale) {
		t.Fatal("retired worker published before sweep", err)
	}
	if err = b.CancelOrphan(ctx); err != nil {
		t.Fatal("orphan recovery", err)
	}
	if err = q.Heartbeat(ctx, l); !errors.Is(err, scheduler.ErrStale) {
		t.Fatal("orphaned worker kept lease", err)
	}
	if err = q.Complete(ctx, l, "pass", 1); !errors.Is(err, scheduler.ErrStale) {
		t.Fatal("orphaned worker published", err)
	}
	if err = b.CancelOrphan(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("duplicate cancellation", err)
	}
	if err = admin.QueryRow(ctx, `SELECT q.reserved=0 AND q.used=0 AND r.status='cancelled' AND l.units=0
 FROM runs r JOIN quotas q USING(org_id) JOIN usage_ledger l ON (r.org_id,r.id)=(l.org_id,l.run_id)
 WHERE r.org_id=$1 AND r.id=$2`, w.Org, l.RunID).Scan(&ok); err != nil || !ok {
		t.Fatal("orphan settlement", err)
	}
	if _, err = b.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("duplicate work", err)
	}
}
