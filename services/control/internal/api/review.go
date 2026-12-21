package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type finding struct {
	ID            string     `json:"id"`
	RunID         string     `json:"runId"`
	ProjectID     string     `json:"projectId"`
	Rule          string     `json:"rule"`
	Signature     string     `json:"signature"`
	Confirmations int        `json:"confirmations"`
	ExpectedID    string     `json:"expectedId"`
	ExpectedLabel string     `json:"expectedLabel"`
	ActualID      string     `json:"actualId"`
	ActualLabel   string     `json:"actualLabel"`
	Version       int        `json:"version"`
	Status        string     `json:"status"`
	AcceptedUntil *time.Time `json:"acceptedUntil,omitempty"`
}

const selectFinding = `SELECT f.id,f.run_id,r.project_id,f.rule,f.signature,f.confirmations,
       f.expected_id,f.expected_label,f.actual_id,f.actual_label,coalesce(d.version,0),
       CASE WHEN d.expires_at <= statement_timestamp() THEN 'expired'
            ELSE coalesce(d.resolution,'unresolved') END,d.expires_at
  FROM findings f JOIN runs r ON (r.org_id,r.id)=(f.org_id,f.run_id)
  LEFT JOIN LATERAL (
    SELECT version,resolution,expires_at FROM decisions
     WHERE org_id=f.org_id AND finding_id=f.id ORDER BY version DESC LIMIT 1
  ) d ON true
  WHERE f.org_id=$1 AND r.status='completed' AND r.verdict='blocking' `

func getFinding(ctx context.Context, s scope, r *http.Request) (any, error) {
	rows, err := s.tx.Query(ctx, selectFinding+"AND f.id=$2", s.org, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[finding])
}

func findings(ctx context.Context, s scope, r *http.Request) (any, error) {
	if _, err := getRun(ctx, s, r); err != nil {
		return nil, err
	}
	rows, err := s.tx.Query(ctx, selectFinding+"AND f.run_id=$2 ORDER BY f.rule,f.id LIMIT 100", s.org, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[finding])
	return map[string]any{"items": list}, err
}

type decisionInput struct {
	ExpectedVersion  *int32 `json:"expectedVersion"`
	Resolution       string `json:"resolution"`
	Reason           string `json:"reason"`
	AcceptForSeconds *int   `json:"acceptForSeconds"`
}

func decide(ctx context.Context, s scope, r *http.Request) (any, error) {
	var input decisionInput
	if decode(r, &input) != nil || input.ExpectedVersion == nil || *input.ExpectedVersion < 0 || *input.ExpectedVersion == 2147483647 ||
		strings.IndexFunc(input.Reason, unicode.IsControl) >= 0 || utf8.RuneCountInString(input.Reason) > 500 || strings.TrimSpace(input.Reason) == "" {
		return nil, invalid
	}
	switch input.Resolution {
	case "accepted":
		if input.AcceptForSeconds == nil || *input.AcceptForSeconds < 60 || *input.AcceptForSeconds > 604800 {
			return nil, invalid
		}
	case "unresolved":
		if input.AcceptForSeconds != nil {
			return nil, invalid
		}
	default:
		return nil, invalid
	}
	id := r.PathValue("id")
	var current int32
	var available bool
	err := s.tx.QueryRow(ctx, `SELECT coalesce((SELECT max(version) FROM decisions
         WHERE org_id=f.org_id AND finding_id=f.id),0),p.expires_at>statement_timestamp()
       FROM findings f JOIN reports p USING(org_id,run_id)
       JOIN runs r ON (r.org_id,r.id)=(f.org_id,f.run_id)
       WHERE f.org_id=$1 AND f.id=$2 AND r.status='completed' AND r.verdict='blocking'`, s.org, id).Scan(&current, &available)
	if err != nil {
		return nil, err
	}
	if current != *input.ExpectedVersion {
		return nil, conflict
	}
	gone := problem{410, "evidence_unavailable", "Run a new comparison before accepting this change."}
	if !available && input.Resolution == "accepted" {
		return nil, gone
	}

	// A concurrent writer choosing the same next version loses to the primary
	// key and receives 409. Derive both scope and expiry from the verified row.
	tag, err := s.tx.Exec(ctx, `INSERT INTO decisions(org_id,finding_id,version,actor_id,resolution,reason,expires_at)
		SELECT f.org_id,f.id,$3,$4,$5,$6,
		 CASE WHEN $5='accepted' THEN least(p.expires_at,statement_timestamp()+$7::int*interval '1 second') END
		FROM findings f JOIN reports p USING(org_id,run_id)
		WHERE f.org_id=$1 AND f.id=$2 AND ($5='unresolved' OR p.expires_at>statement_timestamp())`,
		s.org, id, current+1, s.actor, input.Resolution, strings.TrimSpace(input.Reason), input.AcceptForSeconds)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, gone
	}
	return map[string]int32{"version": current + 1}, record(ctx, s, "finding."+input.Resolution, id)
}

type decision struct {
	Version    int32      `json:"version"`
	Actor      string     `json:"actor"`
	Resolution string     `json:"resolution"`
	Reason     string     `json:"reason"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
}

func decisions(ctx context.Context, s scope, r *http.Request) (any, error) {
	if _, err := getFinding(ctx, s, r); err != nil {
		return nil, err
	}
	const limit = 25
	before := int64(2147483648)
	if raw := r.URL.Query().Get("beforeVersion"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || n < 1 {
			return nil, invalid
		}
		before = n
	}
	rows, err := s.tx.Query(ctx, `SELECT d.version,u.name,d.resolution,d.reason,d.created_at,d.expires_at
		FROM decisions d JOIN users u ON u.id=d.actor_id
		WHERE d.org_id=$1 AND d.finding_id=$2 AND d.version<$3::bigint
		ORDER BY d.version DESC LIMIT $4`, s.org, r.PathValue("id"), before, limit+1)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[decision])
	if err != nil {
		return nil, err
	}
	result := map[string]any{"items": list}
	if len(list) > limit {
		result["nextBeforeVersion"] = list[limit-1].Version
		result["items"] = list[:limit]
	}
	return result, nil
}
