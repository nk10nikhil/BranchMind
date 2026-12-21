package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type invitation struct {
	ID           string    `json:"id"`
	OrgID        string    `json:"orgId"`
	Organization string    `json:"organization"`
	Name         string    `json:"name"`
	Role         string    `json:"role"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

const pendingInvitations = `SELECT i.id,i.org_id,i.organization,u.name,i.role,i.expires_at
 FROM invitations i JOIN users u ON i.recipient=u.id WHERE i.state='pending' AND i.expires_at>statement_timestamp()`

func myInvitations(ctx context.Context, s scope, _ *http.Request) (any, error) {
	return listInvitations(ctx, s, pendingInvitations+" AND i.recipient=$1", s.actor)
}

func teamInvitations(ctx context.Context, s scope, r *http.Request) (any, error) {
	if r.PathValue("id") != s.org {
		return nil, absent
	}
	return listInvitations(ctx, s, pendingInvitations+" AND i.org_id=$1", s.org)
}

func listInvitations(ctx context.Context, s scope, query, id string) (any, error) {
	rows, err := s.tx.Query(ctx, query+" ORDER BY i.expires_at,i.id LIMIT 100", id)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[invitation])
	return map[string]any{"items": list}, err
}

// Lock a single organization/account pair before looking for conflicts.
// Otherwise an INSERT that waits on a pending invitation can miss the
// membership created by the transaction that just accepted it.
func lockInvitee(ctx context.Context, s scope, user string) error {
	_, err := s.tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('invite:'||$1::text||$2::text,0))`, s.org, user)
	return err
}

func createInvitation(ctx context.Context, s scope, r *http.Request) (any, error) {
	if r.PathValue("id") != s.org {
		return nil, absent
	}
	var body struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if decode(r, &body) != nil || !projectName(body.Name) || (body.Role != "reviewer" && body.Role != "viewer" && body.Role != "engineer") {
		return nil, invalid
	}
	if err := requireRecentLogin(ctx, s, r); err != nil {
		return nil, err
	}
	var recipient string
	err := s.tx.QueryRow(ctx, `SELECT u.id FROM users u WHERE u.name=$1 AND EXISTS (
 SELECT FROM identities i WHERE i.issuer='local' AND i.user_id=u.id)`, body.Name).Scan(&recipient)
	if err != nil {
		return nil, err
	}
	if err = lockInvitee(ctx, s, recipient); err != nil {
		return nil, err
	}
	if _, err = s.tx.Exec(ctx, `UPDATE invitations SET state='expired'
 WHERE org_id=$1 AND recipient=$2 AND state='pending' AND expires_at<=statement_timestamp()`, s.org, recipient); err != nil {
		return nil, err
	}
	var m invitation
	m.Name = body.Name
	err = s.tx.QueryRow(ctx, `INSERT INTO invitations(org_id,organization,issuer,recipient,role)
 SELECT o.id,o.name,$2,$3,$4 FROM organizations o WHERE o.id=$1 AND
 NOT EXISTS (SELECT FROM member_directory WHERE org_id=$1 AND user_id=$3)
 ON CONFLICT DO NOTHING RETURNING id,org_id,organization,role,expires_at`, s.org, s.actor, recipient, body.Role).Scan(&m.ID, &m.OrgID, &m.Organization, &m.Role, &m.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, conflict
	}
	if err != nil {
		return nil, err
	}
	return m, record(ctx, s, "invitation.created", m.ID)
}

func emptyRequest(r *http.Request) bool {
	_, err := io.ReadFull(r.Body, make([]byte, 1))
	return err == io.EOF
}

func revokeInvitation(ctx context.Context, s scope, r *http.Request) (any, error) {
	if !emptyRequest(r) {
		return nil, invalid
	}
	if err := requireRecentLogin(ctx, s, r); err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	tag, err := s.tx.Exec(ctx, `UPDATE invitations SET state='revoked' WHERE id=$1 AND org_id=$2 AND state='pending' AND expires_at>statement_timestamp()`, id, s.org)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, absent
	}
	return nil, record(ctx, s, "invitation.revoked", id)
}

func acceptInvitation(ctx context.Context, s scope, r *http.Request) (any, error) {
	if !emptyRequest(r) {
		return nil, invalid
	}
	id := r.PathValue("id")
	// Resolve the tenant from the logged-in recipient's pending grant, never
	// from a request header or the UUID alone.
	err := s.tx.QueryRow(ctx, `SELECT org_id FROM invitations WHERE id=$1 AND recipient=$2
 AND state='pending' AND expires_at>statement_timestamp()`, id, s.actor).Scan(&s.org)
	if err != nil {
		return nil, err
	}
	if _, err = s.tx.Exec(ctx, "SELECT set_config('bm.org',$1,true)", s.org); err != nil {
		return nil, err
	}
	if err = lockInvitee(ctx, s, s.actor); err != nil {
		return nil, err
	}
	tag, err := s.tx.Exec(ctx, `UPDATE invitations SET state='accepted' WHERE id=$1 AND org_id=$2 AND recipient=$3
 AND state='pending' AND expires_at>statement_timestamp()`, id, s.org, s.actor)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "BM018" {
		return nil, absent
	}
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, absent
	}
	current, ok := cookieHash(r)
	if !ok {
		return nil, unauth
	}
	if err = revokeMemberSessions(ctx, s, s.actor, current); err != nil {
		return nil, err
	}
	return nil, record(ctx, s, "invitation.accepted", id)
}

func revokeMemberSessions(ctx context.Context, s scope, user string, keep []byte) error {
	_, err := s.tx.Exec(ctx, `WITH locked AS (
 SELECT digest FROM sessions WHERE user_id=$1 AND revoked_at IS NULL AND digest IS DISTINCT FROM $2::bytea FOR UPDATE NOWAIT)
 UPDATE sessions s SET revoked_at=statement_timestamp() FROM locked l WHERE s.digest=l.digest`, user, keep)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "55P03" {
		return conflict
	}
	return err
}

func removeMember(ctx context.Context, s scope, r *http.Request) (any, error) {
	if r.PathValue("id") != s.org {
		return nil, absent
	}
	var body struct {
		UserID  string `json:"userId"`
		Version int32  `json:"version"`
	}
	if decode(r, &body) != nil || !uuid.MatchString(body.UserID) || body.Version < 1 {
		return nil, invalid
	}
	if body.UserID == s.actor {
		return nil, denied
	}
	if err := requireRecentLogin(ctx, s, r); err != nil {
		return nil, err
	}
	var role string
	if err := s.tx.QueryRow(ctx, "SELECT role FROM member_directory WHERE org_id=$1 AND user_id=$2", s.org, body.UserID).Scan(&role); err != nil {
		return nil, err
	}
	if role == "owner" || (role == "admin" && s.role != "owner") {
		return nil, denied
	}
	tag, err := s.tx.Exec(ctx, `DELETE FROM removable_members WHERE org_id=$1 AND user_id=$2 AND version=$3`, s.org, body.UserID, body.Version)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, conflict
	}
	if err = revokeMemberSessions(ctx, s, body.UserID, nil); err != nil {
		return nil, err
	}
	return nil, record(ctx, s, "member.removed", body.UserID)
}
