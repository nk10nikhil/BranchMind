package api

import (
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
