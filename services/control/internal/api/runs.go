package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/local"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var sha = regexp.MustCompile(`^[a-f0-9]{40}$`)
var keyPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

type Revisions = local.Revisions
type Environments = local.Environments

// Omission preserves the original editing grammar and historical digests.
// Do not turn a malformed scope or explicit null into a broader exploration.
type explorationScope string

func (s *explorationScope) UnmarshalJSON(raw []byte) error {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil || value != "selection-v1" {
		return invalid
	}
	*s = explorationScope(value)
	return nil
}

type runInput struct {
	Revisions
	Seed   *int32           `json:"seed"`
	Budget int              `json:"budget"`
	Scope  explorationScope `json:"scope,omitempty"`
}
type run struct {
	Scope         explorationScope `json:"scope,omitempty"`
	PolicyVersion int32            `json:"policyVersion"`
	ConfigDigest  string           `json:"configDigest"`
	StatusURL     string           `json:"statusUrl"`
	ID            string           `json:"id"`
	Project       string           `json:"projectId"`
	Status        string           `json:"status"`
	Verdict       string           `json:"verdict"`
	Base          string           `json:"baseSha"`
	Head          string           `json:"headSha"`
	Seed          int              `json:"seed"`
	Budget        int              `json:"budget"`
	Created       time.Time        `json:"createdAt"`
	Report        string           `json:"reportId,omitempty"`
	Parent        string           `json:"parentRunId,omitempty"`
	Operation     string           `json:"operation,omitempty"`
}

func (a *API) createRun(ctx context.Context, s scope, r *http.Request) (any, error) {
	var body struct {
		runInput
		PolicyVersion json.RawMessage `json:"policyVersion"`
	}
	in := &body.runInput
	var version int32
	key := r.Header.Get("Idempotency-Key")
	if !keyPattern.MatchString(key) || decode(r, &body) != nil {
		return nil, invalid
	}
	if body.PolicyVersion != nil && (json.Unmarshal(body.PolicyVersion, &version) != nil || version < 1) {
		return nil, invalid
	}
	if in.Seed == nil || *in.Seed < 0 || in.Budget < 1 || in.Budget > 600 ||
		!a.revisions.Allows(in.Revisions) {
		return nil, invalid
	}
	return admit(ctx, s, r.PathValue("id"), key, *in, version, source{})
}

type source struct {
	RunID, FindingID string
}

func (a *API) linked(replay bool) handler {
	return func(ctx context.Context, s scope, r *http.Request) (any, error) {
		key := r.Header.Get("Idempotency-Key")
		if !keyPattern.MatchString(key) {
			return nil, invalid
		}
		if _, err := io.ReadFull(r.Body, make([]byte, 1)); err != io.EOF {
			return nil, invalid
		}
		src := source{RunID: r.PathValue("id")}
		if replay {
			src.FindingID = src.RunID
			err := s.tx.QueryRow(ctx, "SELECT run_id FROM findings WHERE org_id=$1 AND id=$2", s.org, src.FindingID).Scan(&src.RunID)
			if err != nil {
				return nil, err
			}
		}
		parent, err := s.scanRun(s.tx.QueryRow(ctx, selectRun+"WHERE r.org_id=$1 AND r.id=$2", s.org, src.RunID))
		if err != nil {
			return nil, err
		}
		pair := Revisions{Base: parent.Base, Head: parent.Head}
		if !a.revisions.Allows(pair) {
			return nil, conflict
		}
		switch parent.Status {
		case "completed", "cancelled", "failed", "timed_out":
		default:
			return nil, conflict
		}
		if replay && parent.Report == "" {
			return nil, problem{410, "evidence_unavailable", "Run a fresh comparison to generate new evidence."}
		}
		seed := int32(parent.Seed)
		return admit(ctx, s, parent.Project, key, runInput{Revisions: pair, Scope: parent.Scope, Seed: &seed, Budget: parent.Budget}, parent.PolicyVersion, src)
	}
}

