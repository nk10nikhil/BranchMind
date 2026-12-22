package identity

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

const (
	bindCookie    = "__Host-bm-challenge"
	sessionCookie = "__Host-bm-session"
	startPath     = "/signin/start"
	refreshPath   = "/signin/refresh"
	endPath       = "/signin/logout"
)

// Browser is an isolated synthetic handler. It is never mounted by the
// loopback API. Only a preconfigured test transport can contact the issuer.
type Browser struct {
	flow      *Flow
	db        *pgxpool.Pool
	callback  *url.URL
	mu        sync.Mutex
	reset     time.Time
	count     int
	exchanges map[[32]byte]context.CancelFunc
}

func NewBrowser(f *Flow, db *pgxpool.Pool) (*Browser, error) {
	if os.Getenv("BM_ENV") != "local" || f == nil || db == nil || db.Config().ConnConfig.User != "bm_api" {
		return nil, ErrDenied
	}
	u, err := url.Parse(f.config.RedirectURL)
	if err != nil || u.Path == startPath || u.Path == endPath || u.Path == refreshPath {
		return nil, ErrDenied
	}
	return &Browser{flow: f, db: db, callback: u}, nil
}

// Bound total sign-in work without retaining IP addresses or user input.
func (b *Browser) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.flow.now()
	if !now.Before(b.reset) {
		b.reset = now.Add(time.Minute)
		b.count = 0
	}
	if b.count >= 120 {
		return false
	}
	b.count++
	return true
}

// Register before consuming the challenge so that a concurrent logout
// either discards the pending state or cancels the ongoing exchange.
func (b *Browser) exchange(ctx context.Context, binding string, q url.Values, old []byte) (string, error) {
	if len(binding) != 43 {
		return "", ErrDenied
	}
	key := sha256.Sum256([]byte(binding))
	b.mu.Lock()
	if b.exchanges == nil {
		b.exchanges = make(map[[32]byte]context.CancelFunc)
	}
	if b.exchanges[key] != nil || len(b.exchanges) >= 32 {
		b.mu.Unlock()
		return "", ErrDenied
	}
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	b.exchanges[key] = stop
	b.mu.Unlock()
	defer func() {
		stop()
		b.mu.Lock()
		delete(b.exchanges, key)
		b.mu.Unlock()
	}()
	p, err := b.flow.Complete(ctx, b.callback.String(), binding, q)
	if err != nil || ctx.Err() != nil {
		return "", ErrDenied
	}
	return b.rotate(ctx, p, old)
}

func (b *Browser) discard(binding string) {
	b.flow.discard(binding)
	b.mu.Lock()
	defer b.mu.Unlock()
	if stop := b.exchanges[sha256.Sum256([]byte(binding))]; stop != nil {
		stop()
	}
}

func cookie(w http.ResponseWriter, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: seconds, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func (b *Browser) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	if !b.request(w, r) {
		w.WriteHeader(http.StatusForbidden)
	}
}

func (b *Browser) request(w http.ResponseWriter, r *http.Request) bool {
	u := r.URL
	if r.TLS == nil || r.Host != b.callback.Host || u.Host != "" && u.Host != r.Host ||
		u.Scheme != "" && u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.RawPath != "" || u.Fragment != "" ||
		u.ForceQuery || len(u.RawQuery) > 4096 || r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.Context().Err() != nil {
		return false
	}
	previous := r.CookiesNamed(sessionCookie)
	if len(previous) > 1 || len(previous) == 1 && len(previous[0].Value) != 43 {
		return false
	}
	var old []byte
	if len(previous) == 1 {
		old = sessionDigest(previous[0].Value)
	}
	if u.Path == b.callback.Path && r.Method == http.MethodGet {
		bindings := r.CookiesNamed(bindCookie)
		if len(bindings) != 1 || !b.allow() {
			return false
		}
		cookie(w, bindCookie, "", -1)
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return false
		}
		raw, err := b.exchange(r.Context(), bindings[0].Value, q, old)
		if err != nil {
			return false
		}
		cookie(w, sessionCookie, raw, 28800)
		w.Header().Set("Location", "/")
		w.WriteHeader(http.StatusSeeOther)
		return true
	}
	origins := r.Header.Values("Origin")
	if r.Method != http.MethodPost || u.RawQuery != "" || len(origins) != 1 || origins[0] != "https://"+r.Host {
		return false
	}
	if u.Path == startPath || u.Path == endPath {
		bindings := r.CookiesNamed(bindCookie)
		if len(bindings) > 1 {
			return false
		}
		if len(bindings) == 1 {
			b.discard(bindings[0].Value)
		}
	}
	switch u.Path {
	case startPath:
		if !b.allow() {
			return false
		}
		ch, err := b.flow.Begin(true)
		if err != nil {
			return false
		}
		cookie(w, bindCookie, ch.Binding, int(lifetime/time.Second))
		w.Header().Set("Location", ch.URL)
		w.WriteHeader(http.StatusSeeOther)
	case refreshPath:
		if old == nil || !b.allow() {
			return false
		}
		tag, err := b.db.Exec(r.Context(), `UPDATE sessions SET idle_until=least(expires_at,statement_timestamp()+interval '30 minutes')
    WHERE digest=$1 AND revoked_at IS NULL AND statement_timestamp()<idle_until AND statement_timestamp()<expires_at`, old)
		if err != nil || tag.RowsAffected() != 1 {
			return false
		}
		w.WriteHeader(http.StatusNoContent)
	case endPath:
		if old != nil {
			if _, err := b.db.Exec(r.Context(), "UPDATE sessions SET revoked_at=statement_timestamp() WHERE digest=$1 AND revoked_at IS NULL", old); err != nil {
				return false
			}
		}
		cookie(w, sessionCookie, "", -1)
		cookie(w, bindCookie, "", -1)
		w.WriteHeader(http.StatusNoContent)
	default:
		return false
	}
	return true
}

// A token from either login surface must be unusable on the other.
func sessionDigest(raw string) []byte {
	digest := sha256.Sum256([]byte("oidc\x00" + raw))
	return digest[:]
}

func (b *Browser) rotate(ctx context.Context, p Principal, old []byte) (string, error) {
	raw := oauth2.GenerateVerifier()
	err := pgx.BeginFunc(ctx, b.db, func(tx pgx.Tx) error {
		var actor string
		if err := tx.QueryRow(ctx, "SELECT user_id FROM identities WHERE issuer=$1 AND subject=$2", p.Issuer, p.Subject).Scan(&actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('bm.actor',$1,true)", actor); err != nil {
			return err
		}
		if old != nil {
			if _, err := tx.Exec(ctx, "UPDATE sessions SET revoked_at=statement_timestamp() WHERE digest=$1 AND revoked_at IS NULL", old); err != nil {
				return err
			}
		}
		// This test profile requires recent MFA for every role. Check freshness
		// again at insertion and retain the provider time for later step-up checks.
		if !p.RecentMFA(b.flow.now()) {
			return ErrDenied
		}
		tag, err := tx.Exec(ctx, `INSERT INTO sessions(digest,user_id,idle_until,expires_at,authenticated_at)
  SELECT $1,$2,statement_timestamp()+interval '30 minutes',statement_timestamp()+interval '8 hours',$3
  WHERE EXISTS (SELECT FROM memberships WHERE user_id=$2)
    AND $3::timestamptz>statement_timestamp()-interval '5 minutes' AND $3<=statement_timestamp()`, sessionDigest(raw), actor, p.authenticated)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrDenied
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return raw, nil
}
