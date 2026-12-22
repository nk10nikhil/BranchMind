package api

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
)

type offboardingImpact struct {
	ProjectID      string       `json:"projectId"`
	ProjectVersion int          `json:"projectVersion"`
	PolicyVersions int64        `json:"policyVersions"`
	RunCount       int64        `json:"runCount"`
	UnfinishedJobs int64        `json:"unfinishedJobs"`
	ReservedUnits  int64        `json:"reservedUnits"`
	Reports        reportCounts `json:"reports"`
}

type reportCounts struct {
	Active      int64 `json:"active"`
	Expired     int64 `json:"expired"`
	Deleted     int64 `json:"deleted"`
	Quarantined int64 `json:"quarantined"`
	Unmanaged   int64 `json:"unmanaged"`
}

// One statement gives all counts the same snapshot, even during settlement.
// Jobs, reservations, reports and deletion tasks each have at most one row per run.
const impactQuery = `SELECT p.id,p.version,
 (SELECT count(*) FROM policy_versions v WHERE (v.org_id,v.project_id)=(p.org_id,p.id)),
 count(r.id),count(j.run_id),
 coalesce(sum(u.units),0),
 count(*) FILTER (WHERE t.state='pending' AND e.expires_at>statement_timestamp()),
 count(*) FILTER (WHERE t.state='pending' AND e.expires_at<=statement_timestamp()),
 count(*) FILTER (WHERE t.state='deleted'),
 count(*) FILTER (WHERE t.state='quarantined'),
 count(e.run_id) FILTER (WHERE t.state IS NULL)
 FROM projects p
 LEFT JOIN runs r ON (r.org_id,r.project_id)=(p.org_id,p.id)
 LEFT JOIN jobs j ON (j.org_id,j.run_id)=(r.org_id,r.id) AND NOT j.done
 LEFT JOIN usage_reservations u ON (u.org_id,u.run_id)=(r.org_id,r.id) AND u.settled_at IS NULL
 LEFT JOIN reports e ON (e.org_id,e.run_id)=(r.org_id,r.id)
 LEFT JOIN deletion_tasks t ON (t.org_id,t.run_id)=(e.org_id,e.run_id)
 WHERE p.org_id=$1 AND p.id=$2 GROUP BY p.org_id,p.id`

func offboardingPreview(ctx context.Context, s scope, r *http.Request) (any, error) {
	if s.role != "owner" {
		return nil, denied
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.URL.RawQuery != "" || r.URL.ForceQuery {
		return nil, invalid
	}
	if err := requireRecentLogin(ctx, s, r); err != nil {
		return nil, err
	}
	return scanImpact(s.tx.QueryRow(ctx, impactQuery, s.org, r.PathValue("id")))
}

func scanImpact(row pgx.Row) (offboardingImpact, error) {
	var result offboardingImpact
	c := &result.Reports
	err := row.Scan(&result.ProjectID, &result.ProjectVersion, &result.PolicyVersions, &result.RunCount, &result.UnfinishedJobs, &result.ReservedUnits, &c.Active, &c.Expired, &c.Deleted, &c.Quarantined, &c.Unmanaged)
	return result, err
}
