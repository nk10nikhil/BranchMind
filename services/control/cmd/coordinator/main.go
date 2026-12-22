package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/broker"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
	"github.com/nk10nikhil/BranchMind/services/control/internal/github"
	"github.com/nk10nikhil/BranchMind/services/control/internal/local"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
	"github.com/nk10nikhil/BranchMind/services/control/internal/telemetry"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	p, err := database.Pool(ctx, "bm_scheduler")
	if err != nil {
		return errors.New("scheduler database unavailable")
	}
	defer p.Close()
	switch os.Getenv("BM_QUEUE_METRICS") {
	case "", "0":
	case "1":
		m, err := telemetry.Listen(ctx, p)
		if err != nil {
			return errors.New("private metrics listener unavailable")
		}
		defer func() {
			if m.Close() != nil {
				slog.Error("private metrics cleanup failed")
			}
		}()
		slog.Info("private queue metrics ready", "socket", m.Path())
	default:
		return errors.New("BM_QUEUE_METRICS must be 0 or 1")
	}
	q := scheduler.Queue{Pool: p}
	switch os.Getenv("BM_LOCAL_EXPIRY") {
	case "", "0":
	case "1":
		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if _, err := q.ExpireProgress(ctx); err != nil && ctx.Err() == nil {
						slog.Warn("expired graph cleanup deferred")
					}
					for range 8 {
						err := local.SweepOne(ctx, p)
						if errors.Is(err, pgx.ErrNoRows) {
							break
						}
						if err != nil && ctx.Err() == nil {
							slog.Warn("local expiry deferred or quarantined")
							break
						}
					}
				}
			}
		}()
		defer func() { <-done }()
	default:
		return errors.New("BM_LOCAL_EXPIRY must be 0 or 1")
	}
	deliveries := github.Batch{Pool: p}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				lease, err := q.Claim(ctx)
				if err != nil {
					if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
						slog.Error("claim failed")
					}
					continue
				}
				if err = local.Execute(ctx, q, lease); err != nil && ctx.Err() == nil && !errors.Is(err, scheduler.ErrStale) {
					slog.Warn("fixture attempt interrupted", "attempt", lease.Attempt, "run", lease.RunID)
				}
			}
		}
	}()
	defer func() { <-stopped }()
	expiry := time.NewTicker(15 * time.Second)
	defer expiry.Stop()
	grants := broker.Store{Pool: p}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-expiry.C:
			if _, err := grants.Expire(ctx); err != nil && ctx.Err() == nil {
				slog.Error("grant expiry deferred")
			}
		case <-ticker.C:
			if _, err := q.ProcessRemoval(ctx); err != nil && ctx.Err() == nil {
				slog.Error("local project removal deferred")
			}
			for range 8 {
				if err := deliveries.CancelOrphan(ctx); err != nil {
					if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
						slog.Error("comparison cancellation failed")
					}
					break
				}
			}
			for range 32 {
				err = q.Recover(ctx)
				if err != nil {
					if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
						slog.Error("recovery failed")
					}
					break
				}
			}
		}
	}
}
