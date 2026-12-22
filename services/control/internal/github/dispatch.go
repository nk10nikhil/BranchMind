package github

import (
	"context"
	"errors"
	"os"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

// No redirect target can come from a webhook or comparison response.
var site = regexp.MustCompile(`^https://([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

type Route struct {
	Client       *Client
	Previews     Deployments
	ReportOrigin string
	Compare      Compare
	// CloseExpiredFixture permits a single action-required outcome for
	// an unfinished synthetic job past its deadline. Off by default.
	CloseExpiredFixture bool
}
type Routes func(Work) (Route, error)

// The expiration policy is deliberately unavailable to real network transports.
// Only the test transport in this package implements the private marker.
func (c *Client) syntheticChecksOnly() bool {
	_, ok := c.transport.(interface{ syntheticChecks() })
	return ok && os.Getenv("BM_ENV") == "local"
}

// active reads database time and the original receipt, never a cached lease.
func (b Batch) active(ctx context.Context, w Work) error {
	var enabled, active bool
	err := b.Pool.QueryRow(ctx, `SELECT b.enabled AND NOT EXISTS (
    SELECT FROM github_comparisons c JOIN runs r ON (r.org_id,r.id)=(c.org_id,c.run_id)
    WHERE (c.org_id,c.delivery_id)=(g.org_id,g.delivery_id)
      AND c.service_owned AND b.service_actor IS DISTINCT FROM r.actor_id
   ) AND (
    g.reconcile_requested_at IS NULL OR EXISTS (
      SELECT FROM github_comparisons c JOIN runs r ON (r.org_id,r.project_id,r.id)=(c.org_id,c.project_id,c.run_id)
      WHERE (c.org_id,c.project_id,c.delivery_id)=(g.org_id,w.project_id,g.delivery_id)
        AND c.service_owned AND b.service_actor=r.actor_id AND r.status='completed'
        AND (r.base_sha,r.head_sha)=(g.base_sha,g.head_sha)
    )),
   coalesce(g.claim_id=$3 AND g.state='pending' AND g.deadline>clock_timestamp()
   AND g.lease_until>clock_timestamp(),false)
   FROM github_outbox g JOIN webhook_receipts w USING(org_id,delivery_id)
   JOIN repository_bindings b USING(org_id,project_id,installation_id,repository_id)
   WHERE g.org_id=$1 AND g.delivery_id=$2 AND w.project_id=$4 AND w.installation_id=$5
    AND w.repository_id=$6 AND g.pr_number=$7 AND g.head_sha=$8 AND g.base_sha=$9`,
		w.Org, w.ID, w.Claim, w.Project, w.Installation, w.Repository, w.Number, w.Head, w.Base).Scan(&enabled, &active)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !enabled {
		return ErrDenied
	}
	if err != nil {
		return err
	}
	if !active {
		return ErrLost
	}
	return nil
}

// DispatchOne processes only the work selected by the scheduler. The injected
// route must be server-owned, and Compare idempotent by delivery ID. Each
// comparison must honor cancellation. No transaction spans a remote call.
func (b Batch) DispatchOne(ctx context.Context, resolve Routes) error {
	if resolve == nil {
		return ErrDenied
	}
	return b.RunOne(ctx, func(ctx context.Context, w Work) error {
		route, err := resolve(w)
		if err != nil {
			return err
		}
		p := route.Previews.Policy
		if route.Client == nil || (!w.ReconcileOnly && (route.Compare == nil || route.Previews.Fetch == nil)) || !site.MatchString(route.ReportOrigin) || len(route.ReportOrigin) > 261 ||
			w.Org != p.Org || w.Project != p.Project || !p.allows(w.Delivery) {
			return ErrDenied
		}
		if route.CloseExpiredFixture && !route.Client.syntheticChecksOnly() {
			return ErrDenied
		}
		check := func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			err := b.active(ctx, w)
			if errors.Is(err, ErrDenied) {
				route.Client.Revoke()
			}
			return err
		}
		ctx, stop := context.WithCancelCause(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					if err := check(ctx); err != nil {
						stop(err)
						return
					}
				}
			}
		}()
		defer func() { stop(nil); <-done }()
		compare := func(ctx context.Context, d Delivery, a, h Preview) (Outcome, error) {
			saved, err := b.evidence(ctx, w, a, h)
			if err != nil || saved.Run != "" {
				return saved, err
			}
			out, err := route.Compare(ctx, d, a, h)
			if err != nil {
				return Outcome{}, err
			}
			saved, err = b.evidence(ctx, w, a, h)
			if err != nil {
				return Outcome{}, err
			}
			if saved.Run == "" || saved != out {
				return Outcome{}, ErrDenied
			}
			return saved, nil
		}
		prior, err := b.publication(ctx, w, nil)
		if err != nil {
			return err
		}
		pub := publication{check: check, origin: route.ReportOrigin, project: w.Project, prior: prior, reconcileOnly: w.ReconcileOnly,
			record: func(ctx context.Context, i intent) error { _, err := b.publication(ctx, w, &i); return err },
		}
		if route.CloseExpiredFixture && !w.ReconcileOnly {
			pub.expiredFixture = func(ctx context.Context, run string) (bool, error) {
				return b.expiredFixture(ctx, w, run)
			}
		}
		return route.Client.dispatch(ctx, w.Delivery, route.Previews, compare, pub)
	})
}
