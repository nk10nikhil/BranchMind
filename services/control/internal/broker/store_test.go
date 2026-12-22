package broker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

type harness struct {
	admin        *pgxpool.Pool
	store        Store
	queue        scheduler.Queue
	org, project string
}

func setup(t *testing.T) harness {
	t.Helper()
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable cluster")
	}
	pool := func(role string) *pgxpool.Pool {
		p, err := database.Pool(t.Context(), role)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	sched := pool("bm_scheduler")
	h := harness{admin: pool("bm_migrate"), store: Store{Pool: sched}, queue: scheduler.Queue{Pool: sched}}
	err := h.admin.QueryRow(t.Context(), `WITH tenant AS (
 INSERT INTO organizations(name) VALUES(gen_random_uuid()::text) RETURNING id
 ), project AS (
 INSERT INTO projects(org_id,name,slug) SELECT id,'Broker fixture','broker' FROM tenant RETURNING org_id,id
 ), quota AS (
 INSERT INTO quotas(org_id,max_units) SELECT id,5000 FROM tenant
 )
 INSERT INTO policy_versions(org_id,project_id,version) SELECT org_id,id,1 FROM project RETURNING org_id,project_id`).Scan(&h.org, &h.project)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (h harness) claim(t *testing.T) (scheduler.Lease, Scope) {
	t.Helper()
	return h.claimScope(t, "general")
}

func (h harness) claimScope(t *testing.T, mode string) (scheduler.Lease, Scope) {
	t.Helper()
	ctx := t.Context()
	var id string
	err := h.admin.QueryRow(ctx, `WITH r AS (
 INSERT INTO runs(org_id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest,exploration_scope)
 SELECT $1,$2,id,repeat('a',40),repeat('b',40),42,90,repeat('1',64),$3 FROM users WHERE name='alice'
 RETURNING org_id,id
 ), reserve AS (
 UPDATE quotas SET reserved=reserved+90 WHERE org_id=$1
 ), usage AS (
 INSERT INTO usage_reservations(org_id,run_id,units) SELECT org_id,id,90 FROM r
 )
 INSERT INTO jobs(org_id,run_id,deadline) SELECT org_id,id,now()+interval '90 seconds' FROM r RETURNING run_id`, h.org, h.project, mode).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	l, err := h.queue.Claim(ctx)
	if err != nil || l.RunID != id {
		t.Fatal("claim", err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		if err := pgx.BeginFunc(ctx, h.admin, func(tx pgx.Tx) error { return scheduler.Cancel(ctx, tx, l.OrgID, l.RunID) }); err != nil && !errors.Is(err, scheduler.ErrStale) {
			t.Error(err)
		}
	})
	return l, Scope{Version: 1, Org: l.OrgID, Job: id, Attempt: l.Attempt, Fence: l.Fence, Side: "base"}
}

func TestDurableBroker(t *testing.T) {
	h := setup(t)
	ctx := t.Context()
	base, candidate := sha256.Sum256([]byte("base certificate")), sha256.Sum256([]byte("candidate certificate"))
	t.Run("one winner across restarts", func(t *testing.T) {
		l, s := h.claim(t)
		if _, err := h.store.Issue(ctx, l, base, base, 256); !errors.Is(err, ErrDenied) {
			t.Fatal("shared identity accepted")
		}
		p, err := h.store.Issue(ctx, l, base, candidate, 256)
		if err != nil {
			t.Fatal(err)
		}
		other, err := database.Pool(ctx, "bm_scheduler")
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		restarted := Store{Pool: other}
		if _, err = restarted.Issue(ctx, l, base, candidate, 256); !errors.Is(err, ErrDenied) {
			t.Fatal("duplicate issue accepted", err)
		}
		type outcome struct {
			g   Grant
			err error
		}
		results := make(chan outcome, 12)
		for i := range cap(results) {
			b := []Store{h.store, restarted}[i%2]
			go func() { g, err := b.Exchange(ctx, s, base, p.Base); results <- outcome{g, err} }()
		}
		var won Grant
		n := 0
		for range cap(results) {
			r := <-results
			if r.err == nil {
				n++
				won = r.g
			} else if !errors.Is(r.err, ErrDenied) {
				t.Error(r.err)
			}
		}
		if n != 1 || won.Scope != s || !won.Deadline.Equal(l.Deadline) || won.Revision != l.Base || won.Seed != l.Seed || won.MaxBytes != 256 || won.Upload == p.Base || len(won.Upload) != 43 {
			t.Fatal("unexpected manifest or winners", n)
		}
		data := []byte("synthetic")
		sum := sha256.Sum256(data)
		receipt, err := restarted.Acknowledge(ctx, s, base, won.Upload, data)
		if err != nil || receipt.Size != len(data) || receipt.SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatal("bad receipt", err)
		}
		if _, err = h.store.Acknowledge(ctx, s, base, won.Upload, data); !errors.Is(err, ErrDenied) {
			t.Fatal("upload replay")
		}
		s.Side = "candidate"
		g, err := h.store.Exchange(ctx, s, candidate, p.Candidate)
		if err != nil || g.Revision != l.Head {
			t.Fatal("wrong candidate", err)
		}
		if err = restarted.Revoke(ctx, l); err != nil {
			t.Fatal(err)
		}
		if _, err = h.store.Acknowledge(ctx, s, candidate, g.Upload, data); !errors.Is(err, ErrDenied) {
			t.Fatal("revoked upload")
		}
		var ok bool
		if err = h.admin.QueryRow(ctx, `SELECT count(*)=2 AND count(*) FILTER(WHERE phase='closed' AND checksum=$2)=1 AND count(token_digest)=0 FROM attempt_capabilities WHERE attempt=$1`, l.Attempt, sum[:]).Scan(&ok); err != nil || !ok {
			t.Fatal("lost immutable receipt or retained credentials", err)
		}
	})
	for _, reason := range []string{"peer", "tenant", "fence", "expired", "lease", "cancel", "operation", "oversize"} {
		t.Run(reason, func(t *testing.T) {
			l, s := h.claim(t)
			p, err := h.store.Issue(ctx, l, base, candidate, 4)
			if err != nil {
				t.Fatal(err)
			}
			wrong, who := s, base
			switch reason {
			case "peer":
				who = candidate
			case "tenant":
				wrong.Org = s.Job
			case "fence":
				wrong.Fence++
			case "expired":
				_, err = h.admin.Exec(ctx, "UPDATE attempt_capabilities SET expires_at=now() WHERE attempt=$1", l.Attempt)
			case "lease":
				_, err = h.admin.Exec(ctx, "UPDATE jobs SET lease_until=now() WHERE attempt=$1", l.Attempt)
			case "cancel":
				err = pgx.BeginFunc(ctx, h.admin, func(tx pgx.Tx) error { return scheduler.Cancel(ctx, tx, l.OrgID, l.RunID) })
			case "operation":
				if _, err = h.store.Acknowledge(ctx, s, base, p.Base, []byte{1}); !errors.Is(err, ErrDenied) {
					t.Fatal("wrong operation")
				}
				err = nil
			case "oversize":
				g, err := h.store.Exchange(ctx, s, base, p.Base)
				if err != nil {
					t.Fatal(err)
				}
				for _, size := range []int{5, 4} {
					if _, err := h.store.Acknowledge(ctx, s, base, g.Upload, make([]byte, size)); !errors.Is(err, ErrDenied) {
						t.Fatal("oversize grant reusable", err)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = h.store.Exchange(ctx, wrong, who, p.Base); !errors.Is(err, ErrDenied) {
				t.Fatal("accepted invalid use", err)
			}
			if _, err = h.store.Exchange(ctx, s, base, p.Base); !errors.Is(err, ErrDenied) {
				t.Fatal("grant reusable after denial", err)
			}
		})
	}
}

func TestPermanentRevocation(t *testing.T) {
	h := setup(t)
	l, _ := h.claim(t)
	ctx := t.Context()
	if err := h.store.Revoke(ctx, l); err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.Issue(ctx, l, [32]byte{1}, [32]byte{2}, 64); err == nil {
		t.Fatal("revoked attempt issued a new bootstrap")
	}
}

func TestReceiptImmutable(t *testing.T) {
	h := setup(t)
	l, s := h.claimScope(t, "selection-v1")
	ctx := t.Context()
	replay := l
	replay.Source = &scheduler.Source{}
	if _, err := h.store.Issue(ctx, replay, [32]byte{1}, [32]byte{2}, 64); !errors.Is(err, ErrDenied) {
		t.Fatal("unsupported replay issued capabilities", err)
	}
	altered := l
	altered.Scope = ""
	altered.Seed++
	altered.Base = l.Head
	p, err := h.store.Issue(ctx, altered, [32]byte{1}, [32]byte{2}, 64)
	if err != nil {
		t.Fatal(err)
	}
	g, err := h.store.Exchange(ctx, s, [32]byte{1}, p.Base)
	if err != nil || g.Revision != l.Base || g.Seed != l.Seed || g.Exploration != "selection-v1" {
		t.Fatal("manifest not derived from lease", err)
	}
	if _, err = h.store.Acknowledge(ctx, s, [32]byte{1}, g.Upload, []byte("example")); err != nil {
		t.Fatal(err)
	}
	tag, err := h.store.Pool.Exec(ctx, "UPDATE attempt_capabilities SET size=1 WHERE attempt=$1 AND phase='closed'", l.Attempt)
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatal("scheduler can rewrite receipt", err)
	}
}

func TestConcurrentRevocation(t *testing.T) {
	h := setup(t)
	for range 8 {
		t.Run("issue-and-revoke", func(t *testing.T) {
			ctx := t.Context()
			l, s := h.claim(t)
			done := make(chan error, 1)
			go func() { done <- h.store.Revoke(ctx, l) }()
			p, err := h.store.Issue(ctx, l, [32]byte{1}, [32]byte{2}, 64)
			if revokeErr := <-done; revokeErr != nil {
				t.Fatal(revokeErr)
			}
			if err != nil && !errors.Is(err, ErrDenied) {
				t.Fatal(err)
			}
			if err == nil {
				if _, err = h.store.Exchange(ctx, s, [32]byte{1}, p.Base); !errors.Is(err, ErrDenied) {
					t.Fatal("revocation lost", err)
				}
			}
			var count int
			if err = h.admin.QueryRow(ctx, "SELECT count(token_digest) FROM attempt_capabilities WHERE attempt=$1", l.Attempt).Scan(&count); err != nil || count != 0 {
				t.Fatal("live grants after revocation", err)
			}
		})
	}
}

func TestExpireOnlyDueGrants(t *testing.T) {
	h := setup(t)
	l, s := h.claim(t)
	ctx := t.Context()
	p, err := h.store.Issue(ctx, l, [32]byte{1}, [32]byte{2}, 64)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.store.Pool.Exec(ctx, "UPDATE attempt_capabilities SET expires_at=expires_at+interval '1 hour' WHERE attempt=$1", l.Attempt); err == nil {
		t.Fatal("grant extended outside exchange")
	}
	if _, err = h.admin.Exec(ctx, "UPDATE attempt_capabilities SET expires_at=now() WHERE attempt=$1 AND side='candidate'", l.Attempt); err != nil {
		t.Fatal(err)
	}
	if n, err := h.store.Expire(ctx); err != nil || n < 1 || n > 64 {
		t.Fatal("expiry sweep", n, err)
	}
	var cleared bool
	if err = h.admin.QueryRow(ctx, "SELECT phase='revoked' AND token_digest IS NULL FROM attempt_capabilities WHERE attempt=$1 AND side='candidate'", l.Attempt).Scan(&cleared); err != nil || !cleared {
		t.Fatal("did not erase expired grant", err)
	}
	if _, err = h.store.Exchange(ctx, s, [32]byte{1}, p.Base); err != nil {
		t.Fatal("erased active grant", err)
	}
}
