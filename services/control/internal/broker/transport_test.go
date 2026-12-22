package broker

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

// Generate all keys in memory. Only the test server opens a loopback socket.
func identity(t *testing.T, parent *tls.Certificate, usage x509.ExtKeyUsage) tls.Certificate {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
	}
	issuer, signer := template, key
	if parent == nil {
		template.IsCA = true
		template.BasicConstraintsValid = true
		template.KeyUsage = x509.KeyUsageCertSign
	} else {
		template.ExtKeyUsage = []x509.ExtKeyUsage{usage}
		template.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
		issuer, signer = parent.Leaf, parent.PrivateKey.(ed25519.PrivateKey)
	}
	der, err := x509.CreateCertificate(rand.Reader, template, issuer, pub, signer)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

type mockAuthority struct {
	peer      [32]byte
	grant     Grant
	bootstrap string
	calls     atomic.Int32
}

func (m *mockAuthority) Exchange(ctx context.Context, s Scope, peer [32]byte, token string) (Grant, error) {
	m.calls.Add(1)
	if _, ok := ctx.Deadline(); !ok || peer != m.peer || s != m.grant.Scope {
		return Grant{}, ErrDenied
	}
	if token != m.bootstrap {
		return Grant{}, errors.New("unexpected bearer " + token)
	}
	return m.grant, nil
}
func (m *mockAuthority) Acknowledge(_ context.Context, s Scope, peer [32]byte, token string, data []byte) (Receipt, error) {
	m.calls.Add(1)
	if peer != m.peer || s != m.grant.Scope || token != m.grant.Upload {
		return Receipt{}, ErrDenied
	}
	sum := sha256.Sum256(data)
	return Receipt{Size: len(data), SHA256: hex.EncodeToString(sum[:])}, nil
}

type testBroker struct {
	t      *testing.T
	ts     *httptest.Server
	roots  *x509.CertPool
	server tls.Certificate
}

func startBroker(t *testing.T, store Backend, ca tls.Certificate) testBroker {
	t.Helper()
	server := identity(t, &ca, x509.ExtKeyUsageServerAuth)
	roots := x509.NewCertPool()
	roots.AddCert(ca.Leaf)
	if _, err := NewServer(store, server, nil); !errors.Is(err, ErrDenied) {
		t.Fatal("accepted missing trust roots")
	}
	cfg, err := NewServer(store, server, roots)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(nil)
	ts.Config, ts.TLS = cfg, cfg.TLSConfig
	ts.StartTLS()
	t.Cleanup(ts.Close)
	return testBroker{t, ts, roots, server}
}
func (b testBroker) client(max uint16, certs ...tls.Certificate) *http.Client {
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: b.roots, Certificates: certs, MaxVersion: max}}
	b.t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func (tb testBroker) encode(v any) string {
	t := tb.t
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func (b testBroker) request(path, token, body string) *http.Request {
	t := b.t
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), "POST", b.ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	return r
}
func (b testBroker) check(c *http.Client, r *http.Request, status int) []byte {
	t := b.t
	t.Helper()
	res, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status || res.TLS.Version != tls.VersionTLS13 || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Access-Control-Allow-Origin") != "" || res.Header.Get("Location") != "" || status != 200 && len(body) != 0 {
		t.Fatalf("status %d, want %d. read error %v", res.StatusCode, status, err)
	}
	return body
}

