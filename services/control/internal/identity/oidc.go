// Package identity exercises an OIDC authorization code flow against a synthetic
// provider. No live discovery or public routes are enabled.
package identity

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

var ErrDenied = errors.New("sign-in rejected")
var subject = regexp.MustCompile(`^[\x21-\x7e]{1,255}$`)
var code = regexp.MustCompile(`^[\x21-\x7e]+$`)

const lifetime = 3 * time.Minute
const recent = 5 * time.Minute

type Config struct {
	Issuer, AuthorizeURL, TokenURL, KeysURL string
	ClientID, ClientSecret, Callback        string
	AllowedCallbacks                        []string
}

type Principal struct {
	Issuer, Subject string
	mfa             bool
	authenticated   time.Time
}

// RecentMFA supplements a server-side role check. The caller must check this
// again for privileged operations and never assign roles from provider claims.
func (p Principal) RecentMFA(now time.Time) bool {
	age := now.Sub(p.authenticated)
	return p.mfa && age >= 0 && age < recent
}

type Challenge struct {
	URL     string
	Binding string // server-generated browser cookie, never part of the URL
}
type attempt struct {
	binding         [32]byte
	nonce, verifier string
	created         time.Time
	admin           bool
}

type Flow struct {
	issuer   string
	config   oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
	now      func() time.Time
	mu       sync.Mutex
	pending  map[[32]byte]attempt
}

func New(cfg Config, rt http.RoundTripper) (*Flow, error) {
	if rt == nil || !cfg.valid() {
		return nil, ErrDenied
	}
	flow := &Flow{
		issuer: cfg.Issuer,
		config: oauth2.Config{
			ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret,
			Endpoint:    oauth2.Endpoint{AuthURL: cfg.AuthorizeURL, TokenURL: cfg.TokenURL, AuthStyle: oauth2.AuthStyleInHeader},
			RedirectURL: cfg.Callback, Scopes: []string{oidc.ScopeOpenID},
		},
		now:     time.Now,
		pending: make(map[[32]byte]attempt),
		client: &http.Client{Transport: restricted{rt, cfg.TokenURL, cfg.KeysURL}, Timeout: 4 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return ErrDenied }},
	}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), flow.client), cfg.KeysURL)
	flow.verifier = oidc.NewVerifier(cfg.Issuer, keys, &oidc.Config{
		ClientID: cfg.ClientID, SupportedSigningAlgs: []string{oidc.RS256}, Now: func() time.Time { return flow.now() },
	})
	return flow, nil
}

func (f *Flow) Begin(admin bool) (Challenge, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	for digest, a := range f.pending {
		if now.Sub(a.created) >= lifetime {
			delete(f.pending, digest)
		}
	}
	if len(f.pending) >= 256 {
		return Challenge{}, ErrDenied
	}
	// Generate independent high-entropy values for the cookie, state, nonce and PKCE.
	state, binding := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	a := attempt{binding: sha256.Sum256([]byte(binding)), nonce: oauth2.GenerateVerifier(), verifier: oauth2.GenerateVerifier(), created: now, admin: admin}
	f.pending[sha256.Sum256([]byte(state+binding))] = a
	options := []oauth2.AuthCodeOption{oidc.Nonce(a.nonce), oauth2.S256ChallengeOption(a.verifier)}
	if admin {
		options = append(options, oauth2.SetAuthURLParam("prompt", "login"), oauth2.SetAuthURLParam("max_age", "300"))
	}
	return Challenge{URL: f.config.AuthCodeURL(state, options...), Binding: binding}, nil
}

// A new sign-in replaces the previous browser challenge. Logout must
// invalidate it even if the browser restores a discarded cookie.
func (f *Flow) discard(binding string) {
	if len(binding) != 43 {
		return
	}
	match := sha256.Sum256([]byte(binding))
	f.mu.Lock()
	defer f.mu.Unlock()
	for digest, a := range f.pending {
		if a.binding == match {
			delete(f.pending, digest)
		}
	}
}

func (f *Flow) consume(binding, state string) (attempt, bool) {
	if len(binding) != 43 || len(state) != 43 {
		return attempt{}, false
	}
	digest := sha256.Sum256([]byte(state + binding))
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.pending[digest]
	delete(f.pending, digest)
	age := f.now().Sub(a.created)
	return a, ok && age >= 0 && age < lifetime
}

// Complete consumes the matching browser-bound state before any provider call.
// Failed exchanges never return provider error bodies, tokens or user claims.
func (f *Flow) Complete(ctx context.Context, callback, binding string, q url.Values) (Principal, error) {
	if ctx.Err() != nil || callback != f.config.RedirectURL || len(q["state"]) != 1 {
		return Principal{}, ErrDenied
	}
	a, ok := f.consume(binding, q.Get("state"))
	if !ok || len(q["code"]) != 1 || len(q.Get("code")) > 2048 || !code.MatchString(q.Get("code")) || len(q) > 3 {
		return Principal{}, ErrDenied
	}
	for k := range q {
		if k != "state" && k != "code" && k != "iss" {
			return Principal{}, ErrDenied
		}
	}
	if q.Has("iss") && (len(q["iss"]) != 1 || q.Get("iss") != f.issuer) {
		return Principal{}, ErrDenied
	}
	ctx, stop := context.WithTimeout(oidc.ClientContext(ctx, f.client), 7*time.Second)
	defer stop()
	result, err := f.config.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(a.verifier))
	if err != nil {
		return Principal{}, ErrDenied
	}
	raw, ok := result.Extra("id_token").(string)
	if !ok || len(raw) > 16384 {
		return Principal{}, ErrDenied
	}
	id, err := f.verifier.Verify(ctx, raw)
	if err != nil || ctx.Err() != nil || id.Issuer != f.issuer || len(id.Audience) != 1 || id.Audience[0] != f.config.ClientID ||
		!subject.MatchString(id.Subject) || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(a.nonce)) != 1 {
		return Principal{}, ErrDenied
	}
	if id.AccessTokenHash != "" && id.VerifyAccessToken(result.AccessToken) != nil {
		return Principal{}, ErrDenied
	}
	var claims struct {
		Party     *string  `json:"azp"`
		Auth      int64    `json:"auth_time"`
		Methods   []string `json:"amr"`
		NotBefore int64    `json:"nbf"`
	}
	now := f.now()
	if id.Claims(&claims) != nil || claims.Party != nil && *claims.Party != f.config.ClientID ||
		!now.Before(id.Expiry) || now.Sub(a.created) >= lifetime || now.Before(a.created) ||
		id.IssuedAt.After(now) || id.IssuedAt.Before(a.created.Truncate(time.Second)) ||
		claims.NotBefore > now.Unix() || claims.Auth > id.IssuedAt.Unix() {
		return Principal{}, ErrDenied
	}
	p := Principal{Issuer: id.Issuer, Subject: id.Subject, authenticated: time.Unix(claims.Auth, 0), mfa: claims.Auth > 0 && slices.Contains(claims.Methods, "mfa")}
	if a.admin && !p.RecentMFA(now) {
		return Principal{}, ErrDenied
	}
	return p, nil
}
