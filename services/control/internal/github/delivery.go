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
	Installation struct{ ID int64 }
	Repository   struct{ ID int64 }
	Number       int32
	Action       string
	PR           struct {
		Base, Head ref
		Draft      bool
	} `json:"pull_request"`
}
type Delivery struct {
	Installation, Repository int64
	Number                   int32
	ID, Action, Base, Head   string
	hash                     [32]byte
}

func Verify(secret []byte, id, kind, signature string, body []byte) (Delivery, error) {
	if len(secret) < 32 || !deliveryID.MatchString(id) || kind != "pull_request" || len(signature) != 71 || !strings.HasPrefix(signature, "sha256=") || len(body) > 1<<20 {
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
	if json.Unmarshal(body, &e) != nil || e.Number <= 0 || e.Installation.ID <= 0 || e.Repository.ID <= 0 || e.PR.Head.Repo.ID != e.Repository.ID || e.PR.Base.Repo.ID != e.Repository.ID || !sha.MatchString(e.PR.Head.SHA) || !sha.MatchString(e.PR.Base.SHA) {
		return Delivery{}, ErrDenied
	}
	switch e.Action {
	case "opened", "reopened", "ready_for_review", "synchronize":
		if e.PR.Draft {
			return Delivery{}, ErrDenied
		}
	case "closed":
	default:
		return Delivery{}, ErrDenied
	}
	return Delivery{e.Installation.ID, e.Repository.ID, e.Number, id, e.Action, e.PR.Base.SHA, e.PR.Head.SHA, sha256.Sum256(body)}, nil
}
func (d Delivery) Save(ctx context.Context, pool *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('bm.installation',$1,true),set_config('bm.repository',$2,true)", strconv.FormatInt(d.Installation, 10), strconv.FormatInt(d.Repository, 10)); err != nil {
			return err
		}
		var org, project string
		err := tx.QueryRow(ctx, "SELECT org_id,project_id FROM repository_bindings WHERE enabled AND installation_id=$1 AND repository_id=$2", d.Installation, d.Repository).Scan(&org, &project)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "SELECT set_config('bm.org',$1,true)", org); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO webhook_receipts(org_id,project_id,delivery_id,installation_id,repository_id,payload_digest)
  VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, org, project, d.ID, d.Installation, d.Repository, d.hash[:])
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var sum []byte
			if err = tx.QueryRow(ctx, "SELECT payload_digest FROM webhook_receipts WHERE org_id=$1 AND delivery_id=$2", org, d.ID).Scan(&sum); err != nil {
				return err
			}
			if !bytes.Equal(sum, d.hash[:]) {
				return ErrConflict
			}
			return nil
		}
		_, err = tx.Exec(ctx, `INSERT INTO github_outbox(org_id,delivery_id,pr_number,event_action,base_sha,head_sha) VALUES($1,$2,$3,$4,$5,$6)`, org, d.ID, d.Number, d.Action, d.Base, d.Head)
		return err
	})
}
