package github

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/golang-jwt/jwt/v5"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fakeProvider struct {
	changeCheck                      func(string, map[string]any)
	listing                          any
	losePatch                        bool
	readOnly                         bool
	t                                *testing.T
	key                              *rsa.PrivateKey
	d                                Delivery
	tokens, posts, compares, patches int
	state, conclusion, details       string
	throttle, changed, ambiguous     bool
}

func (*fakeProvider) syntheticChecks() {}

func (f *fakeProvider) checkResponse(method string) map[string]any {
	check := map[string]any{"id": 45, "app": map[string]int{"id": 71}, "name": "BranchMind", "head_sha": f.d.Head, "status": f.state, "external_id": f.d.ID, "conclusion": f.conclusion, "details_url": f.details}
	if f.changeCheck != nil {
		f.changeCheck(method, check)
	}
	return check
}

func (f *fakeProvider) RoundTrip(r *http.Request) (*http.Response, error) {
	t := f.t
	if r.URL.Host != "api.github.com" || r.URL.Scheme != "https" || r.Header.Get("X-GitHub-Api-Version") != "2026-03-10" {
		t.Fatal("unexpected destination")
	}
	response := func(data any) (*http.Response, error) {
		raw, _ := json.Marshal(data)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
	}
	defer r.Body.Close()
	if r.URL.Path == "/app/installations/18/access_tokens" {
		f.tokens++
		tok, err := jwt.Parse(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), func(*jwt.Token) (any, error) { return &f.key.PublicKey, nil }, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer("client"))
		if err != nil || !tok.Valid {
			t.Fatal("JWT verification failed")
		}
		var req struct {
			IDs         []int64 `json:"repository_ids"`
			Permissions map[string]string
		}
		scope := "write"
		if f.readOnly {
			scope = "read"
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&req) != nil || len(req.IDs) != 1 || req.IDs[0] != 23 || req.Permissions["checks"] != scope || req.Permissions["metadata"] != "read" || req.Permissions["pull_requests"] != "read" || len(req.Permissions) != 3 {
			t.Fatal("invalid installation scope")
		}
		return response(map[string]any{"token": "synthetic", "expires_at": time.Now().Add(time.Hour)})
	}
	if f.readOnly && r.Method != http.MethodGet {
		t.Fatal("unexpected mutation during reconciliation")
	}
	if r.Header.Get("Authorization") != "Bearer synthetic" {
		t.Fatal("wrong auth")
	}
	if f.throttle {
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": []string{"83"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /repositories/23":
		return response(map[string]any{"id": 23, "full_name": "test/renamed"})
	case "GET /repos/test/renamed/pulls/4":
		head := f.d.Head
		if f.changed && f.compares > 0 {
			head = strings.Repeat("c", 40)
		}
		ref := func(s string) any { return map[string]any{"repo": map[string]int{"id": 23}, "sha": s} }
		return response(map[string]any{"number": 4, "state": "open", "base": ref(f.d.Base), "head": ref(head)})
	case "GET /repos/test/renamed/commits/" + f.d.Head + "/check-runs":
		if r.URL.Query().Get("app_id") != "71" {
			t.Fatal("missing app ID")
		}
		if f.listing != nil {
			return response(f.listing)
		}
		checks := []any{}
		if f.state != "" {
			checks = append(checks, f.checkResponse("GET"))
		}
		return response(map[string]any{"total_count": len(checks), "check_runs": checks})
	case "POST /repos/test/renamed/check-runs":
		var data map[string]string
		if json.NewDecoder(r.Body).Decode(&data) != nil || data["head_sha"] != f.d.Head || data["external_id"] != f.d.ID || len(data) != 4 {
			t.Fatal("invalid Check payload")
		}
		f.posts++
		f.state = "in_progress"
		if f.ambiguous {
			return nil, fmt.Errorf("synthetic response loss")
		}
		return response(f.checkResponse("POST"))
	case "PATCH /repos/test/renamed/check-runs/45":
		var data map[string]string
		if json.NewDecoder(r.Body).Decode(&data) != nil || data["details_url"] != f.details || len(data) != 2+min(len(f.details), 1) {
			t.Fatal("unexpected disclosure")
		}
		f.patches++
		f.state = data["status"]
		f.conclusion = data["conclusion"]
		if f.losePatch {
			return nil, fmt.Errorf("lost PATCH response")
		}
		return response(f.checkResponse("PATCH"))
	}
	t.Fatal("unplanned request")
	return nil, ErrDenied
}
func (f *fakeProvider) Resolve(_ context.Context, d Delivery) (Preview, Preview, error) {
	return Preview{Installation: 18, Repository: 23, Revision: d.Base, Verified: true}, Preview{Installation: 18, Repository: 23, Revision: d.Head, Verified: true}, nil
}
func TestMockCheckLifecycle(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	d := Delivery{ID: "delivery", Installation: 18, Repository: 23, Number: 4, Action: "synchronize", Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40)}
	for _, scenario := range []string{"complete", "response loss", "force push", "rate limit", "revoked"} {
		t.Run(scenario, func(t *testing.T) {
			f := &fakeProvider{t: t, key: key, d: d, ambiguous: scenario == "response loss", changed: scenario == "force push", throttle: scenario == "rate limit"}
			c, err := NewClient(f, key, "client", 18, 23, 71)
			if err != nil {
				t.Fatal(err)
			}
			var prior intent
			dispatch := func() error {
				return c.dispatch(t.Context(), d, f, func(context.Context, Delivery, Preview, Preview) (Outcome, error) {
					f.compares++
					return Outcome{Verdict: "blocking"}, nil
				}, publication{check: func(context.Context) error { return nil }, prior: prior, record: func(_ context.Context, i intent) error { prior = i; return nil }})
			}
			switch scenario {
			case "rate limit":
				var retry *Retry
				if !errors.As(dispatch(), &retry) || retry.After != 83*time.Second || f.compares != 0 {
					t.Fatal("throttling lost")
				}
				return
			case "force push":
				if !errors.Is(dispatch(), ErrDenied) || f.patches != 0 {
					t.Fatal("wrong head")
				}
				return
			case "revoked":
				c.Revoke()
				if !errors.Is(dispatch(), ErrDenied) || f.tokens != 0 {
					t.Fatal("revocation failed")
				}
				return
			case "response loss":
				if !errors.Is(dispatch(), ErrProvider) {
					t.Fatal("write failure expected")
				}
			}
			for range 2 {
				if err = dispatch(); err != nil {
					t.Fatal(err)
				}
			}
			if f.tokens != 1 || f.compares != 1 || f.posts != 1 || f.patches != 1 || f.conclusion != "failure" || f.state != "completed" {
				t.Fatal("duplicate or invalid publication")
			}
		})
	}
}

