package api

import (
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"
)

func checkProjectEdits(t *testing.T, owner, foreign, engineer client) {
	t.Helper()
	path := "projects/" + owner.project
	const body = `{"expectedVersion":1,"name":"Renamed"}`
	check(t, foreign.request("PATCH", path, body, ""), 404)
	check(t, engineer.request("PATCH", path, body, ""), 403)
	for _, raw := range []string{`{}`, `{"name":"missing version"}`, `{"expectedVersion":1}`, `{"expectedVersion":1,"name":null}`, `{"expectedVersion":1,"slug":"/"}`, `{"expectedVersion":1,"name":" "}`, `{"expectedVersion":1,"orgId":"foreign"}`} {
		check(t, owner.request("PATCH", path, raw, ""), 400)
	}
	if conflict := check(t, owner.request("PATCH", path, `{"expectedVersion":1,"slug":"new"}`, ""), 409); conflict["code"] != "slug_taken" {
		t.Fatal("slug conflict not distinguished")
	}
	first := check(t, owner.request("GET", path, "", ""), 200)
	noop := fmt.Sprintf(`{"expectedVersion":1,"slug":"%s"}`, first["slug"])
	if check(t, owner.request("PATCH", path, noop, ""), 200)["version"] != float64(1) {
		t.Fatal("changed version on no-op")
	}
	var wg sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 2)
	for _, edit := range []string{body, `{"expectedVersion":1,"name":"Another"}`} {
		wg.Go(func() { results <- owner.request("PATCH", path, edit, "") })
	}
	wg.Wait()
	close(results)
	name := ""
	for w := range results {
		if w.Code == 409 {
			if check(t, w, 409)["code"] != "stale_project" {
				t.Fatal("expected stale version")
			}
			continue
		}
		if name != "" {
			t.Fatal("both writers won")
		}
		name = check(t, w, 200)["name"].(string)
	}
	final := check(t, owner.request("GET", path, "", ""), 200)
	if name == "" || final["name"] != name || final["version"] != float64(2) || final["slug"] != first["slug"] {
		t.Fatal("wrong final project")
	}
	events := check(t, owner.request("GET", "organizations/"+owner.org+"/audit", "", ""), 200)["items"].([]any)
	count := 0
	for _, item := range events {
		e := item.(map[string]any)
		if e["action"] == "project.updated" && e["target"] == owner.project {
			count++
		}
	}
	if count != 1 {
		t.Fatal("incorrect project audit count", count)
	}
}
