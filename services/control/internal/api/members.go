package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type member struct {
	UserID  string `json:"userId"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Version int32  `json:"version"`
}

func members(ctx context.Context, s scope, r *http.Request) (any, error) {
	if r.PathValue("id") != s.org {
		return nil, absent
	}
	q := r.URL.Query()
	limit := 50
	if q.Has("limit") {
		var err error
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 || len(q["limit"]) != 1 {
			return nil, invalid
		}
	}
	query := "SELECT user_id,name,role,version FROM member_directory WHERE org_id=$1"
	args := []any{s.org, limit + 1}
	if q.Has("cursor") {
		if len(q["cursor"]) != 1 || !uuid.MatchString(q.Get("cursor")) {
			return nil, invalid
		}
		query += " AND user_id>$3"
		args = append(args, q.Get("cursor"))
	}
	rows, err := s.tx.Query(ctx, query+" ORDER BY user_id LIMIT $2", args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[member])
	if err != nil {
		return nil, err
	}
	page := map[string]any{"items": list}
	if len(list) > limit {
		page["items"] = list[:limit]
		page["nextCursor"] = list[limit-1].UserID
	}
	return page, nil
}

func changeRole(ctx context.Context, s scope, r *http.Request) (any, error) {
	if r.PathValue("id") != s.org {
		return nil, absent
	}
	var input struct {
		UserID  string `json:"userId"`
		Role    string `json:"role"`
		Version int32  `json:"version"`
	}
	if decode(r, &input) != nil || !uuid.MatchString(input.UserID) || input.Version < 1 || input.Version == 2147483647 || !authorized(input.Role, "read") {
		return nil, invalid
	}
	if input.UserID == s.actor {
		return nil, denied
	}
	if err := requireRecentLogin(ctx, s, r); err != nil {
		return nil, err
	}
	var err error
	var m member
	err = s.tx.QueryRow(ctx, `SELECT user_id,name,role,version FROM member_directory
	    WHERE org_id=$1 AND user_id=$2`, s.org, input.UserID).Scan(&m.UserID, &m.Name, &m.Role, &m.Version)
	if err != nil {
		return nil, err
	}
	if s.role != "owner" && (authorized(m.Role, "admin") || authorized(input.Role, "admin")) {
		return nil, denied
	}
	if m.Version != input.Version || m.Role == input.Role {
		return nil, conflict
	}
	// The checked view protects both sides of the change. A trigger revokes
	// sessions and records the transition in this same transaction.
	err = s.tx.QueryRow(ctx, `UPDATE editable_members SET role=$3
	    WHERE org_id=$1 AND user_id=$2 AND version=$4 RETURNING role,version`,
		s.org, m.UserID, input.Role, m.Version).Scan(&m.Role, &m.Version)
	var dbErr *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &dbErr) && dbErr.Code == "55P03" {
		return nil, conflict
	}
	return m, err
}

func requireRecentLogin(ctx context.Context, s scope, r *http.Request) error {
	digest, ok := cookieHash(r)
	if !ok {
		return unauth
	}
	var fresh bool
	err := s.tx.QueryRow(ctx, `SELECT authenticated_at IS NOT NULL AND
	   authenticated_at>statement_timestamp()-interval '5 minutes'
	   FROM sessions WHERE user_id=$1 AND digest=$2 AND revoked_at IS NULL`, s.actor, digest).Scan(&fresh)
	if err != nil {
		return err
	}
	if !fresh {
		return problem{403, "recent_login_required", "Sign in again before managing team access."}
	}
	if _, err = s.tx.Exec(ctx, "SELECT set_config('bm.role_session',encode($1,'hex'),true)", digest); err != nil {
		return err
	}
	return nil
}
