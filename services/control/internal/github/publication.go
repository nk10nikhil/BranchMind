package github

import (
	"context"
	"crypto/sha256"
	"errors"
	"github.com/jackc/pgx/v5"
)

type intent struct {
	ID         int64
	Conclusion string
	Details    [32]byte
}

func expected(id int64, conclusion, details string) intent {
	return intent{id, conclusion, sha256.Sum256([]byte(details))}
}

// The database only grants access to the current claim. Never change the
// intended conclusion in response to an ambiguous provider write.
func (b Batch) publication(ctx context.Context, w Work, save *intent) (intent, error) {
	var stored intent
	err := pgx.BeginFunc(ctx, b.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('bm.claim',$1,true)", w.Claim); err != nil {
			return err
		}
		if save != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO check_publications(org_id,delivery_id,check_id,conclusion,details_digest)
       VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, w.Org, w.ID, save.ID, save.Conclusion, save.Details[:]); err != nil {
				return err
			}
		}
		var digest []byte
		err := tx.QueryRow(ctx, `SELECT check_id,conclusion,details_digest FROM check_publications WHERE org_id=$1 AND delivery_id=$2`, w.Org, w.ID).Scan(&stored.ID, &stored.Conclusion, &digest)
		if errors.Is(err, pgx.ErrNoRows) && save == nil {
			return nil
		}
		if err != nil {
			return err
		}
		copy(stored.Details[:], digest)
		if save != nil && *save != stored {
			return ErrProvider
		}
		return nil
	})
	return stored, err
}
