package scheduler

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// These fields are the complete public projection. Raw browser state, names,
// values, and request identifiers must never appear in a progress snapshot.
type Node struct {
	From       int    `json:"from"`
	Action     string `json:"action"`
	Difference bool   `json:"difference"`
}

type Progress struct {
	Transitions int    `json:"transitions"`
	Pruned      int    `json:"pruned"`
	Nodes       []Node `json:"nodes"`
}

func (p Progress) Valid() bool {
	if p.Nodes == nil || len(p.Nodes) > 250 || p.Transitions < 0 || p.Transitions > 1500 ||
		p.Pruned < 0 || p.Pruned > p.Transitions || (len(p.Nodes) == 0 && p.Pruned != 0) || p.Pruned+len(p.Nodes) > p.Transitions+1 {
		return false
	}
	for i, n := range p.Nodes {
		if i == 0 {
			if n.From != -1 || n.Action != "start" {
				return false
			}
			continue
		}
		if n.From < 0 || n.From >= i {
			return false
		}
		switch n.Action {
		case "fill", "focus", "clear", "click", "key", "release", "tick":
		default:
			return false
		}
	}
	return true
}

// Call only while holding the same job row lock as heartbeat or settlement.
func saveProgress(ctx context.Context, tx pgx.Tx, l Lease, p *Progress) error {
	if p == nil {
		return nil
	}
	if !p.Valid() {
		return errors.New("invalid progress snapshot")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO exploration_progress(org_id,run_id,attempt,snapshot)
  VALUES($1,$2,$3,$4)
  ON CONFLICT(org_id,run_id) DO UPDATE SET attempt=excluded.attempt,
  snapshot=excluded.snapshot, recorded_at=statement_timestamp()
  WHERE exploration_progress.attempt<>excluded.attempt OR
   (exploration_progress.snapshot->>'transitions')::integer<=(excluded.snapshot->>'transitions')::integer`,
		l.OrgID, l.RunID, l.Attempt, p)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrStale
	}
	return nil
}

// ExpireProgress deletes only redacted projections, independent of report
// files. RLS enforces the same age floor even when called with a stale clock.
func (q Queue) ExpireProgress(ctx context.Context) (int64, error) {
	tag, err := q.Pool.Exec(ctx, `WITH due AS (
 SELECT org_id,run_id FROM exploration_progress
 WHERE recorded_at<=statement_timestamp()-interval '7 days'
 ORDER BY recorded_at LIMIT 32 FOR UPDATE SKIP LOCKED
 ) DELETE FROM exploration_progress p USING due d
 WHERE (p.org_id,p.run_id)=(d.org_id,d.run_id)`)
	return tag.RowsAffected(), err
}
