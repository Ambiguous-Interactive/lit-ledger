# Session 064: OIDC Existing Identity Login

## PLAN Items Advanced

- **Phase 4 — Implement OIDC login: backend/API authorization-code + PKCE flow
  for already-bound identities.**
- **Phase 4 — Add auth middleware: OIDC callback/start public-route additions.**
- **Phase 4 — Add rate limits for login, invite redemption, and token refresh:
  OIDC start/callback rate limits.**
- **Phase 4 — Tests: OIDC callback and provider token verification coverage.**

## Summary

Added the backend OIDC login slice for identities already bound in
`external_identities`. The flow starts with a provider authorization URL, stores
one-use state plus nonce and PKCE verifier material, verifies the callback ID
token, and issues a bearer session only when the verified issuer and subject
match an existing active user binding.

Unknown OIDC subjects fail closed. Email is not a stable identity key; it is
only copied from the verified token as mutable profile/contact metadata.

## Implementation Notes

- Added OIDC configuration for issuer URL, client ID, client secret, redirect
  URL, and scopes. Issuer, redirect, discovery, token, authorization, and JWKS
  URLs are constrained to HTTPS except loopback development URLs, with fragment
  and userinfo components rejected.
- Added SQLite and Postgres migrations for `oidc_auth_states`, storing only
  hashed state plus nonce, PKCE verifier, redirect target, expiry, and consumed
  metadata.
- Added an OIDC state repository with injected-clock support and atomic
  one-time consume semantics.
- Added an HTTP OIDC provider that performs discovery, builds authorization
  URLs with PKCE S256, exchanges authorization codes, and verifies signed ID
  tokens against JWKS metadata with issuer, audience, expiry, nonce, and
  algorithm checks.
- Added identity service start/callback methods that create state records,
  consume callback state exactly once, reject replay/nonce/unbound/disabled-user
  cases, update last-login/profile metadata, and return bearer sessions.
- Added public `GET /api/auth/oidc/start` and
  `POST /api/auth/oidc/callback` endpoints, OpenAPI schemas, route
  classification, generated TypeScript client DTOs, and separate start/callback
  rate limiters using the shared proxy-aware canonical client bucket helper.

## Tests

- Service/API tests cover OIDC start URL generation, one-use state replay,
  nonce mismatch, unknown/unbound subjects, disabled users, existing bound
  identity login, and start/callback rate limiting.
- Provider tests cover discovery, PKCE token exchange, JWKS signature
  verification, issuer/audience/expiry rejection, unknown key IDs, bad
  signatures, disallowed algorithms, and endpoint URL hygiene.
- Repository tests cover OIDC state persistence, expiry, one-time consumption,
  and injected-clock behavior.

## Adversarial Review Loop

1. Scoping review identified OIDC start/callback, state storage, provider
   verification, router/public-route classification, OpenAPI, and tests as the
   highest-priority Phase 4 slice.
2. First implementation review found that unknown OIDC subjects were
   auto-provisioned, HTTP provider endpoints were too permissive, callback
   requests lacked their own limiter, authorization URL generation ignored
   request context, provider tests were too synthetic, and the state repository
   ignored its injected clock.
3. Follow-up implementation changed OIDC login to fail closed for unbound
   subjects, enforced HTTPS except loopback, added a separate callback limiter,
   threaded context through provider calls, added real provider/JWT tests, and
   fixed injected-clock usage.
4. Second adversarial review found stale auto-provisioning repository helper
   code, imprecise OpenAPI wording, missing PLAN updates, and missing negative
   tests for disabled users, start rate limiting, and invalid JWTs.
5. Follow-up implementation removed the stale helper, corrected OpenAPI
   semantics, added the missing tests, and tightened URL validation.
6. Final adversarial review found no remaining code correctness or security
   blockers; the only remaining issue was PLAN.md drift, which this session
   update resolves.

## Validation

- `go test ./internal/config ./internal/db ./internal/services ./internal/api -run 'TestLoadOIDC|TestIdentityRepositoryContract|TestRunMigrations|TestIdentityServiceOIDC|TestAuthOIDC|TestRouteAuthentication|TestRouteClassification|TestOpenAPI|TestRateLimitIdentifier|TestAuthHandlersUseMiddlewarePrincipal|TestIdentityService' -count=1`
- `go test ./internal/services ./internal/api ./internal/config ./internal/db -run 'TestIdentityServiceOIDC|TestHTTPClientOIDCProvider|TestAuthOIDC|TestLoadOIDCConfig|TestOIDCAuthStateRepositoryUsesInjectedClock|TestIdentityRepositoryContract|TestRateLimitIdentifierContract' -count=1`
- `go test ./...`
- `npm run generate:api-client`
- `npm run check:api-client`
- `npm run typecheck:packages`
- `make lint-plan-checkboxes`
- `npx prettier --check -- docs/openapi.yaml CHANGELOG.md PLAN.md progress/session-064-oidc-existing-identity-login.md`

## Files Touched

- `internal/config/config.go`
- `internal/config/config_test.go`
- `internal/db/identity.go`
- `internal/db/migrate_test.go`
- `internal/db/oidc_state_repository_test.go`
- `internal/db/migrations/028_oidc_auth_states.sql`
- `internal/db/migrations/postgres/030_oidc_auth_states.sql`
- `internal/models/identity.go`
- `internal/services/auth_service.go`
- `internal/services/auth_service_test.go`
- `internal/services/oidc_provider.go`
- `internal/services/oidc_provider_test.go`
- `internal/api/auth.go`
- `internal/api/auth_middleware.go`
- `internal/api/auth_test.go`
- `internal/api/errors.go`
- `internal/api/rate_limit_identifier_contract_test.go`
- `internal/api/router.go`
- `docs/openapi.yaml`
- `docs/permissions/route-classification.yaml`
- `packages/api-client/src/index.ts`
- `packages/domain/src/index.ts`
- `go.mod`
- `CHANGELOG.md`
- `PLAN.md`
- `progress/session-064-oidc-existing-identity-login.md`

## Follow-Up

- Web and native/mobile OIDC client flows remain unchecked in PLAN.md.
- Invitation redemption still uses the invitation token as the credential;
  invite-specific OIDC subject/audience binding remains deferred.
- Token refresh rate limiting remains open.
