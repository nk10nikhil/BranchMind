package api

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// Process-local windows for the loopback server. The global ceiling bounds
// both request work and the number of distinct keys kept for one minute.
type limits struct {
	mu     sync.Mutex
	reset  time.Time
	counts map[string]int
}

func (l *limits) reserve(now time.Time, keys ...limit) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.reset) {
		l.reset = now.Add(time.Minute)
		l.counts = make(map[string]int)
	}
	for _, k := range keys {
		if l.counts[k.key] >= k.max {
			return false
		}
	}
	for _, k := range keys {
		l.counts[k.key]++
	}
	return true
}

type limit struct {
	key string
	max int
}

func (l *limits) inbound(r *http.Request) bool {
	now := time.Now()
	if !l.reserve(now, limit{"server", 600}) {
		return false
	}
	if r.Method != "POST" {
		return true
	}
	// Only the socket peer is authoritative. The local listener has no proxy.
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		peer = "unknown"
	}
	switch r.URL.Path {
	case "/v1/local/session":
		return l.reserve(now, limit{"login:" + peer, 60})
	case hookPath:
		return l.reserve(now, limit{"delivery:" + peer, 120})
	}
	return true
}

// Charge tenant limits only after membership has been verified. Never use
// raw organization headers, session tokens or variable route IDs as keys.
func (l *limits) authenticated(actor, org, pattern string) bool {
	keys := []limit{{"actor:" + actor, 300}}
	if org != "" {
		keys = append(keys, limit{"tenant:" + org, 480})
	}
	max := 0
	switch pattern {
	case "GET /v1/projects/{id}/offboarding-preview", "GET /v1/organizations/{id}/offboarding-preview":
		max = 10
	case "POST /v1/integrations/github/deliveries/{id}/reconcile", "POST /v1/runs/{id}/retention-hold":
		max = 10
	case "POST /v1/organizations/{id}/invitations", "POST /v1/organizations/{id}/members/remove", "POST /v1/organizations/{id}/members/role":
		max = 20
	case "POST /v1/projects/{id}/runs", "POST /v1/runs/{id}/retry", "POST /v1/findings/{id}/replay":
		max = 40
	case "GET /v1/runs/{id}/report":
		max = 60
	}
	if max > 0 {
		keys = append(keys, limit{pattern + ":" + actor, max})
	}
	return l.reserve(time.Now(), keys...)
}
