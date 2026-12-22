package github

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/golang-jwt/jwt/v5"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// One client per verified installation/repository pair. No default client or
// redirect support. In this release only the mock transport is wired.
type Client struct {
	mu                              sync.Mutex
	transport                       http.RoundTripper
	key                             *rsa.PrivateKey
	issuer                          string
	installation, repository, appID int64
	read, write                     installationToken
	revoked                         bool
}

type installationToken struct {
	token   string
	expires time.Time
}

// Reconciliation uses a separate least-privilege token even when an
// unexpired write token exists for the same installation and repository.
type checkSession struct {
	*Client
	readOnly bool
}

func (c checkSession) credential() *installationToken {
	if c.readOnly {
		return &c.read
	}
	return &c.write
}

func NewClient(rt http.RoundTripper, key *rsa.PrivateKey, issuer string, installation, repository, appID int64) (*Client, error) {
	if rt == nil || key == nil || key.N.BitLen() < 2048 || len(issuer) == 0 || len(issuer) > 100 || installation < 1 || repository < 1 || appID < 1 {
		return nil, ErrDenied
	}
	return &Client{transport: rt, key: key, issuer: issuer, installation: installation, repository: repository, appID: appID}, nil
}
func (c *Client) Revoke() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revoked = true
	c.read, c.write = installationToken{}, installationToken{}
	c.key = nil
}

type Retry struct{ After time.Duration }

func (*Retry) Error() string { return "provider throttled" }

var ErrProvider = errors.New("provider request failed")

func (c *Client) request(ctx context.Context, method, path, bearer string, body, out any) error {
	ctx, stop := context.WithTimeout(ctx, 7*time.Second)
	defer stop()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return ErrProvider
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.github.com"+path, &buf)
	if err != nil {
		return ErrProvider
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	req.Header.Set("User-Agent", "BranchMind")
	res, err := c.transport.RoundTrip(req)
	if err != nil {
		return ErrProvider
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || res.StatusCode == 403 && (res.Header.Get("Retry-After") != "" || res.Header.Get("X-RateLimit-Remaining") == "0") {
		delay := time.Minute
		if n, err := strconv.ParseInt(res.Header.Get("Retry-After"), 10, 32); err == nil && n > 0 {
			delay = time.Duration(n) * time.Second
		}
		if n, err := strconv.ParseInt(res.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			delay = max(delay, time.Until(time.Unix(n, 0)))
		}
		return &Retry{delay}
	}
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return ErrDenied
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return ErrProvider
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, out) != nil {
		return ErrProvider
	}
	return nil
}
func (c checkSession) access(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revoked {
		return "", ErrDenied
	}
	now := time.Now()
	cached := c.credential()
	if cached.token != "" && cached.expires.After(now.Add(time.Minute)) {
		return cached.token, nil
	}
	claims := jwt.RegisteredClaims{Issuer: c.issuer, IssuedAt: jwt.NewNumericDate(now.Add(-time.Minute)), ExpiresAt: jwt.NewNumericDate(now.Add(8 * time.Minute))}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(c.key)
	if err != nil {
		return "", ErrDenied
	}
	var reply struct {
		Token  string
		Expiry time.Time `json:"expires_at"`
	}
	scope := "write"
	if c.readOnly {
		scope = "read"
	}
	request := map[string]any{"repository_ids": []int64{c.repository}, "permissions": map[string]string{"checks": scope, "pull_requests": "read", "metadata": "read"}}
	err = c.request(ctx, "POST", fmt.Sprintf("/app/installations/%d/access_tokens", c.installation), signed, request, &reply)
	if err != nil {
		return "", err
	}
	if !reply.Expiry.After(now.Add(time.Minute)) || reply.Expiry.After(now.Add(61*time.Minute)) || reply.Token == "" {
		return "", ErrDenied
	}
	*cached = installationToken{token: reply.Token, expires: reply.Expiry}
	return cached.token, nil
}
func (c checkSession) call(ctx context.Context, method, path string, body, out any) error {
	if c.readOnly && method != http.MethodGet {
		return ErrDenied
	}
	token, err := c.access(ctx)
	if err != nil {
		return err
	}
	err = c.request(ctx, method, path, token, body, out)
	if errors.Is(err, ErrDenied) {
		c.mu.Lock()
		if cached := c.credential(); cached.token == token {
			*cached = installationToken{}
		}
		c.mu.Unlock()
	}
	return err
}

var fullName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9_.-]{1,100}$")

