package identity

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
)

const appOrigin = "https://app.example.test"

func browserRequest(method, target string, cookies ...*http.Cookie) *http.Request {
	r := httptest.NewRequest(method, target, nil)
	if method == "POST" {
		r.Header.Set("Origin", appOrigin)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	return r
}

func (b *Browser) checkResponse(t *testing.T, r *http.Request, status int) *http.Response {
	t.Helper()
	w := httptest.NewRecorder()
	b.ServeHTTP(w, r)
	if w.Code != status || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("unexpected browser response %d, expected %d", w.Code, status)
	}
	if status == 403 && w.Header().Get("Location") != "" {
		t.Fatal("redirect on denial")
	}
	for _, c := range w.Result().Cookies() {
		if !c.HttpOnly || !c.Secure || c.Domain != "" || c.Path != "/" || c.SameSite != http.SameSiteLaxMode {
			t.Fatal("unsafe cookie")
		}
		if status == 403 && c.MaxAge >= 0 {
			t.Fatal("issued cookie on denial")
		}
	}
	return w.Result()
}

func TestBrowserBoundary(t *testing.T) {
	flow, f, ch, q := login(t, key(t), true)
	u, _ := url.Parse(callback)
	b := &Browser{flow: flow, callback: u}
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.TLS = nil },
		func(r *http.Request) { r.Header.Add("Origin", appOrigin) },
		func(r *http.Request) { r.Header.Del("Origin") },
		func(r *http.Request) { r.Header.Set("Origin", issuer) },
		func(r *http.Request) { r.URL.RawQuery = "to=external" },
		func(r *http.Request) { r.Method = "GET" },
	} {
		r := browserRequest("POST", appOrigin+startPath)
		change(r)
		b.checkResponse(t, r, 403)
	}
	c := &http.Cookie{Name: bindCookie, Value: ch.Binding}
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.TLS = nil },
		func(r *http.Request) { r.Host = "other.test" },
		func(r *http.Request) { r.URL.RawPath = "/signin/%63allback" },
		func(r *http.Request) { r.ContentLength = 1 },
		func(r *http.Request) { r.TransferEncoding = []string{"chunked"} },
		func(r *http.Request) { r.URL.RawQuery += "&bad=%zz" },
		func(r *http.Request) { r.URL.RawQuery += "&bad=x;y" },
		func(r *http.Request) { r.URL.RawQuery += strings.Repeat("a", 4097) },
		func(r *http.Request) { r.Header.Del("Cookie") },
		func(r *http.Request) { r.AddCookie(c) },
		func(r *http.Request) { r.URL.RawQuery += "&state=x" },
		func(r *http.Request) { r.URL.RawQuery += "&code=x" },
	} {
		r := browserRequest("GET", callback+"?"+q.Encode(), c)
		change(r)
		b.checkResponse(t, r, 403)
	}
	if f.tokenCalls.Load() != 0 {
		t.Fatal("contacted provider for malformed request")
	}
	b.count = 119
	b.checkResponse(t, browserRequest("POST", appOrigin+startPath), 303)
	b.checkResponse(t, browserRequest("POST", appOrigin+startPath), 403)
	f.now = f.now.Add(time.Minute)
	b.checkResponse(t, browserRequest("POST", appOrigin+startPath), 303)
}

