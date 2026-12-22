package api

import (
	"fmt"
	"net/http/httptest"
	"testing"
)

func TestThrottlingOrigin(t *testing.T) {
	t.Setenv("BM_ENV", "local")
	app, err := New(nil, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, site string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://127.0.0.1:8080/livez", nil)
		req.Header.Set("Origin", site)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w
	}
	check(t, request("OPTIONS", origin), 204)
	for range 599 {
		check(t, request("GET", origin), 200)
	}
	for _, method := range []string{"GET", "POST", "OPTIONS"} {
		w := request(method, origin)
		check(t, w, 429)
		h := w.Header()
		if h.Get("Access-Control-Allow-Origin") != origin || h.Get("Access-Control-Allow-Credentials") != "true" || h.Get("Access-Control-Expose-Headers") != "Retry-After" || h.Get("Retry-After") != "60" {
			t.Fatal("trusted origin cannot read the throttle response")
		}
		bad := request(method, "http://127.0.0.1:9191")
		check(t, bad, 403)
		if bad.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("untrusted origin allowed")
		}
	}
}

func TestIndependentLimits(t *testing.T) {
	var l limits
	for i := range 60 {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8080/v1/local/session", nil)
		req.RemoteAddr = fmt.Sprintf("127.0.0.1:%d", 5000+i)
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("192.0.2.%d", i))
		if !l.inbound(req) {
			t.Fatal("premature sign-in throttle")
		}
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1:8080/v1/local/session", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	if l.inbound(req) {
		t.Fatal("changing source port bypassed limit")
	}
	req.RemoteAddr = "127.0.0.2:1234"
	if !l.inbound(req) {
		t.Fatal("different peer throttled")
	}
	const read = "GET /v1/runs/{id}/progress"
	for range 300 {
		if !l.authenticated("a", "atlas", read) {
			t.Fatal("early user limit")
		}
	}
	if l.authenticated("a", "other", read) {
		t.Fatal("changing tenant bypassed user limit")
	}
	for range 180 {
		if !l.authenticated("b", "atlas", read) {
			t.Fatal("early tenant limit")
		}
	}
	if l.authenticated("b", "atlas", read) || !l.authenticated("b", "other", read) {
		t.Fatal("tenant isolation")
	}
	if !l.reserve(l.reset, limit{"actor:a", 1}) {
		t.Fatal("counter not reset")
	}
}

func TestConcurrentOperationQuota(t *testing.T) {
	var l limits
	const route = "POST /v1/integrations/github/deliveries/{id}/reconcile"
	results := make(chan bool, 64)
	for range cap(results) {
		go func() { results <- l.authenticated("a", "atlas", route) }()
	}
	accepted := 0
	for range cap(results) {
		if <-results {
			accepted++
		}
	}
	if accepted != 10 || !l.authenticated("b", "atlas", route) || !l.authenticated("a", "atlas", "GET /v1/runs/{id}") {
		t.Fatal("unexpected operation quota", accepted)
	}
}
