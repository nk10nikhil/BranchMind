package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var sha = regexp.MustCompile(`^[a-f0-9]{40}$`)
var keyPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

type Revisions struct {
	Base string `json:"baseSha"`
	Head string `json:"headSha"`
}
type runInput struct {
	Revisions
	Seed   *int32 `json:"seed"`
	Budget int    `json:"budget"`
}
type run struct {
	ID      string    `json:"id"`
	Project string    `json:"projectId"`
	Status  string    `json:"status"`
	Verdict string    `json:"verdict"`
	Base    string    `json:"baseSha"`
	Head    string    `json:"headSha"`
	Seed    int       `json:"seed"`
	Budget  int       `json:"budget"`
	Created time.Time `json:"createdAt"`
	Report  string    `json:"reportId,omitempty"`
}

func (a *API) createRun(ctx context.Context, s scope, r *http.Request) (any, error) {
	var in runInput
	key := r.Header.Get("Idempotency-Key")
	if !keyPattern.MatchString(key) || decode(r, &in) != nil || in.Seed == nil || *in.Seed < 0 || in.Budget < 1 || in.Budget > 600 ||
		!sha.MatchString(in.Base) || !sha.MatchString(in.Head) || in.Revisions != a.revisions {
		return nil, invalid
	}
	project := r.PathValue("id")
	var cap int
	err := s.tx.QueryRow(ctx, "SELECT budget_cap FROM policy_versions WHERE org_id=$1 AND project_id=$2 AND version=1", s.org, project).Scan(&cap)
	if err != nil {
		return nil, err
	}
	if in.Budget > cap {
		return nil, invalid
	}
	raw, _ := json.Marshal([]any{"address-v1", project, 1, in})
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	var id string
	err = s.tx.QueryRow(ctx, `INSERT INTO idempotency_keys(org_id,project_id,actor_id,key,digest,run_id)
   VALUES($1,$2,$3,$4,$5,gen_random_uuid()) ON CONFLICT DO NOTHING RETURNING run_id`, s.org, project, s.actor, key, digest).Scan(&id)
	if err == pgx.ErrNoRows {
		var prior string
		err = s.tx.QueryRow(ctx, "SELECT run_id,digest FROM idempotency_keys WHERE org_id=$1 AND project_id=$2 AND actor_id=$3 AND key=$4", s.org, project, s.actor, key).Scan(&id, &prior)
		if err != nil {
			return nil, err
		}
		if prior != digest {
			return nil, conflict
		}
	} else {
		if err != nil {
			return nil, err
		}
		tag, err := s.tx.Exec(ctx, `UPDATE quotas SET reserved=reserved+$2 WHERE org_id=$1 AND used+reserved+$2<=max_units`, s.org, in.Budget)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != 1 {
			return nil, throttle
		}
		if _, err = s.tx.Exec(ctx, `INSERT INTO runs(org_id,id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest)
      VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, s.org, id, project, s.actor, in.Base, in.Head, *in.Seed, in.Budget, digest); err != nil {
			return nil, err
		}
		if _, err = s.tx.Exec(ctx, `INSERT INTO jobs(org_id,run_id,deadline) VALUES($1,$2,clock_timestamp()+$3*interval '1 second')`, s.org, id, in.Budget); err != nil {
			return nil, err
		}
		if _, err = s.tx.Exec(ctx, `INSERT INTO usage_reservations(org_id,run_id,units) VALUES($1,$2,$3)`, s.org, id, in.Budget); err != nil {
			return nil, err
		}
		if _, err = s.tx.Exec(ctx, `INSERT INTO outbox(org_id,run_id,topic) VALUES($1,$2,'queued')`, s.org, id); err != nil {
			return nil, err
		}
		if err = record(ctx, s, "run.queued", id); err != nil {
			return nil, err
		}
	}
	return map[string]string{"id": id, "configDigest": digest, "statusUrl": "/v1/runs/" + id}, nil
}

const selectRun = `SELECT r.id,r.project_id,r.status,r.verdict,r.base_sha,r.head_sha,r.seed,r.budget,r.created_at,coalesce(p.report_id,'')
  FROM runs r LEFT JOIN reports p ON p.org_id=r.org_id AND p.run_id=r.id AND p.expires_at>now() `

func scanRun(r pgx.Row) (run, error) {
	var item run
	err := r.Scan(&item.ID, &item.Project, &item.Status, &item.Verdict, &item.Base, &item.Head, &item.Seed, &item.Budget, &item.Created, &item.Report)
	return item, err
}
func getRun(ctx context.Context, s scope, r *http.Request) (any, error) {
	return scanRun(s.tx.QueryRow(ctx, selectRun+"WHERE r.org_id=$1 AND r.id=$2", s.org, r.PathValue("id")))
}
func runs(ctx context.Context, s scope, r *http.Request) (any, error) {
	project := r.PathValue("id")
	var exists bool
	if err := s.tx.QueryRow(ctx, "SELECT true FROM projects WHERE org_id=$1 AND id=$2", s.org, project).Scan(&exists); err != nil {
		return nil, err
	}
	n := 25
	if raw := r.URL.Query().Get("limit"); raw != "" {
		var err error
		n, err = strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			return nil, invalid
		}
	}
	query := selectRun + "WHERE r.org_id=$1 AND r.project_id=$2 "
	args := []any{s.org, project, n + 1}
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		if len(raw) > 200 {
			return nil, invalid
		}
		buf, err := base64.RawURLEncoding.DecodeString(raw)
		if err != nil {
			return nil, invalid
		}
		stamp, id, _ := strings.Cut(string(buf), "|")
		t, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil || !uuid.MatchString(id) {
			return nil, invalid
		}
		query += "AND (r.created_at,r.id)<($4,$5) "
		args = append(args, t, id)
	}
	rows, err := s.tx.Query(ctx, query+"ORDER BY r.created_at DESC,r.id DESC LIMIT $3", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]run, 0, n+1)
	for rows.Next() {
		item, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	out := map[string]any{"items": list}
	if len(list) > n {
		last := list[n-1]
		out["nextCursor"] = base64.RawURLEncoding.EncodeToString([]byte(last.Created.Format(time.RFC3339Nano) + "|" + last.ID))
		out["items"] = list[:n]
	}
	return out, nil
}
func cancel(ctx context.Context, s scope, r *http.Request) (any, error) {
	id := r.PathValue("id")
	if err := scheduler.Cancel(ctx, s.tx, s.org, id); err != nil {
		return nil, err
	}
	if err := record(ctx, s, "run.cancelled", id); err != nil {
		return nil, err
	}
	return getRun(ctx, s, r)
}

type event struct {
	Seq     int64     `json:"seq"`
	Status  string    `json:"status"`
	Created time.Time `json:"createdAt"`
	Version int       `json:"version"`
}
type eventPage struct {
	Items []event `json:"items"`
}

func events(ctx context.Context, s scope, r *http.Request) (any, error) {
	if _, err := getRun(ctx, s, r); err != nil {
		return nil, err
	}
	start := int64(0)
	if raw := r.Header.Get("Last-Event-ID"); raw != "" {
		var err error
		start, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || start < 0 {
			return nil, invalid
		}
	}
	rows, err := s.tx.Query(ctx, "SELECT seq,status,created_at FROM run_events WHERE org_id=$1 AND run_id=$2 AND seq>$3 ORDER BY seq LIMIT 100", s.org, r.PathValue("id"), start)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := eventPage{Items: []event{}}
	for rows.Next() {
		e := event{Version: 1}
		if err = rows.Scan(&e.Seq, &e.Status, &e.Created); err != nil {
			return nil, err
		}
		out.Items = append(out.Items, e)
	}
	return out, rows.Err()
}
