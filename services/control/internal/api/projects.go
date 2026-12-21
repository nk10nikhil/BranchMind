package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

var slug = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)

func projects(ctx context.Context, s scope, _ *http.Request) (any, error) {
	rows, err := s.tx.Query(ctx, `SELECT id::text AS id,name,slug FROM projects WHERE org_id=$1 ORDER BY name,id LIMIT 100`, s.org)
	if err != nil {
		return nil, err
	}
	return items(rows)
}
func project(ctx context.Context, s scope, r *http.Request) (any, error) {
	var name, slug string
	err := s.tx.QueryRow(ctx, `SELECT name,slug FROM projects WHERE org_id=$1 AND id=$2`, s.org, r.PathValue("id")).Scan(&name, &slug)
	return map[string]string{"name": name, "slug": slug, "id": r.PathValue("id")}, err
}
func createProject(ctx context.Context, s scope, r *http.Request) (any, error) {
	var body struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if decode(r, &body) != nil || !slug.MatchString(body.Slug) || strings.TrimSpace(body.Name) == "" || strings.ContainsRune(body.Name, 0) || utf8.RuneCountInString(body.Name) > 80 {
		return nil, invalid
	}
	var id string
	if err := s.tx.QueryRow(ctx, `INSERT INTO projects(org_id,name,slug) VALUES($1,$2,$3) RETURNING id`, s.org, body.Name, body.Slug).Scan(&id); err != nil {
		return nil, err
	}
	if _, err := s.tx.Exec(ctx, "INSERT INTO policy_versions(org_id,project_id,version) VALUES($1,$2,1)", s.org, id); err != nil {
		return nil, err
	}
	return map[string]string{"id": id, "name": body.Name, "slug": body.Slug}, record(ctx, s, "project.created", id)
}
func record(ctx context.Context, s scope, action, id string) error {
	_, err := s.tx.Exec(ctx, "INSERT INTO audit_events(org_id,actor_id,action,target) VALUES($1,$2,$3,$4)", s.org, s.actor, action, id)
	return err
}
func usage(ctx context.Context, s scope, r *http.Request) (any, error) {
	if s.org != r.PathValue("id") {
		return nil, absent
	}
	var max, used, reserved int64
	err := s.tx.QueryRow(ctx, "SELECT max_units,used,reserved FROM quotas WHERE org_id=$1", s.org).Scan(&max, &used, &reserved)
	return map[string]int64{"maxUnits": max, "used": used, "reserved": reserved}, err
}
func audit(ctx context.Context, s scope, r *http.Request) (any, error) {
	if s.org != r.PathValue("id") {
		return nil, absent
	}
	rows, err := s.tx.Query(ctx, `SELECT id::text AS id, actor_id::text AS "actorId",action,target::text AS target,created_at AS "createdAt"
   FROM audit_events WHERE org_id=$1 ORDER BY created_at DESC,id DESC LIMIT 100`, s.org)
	if err != nil {
		return nil, err
	}
	return items(rows)
}

// retention exposes counts only. An expired grant and a deleted file are
// distinct, and legacy reports are never inferred to have been removed.
func retention(ctx context.Context, s scope, r *http.Request) (any, error) {
	if s.org != r.PathValue("id") {
		return nil, absent
	}
	var active, expired, deleted, quarantined, unmanaged int64
	err := s.tx.QueryRow(ctx, `SELECT
 count(*) FILTER (WHERE t.state='pending' AND p.expires_at>statement_timestamp()),
 count(*) FILTER (WHERE t.state='pending' AND p.expires_at<=statement_timestamp()),
 count(*) FILTER (WHERE t.state='deleted'),
 count(*) FILTER (WHERE t.state='quarantined'),
 count(*) FILTER (WHERE t.state IS NULL)
 FROM reports p LEFT JOIN deletion_tasks t USING(org_id,run_id)
 WHERE p.org_id=$1`, s.org).Scan(&active, &expired, &deleted, &quarantined, &unmanaged)
	return map[string]int64{"active": active, "expired": expired, "deleted": deleted, "quarantined": quarantined, "unmanaged": unmanaged}, err
}