func TestAmbiguousCheckListsCannotPublish(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	d := Delivery{ID: firstID, Installation: 18, Repository: 23, Number: 4, Action: "opened", Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40)}
	existing := map[string]any{"app": map[string]int{"id": 71}, "name": "BranchMind", "id": 12, "external_id": firstID, "head_sha": d.Head, "status": "completed"}
	for i, listing := range []any{
		map[string]any{}, map[string]any{"check_runs": []any{}}, map[string]any{"total_count": 0}, map[string]any{"total_count": 0, "check_runs": nil}, map[string]any{"total_count": 1, "check_runs": []any{map[string]any{}}},
		map[string]any{"total_count": 2, "check_runs": []any{existing, existing}},
		map[string]any{"total_count": 1, "check_runs": []any{existing}},
	} {
		f := &fakeProvider{t: t, key: key, d: d, listing: listing}
		c, err := NewClient(f, key, "client", 18, 23, 71)
		if err != nil {
			t.Fatal(err)
		}
		err = c.dispatch(t.Context(), d, f, func(context.Context, Delivery, Preview, Preview) (Outcome, error) {
			f.compares++
			return Outcome{}, nil
		}, publication{check: func(context.Context) error { return nil }})
		if !errors.Is(err, ErrProvider) || f.posts != 0 || f.patches != 0 || f.compares != 0 {
			t.Errorf("case %d permitted an ambiguous listing; posts=%d", i, f.posts)
		}
	}
}