func (c checkSession) current(ctx context.Context, d Delivery) (string, Current, error) {
	if c.installation != d.Installation || c.repository != d.Repository || d.Action == "closed" {
		return "", Current{}, ErrDenied
	}
	var repo struct {
		ID   int64
		Name string `json:"full_name"`
	}
	if err := c.call(ctx, "GET", fmt.Sprintf("/repositories/%d", d.Repository), nil, &repo); err != nil {
		return "", Current{}, err
	}
	if repo.ID != d.Repository || !fullName.MatchString(repo.Name) || strings.HasSuffix(repo.Name, "/.") || strings.HasSuffix(repo.Name, "/..") {
		return "", Current{}, ErrDenied
	}
	path := "/repos/" + repo.Name
	var pr struct {
		Number     int32
		State      string
		Draft      bool
		Base, Head ref
	}
	if err := c.call(ctx, "GET", fmt.Sprintf("%s/pulls/%d", path, d.Number), nil, &pr); err != nil {
		return "", Current{}, err
	}
	current := Current{d.Installation, repo.ID, pr.Number, pr.Base.SHA, pr.Head.SHA, pr.State == "open" && !pr.Draft, false}
	if pr.Head.Repo.ID != repo.ID || pr.Base.Repo.ID != repo.ID {
		return "", Current{}, ErrDenied
	}
	_, err := d.Result(current, "incomplete")
	return path, current, err
}

// A resolver must independently verify both deployments against project policy.
// Browser URLs and PR descriptions do not enter this interface.
type Resolver interface {
	Resolve(context.Context, Delivery) (Preview, Preview, error)
}
type Preview struct {
	Installation, Repository int64
	Revision                 string
	Verified                 bool
	Digest, Deployment       string
}

func (p Preview) matches(d Delivery, revision string) bool {
	return p.Verified && p.Repository == d.Repository && p.Installation == d.Installation && p.Revision == revision
}

type Outcome struct{ Verdict, Run string }
type Compare func(context.Context, Delivery, Preview, Preview) (Outcome, error)
type publication struct {
	check           func(context.Context) error
	origin, project string
	prior           intent
	reconcileOnly   bool
	expiredFixture  func(context.Context, string) (bool, error)
	record          func(context.Context, intent) error
}

// Query filters are not identity evidence. Validate every response,
// including creation acknowledgments and ambiguous publication recovery.
type providerCheck struct {
	ID         int64
	App        struct{ ID int64 }
	Name       string
	External   string `json:"external_id"`
	Head       string `json:"head_sha"`
	Status     string
	Conclusion string
	Details    string `json:"details_url"`
}

func (v providerCheck) belongs(app int64, head string) bool {
	return v.ID > 0 && v.App.ID == app && v.Name == "BranchMind" && v.Head == head && v.External != ""
}

