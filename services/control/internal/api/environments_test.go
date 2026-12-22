package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

func TestCatalogValidation(t *testing.T) {
	t.Setenv("BM_ENV", "local")
	for _, bad := range []string{"", revisions.Base, revisions.Head, strings.Repeat("X", 40)} {
		catalog := revisions
		catalog.Fixed = bad
		if _, err := New(nil, origin, catalog); err == nil {
			t.Fatal("invalid catalog accepted")
		}
	}
}

func testEnvironments(t *testing.T, c client, q scheduler.Queue) {
	t.Helper()
	ctx := t.Context()
	legacy := check(t, c.request("GET", "revisions", "", ""), 200)
	catalog := check(t, c.request("GET", "environments", "", ""), 200)
	if len(legacy) != 2 || len(catalog) != 3 || catalog["baseSha"] != legacy["baseSha"] || catalog["headSha"] != legacy["headSha"] || catalog["fixedSha"] != revisions.Fixed {
		t.Fatal("inconsistent fixture identities")
	}
	body := func(head, suffix string) string {
		return fmt.Sprintf(`{"baseSha":"%s","headSha":"%s","seed":42,"budget":60%s}`, revisions.Base, head, suffix)
	}
	path := "projects/" + c.project + "/runs"
	for _, suffix := range []string{`,"scope":null`, `,"scope":""`, `,"scope":"general"`, `,"scope":"unknown"`, `,"fixedSha":"bad"`} {
		check(t, c.request("POST", path, body(revisions.Fixed, suffix), "invalid-selection"), 400)
	}
	check(t, c.request("POST", path, body(revisions.Base, ""), "unknown"), 400)
	finite := body(revisions.Fixed, `,"scope":"selection-v1"`)
	receipt := check(t, c.request("POST", path, finite, "selection"), 202)
	check(t, c.request("POST", path, body(revisions.Fixed, ""), "selection"), 409)
	check(t, c.request("POST", path, body(revisions.Head, `,"scope":"selection-v1"`), "selection"), 409)
	id := receipt["id"].(string)
	var visible bool
	if err := q.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM jobs WHERE run_id=$1 FOR UPDATE)`, id).Scan(&visible); err != nil || visible {
		t.Fatalf("legacy coordinator can claim finite job: %v, %v", visible, err)
	}
	original := id
	for round := 0; round < 2; round++ {
		if round == 1 {
			id = check(t, c.request("POST", "runs/"+original+"/retry", "", "retry-selection"), 202)["id"].(string)
		}
		got := check(t, c.request("GET", "runs/"+id, "", ""), 200)
		if got["scope"] != "selection-v1" || got["headSha"] != revisions.Fixed || got["baseSha"] != revisions.Base {
			t.Fatalf("wrong receipt %v", got)
		}
		l, err := q.Claim(ctx)
		if err != nil || l.RunID != id || l.Head != revisions.Fixed || l.Scope != "selection-v1" {
			t.Fatalf("wrong worker claim %v, %v", l, err)
		}
		check(t, c.request("POST", "runs/"+id+"/cancel", "", ""), 200)
	}
}