func TestReconcileJournaledCheck(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	d := Delivery{ID: firstID, Installation: 18, Repository: 23, Number: 4, Action: "opened", Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40)}
	for _, scenario := range []string{"matched", "no journal", "no check", "pending", "duplicate", "wrong ID", "wrong conclusion", "wrong details", "force push", "lost lease", "revoked"} {
		t.Run(scenario, func(t *testing.T) {
			f := &fakeProvider{t: t, key: key, d: d, readOnly: true, state: "completed", conclusion: "failure", details: "https://reports.example.invalid/"}
			c, err := NewClient(f, key, "client", 18, 23, 71)
			if err != nil {
				t.Fatal(err)
			}
			// A fresh, narrowly scoped token is required after expiry, even if
			// the installation also has a valid write token in memory.
			c.read = installationToken{token: "expired", expires: time.Now().Add(-time.Minute)}
			c.write = installationToken{token: "writer", expires: time.Now().Add(time.Hour)}
			fences := 0
			pub := publication{reconcileOnly: true, prior: expected(45, f.conclusion, f.details), check: func(context.Context) error {
				fences++
				if scenario == "lost lease" && fences == 2 {
					return ErrLost
				}
				return nil
			}}
			want, tokens := ErrProvider, 1
			switch scenario {
			case "matched":
				want = nil
			case "no journal":
				pub.prior = intent{}
				tokens = 0
			case "no check":
				f.state = ""
			case "pending":
				f.state = "in_progress"
			case "duplicate":
				v := f.checkResponse("GET")
				f.listing = map[string]any{"total_count": 2, "check_runs": []any{v, v}}
			case "wrong ID":
				pub.prior.ID++
			case "wrong conclusion":
				f.conclusion = "success"
			case "wrong details":
				f.details += "another-run"
			case "force push":
				f.d.Head = strings.Repeat("c", 40)
				want = ErrDenied
			case "lost lease":
				want = ErrLost
			case "revoked":
				c.Revoke()
				want, tokens = ErrDenied, 0
			}
			// Nil resolver, comparison and journal writer enforce read-only behavior.
			err = c.dispatch(t.Context(), d, nil, nil, pub)
			if !errors.Is(err, want) || f.tokens != tokens || f.posts != 0 || f.patches != 0 {
				t.Fatalf("reconcile got %v with %d tokens, want %v with %d tokens", err, f.tokens, want, tokens)
			}
			if want == nil && fences != 2 {
				t.Fatalf("expected initial and final authority checks, got %d", fences)
			}
		})
	}
}

func TestCheckResponseIdentity(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	d := Delivery{ID: firstID, Installation: 18, Repository: 23, Number: 4, Action: "opened", Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40)}
	for _, method := range []string{"GET", "POST", "PATCH"} {
		for _, field := range []string{"app", "name", "head_sha", "external_id", "status"} {
			t.Run(method+"/"+field, func(t *testing.T) {
				f := &fakeProvider{t: t, key: key, d: d}
				if method == "GET" {
					f.state = "in_progress"
				}
				f.changeCheck = func(m string, v map[string]any) {
					if m == method {
						switch field {
						case "app":
							v[field] = map[string]int{"id": 72}
						case "external_id":
							delete(v, field)
						default:
							v[field] = "wrong"
						}
					}
				}
				c, err := NewClient(f, key, "client", 18, 23, 71)
				if err != nil {
					t.Fatal(err)
				}
				err = c.dispatch(t.Context(), d, f, func(context.Context, Delivery, Preview, Preview) (Outcome, error) {
					f.compares++
					return Outcome{Verdict: "blocking"}, nil
				}, publication{check: func(context.Context) error { return nil }, record: func(context.Context, intent) error { return nil }})
				if !errors.Is(err, ErrProvider) || method != "PATCH" && (f.compares != 0 || f.patches != 0) || method == "GET" && f.posts != 0 {
					t.Fatal("accepted mismatched Check metadata", err, f.posts, f.compares, f.patches)
				}
			})
		}
	}
}

