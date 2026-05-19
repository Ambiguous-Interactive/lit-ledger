# Session 061: Invite Redemption + Bootstrap / Redeem Rate Limits

## PLAN Items Advanced

- **Phase 4 — Implement invite redemption** (accept + bind + mark redeemed).
- **Phase 4 — Add rate limits** for invite redemption and bootstrap (login /
  token refresh remain open pending OIDC).
- **Phase 4 — Acceptance criteria** marked for revoked / expired / reused
  invites and the dual-DB concurrent-redemption test.

## Summary

Shipped a public `POST /api/auth/invitations/redeem` endpoint that consumes a
one-time invitation token and materializes the invited account end-to-end:
user row + optional `instance_admin` grant + atomic invitation mark + initial
bearer session, all inside one transaction. Concurrent redemptions of the same
token deterministically collapse to one winner via a guarded SQL UPDATE; loser
inserts are discarded via deferred `tx.Rollback()`.

Added handler-level rate limits to `POST /api/auth/bootstrap` and
`POST /api/auth/invitations/redeem`, both routing through the canonical
`requestRateLimitIdentifier` so loopback families and IPv6 `/64` neighbours
share a single cooldown window, and both honoring reverse-proxy config
(`TrustProxyHeaders` + `TrustedProxyCIDRs`) so production deployments behind a
proxy bucket per real client IP instead of per proxy IP. Recovery limiter is
intentionally left at `false, nil` (loopback-only + forwarded-header rejection
earlier in the handler).

Library-role/scope membership binding is explicitly deferred to Phase 6 with a
`TODO(PHASE_6_MEMBERSHIP_BACKFILL):` marker in both
`internal/db/identity.go::RedeemInvitation` and
`internal/services/auth_service.go::RedeemInvitation` at the exact insertion
point. OIDC-authenticated redemption is deferred until the OIDC login slice
lands.

## Implementation Notes

### Repository — `internal/db/identity.go`

- New `IdentityBootstrapRepository.RedeemInvitation` runs four writes inside
  one transaction (user → optional `instance_admin` → guarded invitation
  UPDATE → session). The guard `UPDATE ... WHERE token_hash = ? AND
redeemed_at IS NULL AND revoked_at IS NULL AND expires_at > ?` is the single
  source of truth for redemption uniqueness; `RowsAffected() != 1` returns
  `ErrNotFound` and the deferred rollback discards the user/admin rows.
- Postgres sequence gaps from rolled-back inserts are explicitly documented
  as acceptable.

### Service — `internal/services/auth_service.go`

- New `IdentityService.RedeemInvitation` orchestrates token hashing,
  pre-fetch state classification (so the handler can emit 410 vs 409 vs 401
  cleanly), display-name fallback chain (input → invitation label →
  `"Invited User"` placeholder), and email normalization through the existing
  `normalizeOptionalEmail` helper.
- After the repo call, on `ErrNotFound` the service performs a best-effort
  re-fetch through an injectable `invitationLookupFn`. A successful re-fetch
  with `RedeemedAt != nil` maps to `ErrInvitationAlreadyRedeemed`; an
  `ErrNotFound` re-fetch maps to `ErrInvitationGone`; any other re-fetch
  failure is wrapped (`classify redemption guard failure: %w`) and surfaces
  as HTTP 500 so transient DB hiccups are not lied about as "already
  redeemed".
- New sentinels: `ErrInvitationGone` (HTTP 410),
  `ErrInvitationAlreadyRedeemed` (HTTP 409). `ErrUnauthenticated` from
  unknown/empty/hash-malformed tokens maps to HTTP 401 with a generic
  `"unauthorized"` body — malformed-vs-unknown is intentionally
  indistinguishable.

### API — `internal/api/auth.go` + `errors.go` + `auth_middleware.go` + `router.go`

- `AuthHandler` now carries `trustProxyHeaders bool` and
  `trustedProxyCIDRs []netip.Prefix`, populated from `cfg`.
- Constants `redeemInvitationCooldown = 5 * time.Second` and
  `bootstrapCooldown = 2 * time.Second`; both limiters wired via the existing
  `resetRateLimiter` primitive. Direct call expression
  `requestRateLimitIdentifier(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs)`
  keeps the Rule 36 contract test happy.
- New `(*resetRateLimiter).refund` method deletes the bucket entry under the
  same mutex as `allow`; `BootstrapFirstAdmin` calls refund on body-bind
  failure and on service-layer `ValidationError` so a corrected operator
  retry within the 2 s cooldown is not throttled.
- New `redeemInvitationPayload` embeds `authPrincipalPayload` (mirroring
  `bootstrapAdminPayload`) to share the principal JSON shape.
- `handleError` maps `ErrInvitationGone → 410` (`"invitation expired or
revoked"`) and `ErrInvitationAlreadyRedeemed → 409` (`"invitation already
redeemed"`).
- Public-route bypass added to `routeAuthenticationIsPublic`: the invitation
  token IS the credential, so requiring a prior bearer session would be a
  chicken-and-egg trap.
- Route registered in `router.go`; OpenAPI + route-classification fixtures
  updated; round-trip contract tests
  (`TestRouteClassificationCoversEveryRegisteredRoute`,
  `TestRouteAuthenticationMiddlewareMatchesClassificationFixture`) enforce
  alignment.

