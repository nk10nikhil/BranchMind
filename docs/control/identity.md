# Synthetic OpenID Connect verification

[The adapter](../../services/control/internal/identity) exercises authorization code sign-in using an injected HTTP transport and reserved `.test` hosts. The isolated [HTTP handler](../../services/control/internal/identity/browser.go) exercises session issuance in a disposable database. No application server mounts these routes. The local dashboard continues to use its synthetic accounts. Production initialization remains disabled.

## Run

From `services/control` with Go 1.27.5, run the following.

```sh
go mod verify
go mod tidy -diff
go vet ./internal/identity
go test -race -cover -count=3 ./internal/identity
```

On Ubuntu 26.04 amd64 on 2026-12-21 these checks passed, with 97.9% statement coverage in the original adapter. Root `make test-control` passed too. The initial code-length expression exceeded Go's regex repetition bound. The adapter now checks the 2,048-byte ceiling separately and rejects empty and oversized codes before exchange. Tests generate ephemeral keys and client secrets, sign synthetic ID tokens, and serve a synthetic public key set in memory. The provider observes the exact redirect, grant type, S256 proof and confidential client authentication. Sixteen competing callbacks consume one state and produce one token request.

## Verification rules

- Use the [Go OAuth2 client](https://pkg.go.dev/golang.org/x/oauth2@v0.38.0) with the authorization code grant, independent PKCE verifier, state, nonce and browser binding. Only `openid` is requested. Store a digest of the state and binding together. Consume the matched attempt under a mutex before calling the provider, even if the exchange or token check fails. A process holds at most 256 pending attempts with three-minute validity.
- Use exact allowlisted HTTPS callbacks and explicit same-host provider endpoints. Reject userinfo, query, fragment, extra fields, repeated callback parameters, redirects, unexpected paths and non-JSON or oversized provider responses. A client request has a four-second timeout and completion has a seven-second deadline. See [OAuth security best current practice](https://www.rfc-editor.org/rfc/rfc9700.html).
- Verify RS256 signatures with [go-oidc](https://pkg.go.dev/github.com/coreos/go-oidc/v3@v3.22.0/oidc) and the configured key set. [go-jose](https://pkg.go.dev/github.com/go-jose/go-jose/v4@v4.1.9) also encodes test keys. Check exact issuer, single client audience, authorized party when provided, subject, nonce, expiry, issuance and validity times, and the access-token hash if supplied. Retain only the principal and authentication evidence. Follow [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html#IDTokenValidation).
- Use the issuer and case-sensitive subject together. Never link by email. The test profile restricts subjects to 1–255 visible ASCII characters. An administrative challenge requests reauthentication and requires a signed [MFA method reference](https://www.rfc-editor.org/rfc/rfc8176.html) and an authentication less than five minutes old. `RecentMFA` conveys freshness only. Database permissions must independently authorize every action.

## Before enabling hosted sign-in

Review the provider's issuer, exact callback registrations, trusted key rollover, TLS policy, clock synchronization, MFA enforcement and claim semantics in a separately approved sandbox. Provision and rotate the confidential client secret in a managed store. Validate concrete provider endpoints through deployment configuration and keep the test-only transport separate. No production endpoints or credentials are configured here.

Persist attempts with atomic consumption across replicas before allowing multiple instances. Add per-source rate limits, bound requests at ingress and exclude all callback URLs from logs. Verify in-flight exchanges racing session revocation, identity deprovisioning, logout and account offboarding. Integrating with application routes will require rechecking membership on each operation and recent MFA on privileged actions.

## Isolated browser handler

Run `make test-control` from the repository root. This includes the PostgreSQL tests skipped by a direct Go invocation without a disposable cluster. Tests use Go HTTP requests with synthetic TLS state and an in-memory token and key provider. They exercise the following behavior.

- A same-origin POST to `/signin/start` requests fresh MFA for all users. A host-only Secure, HttpOnly, SameSite=Lax cookie binds the attempt for three minutes. Starting over discards the previous pending binding.
- The exact HTTPS callback accepts a GET with at most 4,096 bytes of query data. It rejects duplicate or malformed parameters, clears the binding, and returns a fixed local redirect on success. It never echoes claims or provider errors.
- Only prelinked issuer and subject pairs with existing membership can rotate sessions. The database transaction retains the signed authentication time and stores a digest separate from the loopback login format. A failed rotation preserves the old session.
- Same-origin POST to `/signin/refresh` renews the 30-minute idle deadline up to an eight-hour absolute limit. Starts, callbacks and refreshes share a handler budget of 120 requests per minute. Logout at `/signin/logout` accepts same-origin POST independently of this budget, revokes the current session and discards the browser's pending challenge.

On 2026-12-22 a regression test reproduced three callbacks completing after logout. Clearing the cookie had left the server-side challenge usable. The handler now removes pending attempts by binding digest. Three disposable race runs passed with 93.3% package statement coverage. This does not establish hosted sign-in, provider logout or protection against already in-flight exchanges.

### Logout during exchange

A second test delayed the token response until the handler received logout. With only pending challenges removed, three attempts incorrectly redirected to success. The handler now tracks at most 32 active exchanges by binding digest and cancels the corresponding context on logout or restart of sign-in. The same deadline covers session rotation. Three fresh focused race runs passed at 92.7% package statement coverage, followed by the complete control suite. This verifies cancellation during a delayed provider response on one instance. A deployment still needs durable cross-replica invalidation and a session issuance fence at database commit.
