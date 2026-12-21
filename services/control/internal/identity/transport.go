package identity

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Reserved test domains only. No discovery or arbitrary URL from a browser,
// repository, token or user may choose a destination.
var synthetic = regexp.MustCompile(`^https://[a-z0-9-]+(\.[a-z0-9-]+)*\.test(/[A-Za-z0-9_-]+)*$`)

func (c Config) valid() bool {
	if !subject.MatchString(c.ClientID) || len(c.ClientSecret) < 32 || len(c.ClientSecret) > 4096 ||
		len(c.AllowedCallbacks) > 16 || !slices.Contains(c.AllowedCallbacks, c.Callback) {
		return false
	}
	for _, endpoint := range append([]string{c.Issuer, c.AuthorizeURL, c.TokenURL, c.KeysURL}, c.AllowedCallbacks...) {
		if len(endpoint) > 512 || !synthetic.MatchString(endpoint) {
			return false
		}
	}
	issuer, _ := url.Parse(c.Issuer)
	seen := map[string]bool{}
	for _, endpoint := range []string{c.AuthorizeURL, c.TokenURL, c.KeysURL} {
		u, _ := url.Parse(endpoint)
		if u.Host != issuer.Host || seen[endpoint] || u.Path == "" {
			return false
		}
		seen[endpoint] = true
	}
	callback, _ := url.Parse(c.Callback)
	return callback.Host != issuer.Host && callback.Path != ""
}

type restricted struct {
	transport   http.RoundTripper
	token, keys string
}

func (r restricted) RoundTrip(req *http.Request) (*http.Response, error) {
	if !(req.Method == "POST" && req.URL.String() == r.token || req.Method == "GET" && req.URL.String() == r.keys) {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, ErrDenied
	}
	res, err := r.transport.RoundTrip(req)
	if err != nil || res == nil || res.Body == nil {
		return nil, ErrDenied
	}
	defer res.Body.Close()
	content, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || res.StatusCode != 200 || !strings.EqualFold(content, "application/json") {
		return nil, ErrDenied
	}
	const max = 128 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil || len(data) > max {
		return nil, ErrDenied
	}
	res.Body = io.NopCloser(bytes.NewReader(data))
	return res, nil
}