### OpenAPI — `docs/openapi.yaml`

- New `/api/auth/invitations/redeem` POST entry with closed `additionalProperties: false` schemas (`RedeemInvitationRequest`, `RedeemInvitationPayload`, `RedeemInvitationResponse`) — no `allOf` extension of closed schemas.
- Audited every auth endpoint that flows through `handleError`'s default
  branch and added `500` responses for completeness (bootstrap, recovery,
  me, logout, list/create/revoke/redeem invitations). Added `429` to
  bootstrap (matching the new limiter).
- TS client regenerated; `npm run check:api-client` parity passes.

### Tests

Three layers exercised; concurrency test runs against SQLite + Postgres via
the shared `runRepositoryContract` harness.

- **Repo** (`internal/db/identity_contract_test.go`): redemption sub-cases
  (happy library, happy admin-grant, expired, revoked, already-redeemed,
  unknown), plus the dedicated
  `TestIdentityBootstrapRepository_RedeemInvitationIsAtomicUnderConcurrency`
  that fans 8 goroutines, asserts `successes == 1` and `users delta == 1`
  and `sessions delta == 1` and `invitations.redeemed_by_user_id == winner`.
- **Service** (`internal/services/auth_service_test.go`): table of cases
  including the new "re-fetch transient error propagates" path that swaps
  `invitationLookupFn` to a synthetic error on the second call and asserts
  the wrapped error reaches the caller (not `AlreadyRedeemed`).
- **Handler** (`internal/api/auth_test.go`): happy library, happy
  instance-admin (verified via follow-up `/api/auth/me` call), error mapping
  (unknown / empty / malformed JSON / expired / revoked / already-redeemed),
  no-token-leak (`sha256:`, `tokenHash`, raw invite token), redeem and
  bootstrap rate-limit sharing across loopback families,
  `TestAuthRedeemInvitationProxyHeadersGiveSeparateBuckets` that proves
  distinct `X-Forwarded-For` values from a trusted-proxy `RemoteAddr` get
  independent buckets, and
  `TestAuthBootstrapValidationFailureRefundsLimiter`.

### Rate-limit contract — `internal/api/rate_limit_identifier_contract_test.go`

- `knownLimiterAccessorNames` extended with `bootstrapLimiter` and
  `redeemLimiter` so any future regression to `requestRemoteIdentifier` or
  raw `.RemoteAddr` inside the new rejecters is caught by the AST walker.

## Adversarial Review Loop

Three sub-agent rounds:

1. **Initial review** found 1 critical (reverse-proxy crippling) + 4 important
   (contract-test gap, transient-error → 409 misclassification, bootstrap
   cooldown after validation typo, missing OpenAPI 500) + 6 minor.
2. **Fix round** applied all 9 in-scope items, skipping the 2 informational.
3. **Second review** marked "Ready to ship" but flagged the OpenAPI 500
   consistency follow-up as a minor polish item.
4. **Polish round** added 500 (and 429 where applicable) to every auth
   endpoint that goes through `handleError`.
5. **Consensus review** verified all 12 invariants against the source
   (Rules 12, 15, 35, 36, 37, 38; concurrency guard; OpenAPI parity; route
   classification round-trip; TS client parity; CHANGELOG fidelity; PLAN.md
   accuracy; test coverage) and confirmed zero remaining issues at any
   severity.

## Validation

All green:

- `go build ./...`
- `go test ./internal/db -run 'TestIdentity|TestRepository' -count=1`
- `go test ./internal/services -run 'TestIdentity|TestAuth' -count=1`
- `go test ./internal/api -run 'TestAuth|TestRoute|TestOpenAPI|TestRateLimit|TestInvitation' -count=1`
- `go test ./...` (full suite, no failures)
- `npm run preflight:all-early`
- `npm run generate:api-client && npm run check:api-client`
- Frontend `vitest run` (888 tests, all pass)

## Files Touched

Repo: `internal/db/identity.go`, `internal/db/identity_contract_test.go`.
Service: `internal/services/auth_service.go`,
`internal/services/auth_service_test.go`.
API: `internal/api/auth.go`, `internal/api/auth_test.go`,
`internal/api/auth_middleware.go`, `internal/api/router.go`,
`internal/api/errors.go`, `internal/api/config_reset.go`,
`internal/api/rate_limit_identifier_contract_test.go`.
Contracts/fixtures: `docs/openapi.yaml`,
`docs/permissions/route-classification.yaml`.
Generated TS: `packages/domain/src/index.ts`,
`packages/api-client/src/index.ts`.
Docs: `CHANGELOG.md`, `PLAN.md`,
`progress/session-061-invite-redemption-and-rate-limits.md`.

## Follow-Up

- **OIDC login flow** (Phase 4) — web session + native PKCE + invite
  redemption via OIDC-bound subject. Once OIDC lands, add login and
  token-refresh rate limits and tighten the `redeem` endpoint to optionally
  require an OIDC binding.
- **CSRF / cookie-session strategy** (Phase 4) — if web ends up using
  cookies instead of bearer tokens.
- **Library role/scope membership grants** (Phase 6) — `library_memberships`
  table + binding inside the redemption transaction at the
  `TODO(PHASE_6_MEMBERSHIP_BACKFILL)` marker.
- **Frontend redemption UI** — TS client now models `redeemInvitation`; no
  UI was changed in this slice.
