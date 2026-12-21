package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestOpenAPIRoutes(t *testing.T) {
	t.Setenv("BM_ENV", "local")
	raw, err := os.ReadFile("../../api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OpenAPI string
		Paths   map[string]map[string]struct {
			OperationID string
			Responses   map[string]json.RawMessage
		}
	}
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Fatal("OpenAPI schema mismatch")
	}
	app, err := New(nil, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for path, methods := range doc.Paths {
		for m, op := range methods {
			if op.OperationID == "" || seen[op.OperationID] || len(op.Responses) < 2 {
				t.Fatalf("invalid operation %s", op.OperationID)
			}
			seen[op.OperationID] = true
			method := strings.ToUpper(m)
			req := httptest.NewRequest(method, strings.ReplaceAll(path, "{id}", "01234567-89ab-cdef-0123-456789abcdef"), nil)
			if _, pattern := app.mux.Handler(req); pattern != method+" "+path {
				t.Errorf("unmatched: %s %s", method, path)
			}
		}
	}
	if len(seen) != 30 {
		t.Fatalf("unexpected operation count: %d", len(seen))
	}
}

func TestRoles(t *testing.T) {
	permissions := map[string][]string{
		"owner":    {"read", "execute", "admin", "evidence", "review"},
		"admin":    {"read", "execute", "admin", "evidence", "review"},
		"engineer": {"read", "execute", "evidence"},
		"reviewer": {"read", "evidence", "review"},
		"viewer":   {"read"},
		"unknown":  {},
	}
	for role, list := range permissions {
		for _, permission := range []string{"read", "execute", "evidence", "admin", "review", "unknown"} {
			allowed := false
			for _, item := range list {
				if item == permission {
					allowed = true
				}
			}
			if authorized(role, permission) != allowed {
				t.Errorf("wrong grant %s %s", role, permission)
			}
		}
	}
}
func TestOriginAndCSRF(t *testing.T) {
	t.Setenv("BM_ENV", "local")
	for _, bad := range []string{"https://127.0.0.1:3000", "http://localhost:3000", "http://127.0.0.1:8080/", "*"} {
		if _, err := New(nil, bad, revisions); err == nil {
			t.Errorf("accepted origin %s", bad)
		}
	}
	app, err := New(nil, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ host, origin, header string }{
		{"127.0.0.1:8080", origin, ""},
		{"127.0.0.1:8080", "", "1"},
		{"127.0.0.1:8080", "http://127.0.0.1:3010", "1"},
		{"localhost:8080", origin, "1"},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.host+"/v1/local/session", nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("X-BranchMind", tc.header)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		check(t, w, 403)
	}
}
