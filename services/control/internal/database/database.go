// Package database keeps administrative migration access separate from runtime pools.
package database

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LocalDSN restricts synthetic services to a Unix socket on this host.
func LocalDSN(role string) (string, error) {
	if os.Getenv("BM_ENV") != "local" || !filepath.IsAbs(os.Getenv("PGHOST")) || os.Getenv("PGDATABASE") != "branchmind_local" {
		return "", errors.New("requires BM_ENV=local, PGDATABASE=branchmind_local and an absolute PGHOST socket directory")
	}
	if role != "bm_api" && role != "bm_scheduler" && role != "bm_migrate" {
		return "", errors.New("invalid role")
	}
	return "user=" + role, nil
}

func Pool(ctx context.Context, role string) (*pgxpool.Pool, error) {
	dsn, err := LocalDSN(role)
	if err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	c := cfg.ConnConfig
	if c.Host != os.Getenv("PGHOST") || c.Database != "branchmind_local" || c.User != role || len(c.Fallbacks) > 0 {
		return nil, errors.New("local database required")
	}
	cfg.MaxConns = 8
	cfg.MaxConnIdleTime = 5 * time.Minute
	c.ConnectTimeout = 3 * time.Second
	c.RuntimeParams["statement_timeout"] = "5000"
	c.RuntimeParams["lock_timeout"] = "2000"
	c.RuntimeParams["idle_in_transaction_session_timeout"] = "5000"
	c.RuntimeParams["timezone"] = "UTC"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if role != "bm_migrate" {
		var safe bool
		err = pool.QueryRow(ctx, `SELECT current_user=$1 AND NOT rolsuper AND NOT rolbypassrls AND NOT rolcreaterole AND NOT rolcreatedb
    AND NOT EXISTS (SELECT FROM pg_tables WHERE schemaname='public' AND tableowner=current_user)
    FROM pg_roles WHERE rolname=current_user`, role).Scan(&safe)
		if err != nil || !safe {
			pool.Close()
			return nil, errors.New("runtime connection or privilege check failed")
		}
	}
	return pool, nil
}

func Migrate(ctx context.Context, pool *pgxpool.Pool, dir string) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("empty migrations")
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(705403);
    CREATE TABLE IF NOT EXISTS schema_versions (filename text PRIMARY KEY, digest bytea NOT NULL, applied_at timestamptz NOT NULL DEFAULT clock_timestamp())`); err != nil {
			return err
		}
		for i, f := range files {
			if f.IsDir() || !strings.HasPrefix(f.Name(), fmt.Sprintf("%03d_", i+1)) || !strings.HasSuffix(f.Name(), ".sql") {
				return errors.New("unexpected migration sequence")
			}
			raw, err := os.ReadFile(filepath.Join(dir, f.Name()))
			if err != nil {
				return err
			}
			sum := sha256.Sum256(raw)
			var unchanged bool
			err = tx.QueryRow(ctx, "SELECT digest=$2 FROM schema_versions WHERE filename=$1", f.Name(), sum[:]).Scan(&unchanged)
			if err == nil {
				if !unchanged {
					return fmt.Errorf("migration drift %s", f.Name())
				}
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if _, err = tx.Exec(ctx, string(raw)); err != nil {
				return fmt.Errorf("migration %s: %w", f.Name(), err)
			}
			if _, err = tx.Exec(ctx, "INSERT INTO schema_versions(filename,digest) VALUES($1,$2)", f.Name(), sum[:]); err != nil {
				return err
			}
		}
		var n int
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM schema_versions").Scan(&n); err != nil {
			return err
		}
		if n != len(files) {
			return errors.New("unexpected newer schema")
		}
		return nil
	})
}
