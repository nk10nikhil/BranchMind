# Synthetic OpenID Connect verification

[The adapter](../../services/control/internal/identity) exercises authorization code sign-in using an injected HTTP transport and reserved `.test` hosts. It exposes no HTTP route, registers no identity provider and creates no sessions. The local dashboard continues to use its synthetic accounts. Production initialization remains disabled.

## Run

From `services/control` with Go 1.27.5, run the following.

```sh
go mod verify
go mod tidy -diff
go vet ./internal/identity
go test -race -cover -count=3 ./internal/identity
```

On Ubuntu 26.04 amd64 on 2026-12-21 these checks passed, with 97.9% statement coverage in this package. Root `make test-control` passed too. The initial code-length expression exceeded Go's regex repetition bound. The adapter now checks the 2,048-byte ceiling separately and rejects empty and oversized codes before exchange. Tests generate ephemeral keys and client secrets, sign synthetic ID tokens, and serve a synthetic public key set in memory. The provider observes the exact redirect, grant type, S256 proof and confidential client authentication. Sixteen competing callbacks consume one state and produce one token request.

## Verification rules

- Use the [Go OAuth2 client](https://pkg.go.dev/golang.org/x/oauth2@v0.38.0) with the authorization code grant, independent PKCE verifier, state, nonce and browser binding. Only `openid` is requested. Store a digest of the state and binding together. Consume the matched attempt under a mutex before calling the provider, even if the exchange or token check fails. A process holds at most 256 pending attempts with three-minute validity.
- Use exact allowlisted HTTPS callbacks and explicit same-host provider endpoints. Reject userinfo, query, fragment, extra fields, repeated callback parameters, redirects, unexpected paths and non-JSON or oversized provider responses. A client request has a four-second timeout and completion has a seven-second deadline. See [OAuth security best current practice](https://www.rfc-editor.org/rfc/rfc9700.html).
- Verify RS256 signatures with [go-oidc](https://pkg.go.dev/github.com/coreos/go-oidc/v3@v3.22.0/oidc) and the configured key set. [go-jose](https://pkg.go.dev/github.com/go-jose/go-jose/v4@v4.1.9) also encodes test keys. Check exact issuer, single client audience, authorized party when provided, subject, nonce, expiry, issuance and validity times, and the access-token hash if supplied. Retain only the principal and authentication evidence. Follow [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html#IDTokenValidation).
- Use the issuer and case-sensitive subject together. Never link by email. The test profile restricts subjects to 1–255 visible ASCII characters. An administrative challenge requests reauthentication and requires a signed [MFA method reference](https://www.rfc-editor.org/rfc/rfc8176.html) and an authentication less than five minutes old. `RecentMFA` conveys freshness only. Database permissions must independently authorize every action.

## Before enabling hosted sign-in

Review the provider's issuer, exact callback registrations, trusted key rollover, TLS policy, clock synchronization, MFA enforcement and claim semantics in a separately approved sandbox. Provision and rotate the confidential client secret in a managed store. Validate concrete provider endpoints through deployment configuration and keep the test-only transport separate. No production endpoints or credentials are configured here.

The callback handler still needs to bind the challenge to a host-only Secure, HttpOnly, SameSite=Lax cookie, reject malformed query parsing, enforce a request size limit, remove the binding after consumption and avoid logging callback parameters. Persist attempts with atomic consumption across replicas before allowing multiple instances. Rate-limit challenges and exchanges. Recover the account through the issuer and subject, enforce fresh MFA after role lookup, rotate the opaque session and preserve the existing CSRF and membership checks. Test logout, session revocation and account offboarding in that deployment.
