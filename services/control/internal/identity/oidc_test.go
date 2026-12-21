package identity

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
)

const issuer = "https://id.example.test"
const callback = "https://app.example.test/signin/callback"

type fakeIdentity struct {
	t          *testing.T
	config     Config
	key        *rsa.PrivateKey
	query      url.Values
	now        time.Time
	change     func(jwt.MapClaims)
	signing    *rsa.PrivateKey
	tokenCalls atomic.Int32
	mode       string
}

func (f *fakeIdentity) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	result := func(data any) (*http.Response, error) {
		b, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	}
	switch req.Method + " " + req.URL.String() {
	case "GET " + issuer + "/keys":
		if req.Header.Get("Authorization") != "" {
			f.t.Error("credential on key lookup")
		}
		return result(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.key.PublicKey, KeyID: "one", Algorithm: "RS256", Use: "sig"}}})
	case "POST " + issuer + "/token":
		f.tokenCalls.Add(1)
		client, secret, ok := req.BasicAuth()
		if !ok || client != f.config.ClientID || secret != f.config.ClientSecret {
			f.t.Error("missing confidential client authentication")
		}
		if err := req.ParseForm(); err != nil {
			return nil, err
		}
		verifier := req.Form.Get("code_verifier")
		sum := sha256.Sum256([]byte(verifier))
		if len(verifier) < 43 || base64.RawURLEncoding.EncodeToString(sum[:]) != f.query.Get("code_challenge") || req.Form.Get("redirect_uri") != callback || req.Form.Get("grant_type") != "authorization_code" || req.Form.Get("code") != "issued-code" {
			f.t.Error("invalid PKCE exchange")
			return nil, errors.New("invalid exchange")
		}
		switch f.mode {
		case "redirect":
			return &http.Response{StatusCode: 307, Header: http.Header{"Location": []string{issuer + "/other"}}, Body: http.NoBody}, nil
		case "bad MIME":
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/html"}}, Body: http.NoBody}, nil
		case "oversize":
			return result(strings.Repeat("x", 256<<10))
		case "transport":
			return nil, errors.New(f.config.ClientSecret)
		case "missing":
			return result(map[string]string{"access_token": "synthetic"})
		}
		claims := jwt.MapClaims{"iss": issuer, "sub": "subject-17", "aud": f.config.ClientID, "iat": f.now.Unix(), "exp": f.now.Add(10 * time.Minute).Unix(), "auth_time": f.now.Unix(), "amr": []string{"mfa"}, "nonce": f.query.Get("nonce")}
		if f.change != nil {
			f.change(claims)
		}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "one"
		raw, err := token.SignedString(f.signing)
		if err != nil {
			return nil, err
		}
		return result(map[string]string{"id_token": raw, "access_token": "synthetic", "token_type": "Bearer"})
	default:
		f.t.Error("unapproved request")
		return nil, errors.New("unapproved request")
	}
}
func login(t *testing.T, key *rsa.PrivateKey, admin bool) (*Flow, *fakeIdentity, Challenge, url.Values) {
	t.Helper()
	config := Config{Issuer: issuer, ClientID: "client", ClientSecret: base64.RawURLEncoding.EncodeToString(randomSecret()), Callback: callback, AllowedCallbacks: []string{callback}, AuthorizeURL: issuer + "/authorize", TokenURL: issuer + "/token", KeysURL: issuer + "/keys"}
	f := &fakeIdentity{t: t, config: config, key: key, signing: key, now: time.Now().UTC().Truncate(time.Second)}
	flow, err := New(config, f)
	if err != nil {
		t.Fatal(err)
	}
	flow.now = func() time.Time { return f.now }
	ch, err := flow.Begin(admin)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(ch.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "https" || u.Host != "id.example.test" || u.Path != "/authorize" || q.Get("response_type") != "code" || q.Get("client_id") != config.ClientID || q.Get("scope") != "openid" || q.Get("redirect_uri") != callback || q.Get("code_challenge_method") != "S256" ||
		len(q.Get("code_challenge")) != 43 || len(q.Get("nonce")) != 43 || len(q.Get("state")) != 43 || len(ch.Binding) != 43 || strings.Contains(ch.URL, ch.Binding) || strings.Contains(ch.URL, config.ClientSecret) {
		t.Fatal("unsafe authorization request")
	}
	if admin && (q.Get("max_age") != "300" || q.Get("prompt") != "login") {
		t.Fatal("admin reauthentication missing")
	}
	f.query = q
	return flow, f, ch, url.Values{"code": {"issued-code"}, "state": {q.Get("state")}, "iss": {issuer}}
}
func randomSecret() []byte { b := make([]byte, 32); rand.Read(b); return b }
func key(t *testing.T) *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}
func TestCodePKCEAndSingleConsumption(t *testing.T) {
	flow, f, ch, query := login(t, key(t), true)
	done := make(chan error, 16)
	for range 16 {
		go func() {
			id, err := flow.Complete(t.Context(), callback, ch.Binding, query)
			if err == nil {
				if id.Issuer != issuer || id.Subject != "subject-17" || !id.RecentMFA(f.now) || id.RecentMFA(f.now.Add(301*time.Second)) {
					t.Error("wrong principal or MFA lifetime")
				}
			}
			done <- err
		}()
	}
	successes := 0
	for range 16 {
		if err := <-done; err == nil {
			successes++
		} else if !errors.Is(err, ErrDenied) {
			t.Error("unexpected error")
		}
	}
	if successes != 1 || f.tokenCalls.Load() != 1 {
		t.Fatal("state was reusable")
	}
}
func TestRejectInvalidTokenOrProvider(t *testing.T) {
	good, other := key(t), key(t)
	for _, mode := range []string{"issuer", "audience", "multiple", "party", "exp", "missing iat", "future", "future nbf", "stale auth", "no mfa", "nonce", "empty subject", "control char", "long subject", "hash", "forged", "redirect", "oversize", "transport", "missing", "bad MIME"} {
		t.Run(mode, func(t *testing.T) {
			flow, f, ch, q := login(t, good, true)
			f.mode = mode
			if mode == "forged" {
				f.signing = other
			}
			f.change = func(c jwt.MapClaims) {
				switch mode {
				case "issuer":
					c["iss"] = issuer + "/other"
				case "audience":
					c["aud"] = "different"
				case "multiple":
					c["aud"] = []string{f.config.ClientID, "another"}
				case "party":
					c["azp"] = "someone"
				case "exp":
					c["exp"] = f.now.Unix()
				case "missing iat":
					delete(c, "iat")
				case "future":
					c["iat"] = f.now.Add(time.Hour).Unix()
				case "future nbf":
					c["nbf"] = f.now.Add(time.Minute).Unix()
				case "stale auth":
					c["auth_time"] = f.now.Add(-301 * time.Second).Unix()
				case "no mfa":
					c["amr"] = []string{"pwd"}
				case "nonce":
					c["nonce"] = "mismatch"
				case "empty subject":
					c["sub"] = ""
				case "control char":
					c["sub"] = "actor\n"
				case "long subject":
					c["sub"] = strings.Repeat("x", 256)
				case "hash":
					c["at_hash"] = "bad"
				}
			}
			for range 2 {
				if _, err := flow.Complete(t.Context(), callback, ch.Binding, q); err != ErrDenied {
					t.Fatal("expected sanitized rejection")
				}
			}
			if f.tokenCalls.Load() != 1 {
				t.Fatal("failed callback was replayed")
			}
		})
	}
}
func TestNoProviderCallsOnInvalidBrowserState(t *testing.T) {
	k := key(t)
	for _, mode := range []string{"wrong cookie", "state", "short state", "issuer", "parameter collision", "callback", "expired", "denied", "cancelled", "long code", "empty code"} {
		t.Run(mode, func(t *testing.T) {
			flow, f, ch, q := login(t, k, false)
			endpoint := callback
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			switch mode {
			case "short state":
				q.Set("state", "short")
			case "long code":
				q.Set("code", strings.Repeat("a", 2049))
			case "empty code":
				q.Set("code", "")
			case "wrong cookie":
				ch.Binding = strings.Repeat("a", 43)
			case "state":
				q.Set("state", strings.Repeat("b", 43))
			case "issuer":
				q.Set("iss", issuer+"/wrong")
			case "parameter collision":
				q.Add("code", "ignored")
			case "callback":
				endpoint += "/"
			case "expired":
				f.now = f.now.Add(3 * time.Minute)
			case "denied":
				q.Set("error", "access_denied")
			case "cancelled":
				stop()
			}
			if _, err := flow.Complete(ctx, endpoint, ch.Binding, q); err != ErrDenied || f.tokenCalls.Load() != 0 {
				t.Fatal("invalid callback accepted")
			}
		})
	}
}
func TestProviderRestrictionsAndCapacity(t *testing.T) {
	flow, f, ch, q := login(t, key(t), false)
	for _, change := range []func(*Config){
		func(c *Config) { c.Issuer = "http://id.example.test" },
		func(c *Config) { c.Callback += "/" },
		func(c *Config) { c.AllowedCallbacks = nil },
		func(c *Config) { c.TokenURL = "https://example.test/token" },
		func(c *Config) { c.KeysURL = issuer + "/keys?x" },
		func(c *Config) { c.AuthorizeURL = "https://id.example.test@evil.test/auth" },
		func(c *Config) { c.ClientSecret = "" },
	} {
		c := f.config
		change(&c)
		if _, err := New(c, f); err != ErrDenied {
			t.Fatal("unsafe configuration accepted")
		}
	}
	if _, err := New(f.config, nil); err != ErrDenied {
		t.Fatal("accepted implicit transport")
	}
	f.change = func(c jwt.MapClaims) { delete(c, "amr"); delete(c, "auth_time") }
	id, err := flow.Complete(t.Context(), callback, ch.Binding, q)
	if err != nil || id.RecentMFA(f.now) {
		t.Fatal("ordinary login or MFA classification failed")
	}
	for range 256 {
		if _, err = flow.Begin(false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = flow.Begin(false); err != ErrDenied {
		t.Fatal("auth state growth unbounded")
	}
	f.now = f.now.Add(3 * time.Minute)
	if _, err = flow.Begin(false); err != nil {
		t.Fatal("expired state retained")
	}
}

func TestRejectUnapprovedTransport(t *testing.T) {
	flow, _, _, _ := login(t, key(t), false)
	for _, target := range []string{issuer + "/authorize", issuer + "/keys", "https://other.example.test/token"} {
		req, err := http.NewRequestWithContext(t.Context(), "POST", target, strings.NewReader("fake"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = flow.client.Do(req); !errors.Is(err, ErrDenied) {
			t.Fatal("unexpected transport path")
		}
	}
}
