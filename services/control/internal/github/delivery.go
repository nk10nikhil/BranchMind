// Package github validates GitHub App deliveries. It never fetches a URL from
// the payload or executes PR code. Only bound numeric identities reach storage.
package github

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrDenied = errors.New("unverified delivery")
var ErrConflict = errors.New("conflicting delivery")
var deliveryID = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")
var sha = regexp.MustCompile("^[a-f0-9]{40}$")

type ref struct {
	SHA  string
	Repo struct{ ID int64 }
}
type event struct {
	Installation struct {
		ID      int64
		AppID   int64 `json:"app_id"`
		Account struct{ ID int64 }
	}
	Repository struct{ ID int64 }
	Number     int32
	Action     string
	PR         *struct {
		UpdatedAt  *time.Time `json:"updated_at"`
		Base, Head ref
		Draft      bool
	} `json:"pull_request"`
}
type Delivery struct {
	Installation, Repository int64
	Number                   int32
	ID, Action, Base, Head   string
	hash                     [32]byte
	updatedAt                *time.Time
}

func Verify(secret []byte, id, kind, signature string, body []byte) (Delivery, error) {
	if len(secret) < 32 || !deliveryID.MatchString(id) || (kind != "pull_request" && kind != "installation") || len(signature) != 71 || !strings.HasPrefix(signature, "sha256=") || len(body) > 1<<20 {
		return Delivery{}, ErrDenied
	}
	given, err := hex.DecodeString(signature[7:])
	if err != nil {
		return Delivery{}, ErrDenied
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	if !hmac.Equal(given, mac.Sum(nil)) {
		return Delivery{}, ErrDenied
	}
	var e event
	if json.Unmarshal(body, &e) != nil || e.Installation.ID <= 0 {
		return Delivery{}, ErrDenied
	}
	d := Delivery{Installation: e.Installation.ID, ID: id, Action: e.Action, hash: sha256.Sum256(body)}
	if kind == "installation" {
		// Only the body is signed. A different event such as a deleted issue
		// must not become an uninstall by substituting a delivery header.
		if (e.Action != "suspend" && e.Action != "deleted") || e.Installation.AppID <= 0 || e.Installation.Account.ID <= 0 || e.PR != nil || e.Repository.ID != 0 || e.Number != 0 {
			return Delivery{}, ErrDenied
		}
		return d, nil
	}
	if e.PR == nil || e.Number <= 0 || e.Repository.ID <= 0 || e.PR.Head.Repo.ID != e.Repository.ID || e.PR.Base.Repo.ID != e.Repository.ID || !sha.MatchString(e.PR.Head.SHA) || !sha.MatchString(e.PR.Base.SHA) {
		return Delivery{}, ErrDenied
	}
	switch e.Action {
	case "opened", "reopened", "ready_for_review", "synchronize":
		if e.PR.Draft {
			return Delivery{}, ErrDenied
		}
	case "closed":
		if e.PR.UpdatedAt == nil || e.PR.UpdatedAt.IsZero() {
			return Delivery{}, ErrDenied
		}
	default:
		return Delivery{}, ErrDenied
	}
	d.Repository, d.Number, d.Base, d.Head, d.updatedAt = e.Repository.ID, e.Number, e.PR.Base.SHA, e.PR.Head.SHA, e.PR.UpdatedAt
	return d, nil
}
func (d Delivery) Save(ctx context.Context, pool *pgxpool.Pool) error {
	if d.Installation <= 0 || d.hash == ([32]byte{}) {
		return ErrDenied
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('bm.gh_action',$1,true),set_config('bm.gh_delivery',$2,true)", d.Action, d.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('bm.installation',$1,true),set_config('bm.repository',$2,true)", strconv.FormatInt(d.Installation, 10), strconv.FormatInt(d.Repository, 10)); err != nil {
			return err
		}
		// A suspension waits for prior intake and blocks new requests until the
		// binding is disabled. Distinct PRs within an installation can run together.
		if d.Action == "suspend" || d.Action == "deleted" {
			return d.revoke(ctx, tx)
		}
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1::bigint)", -d.Installation); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1),$2::int)", strconv.FormatInt(d.Repository, 10), d.Number); err != nil {
			return err
		}
		var org, project string
		var service bool
		err := tx.QueryRow(ctx, "SELECT org_id,project_id,service_actor IS NOT NULL FROM repository_bindings WHERE enabled AND installation_id=$1 AND repository_id=$2", d.Installation, d.Repository).Scan(&org, &project, &service)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
		if service && (d.updatedAt == nil || d.updatedAt.IsZero()) {
			return ErrDenied
		}
		if _, err = tx.Exec(ctx, "SELECT set_config('bm.org',$1,true)", org); err != nil {
			return err
		}
		fresh, err := d.receipt(ctx, tx, org, project)
		if err != nil || !fresh {
			return err
		}
		return d.enqueue(ctx, tx, org)
	})
}

// A replay can change the unsigned delivery header. Serialize identical bodies
// via the installation / PR locks and reject conflicting reuse of a delivery ID.
func (d Delivery) receipt(ctx context.Context, tx pgx.Tx, org, project string) (bool, error) {
	var sum []byte
	err := tx.QueryRow(ctx, `SELECT payload_digest FROM webhook_receipts
 WHERE org_id=$1 AND (delivery_id=$2 OR (installation_id=$3 AND payload_digest=$4))
 ORDER BY (delivery_id=$2) DESC LIMIT 1`, org, d.ID, d.Installation, d.hash[:]).Scan(&sum)
	if err == nil {
		if !bytes.Equal(sum, d.hash[:]) {
			return false, ErrConflict
		}
		return false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO webhook_receipts(org_id,project_id,delivery_id,installation_id,repository_id,payload_digest,installation_action)
 VALUES($1,nullif($2::text,'')::uuid,$3,$4,nullif($5::bigint,0),$6,CASE WHEN $5=0 THEN $7::text END)
 ON CONFLICT DO NOTHING`, org, project, d.ID, d.Installation, d.Repository, d.hash[:], d.Action)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() != 1 {
		return false, ErrConflict
	}
	return true, nil
}
