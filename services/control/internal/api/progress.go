package api

import (
	"context"
	"net/http"

	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

type progressView struct {
	Status    string              `json:"status"`
	Elapsed   int64               `json:"elapsedMs"`
	Remaining int64               `json:"remainingMs"`
	Workers   int                 `json:"activeWorkers"`
	Attempt   int                 `json:"attempt"`
	Snapshot  *scheduler.Progress `json:"snapshot,omitempty"`
}

// Keep timing on the database clock. A queued retry never inherits progress
// from an expired attempt, and the final event freezes elapsed time.
func progress(ctx context.Context, s scope, r *http.Request) (any, error) {
	var result progressView
	err := s.tx.QueryRow(ctx, progressQuery, s.org, r.PathValue("id")).Scan(&result.Status, &result.Elapsed, &result.Remaining, &result.Workers, &result.Attempt, &result.Snapshot)
	return result, err
}

const progressQuery = `SELECT r.status,
   least(2147483647,greatest(0,extract(epoch FROM
    ((CASE WHEN j.done THEN e.created_at ELSE statement_timestamp() END)-r.created_at))*1000))::bigint,
   CASE WHEN j.done THEN 0 ELSE least(600000,greatest(0,extract(epoch FROM
    (j.deadline-statement_timestamp()))*1000))::bigint END,
   CASE WHEN NOT j.done AND j.lease_until>statement_timestamp() THEN 1 ELSE 0 END,
   j.fence,p.snapshot
 FROM runs r JOIN jobs j ON (j.org_id,j.run_id)=(r.org_id,r.id)
 JOIN run_events e ON (e.org_id,e.run_id,e.seq)=(r.org_id,r.id,r.seq)
 LEFT JOIN job_attempts a ON (a.org_id,a.run_id,a.fence)=(j.org_id,j.run_id,j.fence)
   AND (j.done OR a.attempt=j.attempt)
 LEFT JOIN exploration_progress p ON (p.org_id,p.run_id,p.attempt)=(a.org_id,a.run_id,a.attempt)
 WHERE r.org_id=$1 AND r.id=$2`
