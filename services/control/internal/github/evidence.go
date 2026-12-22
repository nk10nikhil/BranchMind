package github

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// BindRun records the provider identity before the trusted comparison starts.
// Repeat claims may reuse the same run, never redirect an existing delivery.
func (b Batch) BindRun(ctx context.Context, w Work, run string, a, h Preview) error {
	if !deliveryID.MatchString(run) || !a.matches(w.Delivery, w.Base) || !h.matches(w.Delivery, w.Head) ||
		!deliveryID.MatchString(a.Deployment) || !deliveryID.MatchString(h.Deployment) || a.Deployment == h.Deployment ||
		!imageDigest.MatchString(a.Digest) || !imageDigest.MatchString(h.Digest) {
		return ErrDenied
	}
	return pgx.BeginFunc(ctx, b.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('bm.claim',$1,true)", w.Claim); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO github_comparisons(org_id,project_id,delivery_id,run_id,base_deployment,head_deployment,base_digest,head_digest)
  SELECT g.org_id,w.project_id,g.delivery_id,r.id,$5,$6,$7,$8 FROM github_outbox g JOIN webhook_receipts w USING(org_id,delivery_id)
  JOIN runs r ON (r.org_id,r.project_id,r.base_sha,r.head_sha)=(g.org_id,w.project_id,g.base_sha,g.head_sha)
  WHERE g.org_id=$1 AND g.delivery_id=$2 AND g.claim_id=$3 AND r.id=$4 AND g.state='pending' AND r.status='queued'
    AND g.lease_until>clock_timestamp() AND w.project_id=$9 AND w.installation_id=$10 AND w.repository_id=$11
    AND g.base_sha=$12 AND g.head_sha=$13 AND g.pr_number=$14
    FOR UPDATE OF g,r ON CONFLICT DO NOTHING`, w.Org, w.ID, w.Claim, run, a.Deployment, h.Deployment, a.Digest, h.Digest, w.Project, w.Installation, w.Repository, w.Base, w.Head, w.Number)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		return nil
	})
}

// Only the evidence read can identify a healthy bound comparison. An
// ordinary provider Retry, even with the same delay, still spends an attempt.
type comparisonWait struct{ run string }

func (w *comparisonWait) Error() string { return "waiting for bound comparison" }
func (w *comparisonWait) Unwrap() error { return &Retry{After: time.Minute} }

// evidence distinguishes an unbound delivery from a lost lease and from a
// bound run that is still running. Only an unbound delivery can start work.
func (b Batch) evidence(ctx context.Context, w Work, a, h Preview) (Outcome, error) {
	var out Outcome
	var status string
	var match, fresh bool
	err := b.Pool.QueryRow(ctx, `SELECT coalesce(c.run_id::text,''), coalesce(r.status,''), coalesce(r.verdict,''),
      coalesce((c.base_deployment,c.head_deployment,c.base_digest,c.head_digest,r.base_sha,r.head_sha)
        =($4,$5,$6,$7,$8,$9) AND c.project_id=$10,false), coalesce(p.expires_at>clock_timestamp(),false)
      FROM github_outbox g LEFT JOIN github_comparisons c USING(org_id,delivery_id)
      LEFT JOIN runs r ON (r.org_id,r.project_id,r.id)=(c.org_id,c.project_id,c.run_id)
      LEFT JOIN reports p ON (p.org_id,p.run_id)=(r.org_id,r.id)
      WHERE g.org_id=$1 AND g.delivery_id=$2 AND g.claim_id=$3 AND g.state='pending'
      AND g.lease_until>clock_timestamp() AND g.deadline>clock_timestamp()`,
		w.Org, w.ID, w.Claim, a.Deployment, h.Deployment, a.Digest, h.Digest, w.Base, w.Head, w.Project).Scan(&out.Run, &status, &out.Verdict, &match, &fresh)
	if errors.Is(err, pgx.ErrNoRows) {
		return Outcome{}, ErrLost
	}
	if err != nil || out.Run == "" {
		return Outcome{}, err
	}
	if !match {
		return Outcome{}, ErrDenied
	}
	switch status {
	case "queued", "preparing", "exploring", "confirming", "finalizing":
		return Outcome{}, &comparisonWait{run: out.Run}
	case "completed":
		if fresh {
			return out, nil
		}
	}
	return Outcome{}, ErrDenied
}

// Use database time and the fixture's original actor, never an observation
// count or a worker timeout. An unrelated manual run must remain untouched.
func (b Batch) expiredFixture(ctx context.Context, w Work, run string) (bool, error) {
	var expired bool
	err := b.Pool.QueryRow(ctx, `SELECT EXISTS (
   SELECT FROM github_outbox g JOIN github_comparisons c USING(org_id,delivery_id)
   JOIN webhook_receipts w USING(org_id,project_id,delivery_id)
   JOIN repository_bindings b USING(org_id,project_id,installation_id,repository_id)
   JOIN runs r ON (r.org_id,r.project_id,r.id)=(c.org_id,c.project_id,c.run_id)
   JOIN jobs j ON (j.org_id,j.run_id)=(r.org_id,r.id)
   WHERE (g.org_id,g.delivery_id,g.claim_id,c.run_id)=($1,$2,$3,$4)
     AND g.state='pending' AND g.reconcile_requested_at IS NULL
     AND g.lease_until>statement_timestamp() AND g.deadline>statement_timestamp()
     AND c.service_owned AND b.enabled AND b.service_actor=r.actor_id
     AND NOT j.done AND j.deadline<=statement_timestamp()
 )`, w.Org, w.ID, w.Claim, run).Scan(&expired)
	return expired, err
}