func TestBrowserSessions(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires make test-control")
	}
	ctx := t.Context()
	db, err := database.Pool(ctx, "bm_api")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	admin, err := database.Pool(ctx, "bm_migrate")
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	flow, f, _, _ := login(t, key(t), true)
	t.Setenv("BM_ENV", "production")
	if _, err := NewBrowser(flow, db); err == nil {
		t.Fatal("production enabled")
	}
	t.Setenv("BM_ENV", "local")
	if _, err := NewBrowser(flow, admin); err == nil {
		t.Fatal("accepted administrative pool")
	}
	b, err := NewBrowser(flow, db)
	if err != nil {
		t.Fatal(err)
	}
	var old *http.Cookie
	finish := func(status int) {
		t.Helper()
		start := b.checkResponse(t, browserRequest("POST", appOrigin+startPath), 303)
		cookies := start.Cookies()
		if len(cookies) != 1 || cookies[0].Name != bindCookie || cookies[0].MaxAge != 180 {
			t.Fatal("bad binding")
		}
		location, err := start.Location()
		if err != nil || location.Host != "id.example.test" || strings.Contains(location.String(), cookies[0].Value) {
			t.Fatal("unsafe login redirect")
		}
		f.query = location.Query()
		if f.query.Get("prompt") != "login" {
			t.Fatal("no reauthentication")
		}
		if old != nil {
			cookies = append(cookies, old)
		}
		r := browserRequest("GET", callback+"?code=issued-code&state="+f.query.Get("state"), cookies...)
		res := b.checkResponse(t, r, status)
		cs := res.Cookies()
		if len(cs) < 1 || cs[0].Name != bindCookie || cs[0].MaxAge >= 0 {
			t.Fatal("binding retained")
		}
		if status == 303 {
			if len(cs) != 2 || cs[1].Name != sessionCookie || cs[1].MaxAge != 28800 || len(cs[1].Value) != 43 || res.Header.Get("Location") != "/" {
				t.Fatal("invalid session response")
			}
			old = cs[1]
		}
		calls := f.tokenCalls.Load()
		b.checkResponse(t, r, 403)
		if f.tokenCalls.Load() != calls {
			t.Fatal("retried consumed callback")
		}
	}
	f.change = func(c jwt.MapClaims) { c["email"] = "alice"; c["sub"] = "alice" }
	finish(403)
	if _, err := admin.Exec(ctx, `INSERT INTO identities SELECT $1,'subject-17',id FROM users WHERE name='alice' ON CONFLICT DO NOTHING`, issuer); err != nil {
		t.Fatal(err)
	}
	f.change = func(c jwt.MapClaims) { delete(c, "amr") }
	finish(403)
	f.change = func(c jwt.MapClaims) { c["auth_time"] = f.now.Unix() - 60 }
	finish(303)
	first := old
	active := func(c *http.Cookie, want bool) {
		t.Helper()
		plain := sha256.Sum256([]byte(c.Value))
		var correct bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM sessions s JOIN users u ON s.user_id=u.id WHERE
  u.name='alice' AND digest=$1 AND authenticated_at=$2 AND revoked_at IS NULL
  AND expires_at-idle_until=interval '450 minutes') AND NOT EXISTS (SELECT FROM sessions WHERE digest=$3)`, sessionDigest(c.Value), f.now.Add(-time.Minute), plain[:]).Scan(&correct); err != nil || correct != want {
			t.Fatal("wrong session lifetime, scope or revocation", err)
		}
	}
	active(first, true)
	if _, err := admin.Exec(ctx, `INSERT INTO identities SELECT $1,'without-access',id FROM users WHERE name='sam' ON CONFLICT DO NOTHING`, issuer); err != nil {
		t.Fatal(err)
	}
	f.change = func(c jwt.MapClaims) { c["sub"] = "without-access" }
	finish(403)
	active(first, true)
	f.change = func(c jwt.MapClaims) { c["auth_time"] = f.now.Unix() - 60 }
	finish(303)
	active(first, false)
	active(old, true)
	r := browserRequest("POST", appOrigin+endPath, old)
	r.Header.Del("Origin")
	b.checkResponse(t, r, 403)
	active(old, true)
	for range 2 {
		b.checkResponse(t, browserRequest("POST", appOrigin+endPath, old), 204)
	}
	active(old, false)
	refresh := func(c *http.Cookie, status int) {
		b.checkResponse(t, browserRequest("POST", appOrigin+"/signin/refresh", c), status)
	}
	refresh(old, 403)
	finish(303)
	refresh(old, 204)
	refresh(first, 403)
	if _, err := admin.Exec(ctx, "UPDATE sessions SET idle_until=now()-interval '1 second' WHERE digest=$1", sessionDigest(old.Value)); err != nil {
		t.Fatal(err)
	}
	refresh(old, 403)
	finish(303)
	if _, err := admin.Exec(ctx, "UPDATE sessions SET expires_at=now()+interval '1 minute',idle_until=now()+interval '10 seconds' WHERE digest=$1", sessionDigest(old.Value)); err != nil {
		t.Fatal(err)
	}
	refresh(old, 204)
	var capped bool
	if err := db.QueryRow(ctx, "SELECT idle_until=expires_at FROM sessions WHERE digest=$1", sessionDigest(old.Value)).Scan(&capped); err != nil || !capped {
		t.Fatal("session exceeded its absolute lifetime", err)
	}
	start := b.checkResponse(t, browserRequest("POST", appOrigin+startPath), 303)
	location, err := start.Location()
	if err != nil {
		t.Fatal(err)
	}
	f.query = location.Query()
	b.checkResponse(t, browserRequest("POST", appOrigin+endPath, old, start.Cookies()[0]), 204)
	b.checkResponse(t, browserRequest("GET", callback+"?code=issued-code&state="+f.query.Get("state"), start.Cookies()[0]), 403)
	// Simulate a provider response delayed until after logout commits.
	start = b.checkResponse(t, browserRequest("POST", appOrigin+startPath), 303)
	location, err = start.Location()
	if err != nil {
		t.Fatal(err)
	}
	f.query = location.Query()
	f.change = func(jwt.MapClaims) {
		b.checkResponse(t, browserRequest("POST", appOrigin+endPath, start.Cookies()[0]), 204)
	}
	b.checkResponse(t, browserRequest("GET", callback+"?code=issued-code&state="+f.query.Get("state"), start.Cookies()[0]), 403)
}
