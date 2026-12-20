package api

import (
	"errors"
	"github.com/nk10nikhil/BranchMind/services/control/internal/github"
	"io"
	"net/http"
	"strings"
)

const hookPath = "/v1/integrations/github/webhook"

func (a *API) hook(w http.ResponseWriter, r *http.Request) {
	if len(a.hookSecret) < 32 {
		fail(w, problem{503, "disabled", "GitHub integration is not configured."})
		return
	}
	if strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0] != "application/json" || r.Header.Get("Origin") != "" {
		fail(w, invalid)
		return
	}
	for _, name := range []string{"X-GitHub-Delivery", "X-GitHub-Event", "X-Hub-Signature-256"} {
		if len(r.Header.Values(name)) != 1 {
			fail(w, denied)
			return
		}
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		fail(w, problem{413, "too_large", "Use a smaller webhook payload."})
		return
	}
	d, err := github.Verify(a.hookSecret, r.Header.Get("X-GitHub-Delivery"), r.Header.Get("X-GitHub-Event"), r.Header.Get("X-Hub-Signature-256"), raw)
	if err == nil {
		err = d.Save(r.Context(), a.db)
	}
	switch {
	case errors.Is(err, github.ErrDenied):
		fail(w, denied)
	case errors.Is(err, github.ErrConflict):
		fail(w, conflict)
	case err != nil:
		fail(w, err)
	default:
		write(w, 202, map[string]bool{"accepted": true})
	}
}
