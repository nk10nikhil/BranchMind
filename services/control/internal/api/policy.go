package api

import (
	"context"
	"net/http"
)

type policy struct {
	Version   int32 `json:"version"`
	BudgetCap int   `json:"budgetCap"`
}

var stalePolicy = problem{409, "stale_policy", "The project limits changed. Review the latest policy and start a new comparison."}

func currentPolicy(ctx context.Context, s scope, project string) (policy, error) {
	var p policy
	err := s.tx.QueryRow(ctx, `SELECT version,budget_cap FROM policy_versions
 WHERE org_id=$1 AND project_id=$2 ORDER BY version DESC LIMIT 1`, s.org, project).Scan(&p.Version, &p.BudgetCap)
	return p, err
}

func getPolicy(ctx context.Context, s scope, r *http.Request) (any, error) {
	return currentPolicy(ctx, s, r.PathValue("id"))
}

// Admissions share this lock. Publication waits for outstanding transactions.
// Read the latest revision in a separate statement after acquiring the lock so
// READ COMMITTED sees a publisher that finished while we were waiting.
func lockPolicy(ctx context.Context, s scope, project string, publish bool) (policy, error) {
	query := "SELECT pg_advisory_xact_lock_shared(hashtextextended('bm.policy:'||$1::uuid::text,0))"
	if publish {
		query = "SELECT pg_advisory_xact_lock(hashtextextended('bm.policy:'||$1::uuid::text,0))"
	}
	if _, err := s.tx.Exec(ctx, query, project); err != nil {
		return policy{}, err
	}
	return currentPolicy(ctx, s, project)
}

func publishPolicy(ctx context.Context, s scope, r *http.Request) (any, error) {
	var body struct {
		ExpectedVersion int32 `json:"expectedVersion"`
		BudgetCap       int   `json:"budgetCap"`
	}
	if decode(r, &body) != nil || body.ExpectedVersion < 1 || body.BudgetCap < 1 || body.BudgetCap > 600 {
		return nil, invalid
	}
	id := r.PathValue("id")
	p, err := lockPolicy(ctx, s, id, true)
	if err != nil {
		return nil, err
	}
	if p.Version != body.ExpectedVersion {
		return nil, stalePolicy
	}
	if p.BudgetCap == body.BudgetCap {
		return p, nil
	}
	err = s.tx.QueryRow(ctx, `INSERT INTO policy_versions(org_id,project_id,version,budget_cap)
 VALUES($1,$2,$3,$4) RETURNING version,budget_cap`, s.org, id, p.Version+1, body.BudgetCap).Scan(&p.Version, &p.BudgetCap)
	if err != nil {
		return nil, err
	}
	return p, record(ctx, s, "policy.published", id)
}
