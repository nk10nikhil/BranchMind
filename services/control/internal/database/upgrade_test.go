//go:build upgrade

package database_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nk10nikhil/BranchMind/services/control/internal/api"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
)

const current = "../../../../db/migrations"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func check(t *testing.T, db *pgxpool.Pool, predicate string) {
	t.Helper()
	var ok bool
	must(t, db.QueryRow(t.Context(), "SELECT "+predicate).Scan(&ok))
	if !ok {
		t.Fatalf("failed upgrade invariant: %s", predicate)
	}
}

// Preserve the 5b06f53 detail projection and destinations. Keep the same
// prepared statement and runtime connection alive across the DDL transaction.
const oldDetail = `SELECT r.id,r.project_id,r.status,r.verdict,r.base_sha,r.head_sha,r.seed,r.budget,r.created_at,coalesce(p.report_id,'')
  FROM runs r LEFT JOIN reports p ON p.org_id=r.org_id AND p.run_id=r.id AND p.expires_at>now()
  WHERE r.org_id=$1 AND r.id=$2`

type priorRun struct {
	ID, Project, Status, Verdict, Base, Head string
	Seed, Budget                             int
	Created                                  time.Time
	Report                                   string
}

type tenant struct{ user, actor, org, run string }

func (s tenant) oldReader(t *testing.T, conn *pgxpool.Conn) priorRun {
	t.Helper()
	var row priorRun
	must(t, pgx.BeginFunc(t.Context(), conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SELECT set_config('bm.actor',$1,true),set_config('bm.org',$2,true)", s.actor, s.org); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(), "prior_detail", s.org, s.run).Scan(&row.ID, &row.Project, &row.Status, &row.Verdict, &row.Base, &row.Head, &row.Seed, &row.Budget, &row.Created, &row.Report)
	}))
	if row.ID != s.run || row.Status != "completed" || row.Verdict != "pass" || row.Report != "fixture-"+s.run {
		t.Fatal("legacy run or report changed")
	}
	return row
}

func (s tenant) currentReader(t *testing.T, server http.Handler, other tenant) {
	t.Helper()
	const root = "http://127.0.0.1:8080/v1/"
	login := httptest.NewRequest(http.MethodPost, root+"local/session", strings.NewReader(`{"user":"`+s.user+`"}`))
	login.Header.Set("Origin", "http://127.0.0.1:3000")
	login.Header.Set("X-BranchMind", "1")
	login.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.ServeHTTP(w, login)
	if w.Code != http.StatusOK || len(w.Result().Cookies()) != 1 {
		t.Fatal("synthetic login failed")
	}
	read := func(path string, status int) map[string]any {
		t.Helper()
		q := httptest.NewRequest(http.MethodGet, root+"runs/"+path, nil)
		q.AddCookie(w.Result().Cookies()[0])
		q.Header.Set("X-Organization-ID", s.org)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, q)
		if response.Code != status {
			t.Fatalf("current reader returned %d, expected %d", response.Code, status)
		}
		var body map[string]any
		must(t, json.Unmarshal(response.Body.Bytes(), &body))
		return body
	}
	row := read(s.run, 200)
	if row["id"] != s.run || row["verdict"] != "pass" || row["reportId"] != "fixture-"+s.run || row["parentRunId"] != nil {
		t.Fatal("new reader changed old result")
	}
	findings, ok := read(s.run+"/findings", 200)["items"].([]any)
	if !ok || len(findings) != 0 {
		t.Fatal("new reader inferred historical findings")
	}
	read(other.run, 404)
	read(other.run+"/findings", 404)
}

func concurrentUpgrade(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	guard, err := db.Begin(ctx)
	must(t, err)
	defer guard.Rollback(ctx)
	_, err = guard.Exec(ctx, "SELECT pg_advisory_xact_lock(705403)")
	must(t, err)
	result := make(chan error, 2)
	for range 2 {
		go func() { result <- database.Migrate(ctx, db, current) }()
	}
	// Observe both real Postgres waiters before letting either one proceed.
	deadline := time.Now().Add(1500 * time.Millisecond)
	for {
		var waiters int
		must(t, guard.QueryRow(ctx, `SELECT count(*) FROM pg_locks
    WHERE locktype='advisory' AND NOT granted AND classid=0 AND objid=705403 AND objsubid=1`).Scan(&waiters))
		if waiters == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("migration lock waiters %d, expected 2", waiters)
		}
		time.Sleep(10 * time.Millisecond)
	}
	must(t, guard.Commit(ctx))
	for range 2 {
		must(t, <-result)
	}
	t.Log("two advisory lock waiters observed, both migrators succeeded")
}