func (client *Client) dispatch(ctx context.Context, d Delivery, resolver Resolver, compare Compare, pub publication) error {
	if err := pub.check(ctx); err != nil {
		return err
	}
	if !sha.MatchString(d.Head) || !sha.MatchString(d.Base) || d.Number < 1 || d.ID == "" {
		return ErrDenied
	}
	if pub.reconcileOnly && pub.prior.ID <= 0 {
		return ErrProvider
	}
	c := checkSession{Client: client, readOnly: pub.reconcileOnly}
	path, _, err := c.current(ctx, d)
	if err != nil {
		return err
	}
	existing, err := c.lookup(ctx, path, d)
	if err != nil {
		return err
	}
	id := existing.ID
	if existing.Status == "completed" && expected(id, existing.Conclusion, existing.Details) != pub.prior {
		return ErrProvider
	}
	if pub.prior.ID != 0 && pub.prior.ID != id {
		return ErrProvider
	}
	if existing.Status == "completed" {
		return pub.check(ctx)
	}
	// An owner can only confirm the journaled result. A pending Check must
	// never restart preview resolution, comparison or publication.
	if pub.reconcileOnly {
		return ErrProvider
	}
	if id == 0 {
		var check providerCheck
		request := map[string]string{"name": "BranchMind", "status": "in_progress", "head_sha": d.Head, "external_id": d.ID}
		path, _, err = c.current(ctx, d)
		if err != nil {
			return err
		}
		if err = pub.check(ctx); err != nil {
			return err
		}
		if err = c.call(ctx, "POST", path+"/check-runs", request, &check); err != nil {
			return err
		}
		if !check.belongs(c.appID, d.Head) || check.External != d.ID || check.Status != "in_progress" || check.Conclusion != "" {
			return ErrProvider
		}
		id = check.ID
	}
	base, head, err := resolver.Resolve(ctx, d)
	if err != nil && !errors.Is(err, ErrPending) && !errors.Is(err, ErrDenied) {
		return err
	}
	verified := err == nil && base.matches(d, d.Base) && head.matches(d, d.Head)
	var outcome Outcome
	abandoned := false
	if verified {
		if _, _, err = c.current(ctx, d); err != nil {
			return err
		}
		if err = pub.check(ctx); err != nil {
			return err
		}
		outcome, err = compare(ctx, d, base, head)
		if wait, ok := err.(*comparisonWait); ok && pub.expiredFixture != nil &&
			pub.prior.ID == 0 && existing.Status == "in_progress" && existing.Conclusion == "" {
			expired, checkErr := pub.expiredFixture(ctx, wait.run)
			if checkErr != nil {
				return checkErr
			}
			if !expired {
				return wait
			}
			// Missing the job deadline is inconclusive. Suppress the run URL
			// and reuse normal immutable publication and lease checks.
			verified = false
			abandoned = true
			outcome = Outcome{}
		} else if errors.Is(err, ErrDenied) {
			verified = false
			outcome = Outcome{}
		} else if err != nil {
			return err
		}
	}
	path, now, err := c.current(ctx, d)
	if err != nil {
		return err
	}
	if abandoned {
		// Preview resolution can take seconds. Recheck identity and state
		// before journaling, even with a still-current pull request.
		latest, err := c.lookup(ctx, path, d)
		if err != nil {
			return err
		}
		if latest.ID != existing.ID || latest.Status != "in_progress" || latest.Conclusion != "" {
			return ErrProvider
		}
	}
	now.VerifiedPreviews = verified
	result, err := d.Result(now, outcome.Verdict)
	if err != nil {
		return err
	}
	var updated providerCheck
	patch := map[string]string{"status": "completed", "conclusion": result.Conclusion}
	if !verified && pub.origin != "" {
		// Pin the public landing page explicitly instead of relying on an
		// installation-specific default for a missing details_url.
		patch["details_url"] = pub.origin + "/"
	}
	if verified && pub.origin != "" {
		if !deliveryID.MatchString(outcome.Run) || !deliveryID.MatchString(pub.project) || !site.MatchString(pub.origin) {
			return ErrDenied
		}
		patch["details_url"] = pub.origin + "/?project=" + pub.project + "&run=" + outcome.Run
	}
	if err = pub.check(ctx); err != nil {
		return err
	}
	want := expected(id, result.Conclusion, patch["details_url"])
	if pub.record == nil {
		return ErrDenied
	}
	if err = pub.record(ctx, want); err != nil {
		return err
	}
	if err = pub.check(ctx); err != nil {
		return err
	}
	err = c.call(ctx, "PATCH", fmt.Sprintf("%s/check-runs/%d", path, id), patch, &updated)
	if err != nil {
		return err
	}
	if updated.Status != "completed" || updated.External != d.ID || !updated.belongs(c.appID, d.Head) || expected(updated.ID, updated.Conclusion, updated.Details) != want {
		return ErrProvider
	}
	return nil
}

// An incomplete page or more than one matching delivery cannot authorize a write.
func (c checkSession) lookup(ctx context.Context, path string, d Delivery) (providerCheck, error) {
	var list struct {
		Total *int            `json:"total_count"`
		Items []providerCheck `json:"check_runs"`
	}
	if err := c.call(ctx, "GET", path+"/commits/"+d.Head+"/check-runs?check_name=BranchMind&filter=all&per_page=100&app_id="+strconv.FormatInt(c.appID, 10), nil, &list); err != nil {
		return providerCheck{}, err
	}
	if list.Total == nil || list.Items == nil || *list.Total != len(list.Items) || *list.Total > 100 {
		return providerCheck{}, ErrProvider
	}
	var found providerCheck
	for _, v := range list.Items {
		if !v.belongs(c.appID, d.Head) || (v.Status != "completed" && v.Status != "queued" && v.Status != "in_progress") {
			return providerCheck{}, ErrProvider
		}
		if v.External != d.ID {
			continue
		}
		if found.ID != 0 {
			return providerCheck{}, ErrProvider
		}
		found = v
	}
	return found, nil
}
