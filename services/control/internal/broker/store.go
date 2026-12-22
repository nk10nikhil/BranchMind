package broker

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

// The caller delivers these separately to the two trusted guest agents.
// Secrets must never be logged or placed in a browser environment.
type Pair struct{ Base, Candidate string }

func mint() (string, []byte) {
	var raw [32]byte
	rand.Read(raw[:])
	sum := sha256.Sum256(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:]), sum[:]
}

func (b Store) enabled() bool { return b.Pool != nil && os.Getenv("BM_ENV") == "local" }

// Issue reserves both sides atomically, at most once per real attempt. The
// scheduler supplies the pins. Neither deadline nor manifest comes from a guest.
func (b Store) Issue(ctx context.Context, l scheduler.Lease, base, candidate [32]byte, maxBytes int) (Pair, error) {
	if !b.enabled() || l.Source != nil || base == candidate || base == [32]byte{} || candidate == [32]byte{} || maxBytes < 1 || maxBytes > 1<<20 {
		return Pair{}, ErrDenied
	}
	a, da := mint()
	c, dc := mint()
	err := pgx.BeginFunc(ctx, b.Pool, func(tx pgx.Tx) error {
		if err := scheduler.LockActive(ctx, tx, l); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE job_attempts SET capability_state='issued'
 WHERE org_id=$1 AND run_id=$2 AND attempt=$3 AND fence=$4
   AND capability_state='new' AND ended_at IS NULL`, l.OrgID, l.RunID, l.Attempt, l.Fence)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrDenied
		}
		tag, err = tx.Exec(ctx, `INSERT INTO attempt_capabilities(org_id,run_id,attempt,side,peer,max_bytes,token_digest,expires_at)
    SELECT j.org_id,j.run_id,j.attempt,v.side,v.peer,$5,v.digest,least(j.deadline,clock_timestamp()+interval '30 seconds')
    FROM jobs j CROSS JOIN (VALUES ('base',$6::bytea,$7::bytea),('candidate',$8::bytea,$9::bytea)) v(side,peer,digest)
    WHERE j.org_id=$1 AND j.run_id=$2 AND j.attempt=$3 AND j.fence=$4
      AND NOT EXISTS(SELECT FROM run_links link WHERE (link.org_id,link.run_id)=(j.org_id,j.run_id)
        AND link.source_finding_id IS NOT NULL)
      AND j.lease_until>clock_timestamp() AND j.deadline<=clock_timestamp()+interval '10 minutes'
    ON CONFLICT DO NOTHING`, l.OrgID, l.RunID, l.Attempt, l.Fence, maxBytes, base[:], da, candidate[:], dc)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 2 {
			return ErrDenied
		}
		return nil
	})
	if err != nil {
		return Pair{}, err
	}
	return Pair{Base: a, Candidate: c}, nil
}

func (b Store) Exchange(ctx context.Context, s Scope, peer [32]byte, token string) (Grant, error) {
	return b.consume(ctx, s, peer, token, nil)
}

func (b Store) Acknowledge(ctx context.Context, s Scope, peer [32]byte, token string, data []byte) (Receipt, error) {
	if len(data) > 1<<20 {
		return Receipt{}, ErrDenied
	}
	digest := sha256.Sum256(data)
	receipt := Receipt{Size: len(data), SHA256: hex.EncodeToString(digest[:])}
	if _, err := b.consume(ctx, s, peer, token, &receipt); err != nil {
		return Receipt{}, err
	}
	return receipt, nil
}

// A failed scope, peer, operation or size check burns the presented grant.
// Do not return ErrDenied inside the transaction after a burn: that would
// roll it back. Look up the trusted lease by digest. Take the job lock before
// updating the token, so concurrent revocation cannot invert the lock order.
func (b Store) consume(ctx context.Context, s Scope, peer [32]byte, token string, receipt *Receipt) (Grant, error) {
	if !b.enabled() || len(token) != 43 {
		return Grant{}, ErrDenied
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != 32 {
		return Grant{}, ErrDenied
	}
	hash := sha256.Sum256(raw)
	var grant Grant
	var accepted bool
	err = pgx.BeginFunc(ctx, b.Pool, func(tx pgx.Tx) error {
		var phase string
		var samePeer bool
		actual := Scope{Version: 1}
		err := tx.QueryRow(ctx, `SELECT c.org_id,c.run_id,c.attempt,c.side,a.fence,c.peer=$2,c.phase,c.max_bytes
   FROM attempt_capabilities c JOIN job_attempts a USING(org_id,run_id,attempt)
   WHERE c.token_digest=$1`, hash[:], peer[:]).Scan(&actual.Org, &actual.Job, &actual.Attempt, &actual.Side, &actual.Fence, &samePeer, &phase, &grant.MaxBytes)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		burn := func() error {
			_, err := tx.Exec(ctx, "UPDATE attempt_capabilities SET phase='revoked',token_digest=NULL WHERE token_digest=$1", hash[:])
			return err
		}
		upload := receipt != nil
		if s != actual || !samePeer || upload != (phase == "upload") || upload && (receipt.Size < 1 || receipt.Size > grant.MaxBytes) {
			return burn()
		}
		l := scheduler.Lease{OrgID: s.Org, RunID: s.Job, Attempt: s.Attempt, Fence: s.Fence}
		if err = scheduler.LockActive(ctx, tx, l); errors.Is(err, scheduler.ErrStale) {
			return burn()
		} else if err != nil {
			return err
		}
		// Recheck both clocks after all lock waits. Consume and rotate in one
		// update. Tokens cannot be recovered from the resulting receipt.
		var next []byte
		var size *int
		var checksum *string
		if upload {
			size = &receipt.Size
			checksum = &receipt.SHA256
		} else {
			grant.Upload, next = mint()
		}
		err = tx.QueryRow(ctx, `UPDATE attempt_capabilities c
    SET token_digest=$2,phase=CASE WHEN $2::bytea IS NULL THEN 'closed' ELSE 'upload' END,
       expires_at=least(j.deadline,clock_timestamp()+interval '30 seconds'),size=$3,checksum=decode($4,'hex')
    FROM jobs j JOIN runs r ON (r.org_id,r.id)=(j.org_id,j.run_id)
    WHERE c.token_digest=$1 AND (j.org_id,j.run_id,j.attempt)=(c.org_id,c.run_id,c.attempt)
      AND c.expires_at>clock_timestamp() AND j.lease_until>clock_timestamp()
    RETURNING j.deadline,r.seed,r.exploration_scope,CASE WHEN c.side='base' THEN r.base_sha ELSE r.head_sha END`, hash[:], next, size, checksum).Scan(&grant.Deadline, &grant.Seed, &grant.Exploration, &grant.Revision)
		if errors.Is(err, pgx.ErrNoRows) {
			return burn()
		}
		if err != nil {
			return err
		}
		grant.Scope = s
		accepted = true
		return nil
	})
	if err != nil {
		return Grant{}, err
	}
	if !accepted {
		return Grant{}, ErrDenied
	}
	return grant, nil
}

func (b Store) Revoke(ctx context.Context, l scheduler.Lease) error {
	if !b.enabled() {
		return ErrDenied
	}
	return pgx.BeginFunc(ctx, b.Pool, func(tx pgx.Tx) error {
		// One statement per lock stage to see credentials issued while we waited.
		_, err := tx.Exec(ctx, `UPDATE job_attempts SET capability_state='revoked'
     WHERE org_id=$1 AND run_id=$2 AND attempt=$3 AND fence=$4 AND capability_state<>'revoked'`, l.OrgID, l.RunID, l.Attempt, l.Fence)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE attempt_capabilities c SET phase='revoked',token_digest=NULL
    FROM job_attempts a WHERE (a.org_id,a.run_id,a.attempt)=(c.org_id,c.run_id,c.attempt)
    AND (a.org_id,a.run_id,a.attempt,a.fence)=($1,$2,$3,$4) AND c.token_digest IS NOT NULL`, l.OrgID, l.RunID, l.Attempt, l.Fence)
		return err
	})
}

// Expire erases a bounded batch of spent digests. Authorization always checks
// the lease and expiration inline, independent of this maintenance operation.
func (b Store) Expire(ctx context.Context) (int64, error) {
	if !b.enabled() {
		return 0, ErrDenied
	}
	tag, err := b.Pool.Exec(ctx, `WITH due AS (
     SELECT token_digest FROM attempt_capabilities
     WHERE token_digest IS NOT NULL AND expires_at<=statement_timestamp()
     ORDER BY expires_at LIMIT 64 FOR UPDATE SKIP LOCKED
   ) UPDATE attempt_capabilities c SET token_digest=NULL,phase='revoked'
     FROM due WHERE c.token_digest=due.token_digest`)
	return tag.RowsAffected(), err
}