func TestMutualTLS(t *testing.T) {
	ca := identity(t, nil, 0)
	guest := identity(t, &ca, x509.ExtKeyUsageClientAuth)
	scope := Scope{Version: 1, Org: "608a4dd4-a491-49d4-abd4-8f2d243b0b29", Job: "c9e8fba3-050e-44af-aa9c-8ca00819f8c2", Attempt: "a6290da2-ee2c-46f7-aaa6-e91f4a88cc05", Side: "base", Fence: 7}
	secret := func() string { return base64.RawURLEncoding.EncodeToString(randBytes(t, 32)) }
	store := &mockAuthority{peer: sha256.Sum256(guest.Leaf.Raw), bootstrap: secret(),
		grant: Grant{Scope: scope, Revision: strings.Repeat("a", 40), Seed: 42, Deadline: time.Now().UTC().Add(time.Minute), MaxBytes: maxPayload, Upload: secret()}}
	b := startBroker(t, store, ca)
	client, encode, request, check := b.client, b.encode, b.request, b.check
	exchange := "/v1/exchange"
	ack := "/v1/acknowledge"
	payload := encode(map[string]any{"scope": scope})
	foreign := identity(t, nil, 0)
	for _, c := range []*http.Client{client(tls.VersionTLS12, guest), client(tls.VersionTLS13), client(tls.VersionTLS13, identity(t, &foreign, x509.ExtKeyUsageClientAuth)), client(tls.VersionTLS13, b.server)} {
		if res, err := c.Do(request(exchange, store.bootstrap, payload)); err == nil {
			res.Body.Close()
			t.Fatal("expected TLS handshake rejection")
		}
	}
	if store.calls.Load() != 0 {
		t.Fatal("unverified credentials reached authority")
	}
	c := client(tls.VersionTLS13, guest)
	other := client(tls.VersionTLS13, identity(t, &ca, x509.ExtKeyUsageClientAuth))
	check(other, request(exchange, store.bootstrap, payload), 403)
	check(c, request(exchange, secret(), payload), 503)
	var grant Grant
	if json.Unmarshal(check(c, request(exchange, store.bootstrap, payload), 200), &grant) != nil || grant != store.grant {
		t.Fatal("invalid grant")
	}
	data := bytes.Repeat([]byte{0xfc}, maxPayload)
	upload := func(data []byte) string { return encode(map[string]any{"scope": scope, "data": data}) }
	var receipt Receipt
	sum := sha256.Sum256(data)
	if json.Unmarshal(check(c, request(ack, grant.Upload, upload(data)), 200), &receipt) != nil || receipt.Size != maxPayload || receipt.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal("invalid receipt")
	}
	before := store.calls.Load()
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{exchange + "?query=1", payload, 404}, {"/v1//exchange", payload, 404}, {exchange + "/", payload, 404},
		{exchange, payload + "{}", 400}, {exchange, `{"scope":null}`, 400}, {exchange, `{"Scope":{}}`, 400},
		{exchange, `{"scope":{"job":"a","job":"b"}}`, 400}, {exchange, `{"scope":{},"data":null}`, 400},
		{exchange, strings.Repeat(" ", maxEnvelope+1), 413}, {ack, payload, 400}, {ack, upload(nil), 400},
		{ack, upload(append(data, 1)), 400}, {ack, upload(append(data, make([]byte, maxEnvelope)...)), 413},
	} {
		check(c, request(tc.path, store.bootstrap, tc.body), tc.status)
	}
	plain := httptest.NewRecorder()
	b.ts.Config.Handler.ServeHTTP(plain, request(exchange, store.bootstrap, payload))
	if plain.Code != 403 {
		t.Fatal("accepted plaintext")
	}
	check(c, request(exchange, strings.Repeat("!", 43), payload), 403)
	r := request(exchange, store.bootstrap, payload)
	r.Header.Set("Content-Encoding", "gzip")
	check(c, r, 415)
	r = request(exchange, store.bootstrap, payload)
	r.Header.Set("Origin", "https://example.invalid")
	check(c, r, 403)
	r = request(exchange, store.bootstrap, payload)
	r.Header.Add("Authorization", "Bearer "+secret())
	check(c, r, 403)
	r = request(exchange, store.bootstrap, payload)
	r.Method = "GET"
	check(c, r, 405)
	// An exhausted broker returns immediately without parsing another body.
	slots := b.ts.Config.Handler.(*transport).slots
	for range cap(slots) {
		slots <- struct{}{}
	}
	check(c, request(exchange, store.bootstrap, payload), 503)
	for range cap(slots) {
		<-slots
	}
	if store.calls.Load() != before {
		t.Fatal("malformed input reached authority")
	}
}

func randBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBrokerRoundTrip(t *testing.T) {
	h := setup(t)
	ca := identity(t, nil, 0)
	guest := identity(t, &ca, x509.ExtKeyUsageClientAuth)
	second := identity(t, &ca, x509.ExtKeyUsageClientAuth)
	b := startBroker(t, h.store, ca)
	base := b.client(tls.VersionTLS13, guest)
	candidate := b.client(tls.VersionTLS13, second)
	ctx := t.Context()
	l, s := h.claim(t)
	pair, err := h.store.Issue(ctx, l, sha256.Sum256(guest.Leaf.Raw), sha256.Sum256(second.Leaf.Raw), 1024)
	if err != nil {
		t.Fatal(err)
	}
	payload := b.encode(map[string]any{"scope": s})
	req := func() *http.Request { return b.request("/v1/exchange", pair.Base, payload) }
	var g Grant
	if json.Unmarshal(b.check(base, req(), 200), &g) != nil || g.Scope != s || g.Revision != l.Base || g.Exploration != "general" ||
		g.Seed != l.Seed || g.MaxBytes != 1024 || !g.Deadline.Equal(l.Deadline) || len(g.Upload) != 43 {
		t.Fatal("wrong manifest")
	}
	b.check(base, req(), 403)
	data := []byte("synthetic broker round trip")
	body := b.encode(map[string]any{"scope": s, "data": data})
	upload := func() *http.Request { return b.request("/v1/acknowledge", g.Upload, body) }
	var receipt Receipt
	sum := sha256.Sum256(data)
	if json.Unmarshal(b.check(base, upload(), 200), &receipt) != nil || receipt.Size != len(data) || receipt.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal("wrong evidence receipt")
	}
	b.check(base, upload(), 403)
	if err = pgx.BeginFunc(ctx, h.admin, func(tx pgx.Tx) error { return scheduler.Cancel(ctx, tx, l.OrgID, l.RunID) }); err != nil {
		t.Fatal(err)
	}
	s.Side = "candidate"
	b.check(candidate, b.request("/v1/exchange", pair.Candidate, b.encode(map[string]any{"scope": s})), 403)
	var closed bool
	if err = h.admin.QueryRow(ctx, `SELECT count(*)=2 AND count(token_digest)=0 AND
 count(*) FILTER(WHERE side='base' AND phase='closed' AND checksum=$2 AND size=$3)=1
 FROM attempt_capabilities WHERE attempt=$1`, l.Attempt, sum[:], len(data)).Scan(&closed); err != nil || !closed {
		t.Fatal("missing persisted receipt or reusable token after cancellation", err)
	}
}
