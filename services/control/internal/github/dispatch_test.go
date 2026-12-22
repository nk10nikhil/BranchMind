package github

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
)

const firstID = "565ac304-5273-43d9-a63f-84bca0a26f28"
const secondID = "55350b67-3be9-4524-a440-9f384e745e45"

func deployments(t *testing.T, org, project string, edit func(*Attestation)) Deployments {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return Deployments{Policy: Policy{Org: org, Project: project, Issuer: "preview-fixture", BaseEnvironment: "base", HeadEnvironment: "candidate", Installation: 18, Repository: 23, Owner: 77, PublicKey: pub}, Wait: time.Second,
		Fetch: func(_ context.Context, repo int64, env, revision string) (string, error) {
			id := firstID
			if env == "candidate" {
				id = secondID
			}
			now := time.Now()
			a := Attestation{Installation: 18, Repository: repo, Owner: 77, Environment: env, Revision: revision, Digest: "sha256:" + strings.Repeat("1", 64), RegisteredClaims: jwt.RegisteredClaims{ID: id, Issuer: "preview-fixture", Subject: "deployment", Audience: jwt.ClaimStrings{"branchmind:" + org + ":" + project}, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute))}}
			if edit != nil {
				edit(&a)
			}
			return jwt.NewWithClaims(jwt.SigningMethodEdDSA, a).SignedString(key)
		}}
}
func TestVerifyDeploymentRecords(t *testing.T) {
	d := Delivery{Installation: 18, Repository: 23, Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40)}
	for _, edit := range []func(*Attestation){
		func(a *Attestation) { a.Issuer = "foreign" }, func(a *Attestation) { a.Owner++ }, func(a *Attestation) { a.Repository++ }, func(a *Attestation) { a.Installation++ },
		func(a *Attestation) { a.Environment = "candidate" }, func(a *Attestation) { a.Revision = d.Head }, func(a *Attestation) { a.ID = firstID }, func(a *Attestation) { a.Digest = "latest" },
		func(a *Attestation) { a.Audience = jwt.ClaimStrings{"other"} }, func(a *Attestation) { a.IssuedAt = nil }, func(a *Attestation) { a.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute)) },
		func(a *Attestation) { a.ExpiresAt = jwt.NewNumericDate(time.Now().Add(time.Hour)) },
	} {
		p := deployments(t, firstID, secondID, edit)
		if _, _, err := p.Resolve(t.Context(), d); !errors.Is(err, ErrDenied) {
			t.Fatal("accepted untrusted deployment", err)
		}
	}
	p := deployments(t, firstID, secondID, nil)
	p.PublicKey = deployments(t, firstID, secondID, nil).PublicKey
	if _, _, err := p.Resolve(t.Context(), d); !errors.Is(err, ErrDenied) {
		t.Fatal("wrong signer")
	}
	p = deployments(t, firstID, secondID, nil)
	fetch := p.Fetch
	calls := 0
	p.Fetch = func(ctx context.Context, repo int64, env, revision string) (string, error) {
		calls++
		if calls == 2 {
			return "", ErrPending
		}
		return fetch(ctx, repo, env, revision)
	}
	a, b, err := p.Resolve(t.Context(), d)
	if err != nil || calls != 4 || !a.matches(d, d.Base) || !b.matches(d, d.Head) {
		t.Fatal("base was not refreshed", err)
	}
}

