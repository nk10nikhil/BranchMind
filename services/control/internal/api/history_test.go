package api

import (
	"net/url"
	"testing"
	"time"
)

func checkHistory(t *testing.T, owner, viewer, other client, id string) {
	t.Helper()
	base := "projects/" + owner.project + "/runs?"
	first := check(t, owner.request("GET", "runs/"+id, "", ""), 200)
	stamp, err := time.Parse(time.RFC3339Nano, first["createdAt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	date := stamp.UTC().Format(time.DateOnly)
	for _, tc := range []struct {
		query string
		count int
	}{
		{"author=test-owner", 1}, {"author=test-other", 0}, {"author=%25", 0},
		{"filter=" + id[:8], 1}, {"filter=" + id[:8] + "ff00ff00", 0}, {"filter=" + revisions.Head, 1},
		{"filter=42", 1}, {"filter=blocked", 0}, {"filter=%25", 0}, {"filter=_", 0},
		{"verdict=blocking", 1}, {"verdict=incomplete", 0}, {"date=" + date, 1}, {"date=2001-01-01", 0},
		{"rule=selected-city&author=test-owner&verdict=blocking&date=" + date, 1},
	} {
		items := check(t, owner.request("GET", base+tc.query, "", ""), 200)["items"].([]any)
		if len(items) != tc.count || len(items) > 0 && items[0].(map[string]any)["id"] != id {
			t.Errorf("unexpected result for %s", tc.query)
		}
	}
	for _, bad := range []string{"verdict=bad", "rule=unknown", "date=2026-02-30", "limit=1&limit=2", "cursor=abc", "filter=%00", "author=a&author=b", "filter=" + url.QueryEscape("long-long-long-long-long-long-long-long-long-long-long-long-long-long-long-long-long-long")} {
		check(t, owner.request("GET", base+bad, "", ""), 400)
	}
	check(t, viewer.request("GET", base+"rule=selected-city", "", ""), 403)
	check(t, other.request("GET", base+"verdict=blocking", "", ""), 404)
}
