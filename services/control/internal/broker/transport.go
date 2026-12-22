package broker

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

type Backend interface {
	Exchange(context.Context, Scope, [32]byte, string) (Grant, error)
	Acknowledge(context.Context, Scope, [32]byte, string, []byte) (Receipt, error)
}

var _ Backend = Store{}

const (
	maxPayload  = 1 << 20
	maxEnvelope = 4096
)

// NewServer configures a private synthetic broker. It never binds a socket.
// Only the test harness supplies an ephemeral identity and a private client CA.
func NewServer(backend Backend, identity tls.Certificate, trustedClients *x509.CertPool) (*http.Server, error) {
	if backend == nil || identity.PrivateKey == nil || len(identity.Certificate) == 0 ||
		trustedClients == nil || trustedClients.Equal(x509.NewCertPool()) {
		return nil, ErrDenied
	}
	leaf, err := x509.ParseCertificate(identity.Certificate[0])
	if err != nil || leaf.IsCA || !current(leaf) {
		return nil, ErrDenied
	}
	identity.Leaf = leaf
	return &http.Server{
		Handler: &transport{backend: backend, slots: make(chan struct{}, 8)},
		TLSConfig: &tls.Config{
			MinVersion:             tls.VersionTLS13,
			Certificates:           []tls.Certificate{identity},
			ClientAuth:             tls.RequireAndVerifyClientCert,
			ClientCAs:              trustedClients.Clone(),
			SessionTicketsDisabled: true,
		},
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       10 * time.Second,
		MaxHeaderBytes:    8192,
	}, nil
}

type transport struct {
	backend Backend
	slots   chan struct{}
}

func current(cert *x509.Certificate) bool {
	now := time.Now()
	return !now.Before(cert.NotBefore) && now.Before(cert.NotAfter)
}

// Recheck the verified peer on each request, including persistent connections.
// Forwarded identity headers cannot authenticate a caller.
func peerFingerprint(state *tls.ConnectionState) ([32]byte, bool) {
	if state == nil || !state.HandshakeComplete || state.Version != tls.VersionTLS13 ||
		len(state.VerifiedChains) == 0 || len(state.VerifiedChains[0]) == 0 || len(state.PeerCertificates) == 0 {
		return [32]byte{}, false
	}
	leaf := state.VerifiedChains[0][0]
	if leaf.IsCA || !leaf.Equal(state.PeerCertificates[0]) {
		return [32]byte{}, false
	}
	for _, cert := range state.VerifiedChains[0] {
		if !current(cert) {
			return [32]byte{}, false
		}
	}
	return sha256.Sum256(leaf.Raw), true
}

func (t *transport) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	peer, ok := peerFingerprint(r.TLS)
	if !ok || len(r.Header.Values("Origin")) != 0 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	limit := maxEnvelope
	switch r.RequestURI {
	case "/v1/exchange":
	case "/v1/acknowledge":
		limit += base64.StdEncoding.EncodedLen(maxPayload)
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(r.Header.Values("Authorization")) != 1 || len(token) != 43 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(token); err != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.Header.Get("Content-Type") != "application/json" || len(r.Header.Values("Content-Type")) != 1 ||
		len(r.Header.Values("Content-Encoding")) != 0 {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	select {
	case t.slots <- struct{}{}:
		defer func() { <-t.slots }()
	default:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(limit)))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var result any
	if r.RequestURI == "/v1/exchange" {
		var in struct {
			Scope *Scope `json:"scope"`
		}
		if json.Unmarshal(body, &in, json.RejectUnknownMembers(true)) != nil || in.Scope == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, err = t.backend.Exchange(ctx, *in.Scope, peer, token)
	} else {
		var in struct {
			Scope *Scope `json:"scope"`
			Data  []byte `json:"data"`
		}
		if json.Unmarshal(body, &in, json.RejectUnknownMembers(true)) != nil || in.Scope == nil ||
			len(in.Data) == 0 || len(in.Data) > maxPayload {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, err = t.backend.Acknowledge(ctx, *in.Scope, peer, token, in.Data)
	}
	if errors.Is(err, ErrDenied) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	out, err := json.Marshal(result)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(out); err != nil {
		slog.Warn("broker response interrupted")
	}
}
