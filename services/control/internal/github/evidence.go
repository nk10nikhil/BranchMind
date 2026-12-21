package github

import (
	"context"
	"errors"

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

// Only a completed run with unexpired evidence and an immutable match to this
// leased delivery may supply a verdict or an authorized dashboard link.
func (b Batch) persisted(ctx context.Context, w Work, a, h Preview, out Outcome) (Outcome, error) {
	if !deliveryID.MatchString(out.Run) {
		return Outcome{}, ErrDenied
	}
	var verdict string
	err := b.Pool.QueryRow(ctx, `SELECT r.verdict
 FROM github_comparisons c JOIN github_outbox g USING(org_id,delivery_id)
 JOIN runs r ON (r.org_id,r.project_id,r.id)=(c.org_id,c.project_id,c.run_id)
 JOIN reports p ON (p.org_id,p.run_id)=(r.org_id,r.id)
 WHERE c.org_id=$1 AND c.project_id=$2 AND c.delivery_id=$3 AND c.run_id=$4
 AND (c.base_deployment,c.head_deployment,c.base_digest,c.head_digest)=($5,$6,$7,$8)
 AND (r.base_sha,r.head_sha)=($9,$10) AND r.status='completed' AND p.expires_at>clock_timestamp()
 AND g.state='pending' AND g.claim_id=$11 AND g.lease_until>clock_timestamp()`,
		w.Org, w.Project, w.ID, out.Run, a.Deployment, h.Deployment, a.Digest, h.Digest, w.Base, w.Head, w.Claim).Scan(&verdict)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && verdict != out.Verdict {
		return Outcome{}, ErrDenied
	}
	if err != nil {
		return Outcome{}, err
	}
	return Outcome{Run: out.Run, Verdict: verdict}, nil
}
