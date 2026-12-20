package api

import (
	"context"
	"crypto/sha256"
	"github.com/jackc/pgx/v5"
	"net/http"
)

const cookieName = "bm_local"

func cookieHash(r *http.Request) ([]byte, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil || len(c.Value) != 43 {
		return nil, false
	}
	d := sha256.Sum256([]byte(c.Value))
	return d[:], true
}
func setCookie(w http.ResponseWriter, v string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: v, Path: "/v1", MaxAge: seconds, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}
func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		User string `json:"user"`
	}
	if err := decode(r, &body); err != nil {
		fail(w, err)
		return
	}
	raw := token()
	digest := sha256.Sum256([]byte(raw))
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if old, ok := cookieHash(r); ok {
			if _, err := tx.Exec(ctx, "UPDATE sessions SET revoked_at=now() WHERE digest=$1 AND revoked_at IS NULL", old); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO sessions(digest,user_id,idle_until,expires_at)
     SELECT $1,user_id,now()+interval '30 minutes',now()+interval '8 hours'
     FROM identities WHERE issuer='local' AND subject=$2`, digest[:], body.User)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return unauth
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	setCookie(w, raw, 28800)
	write(w, 200, map[string]string{"name": body.User})
}
func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if old, ok := cookieHash(r); ok {
		_, err := a.db.Exec(r.Context(), "UPDATE sessions SET revoked_at=now() WHERE digest=$1", old)
		if err != nil {
			fail(w, err)
			return
		}
	}
	setCookie(w, "", -1)
	w.WriteHeader(204)
}
func me(ctx context.Context, s scope, _ *http.Request) (any, error) {
	var name string
	err := s.tx.QueryRow(ctx, "SELECT name FROM users WHERE id=$1", s.actor).Scan(&name)
	return map[string]string{"id": s.actor, "name": name}, err
}
func organizations(ctx context.Context, s scope, _ *http.Request) (any, error) {
	rows, err := s.tx.Query(ctx, `SELECT o.id::text AS id,o.name,m.role FROM organizations o JOIN memberships m ON m.org_id=o.id
 WHERE m.user_id=$1 ORDER BY o.name,o.id LIMIT 100`, s.actor)
	if err != nil {
		return nil, err
	}
	return items(rows)
}
func items(rows pgx.Rows) (any, error) {
	data, err := pgx.CollectRows(rows, pgx.RowToMap)
	return map[string]any{"items": data}, err
}
