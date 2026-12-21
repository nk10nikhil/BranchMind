package github

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// revoke runs in one transaction, under an exclusive installation lock. The
// webhook's repositories list is optional and never controls what to revoke.
func (d Delivery) revoke(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1::bigint)", -d.Installation); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT org_id FROM repository_bindings
 WHERE installation_id=$1 ORDER BY org_id`, d.Installation)
	if err != nil {
		return err
	}
	orgs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if len(orgs) == 0 {
		return ErrDenied
	}
	for _, org := range orgs {
		if _, err = tx.Exec(ctx, "SELECT set_config('bm.org',$1,true)", org); err != nil {
			return err
		}
		fresh, err := d.receipt(ctx, tx, org, "")
		if err != nil {
			return err
		}
		if !fresh {
			continue
		}
		if _, err = tx.Exec(ctx, `UPDATE github_outbox g SET state='superseded',claim_id=NULL,lease_until=NULL
    FROM webhook_receipts w WHERE (g.org_id,g.delivery_id)=(w.org_id,w.delivery_id)
    AND g.org_id=$1 AND w.installation_id=$2 AND g.state='pending'`, org, d.Installation); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE repository_bindings SET enabled=false WHERE org_id=$1 AND installation_id=$2 AND enabled`, org, d.Installation); err != nil {
			return err
		}
	}
	return nil
}

// A closure is kept as a terminal event. Ties resolve to closed. A newer
// provider revision must still pass the current-PR check before publication.
func (d Delivery) enqueue(ctx context.Context, tx pgx.Tx, org string) error {
	if d.Action == "closed" {
		if _, err := tx.Exec(ctx, `UPDATE github_outbox g SET state='superseded',claim_id=NULL,lease_until=NULL
    FROM webhook_receipts w WHERE (g.org_id,g.delivery_id)=(w.org_id,w.delivery_id)
    AND g.org_id=$1 AND w.installation_id=$2 AND w.repository_id=$3
    AND g.pr_number=$4 AND g.state='pending' AND (g.pr_updated_at IS NULL OR g.pr_updated_at<=$5)`,
			org, d.Installation, d.Repository, d.Number, d.updatedAt); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO github_outbox(org_id,delivery_id,pr_number,event_action,base_sha,head_sha,pr_updated_at,state)
  SELECT $1::uuid,$2::uuid,$3::integer,$4::text,$5,$6,$7::timestamptz,
   CASE WHEN $4='closed' OR EXISTS(
    SELECT FROM github_outbox g JOIN webhook_receipts w USING(org_id,delivery_id)
    WHERE g.org_id=$1 AND g.pr_number=$3
      AND w.installation_id=$8 AND w.repository_id=$9
      AND ((g.event_action='closed' AND ($7 IS NULL OR g.pr_updated_at >= $7))
         OR (g.pr_updated_at>$7 AND (g.base_sha,g.head_sha)<>($5,$6)))
   ) THEN 'superseded' ELSE 'pending' END`,
		org, d.ID, d.Number, d.Action, d.Base, d.Head, d.updatedAt, d.Installation, d.Repository)
	if err != nil || d.updatedAt == nil || d.Action == "closed" {
		return err
	}
	// Intake already holds the per-repository PR lock. Only a strictly
	// newer timestamp determines order. Equal timestamps still require the
	// provider's current-PR check. Never fence work for a different repository.
	_, err = tx.Exec(ctx, `UPDATE github_outbox old SET state='superseded',claim_id=NULL,lease_until=NULL
 FROM webhook_receipts w, github_outbox fresh
 WHERE (old.org_id,old.delivery_id)=(w.org_id,w.delivery_id)
  AND (fresh.org_id,fresh.delivery_id)=($1,$2) AND fresh.state='pending'
  AND (w.org_id,w.installation_id,w.repository_id)=($1,$3,$4)
  AND old.pr_number=fresh.pr_number AND old.state='pending'
  AND old.pr_updated_at<fresh.pr_updated_at
  AND (old.base_sha,old.head_sha)<>(fresh.base_sha,fresh.head_sha)`,
		org, d.ID, d.Installation, d.Repository)
	return err
}
