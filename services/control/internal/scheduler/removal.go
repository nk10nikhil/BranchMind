package scheduler

import (
	"context"
	"time"
)

// ProcessRemoval claims and settles at most one local request in a single
// database statement. No external effects can outlive a rollback.
func (q Queue) ProcessRemoval(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var state *string
	err := q.Pool.QueryRow(ctx, "SELECT process_project_removal()").Scan(&state)
	if err != nil || state == nil {
		return "", err
	}
	return *state, nil
}
