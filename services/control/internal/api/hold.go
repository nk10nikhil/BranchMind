package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

type reportHold struct {
	RunID   string `json:"runId"`
	Held    bool   `json:"held"`
	Version int32  `json:"version"`
}

func getHold(ctx context.Context, s scope, r *http.Request) (any, error) {
	if s.role != "owner" {
		return nil, denied
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.URL.RawQuery != "" || r.URL.ForceQuery {
		return nil, invalid
	}
	var result reportHold
	err := s.tx.QueryRow(ctx, `SELECT run_id,held,hold_version FROM deletion_tasks
 WHERE org_id=$1 AND run_id=$2 AND state='pending' AND attempts=0
 AND (held OR available_at>statement_timestamp())`, s.org, r.PathValue("id")).Scan(&result.RunID, &result.Held, &result.Version)
	return result, err
}

func changeHold(ctx context.Context, s scope, r *http.Request) (any, error) {
	if s.role != "owner" {
		return nil, denied
	}
	var body struct {
		Action  string `json:"action"`
		Version int32  `json:"version"`
		Confirm string `json:"confirmRunId"`
	}
	if decode(r, &body) != nil || (body.Action != "hold" && body.Action != "release") || body.Confirm != r.PathValue("id") || body.Version < 1 || r.URL.RawQuery != "" || r.URL.ForceQuery {
		return nil, invalid
	}
	if err := requireRecentLogin(ctx, s, r); err != nil {
		return nil, err
	}
	var result reportHold
	err := s.tx.QueryRow(ctx, `UPDATE deletion_tasks SET held=$4
 WHERE org_id=$1 AND run_id=$2 AND hold_version=$3 AND held<>$4
 RETURNING run_id,held,hold_version`, s.org, body.Confirm, body.Version, body.Action == "hold").Scan(&result.RunID, &result.Held, &result.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, conflict
	}
	return result, err
}
