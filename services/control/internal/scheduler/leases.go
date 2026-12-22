// Package scheduler implements fenced, at-least-once leases. No transaction
// stays open while waiting for a worker. The jobs row serializes all outcomes.
package scheduler

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrStale = errors.New("stale lease or terminal job")

type Source struct {
	ID      string
	Sum     []byte
	Expires time.Time
}

type Lease struct {
	Source     *Source `json:"-"`
	Base, Head string
	Scope      string    `json:"scope,omitempty"`
	OrgID      string    `json:"orgId"`
	RunID      string    `json:"runId"`
	Attempt    string    `json:"attempt"`
	Fence      int64     `json:"fence"`
	Deadline   time.Time `json:"deadline"`
	Seed       int       `json:"seed"`
	Budget     int       `json:"budget"`
}
type Queue struct{ Pool *pgxpool.Pool }

// Serialize with a competing delivery writer. Re-check retirement in a
// separate SQL statement after the lock wait to see the committed update.
func lockDelivery(ctx context.Context, tx pgx.Tx, l Lease) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM github_comparisons c JOIN github_outbox g USING(org_id,delivery_id)
             WHERE (c.org_id,c.run_id)=($1,$2) AND c.service_owned FOR SHARE OF g`, l.OrgID, l.RunID)
	return err
}

// LockActive fences a private broker operation against cancellation, job
// recovery and revision retirement. Only hold this lock for database work.
func LockActive(ctx context.Context, tx pgx.Tx, l Lease) error {
	if err := lockDelivery(ctx, tx, l); err != nil {
		return err
	}
	var ok bool
	err := tx.QueryRow(ctx, `SELECT true FROM jobs
 WHERE org_id=$1 AND run_id=$2 AND attempt=$3 AND fence=$4 AND NOT done
 AND lease_until>clock_timestamp()
 AND NOT EXISTS (SELECT FROM retired_fixture_runs WHERE org_id=$1 AND run_id=$2)
 FOR SHARE`, l.OrgID, l.RunID, l.Attempt, l.Fence).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStale
	}
	return err
}

func (q Queue) Claim(ctx context.Context) (Lease, error) {
	var l Lease
	err := pgx.BeginFunc(ctx, q.Pool, func(tx pgx.Tx) error {
		// Serialize admission counters only for the duration of this short claim.
		// This also bounds concurrent dispatch across coordinator replicas.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(705404),set_config('bm.selection_worker','1',true)`); err != nil {
			return err
		}
		var status, sourceRun string
		err := tx.QueryRow(ctx, `
    SELECT j.org_id,j.run_id,j.deadline,r.seed,r.budget,r.status,r.base_sha,r.head_sha, CASE WHEN r.exploration_scope='general' THEN '' ELSE r.exploration_scope END,
         coalesce(l.source_run_id::text,'')
    FROM jobs j JOIN quotas q USING(org_id) JOIN runs r ON (r.org_id,r.id)=(j.org_id,j.run_id)
    LEFT JOIN run_links l ON (l.org_id,l.run_id)=(j.org_id,j.run_id) AND l.source_finding_id IS NOT NULL
    WHERE NOT j.done AND j.attempt IS NULL AND j.fence<3 AND j.available_at<=clock_timestamp()
      AND j.deadline>clock_timestamp()
      AND NOT EXISTS (SELECT FROM retired_fixture_runs f WHERE (f.org_id,f.run_id)=(j.org_id,j.run_id))
      AND (SELECT count(*) FROM jobs WHERE NOT done AND attempt IS NOT NULL)<4
      AND (SELECT count(*) FROM jobs x WHERE NOT x.done AND x.attempt IS NOT NULL AND x.org_id=j.org_id)<q.slots
      AND NOT EXISTS (SELECT FROM jobs x JOIN runs y ON (x.org_id,x.run_id)=(y.org_id,y.id)
        WHERE NOT x.done AND x.attempt IS NOT NULL AND x.org_id=j.org_id AND y.project_id=r.project_id)
    ORDER BY q.last_claim NULLS FIRST,j.priority DESC,j.available_at,j.run_id LIMIT 1 FOR UPDATE OF j SKIP LOCKED`).
			Scan(&l.OrgID, &l.RunID, &l.Deadline, &l.Seed, &l.Budget, &status, &l.Base, &l.Head, &l.Scope, &sourceRun)
		if err != nil {
			return err
		}
		if err = lockDelivery(ctx, tx, l); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `UPDATE jobs SET fence=fence+1,attempt=gen_random_uuid(),
       lease_until=least(deadline,clock_timestamp()+interval '15 seconds')
       WHERE org_id=$1 AND run_id=$2 AND deadline>clock_timestamp()
        AND NOT EXISTS (SELECT FROM retired_fixture_runs f WHERE (f.org_id,f.run_id)=($1,$2))
       RETURNING attempt,fence`, l.OrgID, l.RunID).Scan(&l.Attempt, &l.Fence); err != nil {
			return err
		}
		if sourceRun != "" {
			l.Source = new(Source)
			err = tx.QueryRow(ctx, `SELECT report_id,sha256,expires_at FROM reports WHERE org_id=$1 AND run_id=$2`, l.OrgID, sourceRun).
				Scan(&l.Source.ID, &l.Source.Sum, &l.Source.Expires)
			if err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE quotas SET last_claim=clock_timestamp() WHERE org_id=$1`, l.OrgID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO job_attempts(org_id,run_id,attempt,fence) VALUES($1,$2,$3,$4)`, l.OrgID, l.RunID, l.Attempt, l.Fence); err != nil {
			return err
		}
		if status == "queued" {
			for _, s := range []string{"preparing", "exploring"} {
				if err = move(ctx, tx, l, s, "incomplete"); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return l, err
}

func (q Queue) Heartbeat(ctx context.Context, l Lease) error {
	return q.HeartbeatProgress(ctx, l, nil)
}

func (q Queue) HeartbeatProgress(ctx context.Context, l Lease, p *Progress) error {
	return pgx.BeginFunc(ctx, q.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE jobs SET lease_until=least(deadline,clock_timestamp()+interval '15 seconds')
   WHERE org_id=$1 AND run_id=$2 AND attempt=$3 AND fence=$4 AND lease_until>clock_timestamp() AND NOT done
      AND NOT EXISTS (SELECT FROM retired_fixture_runs f WHERE (f.org_id,f.run_id)=($1,$2))`,
			l.OrgID, l.RunID, l.Attempt, l.Fence)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrStale
		}
		return saveProgress(ctx, tx, l, p)
	})

}

func move(ctx context.Context, tx pgx.Tx, l Lease, status, verdict string) error {
	tag, err := tx.Exec(ctx, `UPDATE runs SET status=$3,verdict=$4 WHERE org_id=$1 AND id=$2`, l.OrgID, l.RunID, status, verdict)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrStale
	}
	return err
}

// Complete validates the current fence and the original reservation in the same
// transaction as the verdict, event history and usage entry.
func (q Queue) Complete(ctx context.Context, l Lease, verdict string, units int) error {
	return q.Publish(ctx, l, verdict, units, Report{})
}

type Finding struct {
	Rule, Signature           string
	ExpectedID, ExpectedLabel string
	ActualID, ActualLabel     string
	Confirmations             int
}

type Report struct {
	Progress    *Progress
	ManagedJSON bool
	Finding     *Finding
	ID          string
	Sum         [32]byte
	Size        int
}

func (q Queue) Publish(ctx context.Context, l Lease, verdict string, units int, report Report) error {
	if l.Source != nil && (verdict == "pass" || report.ID == "") {
		return errors.New("invalid replay result")
	}
	if (report.ID != "" && verdict == "blocking") != (report.Finding != nil) {
		return errors.New("finding and evidence mismatch")
	}
	if units < 0 || (verdict != "pass" && verdict != "blocking" && verdict != "review" && verdict != "incomplete") {
		return errors.New("invalid outcome")
	}
	return pgx.BeginFunc(ctx, q.Pool, func(tx pgx.Tx) error {
		if err := lockDelivery(ctx, tx, l); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE jobs SET done=true,attempt=NULL,lease_until=NULL
      WHERE org_id=$1 AND run_id=$2 AND attempt=$3 AND fence=$4 AND lease_until>clock_timestamp() AND NOT done
      AND NOT EXISTS (SELECT FROM retired_fixture_runs f WHERE (f.org_id,f.run_id)=($1,$2))`,
			l.OrgID, l.RunID, l.Attempt, l.Fence)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrStale
		}
		if report.ID != "" {
			if _, err = tx.Exec(ctx, "INSERT INTO reports(org_id,run_id,attempt,report_id,sha256,bytes) VALUES($1,$2,$3,$4,$5,$6)", l.OrgID, l.RunID, l.Attempt, report.ID, report.Sum[:], report.Size); err != nil {
				return err
			}
		}
		if err := saveProgress(ctx, tx, l, report.Progress); err != nil {
			return err
		}
		if report.ManagedJSON {
			if _, err = tx.Exec(ctx, "INSERT INTO deletion_tasks(org_id,run_id) VALUES($1,$2)", l.OrgID, l.RunID); err != nil {
				return err
			}
		}
		if f := report.Finding; f != nil {
			_, err = tx.Exec(ctx, `INSERT INTO findings(org_id,run_id,rule,signature,confirmations,expected_id,expected_label,actual_id,actual_label)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, l.OrgID, l.RunID, f.Rule, f.Signature, f.Confirmations, f.ExpectedID, f.ExpectedLabel, f.ActualID, f.ActualLabel)
			if err != nil {
				return err
			}
		}
		if verdict == "blocking" || verdict == "review" {
			if err = move(ctx, tx, l, "confirming", "incomplete"); err != nil {
				return err
			}
		}
		if err = move(ctx, tx, l, "finalizing", "incomplete"); err != nil {
			return err
		}
		return finish(ctx, tx, l, "completed", verdict, units)
	})
}

// Cancel runs inside the API's membership-scoped transaction.
func Cancel(ctx context.Context, tx pgx.Tx, org, id string) error {
	l := Lease{OrgID: org, RunID: id}
	var done bool
	if err := tx.QueryRow(ctx, `SELECT done,coalesce(attempt::text,'') FROM jobs WHERE org_id=$1 AND run_id=$2 FOR UPDATE`, org, id).Scan(&done, &l.Attempt); err != nil {
		return err
	}
	if done {
		return ErrStale
	}
	if _, err := tx.Exec(ctx, `UPDATE jobs SET done=true,attempt=NULL,lease_until=NULL WHERE org_id=$1 AND run_id=$2`, org, id); err != nil {
		return err
	}
	if err := move(ctx, tx, l, "cancel_requested", "incomplete"); err != nil {
		return err
	}
	return finish(ctx, tx, l, "cancelled", "incomplete", 0)
}

func endAttempt(ctx context.Context, tx pgx.Tx, l Lease, result string) error {
	if l.Attempt == "" {
		return nil
	}
	tag, err := tx.Exec(ctx, `UPDATE job_attempts SET ended_at=clock_timestamp(),outcome=$4
    WHERE org_id=$1 AND run_id=$2 AND attempt=$3 AND ended_at IS NULL`, l.OrgID, l.RunID, l.Attempt, result)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrStale
	}
	return err
}

func finish(ctx context.Context, tx pgx.Tx, l Lease, status, verdict string, units int) error {
	if err := endAttempt(ctx, tx, l, status); err != nil {
		return err
	}
	if err := move(ctx, tx, l, status, verdict); err != nil {
		return err
	}
	var reserved int
	if err := tx.QueryRow(ctx, `UPDATE usage_reservations SET settled_at=clock_timestamp()
    WHERE org_id=$1 AND run_id=$2 AND settled_at IS NULL RETURNING units`, l.OrgID, l.RunID).Scan(&reserved); err != nil {
		return err
	}
	if units > reserved {
		return errors.New("over budget")
	}
	if _, err := tx.Exec(ctx, `UPDATE quotas SET reserved=reserved-$2,used=used+$3 WHERE org_id=$1`, l.OrgID, reserved, units); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO usage_ledger(org_id,run_id,attempt,units) VALUES($1,$2,nullif($3,'')::uuid,$4)`,
		l.OrgID, l.RunID, l.Attempt, units); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO outbox(org_id,run_id,topic) VALUES($1,$2,$3)`, l.OrgID, l.RunID, status)
	return err
}

// Recover handles at most one expired lease or queued deadline per call.
func (q Queue) Recover(ctx context.Context) error {
	return pgx.BeginFunc(ctx, q.Pool, func(tx pgx.Tx) error {
		var l Lease
		var timeout bool
		err := tx.QueryRow(ctx, `SELECT org_id,run_id,coalesce(attempt::text,''),fence,deadline<=clock_timestamp()
    FROM jobs WHERE NOT done AND (deadline<=clock_timestamp() OR lease_until<=clock_timestamp())
    ORDER BY deadline,run_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&l.OrgID, &l.RunID, &l.Attempt, &l.Fence, &timeout)
		if err != nil {
			return err
		}
		terminal := timeout || l.Fence >= 3
		delay := 100*(1<<l.Fence) + rand.IntN(100) // jitter only, never a security boundary
		if _, err = tx.Exec(ctx, `UPDATE jobs SET done=$3,attempt=NULL,lease_until=NULL,
    available_at=clock_timestamp()+$4*interval '1 millisecond' WHERE org_id=$1 AND run_id=$2`, l.OrgID, l.RunID, terminal, delay); err != nil {
			return err
		}
		if timeout {
			return finish(ctx, tx, l, "timed_out", "incomplete", 0)
		}
		if terminal {
			return finish(ctx, tx, l, "failed", "incomplete", 0)
		}
		return endAttempt(ctx, tx, l, "expired")
	})
}
