// Package api serves the synthetic local control plane. It will not initialize
// with production mode or a non-loopback origin.
package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type API struct {
	hookSecret []byte
	revisions  Environments
	db         *pgxpool.Pool
	origin     string
	mux        *http.ServeMux
	limits     limits
}
type problem struct {
	status       int
	code, remedy string
}

func (p problem) Error() string { return p.code }

var (
	invalid  = problem{400, "invalid_input", "Check the request against the local API schema."}
	unauth   = problem{401, "unauthenticated", "Sign in again with a synthetic account."}
	denied   = problem{403, "forbidden", "Check organization membership, origin and role."}
	absent   = problem{404, "not_found", "Check organization and resource identifiers."}
	conflict = problem{409, "conflict", "Refresh state or use a distinct idempotency key."}
	throttle = problem{429, "limit", "Wait for capacity or reduce the budget."}
	uuid     = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
)

func token() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
func write(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if data != nil {
		if err := json.NewEncoder(w).Encode(data); err != nil {
			slog.Warn("response write interrupted")
		}
	}
}
func fail(w http.ResponseWriter, err error) {
	p := problem{500, "internal", "Retry later and provide the request ID."}
	var dbErr *pgconn.PgError
	switch {
	case errors.As(err, &p):
	case errors.Is(err, pgx.ErrNoRows):
		p = absent
	case errors.Is(err, scheduler.ErrStale):
		p = conflict
	case errors.As(err, &dbErr) && dbErr.Code == "23505":
		p = conflict
	default:
		code := "unknown"
		if dbErr != nil {
			code = dbErr.Code
		}
		slog.Error("request failed", "requestId", w.Header().Get("X-Request-ID"), "databaseCode", code)
	}
	if p.status == 429 {
		w.Header().Set("Retry-After", "60")
	}
	write(w, p.status, map[string]any{"code": p.code, "remedy": p.remedy, "requestId": w.Header().Get("X-Request-ID")})
}
func decode(r *http.Request, v any) error {
	if strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0] != "application/json" {
		return invalid
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		return invalid
	}
	return nil
}

type scope struct {
	tx    pgx.Tx
	actor string
	org   string
	role  string
}
type handler func(context.Context, scope, *http.Request) (any, error)

