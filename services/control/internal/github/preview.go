package github

import (
	"context"
	"crypto/ed25519"
	"errors"
	"regexp"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Records come from a trusted deployment provider, never a PR description.
// This adapter accepts opaque deployment identities only. It cannot route a
// browser or initiate a connection.
type Attestation struct {
	jwt.RegisteredClaims
	Installation int64  `json:"installation"`
	Repository   int64  `json:"repository"`
	Owner        int64  `json:"owner"`
	Environment  string `json:"environment"`
	Revision     string `json:"revision"`
	Digest       string `json:"digest"`
}
type Policy struct {
	Org, Project, Issuer, BaseEnvironment, HeadEnvironment string
	Installation, Repository, Owner                        int64
	PublicKey                                              ed25519.PublicKey
}
type Lookup func(ctx context.Context, repository int64, environment, revision string) (string, error)
type Deployments struct {
	Policy
	Fetch Lookup
	Wait  time.Duration
}

var ErrPending = errors.New("awaiting verified previews")
var imageDigest = regexp.MustCompile("^sha256:[a-f0-9]{64}$")
var environmentID = regexp.MustCompile("^[a-z][a-z0-9-]{0,62}$")

func (p Policy) allows(d Delivery) bool {
	return p.Owner > 0 && p.Installation > 0 && p.Repository > 0 && p.Installation == d.Installation && p.Repository == d.Repository &&
		len(p.PublicKey) == ed25519.PublicKeySize && len(p.Issuer) > 0 && len(p.Issuer) <= 200 && deliveryID.MatchString(p.Org) && deliveryID.MatchString(p.Project) &&
		environmentID.MatchString(p.BaseEnvironment) && environmentID.MatchString(p.HeadEnvironment) && p.BaseEnvironment != p.HeadEnvironment && sha.MatchString(d.Base) && sha.MatchString(d.Head)
}
func (p Deployments) verify(raw, environment, revision string) (Preview, error) {
	if len(raw) > 4096 || raw == "" {
		return Preview{}, ErrDenied
	}
	a := new(Attestation)
	token, err := jwt.ParseWithClaims(raw, a, func(t *jwt.Token) (any, error) { return p.PublicKey, nil },
		jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithIssuer(p.Issuer), jwt.WithAudience("branchmind:"+p.Org+":"+p.Project),
		jwt.WithSubject("deployment"), jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithStrictDecoding())
	if err != nil || !token.Valid || a.IssuedAt == nil || a.ExpiresAt == nil || a.ExpiresAt.Sub(a.IssuedAt.Time) > 10*time.Minute ||
		a.Owner != p.Owner || a.Repository != p.Repository || a.Installation != p.Installation || a.Environment != environment ||
		a.Revision != revision || !imageDigest.MatchString(a.Digest) || !deliveryID.MatchString(a.ID) {
		return Preview{}, ErrDenied
	}
	return Preview{Installation: a.Installation, Repository: a.Repository, Revision: a.Revision, Verified: true, Digest: a.Digest, Deployment: a.ID}, nil
}

func (p Deployments) Resolve(ctx context.Context, d Delivery) (Preview, Preview, error) {
	if !p.Policy.allows(d) || p.Wait <= 0 || p.Wait > 30*time.Second || p.Fetch == nil {
		return Preview{}, Preview{}, ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, p.Wait)
	defer cancel()
	// Refetch both sides on each attempt to avoid carrying a stale base.
	lookup := func(env, revision string) (Preview, error) {
		raw, err := p.Fetch(ctx, d.Repository, env, revision)
		if err != nil {
			return Preview{}, err
		}
		return p.verify(raw, env, revision)
	}
	for attempt := 0; attempt < 6; attempt++ {
		if ctx.Err() != nil {
			return Preview{}, Preview{}, ErrPending
		}
		a, err := lookup(p.BaseEnvironment, d.Base)
		if err == nil {
			var b Preview
			b, err = lookup(p.HeadEnvironment, d.Head)
			if err == nil {
				if a.Deployment == b.Deployment {
					return Preview{}, Preview{}, ErrDenied
				}
				return a, b, nil
			}
		}
		if !errors.Is(err, ErrPending) {
			return Preview{}, Preview{}, err
		}
		if attempt < 5 {
			select {
			case <-ctx.Done():
				return Preview{}, Preview{}, ErrPending
			case <-time.After((200 * time.Millisecond) << attempt):
			}
		}
	}
	return Preview{}, Preview{}, ErrPending
}
