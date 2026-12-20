package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nk10nikhil/BranchMind/services/control/internal/api"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
	"github.com/nk10nikhil/BranchMind/services/control/internal/local"
)

func serve(ctx context.Context) error {
	pool, err := database.Pool(ctx, "bm_api")
	if err != nil {
		return err
	}
	defer pool.Close()
	origin := os.Getenv("BM_WEB_ORIGIN")
	if origin == "" {
		origin = "http://127.0.0.1:3000"
	}
	base, head, err := local.Revisions(ctx)
	if err != nil {
		return err
	}
	app, err := api.New(pool, origin, api.Revisions{Base: base, Head: head})
	if err != nil {
		return err
	}
	server := &http.Server{Addr: "127.0.0.1:8080", Handler: app, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		deadline, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		return server.Shutdown(deadline)
	}
}
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("local API unavailable, check database, fixture runtime and port 8080")
		os.Exit(1)
	}
}