func New(db *pgxpool.Pool, origin string, revisions Environments) (*API, error) {
	if !revisions.Valid() {
		return nil, errors.New("invalid fixture catalog")
	}
	u, err := url.Parse(origin)
	if err != nil || os.Getenv("BM_ENV") != "local" || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || origin != "http://127.0.0.1:"+u.Port() {
		return nil, errors.New("local origin required")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1024 || port > 65535 {
		return nil, errors.New("invalid port")
	}
	a := &API{revisions: revisions, db: db, origin: origin, mux: http.NewServeMux()}
	a.mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { write(w, 200, map[string]bool{"ok": true}) })
	a.mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		var ok bool
		if err := a.db.QueryRow(r.Context(), "SELECT to_regclass('public.runs') IS NOT NULL").Scan(&ok); err != nil || !ok {
			write(w, 503, map[string]bool{"ok": false})
			return
		}
		write(w, 200, map[string]bool{"ok": true})
	})
	a.mux.HandleFunc("POST /v1/local/session", a.login)
	a.mux.HandleFunc("POST "+hookPath, a.hook)
	a.mux.HandleFunc("DELETE /v1/local/session", a.logout)
	a.handle("GET /v1/me", "", 200, me)
	a.handle("GET /v1/revisions", "", 200, func(context.Context, scope, *http.Request) (any, error) { return revisions.Revisions, nil })
	a.handle("GET /v1/environments", "", 200, func(context.Context, scope, *http.Request) (any, error) { return revisions, nil })
	a.handle("GET /v1/organizations", "", 200, organizations)
	a.handle("GET /v1/projects", "read", 200, projects)
	a.handle("GET /v1/projects/{id}", "read", 200, project)
	a.handle("PATCH /v1/projects/{id}", "admin", 200, editProject)
	a.handle("GET /v1/projects/{id}/policy", "read", 200, getPolicy)
	a.handle("GET /v1/projects/{id}/removal", "admin", 200, latestRemoval)
	a.handle("POST /v1/projects/{id}/removal", "admin", 200, a.requestRemoval)
	a.handle("GET /v1/projects/{id}/offboarding-preview", "admin", 200, offboardingPreview)
	a.handle("POST /v1/projects/{id}/policy", "admin", 200, publishPolicy)
	a.handle("POST /v1/projects", "admin", 201, createProject)
	a.handle("GET /v1/projects/{id}/runs", "read", 200, runs)
	a.handle("POST /v1/projects/{id}/runs", "execute", 202, a.createRun)
	a.handle("GET /v1/runs/{id}", "read", 200, getRun)
	a.handle("GET /v1/runs/{id}/findings", "evidence", 200, findings)
	a.handle("GET /v1/findings/{id}", "evidence", 200, getFinding)
	a.handle("GET /v1/findings/{id}/decisions", "evidence", 200, decisions)
	a.handle("POST /v1/findings/{id}/decisions", "review", 201, decide)
	a.handle("GET /v1/runs/{id}/report", "evidence", 200, report)
	a.handle("GET /v1/runs/{id}/manifest", "evidence", 200, manifest)
	a.handle("GET /v1/runs/{id}/retention-hold", "admin", 200, getHold)
	a.handle("POST /v1/runs/{id}/retention-hold", "admin", 200, changeHold)
	a.handle("GET /v1/runs/{id}/progress", "evidence", 200, progress)
	a.handle("GET /v1/runs/{id}/events", "read", 200, events)
	a.handle("POST /v1/runs/{id}/retry", "execute", 202, a.linked(false))
	a.handle("POST /v1/findings/{id}/replay", "execute", 202, a.linked(true))
	a.handle("POST /v1/runs/{id}/cancel", "execute", 200, cancel)
	a.handle("GET /v1/organizations/{id}/usage", "read", 200, usage)
	a.handle("GET /v1/organizations/{id}/members", "admin", 200, members)
	a.handle("POST /v1/organizations/{id}/members/role", "admin", 200, changeRole)
	a.handle("POST /v1/organizations/{id}/members/remove", "admin", 204, removeMember)
	a.handle("GET /v1/organizations/{id}/invitations", "admin", 200, teamInvitations)
	a.handle("POST /v1/organizations/{id}/invitations", "admin", 201, createInvitation)
	a.handle("GET /v1/invitations", "", 200, myInvitations)
	a.handle("POST /v1/invitations/{id}/accept", "", 204, acceptInvitation)
	a.handle("POST /v1/invitations/{id}/revoke", "admin", 204, revokeInvitation)
	a.handle("POST /v1/integrations/github/deliveries/{id}/reconcile", "admin", 204, reconcileCheck)
	a.handle("GET /v1/organizations/{id}/audit", "admin", 200, audit)
	a.handle("GET /v1/organizations/{id}/retention", "admin", 200, retention)
	a.handle("GET /v1/organizations/{id}/offboarding-preview", "admin", 200, organizationPreview)
	return a, nil
}
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Request-ID", token()[:20])
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Vary", "Origin")
	origin := r.Header.Get("Origin")
	if r.Host != "127.0.0.1:8080" || (origin != "" && origin != a.origin) {
		fail(w, denied)
		return
	}
	if origin == a.origin {
		w.Header().Set("Access-Control-Expose-Headers", "Retry-After")
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Organization-ID, X-BranchMind, Idempotency-Key, Last-Event-ID")
	}
	if !a.limits.inbound(r) {
		fail(w, throttle)
		return
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Max-Age", "300")
		w.WriteHeader(204)
		return
	}
	isHook := r.Method == "POST" && r.URL.Path == hookPath && r.URL.RawPath == ""
	if !isHook && r.Method != "GET" && r.Method != "HEAD" && (origin != a.origin || r.Header.Get("X-BranchMind") != "1") {
		fail(w, denied)
		return
	}
	ctx, stop := context.WithTimeout(r.Context(), 5*time.Second)
	defer stop()
	if !isHook {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
	}
	a.mux.ServeHTTP(w, r.WithContext(ctx))
}
func authorized(role, permission string) bool {
	if permission == "review" {
		return role == "owner" || role == "admin" || role == "reviewer"
	}
	if permission == "evidence" {
		return role == "owner" || role == "admin" || role == "engineer" || role == "reviewer"
	}
	switch role {
	case "owner", "admin":
		return permission == "read" || permission == "execute" || permission == "admin"
	case "engineer":
		return permission == "read" || permission == "execute"
	case "viewer", "reviewer":
		return permission == "read"
	}
	return false
}
func (a *API) handle(path, permission string, status int, h handler) {
	a.mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var data any
		err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
			digest, ok := cookieHash(r)
			if !ok {
				return unauth
			}
			s := scope{tx: tx, org: r.Header.Get("X-Organization-ID")}
			err := tx.QueryRow(ctx, `UPDATE sessions SET idle_until=least(expires_at,now()+interval '30 minutes')
       WHERE digest=$1 AND revoked_at IS NULL AND now()<idle_until AND now()<expires_at RETURNING user_id`, digest).Scan(&s.actor)
			if errors.Is(err, pgx.ErrNoRows) {
				return unauth
			}
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "SELECT set_config('bm.actor',$1,true)", s.actor); err != nil {
				return err
			}
			if permission != "" {
				if !uuid.MatchString(s.org) {
					return invalid
				}
				err = tx.QueryRow(ctx, "SELECT role FROM memberships WHERE org_id=$1 AND user_id=$2", s.org, s.actor).Scan(&s.role)
				if err != nil {
					return err
				}
				if !authorized(s.role, permission) {
					return denied
				}
				if _, err = tx.Exec(ctx, "SELECT set_config('bm.org',$1,true)", s.org); err != nil {
					return err
				}
			}
			tenant := ""
			if permission != "" {
				tenant = s.org
			}
			if !a.limits.authenticated(s.actor, tenant, path) {
				return throttle
			}
			if id := r.PathValue("id"); id != "" && !uuid.MatchString(id) {
				return invalid
			}
			data, err = h(ctx, s, r)
			return err
		})
		if err != nil {
			fail(w, err)
			return
		}
		if ref, ok := data.(evidenceRef); ok {
			ref.respond(w, status)
			return
		}
		if batch, ok := data.(eventPage); ok && r.Header.Get("Accept") == "text/event-stream" {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, e := range batch.Items {
				b, _ := json.Marshal(e)
				if _, err = fmt.Fprintf(w, "id: %d\nevent: run\ndata: %s\n\n", e.Seq, b); err != nil {
					return
				}
			}
			fmt.Fprint(w, "retry: 2000\n\n")
			return
		}
		write(w, status, data)
	})
}
