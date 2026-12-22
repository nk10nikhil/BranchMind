package api

import (
	"context"
	"net/http"
)

// An owner can request one observation of a journaled result. No provider
// secrets, Check IDs, conclusions or report links come from this request.
func reconcileCheck(ctx context.Context, s scope, r *http.Request) (any, error) {
	if s.role != "owner" {
		return nil, denied
	}
	var input struct {
		Head string `json:"headSha"`
	}
	if decode(r, &input) != nil || !sha.MatchString(input.Head) {
		return nil, invalid
	}
	if err := requireRecentLogin(ctx, s, r); err != nil {
		return nil, err
	}
	var accepted bool
	if err := s.tx.QueryRow(ctx, "SELECT request_check_reconciliation($1,$2)", r.PathValue("id"), input.Head).Scan(&accepted); err != nil {
		return nil, err
	}
	if !accepted {
		return nil, absent
	}
	return nil, nil
}
