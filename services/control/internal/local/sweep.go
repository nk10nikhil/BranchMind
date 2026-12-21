package local

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SweepOne uses a per-task row lock only for a small local filesystem operation.
// An interrupted commit is recoverable because absent entries are idempotent.
// Do not reuse this transaction model with network filesystems or object stores.
func SweepOne(ctx context.Context, pool *pgxpool.Pool) error {
	if os.Getenv("BM_ENV") != "local" || pool == nil || pool.Config().ConnConfig.User != "bm_scheduler" {
		return ErrRetentionPolicy
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var failure error
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var item RetentionRecord
		var org, run string
		var digest []byte
		var now time.Time
		var attempts int
		err := tx.QueryRow(ctx, `SELECT t.org_id,t.run_id,t.attempts,p.report_id,p.expires_at,p.bytes,p.sha256,statement_timestamp()
   FROM deletion_tasks t JOIN reports p USING(org_id,run_id)
   WHERE t.state='pending' AND t.available_at<=statement_timestamp()
   AND p.expires_at<=statement_timestamp()
   AND NOT EXISTS(SELECT FROM run_links l JOIN jobs j USING(org_id,run_id)
       WHERE l.org_id=t.org_id AND l.source_run_id=t.run_id AND l.source_finding_id IS NOT NULL AND NOT j.done)
   ORDER BY t.available_at,t.run_id LIMIT 1 FOR UPDATE OF t SKIP LOCKED`).Scan(
			&org, &run, &attempts, &item.ID, &item.ExpiresAt, &item.JSON.Size, &digest, &now)
		if err != nil {
			return err
		}
		copy(item.JSON.Sum[:], digest)
		root, err := os.OpenRoot(".branchmind")
		if err != nil {
			failure = ErrRetentionIO
		} else {
			defer root.Close()
			_, failure = ExpireReport(ctx, root, now, item)
		}
		state := "deleted"
		if failure != nil {
			state = "quarantined"
			if errors.Is(failure, ErrRetentionIO) && attempts < 2 {
				state = "pending"
			}
		}
		_, err = tx.Exec(ctx, `UPDATE deletion_tasks SET state=$3,attempts=attempts+1,
    available_at=statement_timestamp()+$4*interval '1 second',
    finished_at=CASE WHEN $3='pending' THEN NULL ELSE statement_timestamp() END
    WHERE org_id=$1 AND run_id=$2`, org, run, state, 60*(1<<attempts)+rand.IntN(30))
		return err
	})
	if err != nil {
		return err
	}
	return failure
}