func TestExpiredFixturePublicationFences(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	d := Delivery{ID: firstID, Installation: 18, Repository: 23, Number: 4, Action: "opened", Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40)}
	for _, scenario := range []string{"wrong ID", "already completed", "missing", "prior intent", "queued", "changed revision", "expired lease", "throttled", "policy read failed", "provider retry", "owner recovery"} {
		t.Run(scenario, func(t *testing.T) {
			f := &fakeProvider{t: t, key: key, d: d, state: "in_progress", details: "https://reports.example.invalid/"}
			c, err := NewClient(f, key, "client", 18, 23, 71)
			if err != nil {
				t.Fatal(err)
			}
			expired := false
			pub := publication{origin: "https://reports.example.invalid", project: secondID, record: func(context.Context, intent) error { t.Fatal("unexpected intent"); return nil },
				check: func(context.Context) error {
					if expired && scenario == "expired lease" {
						return ErrLost
					}
					return nil
				},
				expiredFixture: func(_ context.Context, run string) (bool, error) {
					if run != secondID {
						t.Fatal("wrong run")
					}
					expired = true
					switch scenario {
					case "wrong ID":
						f.changeCheck = func(_ string, v map[string]any) { v["id"] = 81 }
					case "already completed":
						f.state = "completed"
						f.conclusion = "success"
					case "missing":
						f.state = ""
					case "changed revision":
						f.changed = true
					case "throttled":
						f.throttle = true
					case "policy read failed":
						return false, ErrLost
					default:
						if scenario != "expired lease" {
							t.Fatal("must not invoke policy")
						}
					}
					return true, nil
				}}
			wait := &comparisonWait{run: secondID}
			var want error = ErrProvider
			switch scenario {
			case "prior intent":
				pub.prior = expected(45, "failure", f.details)
				want = wait
			case "queued":
				f.state = "queued"
				want = wait
			case "changed revision":
				want = ErrDenied
			case "expired lease", "policy read failed":
				want = ErrLost
			case "owner recovery":
				pub.prior = expected(45, "failure", f.details)
				pub.reconcileOnly = true
				f.readOnly = true
			}
			err = c.dispatch(t.Context(), d, f, func(context.Context, Delivery, Preview, Preview) (Outcome, error) {
				f.compares++
				if scenario == "provider retry" {
					return Outcome{}, &Retry{After: time.Minute}
				}
				return Outcome{}, wait
			}, pub)
			var retry *Retry
			if scenario == "throttled" || scenario == "provider retry" {
				if !errors.As(err, &retry) {
					t.Fatal("lost throttle", err)
				}
			} else if !errors.Is(err, want) {
				t.Fatal("unexpected result", err)
			}
			if f.posts != 0 || f.patches != 0 || f.readOnly && f.compares != 0 {
				t.Fatal("unexpected publication or owner side effect")
			}
		})
	}
}

func TestExpiredFixtureTransport(t *testing.T) {
	t.Setenv("BM_ENV", "local")
	client := Client{transport: &fakeProvider{}}
	if !client.syntheticChecksOnly() {
		t.Fatal("mock transport denied")
	}
	// Same inert transport, with its opt-in deliberately hidden.
	client.transport = struct{ http.RoundTripper }{client.transport}
	if client.syntheticChecksOnly() {
		t.Fatal("unmarked transport accepted")
	}
	t.Setenv("BM_ENV", "production")
	client.transport = &fakeProvider{}
	if client.syntheticChecksOnly() {
		t.Fatal("nonlocal fixture policy enabled")
	}
}