// The version is encoded once, outside runInput, preserving legacy v1 digests.
func configDigest(project string, version int32, in runInput, src source) string {
	config := []any{"address-v1", project, version, in}
	if src.RunID != "" {
		config = append(config, src)
	}
	raw, _ := json.Marshal(config)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func admit(ctx context.Context, s scope, project, key string, in runInput, expected int32, src source) (any, error) {
	p, err := lockPolicy(ctx, s, project, false)
	if err != nil {
		return nil, err
	}
	digest := configDigest(project, p.Version, in, src)
	var id string
	err = s.tx.QueryRow(ctx, `INSERT INTO idempotency_keys(org_id,project_id,actor_id,key,digest,run_id)
   VALUES($1,$2,$3,$4,$5,gen_random_uuid()) ON CONFLICT DO NOTHING RETURNING run_id`, s.org, project, s.actor, key, digest).Scan(&id)
	if err == pgx.ErrNoRows {
		var prior string
		var pinned int32
		err = s.tx.QueryRow(ctx, `SELECT k.run_id,k.digest,r.policy_version FROM idempotency_keys k
 JOIN runs r ON (r.org_id,r.project_id,r.id)=(k.org_id,k.project_id,k.run_id)
 WHERE k.org_id=$1 AND k.project_id=$2 AND k.actor_id=$3 AND k.key=$4`, s.org, project, s.actor, key).Scan(&id, &prior, &pinned)
		if err != nil {
			return nil, err
		}
		// Retrying a lost receipt must not enqueue or charge again after a policy change.
		digest = configDigest(project, pinned, in, src)
		if expected != 0 && expected != pinned || prior != digest {
			return nil, conflict
		}
	} else {
		if err != nil {
			return nil, err
		}
		if expected != 0 && expected != p.Version {
			return nil, stalePolicy
		}
		if in.Budget > p.BudgetCap {
			return nil, problem{400, "budget_exceeded", "Reduce the run budget to the current project limit."}
		}
		tag, err := s.tx.Exec(ctx, `UPDATE quotas SET reserved=reserved+$2 WHERE org_id=$1 AND used+reserved+$2<=max_units`, s.org, in.Budget)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != 1 {
			return nil, throttle
		}
		if _, err = s.tx.Exec(ctx, `INSERT INTO runs(org_id,id,project_id,actor_id,base_sha,head_sha,seed,budget,config_digest,policy_version,exploration_scope)
      VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,coalesce(nullif($11,''),'general'))`, s.org, id, project, s.actor, in.Base, in.Head, *in.Seed, in.Budget, digest, p.Version, string(in.Scope)); err != nil {
			return nil, err
		}
		if src.RunID != "" {
			_, err = s.tx.Exec(ctx, `INSERT INTO run_links(org_id,run_id,source_run_id,source_finding_id)
                 VALUES($1,$2,$3,nullif($4,'')::uuid)`, s.org, id, src.RunID, src.FindingID)
			if err != nil {
				return nil, err
			}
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
		event := "run.queued"
		if src.FindingID != "" {
			event = "finding.replayed"
		} else if src.RunID != "" {
			event = "run.retried"
		}
		if err = record(ctx, s, event, id); err != nil {
			return nil, err
		}
	}
	return map[string]string{"id": id, "configDigest": digest, "statusUrl": "/v1/runs/" + id}, nil
}

const selectRun = `SELECT CASE WHEN r.exploration_scope='general' THEN '' ELSE r.exploration_scope END,r.config_digest,r.id,r.project_id,r.status,r.verdict,r.base_sha,r.head_sha,r.seed,r.budget,r.policy_version,r.created_at,coalesce(p.report_id,''),coalesce(l.source_run_id::text,''),
   CASE WHEN l.source_finding_id IS NOT NULL THEN 'replay' WHEN l.source_run_id IS NOT NULL THEN 'retry' ELSE '' END
  FROM runs r LEFT JOIN run_links l ON (l.org_id,l.run_id)=(r.org_id,r.id)
  LEFT JOIN reports p ON p.org_id=r.org_id AND p.run_id=r.id AND p.expires_at>now() `

func (s scope) scanRun(r pgx.Row) (run, error) {
	var item run
	err := r.Scan(&item.Scope, &item.ConfigDigest, &item.ID, &item.Project, &item.Status, &item.Verdict, &item.Base, &item.Head, &item.Seed, &item.Budget, &item.PolicyVersion, &item.Created, &item.Report, &item.Parent, &item.Operation)
	item.StatusURL = "/v1/runs/" + item.ID
	if !authorized(s.role, "evidence") {
		item.Report = ""
	}
	return item, err
}
func getRun(ctx context.Context, s scope, r *http.Request) (any, error) {
	return s.scanRun(s.tx.QueryRow(ctx, selectRun+"WHERE r.org_id=$1 AND r.id=$2", s.org, r.PathValue("id")))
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
	filters, args, err := historyFilters(r.URL.RawQuery, s.role, args)
	if err != nil {
		return nil, err
	}
	query += filters
	rows, err := s.tx.Query(ctx, query+"ORDER BY r.created_at DESC,r.id DESC LIMIT $3", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]run, 0, n+1)
	for rows.Next() {
		item, err := s.scanRun(rows)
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
