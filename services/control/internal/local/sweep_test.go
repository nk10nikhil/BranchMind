package local

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
)

func TestSweepOne(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable PostgreSQL")
	}
	t.Chdir(t.TempDir())
	ctx := t.Context()
	admin, err := database.Pool(ctx, "bm_migrate")
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	p, err := database.Pool(ctx, "bm_scheduler")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if !errors.Is(SweepOne(ctx, admin), ErrRetentionPolicy) {
		t.Fatal("accepted privileged owner")
	}
	data := []byte(`{"synthetic":true}`)
	digest := sha256.Sum256(data)
	for _, mode := range []string{"normal", "tamper", "missing", "retry"} {
		t.Run(mode, func(t *testing.T) {
			var org, run, id string
			err := admin.QueryRow(ctx, `INSERT INTO runs(org_id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest)
 SELECT p.org_id,p.id,m.user_id,repeat('1',40),repeat('2',40),1,60,repeat('a',64)
 FROM projects p JOIN memberships m USING(org_id) WHERE m.role='owner' AND p.slug='address-demo'
 LIMIT 1 RETURNING org_id,id,gen_random_uuid()`).Scan(&org, &run, &id)
			if err != nil {
				t.Fatal(err)
			}
			exec := func(sql string) {
				t.Helper()
				if tag, err := admin.Exec(ctx, sql, org, run); err != nil || tag.RowsAffected() != 1 {
					t.Fatal(sql, err)
				}
			}
			exec("INSERT INTO jobs(org_id,run_id,deadline,fence,done) VALUES ($1,$2,now(),1,true)")
			exec("INSERT INTO job_attempts(org_id,run_id,attempt,fence,ended_at,outcome) VALUES($1,$2,gen_random_uuid(),1,now(),'completed')")
			for _, stage := range []string{"preparing", "exploring", "finalizing", "completed"} {
				exec("UPDATE runs SET status='" + stage + "' WHERE org_id=$1 AND id=$2")
			}
			if _, err = admin.Exec(ctx, `INSERT INTO reports(org_id,run_id,attempt,report_id,sha256,bytes)
 SELECT org_id,run_id,attempt,$3,$4,$5 FROM job_attempts WHERE org_id=$1 AND run_id=$2`, org, run, id, digest[:], len(data)); err != nil {
				t.Fatal(err)
			}
			if _, err = p.Exec(ctx, "INSERT INTO deletion_tasks(org_id,run_id) VALUES($1,$2)", org, run); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(".branchmind", id)
			file := filepath.Join(dir, "run.json")
			if err = os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			body := data
			if mode == "tamper" {
				body = []byte(`{"synthetic":null}`)
			}
			if err = os.WriteFile(file, body, 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "missing" {
				if err = os.Remove(file); err != nil {
					t.Fatal(err)
				}
			}
			exec("UPDATE deletion_tasks SET available_at=now()-interval '1 minute' WHERE org_id=$1 AND run_id=$2")
			skip := func() {
				t.Helper()
				if err := SweepOne(ctx, p); !errors.Is(err, pgx.ErrNoRows) {
					t.Fatal("ineligible lease", err)
				}
			}
			skip()
			exec("UPDATE reports SET expires_at=now()-interval '1 minute' WHERE org_id=$1 AND run_id=$2")
			lock, err := admin.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Rollback(ctx)
			if _, err = lock.Exec(ctx, "SELECT FROM deletion_tasks WHERE org_id=$1 AND run_id=$2 FOR UPDATE", org, run); err != nil {
				t.Fatal(err)
			}
			skip()
			if err = lock.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			if mode == "retry" {
				if err = os.Rename(".branchmind", "unavailable"); err != nil {
					t.Fatal(err)
				}
				if err = SweepOne(ctx, p); !errors.Is(err, ErrRetentionIO) {
					t.Fatal("missing storage not deferred", err)
				}
				skip()
				if err = os.Rename("unavailable", ".branchmind"); err != nil {
					t.Fatal(err)
				}
				exec("UPDATE deletion_tasks SET available_at=now() WHERE org_id=$1 AND run_id=$2")
			}
			want := "deleted"
			err = SweepOne(ctx, p)
			if mode == "tamper" {
				want = "quarantined"
				if !errors.Is(err, ErrRetentionIntegrity) {
					t.Fatal("unverified cleanup", err)
				}
				if _, err = os.Stat(file); err != nil {
					t.Fatal("unexpected removal")
				}
			} else if err != nil {
				t.Fatal(err)
			} else if _, err = os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("unexpected files")
			}
			skip()
			var state string
			var attempts int
			if err = admin.QueryRow(ctx, "SELECT state,attempts FROM deletion_tasks WHERE org_id=$1 AND run_id=$2 AND finished_at IS NOT NULL", org, run).Scan(&state, &attempts); err != nil || state != want || attempts != map[bool]int{true: 2, false: 1}[mode == "retry"] {
				t.Fatal(state, attempts, err)
			}
		})
	}
}
