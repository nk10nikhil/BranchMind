package github

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"math/rand/v2"
	"time"
)

type Batch struct{ Pool *pgxpool.Pool }
type Work struct {
	Delivery
	Org, Project, Claim string
	Attempt             int
	Until               time.Time
	ReconcileOnly       bool
}

var ErrLost = errors.New("delivery lease lost")

// The opt-in is local to one transaction. Older dispatchers sharing a
// role or pooled connection must never see recovery work as writable.
func (b Batch) withDeliveryWrite(ctx context.Context, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, b.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL bm.github_dispatch_version = '2'"); err != nil {
			return err
		}
		return fn(tx)
	})
}

// One bounded claim. The provider call must run outside this transaction.
func (b Batch) Claim(ctx context.Context) (Work, error) {
	var w Work
	err := b.withDeliveryWrite(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `WITH expired AS (
    SELECT org_id,delivery_id FROM github_outbox
    WHERE state='pending' AND (deadline<=clock_timestamp() OR attempts>=5)
      AND (lease_until IS NULL OR lease_until<=clock_timestamp())
    ORDER BY available_at LIMIT 32 FOR UPDATE SKIP LOCKED
  ) UPDATE github_outbox g SET state='dead',lease_until=NULL,claim_id=NULL
    FROM expired e WHERE (g.org_id,g.delivery_id)=(e.org_id,e.delivery_id)`)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `WITH next AS (
     SELECT g.org_id,g.delivery_id,w.project_id,w.repository_id,w.installation_id
     FROM github_outbox g JOIN webhook_receipts w USING(org_id,delivery_id)
     JOIN repository_bindings b USING(org_id,project_id,repository_id,installation_id)
     WHERE g.state='pending' AND g.attempts<5 AND g.deadline>clock_timestamp() AND b.enabled
       AND g.available_at<=clock_timestamp() AND (g.lease_until IS NULL OR g.lease_until<=clock_timestamp())
     ORDER BY g.available_at,g.delivery_id LIMIT 1 FOR UPDATE OF g SKIP LOCKED
    ) UPDATE github_outbox g SET attempts=attempts+1,claim_id=gen_random_uuid(),
       lease_until=least(deadline,clock_timestamp()+interval '90 seconds')
       FROM next n WHERE (n.org_id,n.delivery_id)=(g.org_id,g.delivery_id)
    RETURNING g.org_id,n.project_id,g.delivery_id,g.claim_id,g.attempts,g.lease_until,
      n.installation_id,n.repository_id,g.pr_number,g.event_action,g.base_sha,g.head_sha,g.reconcile_requested_at IS NOT NULL`).
			Scan(&w.Org, &w.Project, &w.ID, &w.Claim, &w.Attempt, &w.Until, &w.Installation, &w.Repository, &w.Number, &w.Action, &w.Base, &w.Head, &w.ReconcileOnly)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err == nil && w.Claim == "" {
		err = pgx.ErrNoRows
	}
	return w, err
}
func (b Batch) Finish(ctx context.Context, w Work, outcome error) error {
	state := "sent"
	var retry *Retry
	delay := time.Duration(0)
	switch {
	case errors.Is(outcome, ErrDenied):
		state = "superseded"
	case outcome != nil:
		state = "pending"
		delay = time.Second << min(max(w.Attempt, 1), 5)
		delay += time.Duration(rand.IntN(1000)) * time.Millisecond
		if errors.As(outcome, &retry) {
			delay = max(delay, retry.After)
		}
	}
	return b.withDeliveryWrite(ctx, func(tx pgx.Tx) error {
		// Polling existing work is not a provider failure. Return this claim's
		// attempt only for its exact binding. Keep the original hard deadline.
		if wait, ok := outcome.(*comparisonWait); ok && !w.ReconcileOnly {
			tag, err := tx.Exec(ctx, `UPDATE github_outbox g
        SET attempts=attempts-1,claim_id=NULL,lease_until=NULL,
            available_at=least(deadline,clock_timestamp()+interval '1 minute')
        WHERE org_id=$1 AND delivery_id=$2 AND claim_id=$3 AND attempts>0
          AND state='pending' AND reconcile_requested_at IS NULL
          AND lease_until>clock_timestamp() AND deadline>clock_timestamp()
          AND EXISTS(SELECT FROM github_comparisons c
            WHERE (c.org_id,c.delivery_id,c.run_id)=(g.org_id,g.delivery_id,$4))`,
				w.Org, w.ID, w.Claim, wait.run)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrLost
			}
			return nil
		}
		tag, err := tx.Exec(ctx, `UPDATE github_outbox SET claim_id=NULL,lease_until=NULL,
  state=CASE WHEN $4='pending' AND (attempts>=5 OR clock_timestamp()+$5*interval '1 second'>=deadline) THEN 'dead' ELSE $4 END,
  available_at=clock_timestamp()+$5*interval '1 second'
  WHERE org_id=$1 AND delivery_id=$2 AND claim_id=$3 AND lease_until>clock_timestamp() AND state='pending'`,
			w.Org, w.ID, w.Claim, state, delay.Seconds())
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrLost
		}
		return nil
	})
}

// The injected dispatcher owns provider authentication and revision resolution.
// Only a test double is supplied in local mode.
func (b Batch) RunOne(ctx context.Context, send func(context.Context, Work) error) error {
	w, err := b.Claim(ctx)
	if err != nil {
		return err
	}
	attempt, stop := context.WithDeadline(ctx, w.Until)
	defer stop()
	outcome := send(attempt, w)
	if err = b.Finish(ctx, w, outcome); err != nil {
		return err
	}
	return outcome
}
