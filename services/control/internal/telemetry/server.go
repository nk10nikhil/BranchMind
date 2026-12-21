package telemetry

import (
	"context"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Server struct {
	path    string
	http    *http.Server
	stopped chan struct{}
	once    sync.Once
	err     error
}

// net/http errors may incorporate untrusted request data.
type safeLog struct{ logger *slog.Logger }

func (l safeLog) Write(raw []byte) (int, error) {
	l.logger.Warn("private metrics HTTP error")
	return len(raw), nil
}

func (s *Server) Path() string { return s.path }

// Listen never binds a TCP address or accepts an operator-supplied path.
// Close the listener before closing the coordinator pool.
func Listen(ctx context.Context, p *pgxpool.Pool) (*Server, error) {
	if os.Getenv("BM_ENV") != "local" || os.Geteuid() == 0 || p == nil || p.Config().ConnConfig.User != "bm_scheduler" {
		return nil, errors.New("local unprivileged scheduler required")
	}
	dir, err := os.MkdirTemp("/tmp", "bm-metrics-")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "metrics.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, errors.Join(err, os.Remove(dir))
	}
	if err = os.Chmod(path, 0600); err != nil {
		return nil, errors.Join(err, ln.Close(), os.Remove(dir))
	}
	s := &Server{path: path, stopped: make(chan struct{}), http: &http.Server{
		Handler:     metrics(func(ctx context.Context) (snapshot, error) { return collect(ctx, p) }),
		BaseContext: func(net.Listener) context.Context { return ctx },
		ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second, MaxHeaderBytes: 4096,
		ErrorLog: log.New(safeLog{slog.Default()}, "", 0),
	}}
	s.http.SetKeepAlivesEnabled(false)
	go func() {
		defer close(s.stopped)
		if err := s.http.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			slog.Error("private metrics server stopped unexpectedly")
		}
	}()
	return s, nil
}

func (s *Server) Close() error {
	s.once.Do(func() {
		err := s.http.Close()
		<-s.stopped
		s.err = errors.Join(err, os.Remove(filepath.Dir(s.path)))
	})
	return s.err
}

func metrics(read func(context.Context) (snapshot, error)) http.Handler {
	slot := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.RequestURI != "/metrics" || r.Method != http.MethodGet || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			http.NotFound(w, r)
			return
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			http.Error(w, "collector busy", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 750*time.Millisecond)
		defer cancel()
		s, err := read(ctx)
		if err != nil || ctx.Err() != nil {
			http.Error(w, "metrics unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		if _, err := io.WriteString(w, s.render()); err != nil {
			slog.Warn("private metrics response interrupted")
		}
	})
}