func TestDispatchWithDatabaseFence(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable cluster")
	}
	ctx := t.Context()
	admin, err := database.Pool(ctx, "bm_migrate")
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	pool, err := database.Pool(ctx, "bm_scheduler")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	batch := Batch{Pool: pool}
	var org, project string
	if err = admin.QueryRow(ctx, "SELECT p.org_id,p.id FROM projects p JOIN organizations o ON o.id=p.org_id WHERE o.name='Boreal' AND p.slug='address-demo'").Scan(&org, &project); err != nil {
		t.Fatal(err)
	}
	if _, err = admin.Exec(ctx, "INSERT INTO repository_bindings VALUES ($1,$2,18,23,true)", org, project); err != nil {
		t.Fatal(err)
	}
	requireSQL(t, admin, "INSERT INTO users(name) VALUES ('dispatch-service')")
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for i, scenario := range []string{"complete", "passed", "missing", "rejected", "unknown", "forged", "expired", "different", "interrupted", "waiting", "patch lost", "recheck", "unresolved", "actor removed", "abandoned", "revoked"} {
		t.Run(scenario, func(t *testing.T) {
			d := Delivery{ID: fmt.Sprintf("acbd30c9-5649-466c-a529-%012d", i), Installation: 18, Repository: 23, Action: "opened", Number: 4, Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40)}
			if _, err := admin.Exec(ctx, `INSERT INTO webhook_receipts(org_id,project_id,delivery_id,installation_id,repository_id,payload_digest) VALUES ($1,$2,$3,18,23,sha256($4))`, org, project, d.ID, []byte(d.ID)); err != nil {
				t.Fatal(err)
			}
			if _, err := admin.Exec(ctx, `INSERT INTO github_outbox(org_id,delivery_id,pr_number,event_action,base_sha,head_sha,pr_updated_at) VALUES ($1,$2,4,'opened',$3,$4,now())`, org, d.ID, d.Base, d.Head); err != nil {
				t.Fatal(err)
			}
			f := &fakeProvider{t: t, key: key, d: d, details: "https://reports.example.invalid/"}
			c, err := NewClient(f, key, "client", 18, 23, 71)
			if err != nil {
				t.Fatal(err)
			}
			p := deployments(t, org, project, nil)
			if scenario == "missing" {
				p.Wait = 10 * time.Millisecond
				p.Fetch = func(context.Context, int64, string, string) (string, error) { return "", ErrPending }
			}
			if scenario == "rejected" {
				p.Owner++
			}
			var claimed Work
			runID := fmt.Sprintf("22326478-3ada-4f61-83de-%012d", i)
			recheck := scenario == "recheck" || scenario == "unresolved" || scenario == "actor removed"
			abandoned := scenario == "abandoned"
			if recheck || abandoned {
				requireSQL(t, admin, "UPDATE repository_bindings SET service_actor=(SELECT id FROM users WHERE name='dispatch-service') WHERE installation_id=18")
				defer requireSQL(t, admin, "UPDATE repository_bindings SET service_actor=NULL WHERE installation_id=18")
				p = deployments(t, org, project, func(a *Attestation) { a.Digest = "sha256:" + a.Revision + strings.Repeat("0", 24) })
			}
			f.losePatch = scenario == "patch lost" || recheck
			if scenario == "complete" || scenario == "passed" || scenario == "interrupted" || scenario == "waiting" || f.losePatch {
				f.details = "https://reports.example.invalid/?project=" + project + "&run=" + runID
			}
			complete := func() string {
				job := "INSERT INTO jobs(org_id,run_id,deadline,fence,done) VALUES($1,$2,now()+interval '60 seconds',1,true)"
				if recheck || scenario == "waiting" {
					job = "UPDATE jobs SET fence=1,done=true WHERE org_id=$1 AND run_id=$2"
				}
				for _, statement := range []string{
					job,
					"INSERT INTO job_attempts(org_id,run_id,attempt,fence,ended_at,outcome) VALUES ($1,$2,gen_random_uuid(),1,now(),'completed')",
					"UPDATE runs SET status='preparing' WHERE org_id=$1 AND id=$2",
					"UPDATE runs SET status='exploring' WHERE org_id=$1 AND id=$2",
					"UPDATE runs SET status='finalizing' WHERE org_id=$1 AND id=$2",
					"INSERT INTO reports(org_id,run_id,attempt,report_id,sha256,bytes) SELECT org_id,run_id,attempt,gen_random_uuid()::text,sha256('fixture'::bytea),7 FROM job_attempts WHERE org_id=$1 AND run_id=$2",
				} {
					if _, err := admin.Exec(ctx, statement, org, runID); err != nil {
						t.Fatal(err)
					}
				}
				verdict := "blocking"
				if scenario == "passed" {
					verdict = "pass"
				}
				if _, err := admin.Exec(ctx, "UPDATE runs SET status='completed',verdict=$3 WHERE org_id=$1 AND id=$2", org, runID, verdict); err != nil {
					t.Fatal(err)
				}
				return verdict
			}
			compare := func(ctx context.Context, delivery Delivery, a, b Preview) (Outcome, error) {
				if delivery.ID != d.ID || !a.matches(d, d.Base) || !b.matches(d, d.Head) || a.Deployment != firstID || b.Deployment != secondID || f.state != "in_progress" {
					t.Fatal("invalid comparison scope")
				}
				f.compares++
				if f.compares != 1 {
					t.Fatal("restarted an already-bound comparison")
				}
				if scenario == "revoked" {
					if _, err := admin.Exec(ctx, "UPDATE repository_bindings SET enabled=false WHERE installation_id=18"); err != nil {
						t.Fatal(err)
					}
					select {
					case <-ctx.Done():
						return Outcome{}, ctx.Err()
					case <-time.After(4 * time.Second):
						t.Fatal("comparison continued after revocation")
					}
				}
				if scenario == "unknown" {
					return Outcome{Verdict: "pass", Run: firstID}, nil
				}
				if recheck || abandoned {
					// Use the real admission function so recovery is bound to
					// the original service actor, independent of later rotation.
					if err := pool.QueryRow(ctx, queueFixture, org, project, d.ID, claimed.Claim, d.Installation, d.Repository, d.Number, a.Deployment, b.Deployment, a.Digest, b.Digest).Scan(&runID); err != nil {
						t.Fatal(err)
					}
					if abandoned {
						return Outcome{}, &Retry{After: 5 * time.Second}
					}
					f.details = "https://reports.example.invalid/?project=" + project + "&run=" + runID
					return Outcome{Verdict: complete(), Run: runID}, nil
				}
				if _, err := admin.Exec(ctx, `INSERT INTO runs(org_id,id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest)
 SELECT $1,$2,$3,user_id,$4,$5,42,90,repeat('1',64) FROM memberships WHERE org_id=$1 AND role='owner'`,
					org, runID, project, d.Base, d.Head); err != nil {
					t.Fatal(err)
				}
				stale := claimed
				stale.Claim = firstID
				if err := batch.BindRun(ctx, stale, runID, a, b); !errors.Is(err, ErrConflict) {
					t.Fatal("accepted stale lease", err)
				}
				if scenario == "different" {
					a.Digest = "sha256:" + strings.Repeat("c", 64)
				}
				if err := batch.BindRun(ctx, claimed, runID, a, b); err != nil {
					t.Fatal(err)
				}
				if err := batch.BindRun(ctx, claimed, runID, a, b); !errors.Is(err, ErrConflict) {
					t.Fatal("unexpected rebind", err)
				}
				if scenario == "waiting" {
					return Outcome{}, ErrProvider
				}
				verdict := complete()
				if scenario == "interrupted" {
					return Outcome{}, ErrProvider
				}
				if scenario == "expired" {
					if _, err := admin.Exec(ctx, "UPDATE reports SET expires_at=now() WHERE org_id=$1 AND run_id=$2", org, runID); err != nil {
						t.Fatal(err)
					}
				}
				if scenario == "forged" {
					verdict = "pass"
				}
				return Outcome{Verdict: verdict, Run: runID}, nil
			}
			closeExpired := abandoned
			route := func(w Work) (Route, error) {
				if w.ID != d.ID || w.Org != org || w.Project != project {
					t.Fatal("unexpected binding")
				}
				claimed = w
				return Route{Client: c, Previews: p, ReportOrigin: "https://reports.example.invalid", Compare: compare, CloseExpiredFixture: closeExpired}, nil
			}
			err = batch.DispatchOne(ctx, route)
			if abandoned {
				var retry *Retry
				if !errors.As(err, &retry) || f.posts != 1 || f.patches != 0 {
					t.Fatal("expected one active Check", err)
				}
				poll := func() error {
					requireSQL(t, admin, "UPDATE github_outbox SET available_at=now() WHERE org_id=$1 AND delivery_id=$2 AND state='pending'", org, d.ID)
					return batch.DispatchOne(ctx, route)
				}
				var wait *comparisonWait
				if err = poll(); !errors.As(err, &wait) || f.patches != 0 {
					t.Fatal("closed live job", err)
				}
				requireSQL(t, admin, "UPDATE jobs SET deadline=now()-interval '1 minute' WHERE org_id=$1 AND run_id=$2", org, runID)
				closeExpired = false
				if err = poll(); !errors.As(err, &wait) || f.patches != 0 {
					t.Fatal("closed without opt-in", err)
				}
				closeExpired = true
				f.losePatch = true
				if err = poll(); !errors.Is(err, ErrProvider) || f.patches != 1 {
					t.Fatal("ambiguous publication not detected", err)
				}
				err = poll()
				if err != nil || f.conclusion != "action_required" || f.posts != 1 || f.compares != 1 || f.patches != 1 {
					t.Fatal("abandoned Check did not close exactly once", err)
				}
				var settled bool
				if err = admin.QueryRow(ctx, `SELECT g.state='sent' AND g.claim_id IS NULL AND p.check_id=45
  AND p.conclusion='action_required' AND p.details_digest=sha256($3)
  FROM github_outbox g JOIN check_publications p USING(org_id,delivery_id)
  WHERE g.org_id=$1 AND g.delivery_id=$2`, org, d.ID, []byte(f.details)).Scan(&settled); err != nil || !settled {
					t.Fatal("missing immutable outcome", err)
				}
				if err = batch.CancelOrphan(ctx); err != nil {
					t.Fatal("abandoned job cancellation", err)
				}
				if err = batch.CancelOrphan(ctx); !errors.Is(err, pgx.ErrNoRows) {
					t.Fatal("second cancellation", err)
				}
				if err = admin.QueryRow(ctx, `SELECT r.status='cancelled' AND j.done AND u.settled_at IS NOT NULL
  FROM jobs j JOIN usage_reservations u USING(org_id,run_id) JOIN runs r ON r.org_id=j.org_id AND r.id=j.run_id
  WHERE j.org_id=$1 AND j.run_id=$2`, org, runID).Scan(&settled); err != nil || !settled {
					t.Fatal("job did not settle", err)
				}
				return
			}
			if f.losePatch {
				if !errors.Is(err, ErrProvider) || f.patches != 1 {
					t.Fatal("expected lost PATCH response", err)
				}
				retry := func() error {
					if _, err := admin.Exec(ctx, "UPDATE github_outbox SET available_at=now() WHERE org_id=$1 AND delivery_id=$2 AND state='pending'", org, d.ID); err != nil {
						t.Fatal(err)
					}
					return batch.DispatchOne(ctx, route)
				}
				details := f.details
				f.conclusion = "success"
				if !errors.Is(retry(), ErrProvider) {
					t.Fatal("settled a mismatched conclusion")
				}
				f.conclusion = "failure"
				f.details = "https://reports.example.invalid/"
				if !errors.Is(retry(), ErrProvider) {
					t.Fatal("settled mismatched details")
				}
				f.details = details
				f.listing = map[string]any{"total_count": 0, "check_runs": []any{}}
				if !errors.Is(retry(), ErrProvider) || f.posts != 1 {
					t.Fatal("recreated a Check on an inconclusive listing")
				}
				if recheck {
					if !errors.Is(retry(), ErrProvider) {
						t.Fatal("expected exhaustion after fifth failed attempt")
					}
					// Simulate the scheduling transition only. The API tests exercise
					// owner authorization and the service-owned run requirement.
					tag, err := admin.Exec(ctx, `UPDATE github_outbox SET state='pending', attempts=4,
  reconcile_requested_at=now(),available_at=now(),deadline=now()+interval '90 seconds'
  WHERE org_id=$1 AND delivery_id=$2 AND state='dead' AND attempts=5 AND claim_id IS NULL`, org, d.ID)
					if err != nil || tag.RowsAffected() != 1 {
						t.Fatal("expected a single dead, exhausted delivery", err)
					}
					f.readOnly = true
					if scenario == "actor removed" {
						requireSQL(t, admin, "UPDATE repository_bindings SET service_actor=NULL WHERE installation_id=18")
					}
					if scenario == "unresolved" {
						f.state = "in_progress"
					}
				}
				f.listing = nil
				err = retry()
				if recheck {
					if !claimed.ReconcileOnly || claimed.Attempt != 5 || f.posts != 1 || f.patches != 1 || f.compares != 1 {
						t.Fatal("unexpected recovery side effects or claim")
					}
					var state string
					if e := admin.QueryRow(ctx, "SELECT state FROM github_outbox WHERE org_id=$1 AND delivery_id=$2", org, d.ID).Scan(&state); e != nil {
						t.Fatal(e)
					}
					if scenario == "actor removed" {
						if state != "superseded" || !errors.Is(err, ErrDenied) || f.tokens != 1 {
							t.Fatal("provider accessed after service actor removal", state, err)
						}
						return
					}
					if f.tokens != 2 {
						t.Fatal("expected scoped reauthentication")
					}
					if scenario == "unresolved" {
						if state != "dead" || !errors.Is(err, ErrProvider) {
							t.Fatal("ambiguous result must remain dead", state, err)
						}
						return
					}
					if state != "sent" {
						t.Fatal("recovery did not settle the exact result", state)
					}
				}
			}
			if scenario == "interrupted" || scenario == "waiting" {
				retry := func() error {
					if _, err := admin.Exec(ctx, "UPDATE github_outbox SET available_at=now() WHERE org_id=$1 AND delivery_id=$2 AND state='pending'", org, d.ID); err != nil {
						t.Fatal(err)
					}
					return batch.DispatchOne(ctx, route)
				}
				if !errors.Is(err, ErrProvider) || f.patches != 0 {
					t.Fatal("unexpected first result", err)
				}
				if scenario == "waiting" {
					var after *Retry
					if err = retry(); !errors.As(err, &after) || after.After <= 0 || f.patches != 0 {
						t.Fatal("active run must defer publication", err)
					}
					if err := batch.Finish(ctx, claimed, err); !errors.Is(err, ErrLost) {
						t.Fatal("duplicate deferral changed the budget", err)
					}
					if _, err := batch.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
						t.Fatal("deferral was immediately claimable", err)
					}
					var deadline time.Time
					if err := admin.QueryRow(ctx, "SELECT deadline FROM github_outbox WHERE org_id=$1 AND delivery_id=$2", org, d.ID).Scan(&deadline); err != nil {
						t.Fatal(err)
					}
					// More than five healthy observations may fit within the
					// original ten-minute deadline. Never restart the comparison.
					for range 6 {
						if err = retry(); !errors.As(err, &after) || after.After < time.Minute || f.compares != 1 || f.patches != 0 {
							t.Fatal("polling exhausted delivery", err)
						}
					}
					var spent int
					if err := admin.QueryRow(ctx, "SELECT attempts FROM github_outbox WHERE org_id=$1 AND delivery_id=$2 AND state='pending' AND deadline=$3 AND available_at<=deadline AND claim_id IS NULL", org, d.ID, deadline).Scan(&spent); err != nil || spent != 1 {
						t.Fatal("only the initial provider failure should be charged", spent, err)
					}
					// An old manual binding never authorizes fixture termination.
					closeExpired = true
					requireSQL(t, admin, "INSERT INTO jobs(org_id,run_id,deadline) VALUES($1,$2,now()-interval '1 minute')", org, runID)
					var waiting *comparisonWait
					if err = retry(); !errors.As(err, &waiting) || f.patches != 0 {
						t.Fatal("closed manual comparison", err)
					}
					requireSQL(t, admin, "UPDATE jobs SET deadline=now()+interval '60 seconds' WHERE org_id=$1 AND run_id=$2", org, runID)
					complete()
				}
				err = retry()
			}
			if scenario == "revoked" {
				if err == nil || f.patches != 0 || c.write.token != "" || c.read.token != "" || !c.revoked {
					t.Fatal("published revoked work")
				}
				return
			}
			if err != nil || f.posts != 1 || f.patches != 1 {
				t.Fatal("unexpected publication", err)
			}
			if f.losePatch || scenario == "complete" || scenario == "interrupted" || scenario == "waiting" {
				if f.conclusion != "failure" || f.compares != 1 {
					t.Fatal("lost blocking verdict")
				}
			} else if scenario == "passed" {
				if f.conclusion != "success" || f.compares != 1 {
					t.Fatal("verified pass withheld")
				}
			} else if scenario == "unknown" || scenario == "expired" || scenario == "different" || scenario == "forged" {
				if f.conclusion != "action_required" || f.compares != 1 {
					t.Fatal("published unauthorized outcome")
				}
			} else if f.conclusion != "action_required" || f.compares != 0 {
				t.Fatal("ran without previews")
			}
			if _, err = batch.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatal("work not settled", err)
			}
		})
	}
}
