package api

import (
	"context"
	"net/http"
	"time"
)

type removalReceipt struct {
	RequestID string `json:"requestId"`
	ProjectID string `json:"projectId"`
	State     string `json:"state"`
}

func latestRemoval(ctx context.Context, s scope, r *http.Request) (any, error) {
	if err := authorizePreview(ctx, s, r); err != nil {
		return nil, err
	}
	var result removalReceipt
	err := s.tx.QueryRow(ctx, `SELECT request_id,project_id,state FROM project_removals
 WHERE org_id=$1 AND project_id=$2 ORDER BY requested_at DESC,request_id DESC LIMIT 1`, s.org, r.PathValue("id")).Scan(&result.RequestID, &result.ProjectID, &result.State)
	return result, err
}

func (a *API) requestRemoval(ctx context.Context, s scope, r *http.Request) (any, error) {
	if s.role != "owner" {
		return nil, denied
	}
	var body struct {
		Action    string `json:"action"`
		RequestID string `json:"requestId"`
		ConfirmID string `json:"confirmProjectId"`
		Slug      string `json:"confirmSlug"`
		Version   int32  `json:"expectedVersion"`
	}
	if decode(r, &body) != nil || r.URL.RawQuery != "" || r.URL.ForceQuery || !uuid.MatchString(body.RequestID) ||
		body.ConfirmID != r.PathValue("id") || !slug.MatchString(body.Slug) || body.Version < 1 ||
		(body.Action != "request" && body.Action != "cancel") {
		return nil, invalid
	}
	if err := requireRecentLogin(ctx, s, r); err != nil {
		return nil, err
	}
	// Keep cancellation available when the request quota is exhausted.
	if !a.limits.reserve(time.Now(), limit{"removal:" + body.Action + ":" + s.actor, 10}) {
		return nil, throttle
	}
	var state *string
	if err := s.tx.QueryRow(ctx, "SELECT change_project_removal($1,$2,$3,$4,$5,$6)", s.org, body.ConfirmID, body.RequestID, body.Version, body.Slug, body.Action == "cancel").Scan(&state); err != nil {
		return nil, err
	}
	if state == nil {
		return nil, conflict
	}
	return removalReceipt{body.RequestID, body.ConfirmID, *state}, nil
}