func TestCompatibleUpgrade(t *testing.T) {
	ctx := t.Context()
	prior := os.Getenv("BM_UPGRADE_PRIOR")
	if !regexp.MustCompile(`^/tmp/branchmind-upgrade\.[a-zA-Z0-9]{8}/db/migrations$`).MatchString(prior) ||
		!regexp.MustCompile(`^/tmp/branchmind-db\.[a-zA-Z0-9]{8}$`).MatchString(os.Getenv("PGHOST")) {
		t.Fatal("use scripts/upgrade.sh with a fresh private cluster")
	}
	admin, err := database.Pool(ctx, "bm_migrate")
	must(t, err)
	defer admin.Close()
	const before = `(SELECT count(*) FROM schema_versions)=5 AND to_regclass('public.findings') IS NULL AND
    to_regclass('public.upgrade_probe') IS NULL AND
    NOT EXISTS(SELECT FROM information_schema.columns WHERE table_name='webhook_receipts' AND column_name='installation_action')`
	check(t, admin, `current_setting('listen_addresses')='' AND current_database()='branchmind_local'
 AND current_user='bm_migrate' AND (SELECT count(*) FROM runs)=4 AND `+before)
	runtime, err := database.Pool(ctx, "bm_api")
	must(t, err)
	defer runtime.Close()
	live, err := runtime.Acquire(ctx)
	must(t, err)
	defer live.Release()
	_, err = live.Conn().Prepare(ctx, "prior_detail", oldDetail)
	must(t, err)
	tenants := []tenant{{user: "alice"}, {user: "bob"}}
	original := make([]priorRun, len(tenants))
	for i := range tenants {
		s := &tenants[i]
		must(t, admin.QueryRow(ctx, `SELECT u.id,r.org_id,r.id FROM users u JOIN runs r ON r.actor_id=u.id WHERE u.name=$1 AND r.seed=1`, s.user).Scan(&s.actor, &s.org, &s.run))
		original[i] = s.oldReader(t, live)
	}
	if tenants[0].org == tenants[1].org {
		t.Fatal("tenants overlap")
	}
	rollbackReader := func() {
		t.Helper()
		for i, s := range tenants {
			if s.oldReader(t, live) != original[i] {
				t.Fatal("legacy scan no longer matches")
			}
		}
	}
	migrations, err := os.ReadDir(current)
	must(t, err)
	if len(migrations) < 7 {
		t.Fatal("missing upgrade migrations")
	}
	fixture := t.TempDir()
	must(t, os.CopyFS(fixture, os.DirFS(current)))
	probe := fmt.Sprintf("%03d_probe.sql", len(migrations)+1)
	must(t, os.WriteFile(filepath.Join(fixture, probe), []byte(`CREATE TABLE upgrade_probe (id int); UPDATE quotas SET used=77; SELECT 1/0;`), 0600))
	err = database.Migrate(ctx, admin, fixture)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "22012" || !strings.Contains(err.Error(), probe) {
		t.Fatalf("wrong failure cause %v", err)
	}
	check(t, admin, before+` AND (SELECT count(*) FROM quotas WHERE used=5)=2`)
	rollbackReader()
	t.Log("injected SQLSTATE 22012 rolled back pending migrations, table creation, data changes and version records")
	concurrentUpgrade(t, admin)
	check(t, admin, fmt.Sprintf(`(SELECT count(*) FROM schema_versions)=%d
 AND (SELECT count(*) FROM github_outbox WHERE state='pending' AND attempts=1 AND claim_id IS NOT NULL AND lease_until IS NOT NULL AND pr_updated_at IS NULL)=2
 AND (SELECT count(*) FROM webhook_receipts WHERE installation_action IS NULL AND repository_id IS NOT NULL)=2
 AND (SELECT count(*) FROM run_events)=12 AND (SELECT count(*) FROM usage_ledger)=2
 AND (SELECT sum(units) FROM usage_ledger)=10 AND (SELECT count(*) FROM reports)=2
 AND NOT EXISTS(SELECT FROM findings) AND NOT EXISTS(SELECT FROM decisions)`, len(migrations)))
	for _, file := range migrations {
		data, err := os.ReadFile(filepath.Join(current, file.Name()))
		must(t, err)
		expected := sha256.Sum256(data)
		var match bool
		must(t, admin.QueryRow(ctx, "SELECT digest=$2 FROM schema_versions WHERE filename=$1", file.Name(), expected[:]).Scan(&match))
		if !match {
			t.Fatal("stored migration digest mismatch")
		}
	}
	server, err := api.New(runtime, "http://127.0.0.1:3000", api.Environments{Revisions: api.Revisions{Base: strings.Repeat("1", 40), Head: strings.Repeat("2", 40)}, Fixed: strings.Repeat("3", 40)})
	must(t, err)
	for i, s := range tenants {
		s.currentReader(t, server, tenants[1-i])
	}
	rollbackReader()
	if err = database.Migrate(ctx, admin, prior); err == nil || err.Error() != "unexpected newer schema" {
		t.Fatalf("old migration runner should refuse a newer schema, got %v", err)
	}
	must(t, os.WriteFile(filepath.Join(fixture, migrations[0].Name()), []byte("-- altered migration"), 0600))
	if err = database.Migrate(ctx, admin, fixture); err == nil || err.Error() != "migration drift "+migrations[0].Name() {
		t.Fatalf("unexpected drift result %v", err)
	}
	must(t, database.Migrate(ctx, admin, current))
	rollbackReader()
	t.Logf("005 to %03d verified, two prior prepared reads and current API tenancy checks passed, downgrade and checksum drift refused", len(migrations))
}
