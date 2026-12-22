// Package broker exercises the private capability protocol against local
// synthetic jobs only. Neither the public API nor the worker owns this store.
package broker

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrDenied = errors.New("capability denied")

type Store struct{ Pool *pgxpool.Pool }
type Scope struct {
	Version int    `json:"version"`
	Org     string `json:"org"`
	Job     string `json:"job"`
	Attempt string `json:"attempt"`
	Side    string `json:"side"`
	Fence   int64  `json:"fence"`
}
type Grant struct {
	Scope       Scope     `json:"scope"`
	Exploration string    `json:"exploration"`
	Revision    string    `json:"revision"`
	Seed        int       `json:"seed"`
	Deadline    time.Time `json:"deadline"`
	MaxBytes    int       `json:"maxBytes"`
	Upload      string    `json:"upload"`
}
type Receipt struct {
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
}
