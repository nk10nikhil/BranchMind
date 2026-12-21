// Package telemetry serves aggregate coordinator health on a private local socket.
package telemetry

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Use a single MVCC snapshot and timestamp for jobs and both outboxes.
// Include work waiting for a slot in queue age, exclude delayed retries.
const snapshotSQL = `
WITH open AS (
 SELECT available_at, attempt, lease_until, deadline, f.run_id IS NOT NULL AS retired,
    attempt IS NULL AND fence < 3 AND available_at <= statement_timestamp()
       AND deadline > statement_timestamp() AND f.run_id IS NULL AS ready
 FROM jobs j LEFT JOIN retired_fixture_runs f USING(org_id,run_id) WHERE NOT j.done
)
SELECT count(*) FILTER (WHERE ready),
       coalesce(floor(extract(epoch FROM statement_timestamp() -
           min(available_at) FILTER (WHERE ready)))::bigint, 0),
       count(*) FILTER (WHERE attempt IS NOT NULL AND lease_until > statement_timestamp()),
       count(*) FILTER (WHERE lease_until <= statement_timestamp() OR deadline <= statement_timestamp()),
       (SELECT count(*) FROM outbox WHERE delivered_at IS NULL),
       (SELECT count(*) FROM github_outbox WHERE state = 'pending'),
       count(*) FILTER (WHERE retired)
FROM open`

type snapshot struct {
	ready, oldest, active, expired, messages, checks, retired int64
	busy, limit                                               int32
}

type reader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *snapshot) read(ctx context.Context, db reader) error {
	return db.QueryRow(ctx, snapshotSQL).Scan(&s.ready, &s.oldest, &s.active, &s.expired, &s.messages, &s.checks, &s.retired)
}

func collect(ctx context.Context, p *pgxpool.Pool) (snapshot, error) {
	// Sample pool usage before borrowing a connection for this scrape.
	stats := p.Stat()
	s := snapshot{busy: stats.AcquiredConns(), limit: stats.MaxConns()}
	err := s.read(ctx, p)
	return s, err
}

func (s snapshot) render() string {
	var buf strings.Builder
	for _, g := range []struct {
		name, help string
		value      int64
	}{
		{"queue_ready_jobs", "Jobs ready before slot and fairness limits.", s.ready},
		{"queue_oldest_ready_seconds", "Whole seconds since the oldest ready job became available.", s.oldest},
		{"queue_active_leases", "Unexpired leases on unfinished jobs.", s.active},
		{"queue_recovery_jobs", "Unfinished jobs due for deadline or lease recovery.", s.expired},
		{"outbox_pending_messages", "Run events awaiting delivery.", s.messages},
		{"github_pending_deliveries", "Pending GitHub deliveries including scheduled retries.", s.checks},
		{"github_retired_jobs", "Unfinished service comparisons pending cancellation.", s.retired},
		{"coordinator_pool_acquired", "PostgreSQL connections in use before collection.", int64(s.busy)},
		{"coordinator_pool_limit", "Coordinator PostgreSQL connection limit.", int64(s.limit)},
	} {
		fmt.Fprintf(&buf, "# HELP branchmind_%[1]s %[2]s\n# TYPE branchmind_%[1]s gauge\nbranchmind_%[1]s %[3]d\n", g.name, g.help, g.value)
	}
	return buf.String()
}
