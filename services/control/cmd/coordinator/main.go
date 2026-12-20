package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
	"github.com/nk10nikhil/BranchMind/services/control/internal/local"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	p, err := database.Pool(ctx, "bm_scheduler")
	if err != nil {
		slog.Error("scheduler database unavailable")
		os.Exit(1)
	}
	defer p.Close()
	q := scheduler.Queue{Pool: p}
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
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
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
