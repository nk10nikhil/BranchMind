package api

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
)

type offboardingImpact struct {
	RemovalEligible  bool         `json:"removalEligible"`
	ProjectID        string       `json:"projectId"`
	ProjectVersion   int          `json:"projectVersion"`
	PolicyVersions   int64        `json:"policyVersions"`
	RunCount         int64        `json:"runCount"`
	UnfinishedJobs   int64        `json:"unfinishedJobs"`
	ReservedUnits    int64        `json:"reservedUnits"`
	EnabledBindings  int64        `json:"enabledBindings"`
	DisabledBindings int64        `json:"disabledBindings"`
	Reports          reportCounts `json:"reports"`
}

type reportCounts struct {
	Held        int64 `json:"held,omitempty"`
	Active      int64 `json:"active"`
	Expired     int64 `json:"expired"`
	Deleted     int64 `json:"deleted"`
	Quarantined int64 `json:"quarantined"`
	Unmanaged   int64 `json:"unmanaged"`
}

// One statement gives all counts the same snapshot, even during settlement.
// Jobs, reservations, reports and deletion tasks each have at most one row per run.
const impactCounts = ` count(r.id),count(j.run_id),
 coalesce(sum(u.units),0),
 count(*) FILTER (WHERE t.state='pending' AND e.expires_at>statement_timestamp()),
 count(*) FILTER (WHERE t.state='pending' AND e.expires_at<=statement_timestamp()),
 count(*) FILTER (WHERE t.state='deleted'),
 count(*) FILTER (WHERE t.state='quarantined'),
 count(e.run_id) FILTER (WHERE t.state IS NULL),
 count(*) FILTER (WHERE t.held)
`
const impactJoins = ` LEFT JOIN jobs j ON (j.org_id,j.run_id)=(r.org_id,r.id) AND NOT j.done
 LEFT JOIN usage_reservations u ON (u.org_id,u.run_id)=(r.org_id,r.id) AND u.settled_at IS NULL
 LEFT JOIN reports e ON (e.org_id,e.run_id)=(r.org_id,r.id)
 LEFT JOIN deletion_tasks t ON (t.org_id,t.run_id)=(e.org_id,e.run_id)
`
const impactQuery = `SELECT work.*,b.enabled_count,b.disabled_count FROM (
 SELECT p.id,p.version,p.local_removal,
 (SELECT count(*) FROM policy_versions v WHERE (v.org_id,v.project_id)=(p.org_id,p.id)),
` + impactCounts + ` FROM projects p
 LEFT JOIN runs r ON (r.org_id,r.project_id)=(p.org_id,p.id)
` + impactJoins + ` WHERE p.org_id=$1 AND p.id=$2 GROUP BY p.org_id,p.id
 ) work CROSS JOIN binding_inventory($1,$2) b`

type organizationImpact struct {
	OrganizationID   string       `json:"organizationId"`
	Projects         int64        `json:"projects"`
	Members          int64        `json:"members"`
	Owners           int64        `json:"owners"`
	Invitations      int64        `json:"invitations"`
	RunCount         int64        `json:"runCount"`
	UnfinishedJobs   int64        `json:"unfinishedJobs"`
	ReservedUnits    int64        `json:"reservedUnits"`
	EnabledBindings  int64        `json:"enabledBindings"`
	DisabledBindings int64        `json:"disabledBindings"`
	Reports          reportCounts `json:"reports"`
}

// Aggregate each one-to-many relationship separately. Never return member
// names, invitation recipients, report identifiers or repository settings.
const organizationImpactQuery = `SELECT work.*,b.enabled_count,b.disabled_count FROM (
 SELECT o.id,
 (SELECT count(*) FROM projects p WHERE p.org_id=o.id),
 m.members,m.owners,
 (SELECT count(*) FROM invitations i WHERE i.org_id=o.id
   AND i.state='pending' AND i.expires_at>statement_timestamp()),
` + impactCounts + `
 FROM organizations o
 CROSS JOIN LATERAL (SELECT count(*) AS members,count(*) FILTER(WHERE role='owner') AS owners
   FROM member_directory WHERE org_id=o.id) m
 LEFT JOIN runs r ON r.org_id=o.id
` + impactJoins + `
 WHERE o.id=$1 GROUP BY o.id,m.members,m.owners
 ) work CROSS JOIN binding_inventory($1,NULL) b`

func authorizePreview(ctx context.Context, s scope, r *http.Request) error {
	if s.role != "owner" {
		return denied
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.URL.RawQuery != "" || r.URL.ForceQuery {
		return invalid
	}
	return requireRecentLogin(ctx, s, r)
}

func organizationPreview(ctx context.Context, s scope, r *http.Request) (any, error) {
	if s.org != r.PathValue("id") {
		return nil, absent
	}
	if err := authorizePreview(ctx, s, r); err != nil {
		return nil, err
	}
	return scanOrganizationImpact(s.tx.QueryRow(ctx, organizationImpactQuery, s.org))
}

func scanOrganizationImpact(row pgx.Row) (organizationImpact, error) {
	var result organizationImpact
	c := &result.Reports
	err := row.Scan(&result.OrganizationID, &result.Projects, &result.Members, &result.Owners, &result.Invitations,
		&result.RunCount, &result.UnfinishedJobs, &result.ReservedUnits,
		&c.Active, &c.Expired, &c.Deleted, &c.Quarantined, &c.Unmanaged, &c.Held,
		&result.EnabledBindings, &result.DisabledBindings)
	return result, err
}

func offboardingPreview(ctx context.Context, s scope, r *http.Request) (any, error) {
	if err := authorizePreview(ctx, s, r); err != nil {
		return nil, err
	}
	return scanImpact(s.tx.QueryRow(ctx, impactQuery, s.org, r.PathValue("id")))
}

func scanImpact(row pgx.Row) (offboardingImpact, error) {
	var result offboardingImpact
	c := &result.Reports
	err := row.Scan(&result.ProjectID, &result.ProjectVersion, &result.RemovalEligible, &result.PolicyVersions,
		&result.RunCount, &result.UnfinishedJobs, &result.ReservedUnits,
		&c.Active, &c.Expired, &c.Deleted, &c.Quarantined, &c.Unmanaged, &c.Held,
		&result.EnabledBindings, &result.DisabledBindings)
	return result, err
}
