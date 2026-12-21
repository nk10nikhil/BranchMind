package github

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

// FixtureComparison connects the local dispatcher to the durable job queue.
// Checksums must come from the operator's bundled fixture, independent of the
// signed deployment records. No provider-supplied URL or script is executed.
// A later dispatch reads the committed verdict via evidence.
func (b Batch) FixtureComparison(w Work, baseSum, headSum string) Compare {
	return func(ctx context.Context, d Delivery, a, h Preview) (Outcome, error) {
		if os.Getenv("BM_ENV") != "local" || d.ID != w.ID || d.Installation != w.Installation ||
			d.Repository != w.Repository || d.Number != w.Number || d.Action != w.Action ||
			d.Base != w.Base || d.Head != w.Head || d.Action == "closed" || !sha.MatchString(d.Base) ||
			!sha.MatchString(d.Head) || !imageDigest.MatchString(baseSum) || !imageDigest.MatchString(headSum) ||
			!strings.HasPrefix(baseSum, "sha256:"+d.Base) || !strings.HasPrefix(headSum, "sha256:"+d.Head) ||
			!a.matches(d, d.Base) || !h.matches(d, d.Head) || a.Digest != baseSum || h.Digest != headSum ||
			!deliveryID.MatchString(a.Deployment) || !deliveryID.MatchString(h.Deployment) || a.Deployment == h.Deployment {
			return Outcome{}, ErrDenied
		}
		var run *string
		err := b.Pool.QueryRow(ctx, queueFixture, w.Org, w.Project, d.ID, w.Claim, d.Installation, d.Repository, d.Number, a.Deployment, h.Deployment, a.Digest, h.Digest).Scan(&run)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "BM001" {
			return Outcome{}, ErrLost
		}
		if err != nil {
			return Outcome{}, err
		}
		if run == nil {
			return Outcome{}, ErrDenied
		}
		return Outcome{}, &Retry{After: 5 * time.Second}
	}
}

const queueFixture = "SELECT queue_github_fixture($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)"

// CancelOrphan releases one service-owned job after revocation, closure,
// supersession or exhausted retries. A lost claim alone is not cancellation.
// The jobs lock serializes against publication and stale worker heartbeats.
func (b Batch) CancelOrphan(ctx context.Context) error {
	return pgx.BeginFunc(ctx, b.Pool, func(tx pgx.Tx) error {
		var org, id string
		err := tx.QueryRow(ctx, `SELECT j.org_id,j.run_id
  FROM github_comparisons c JOIN github_outbox g USING(org_id,delivery_id)
  JOIN webhook_receipts w USING(org_id,project_id,delivery_id)
  JOIN repository_bindings b USING(org_id,project_id,installation_id,repository_id)
  JOIN jobs j USING(org_id,run_id)
  JOIN runs r ON (r.org_id,r.project_id,r.id,r.actor_id)=(c.org_id,c.project_id,c.run_id,b.service_actor)
  WHERE NOT j.done AND (NOT b.enabled OR g.state IN ('superseded','dead'))
  ORDER BY j.deadline,j.run_id LIMIT 1 FOR UPDATE OF j SKIP LOCKED`).Scan(&org, &id)
		if err != nil {
			return err
		}
		return scheduler.Cancel(ctx, tx, org, id)
	})
}
