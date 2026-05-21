# Session 066: Bearer-Session Refresh + Rotation

## Summary

Implemented a new authenticated endpoint, `POST /api/auth/session/refresh`,
that rotates the caller's bearer session: it revokes the current session and
issues a fresh token in a single repository transaction, with a **sliding
expiry capped at an absolute session lifetime**. Replaying a superseded
(rotated-out) token is treated as potential theft and collapses the entire
rotation family. This completes the open Phase 4 "token refresh" rate-limit
item and adds the surrounding refresh capability the plan implied.

The work passed a full adversarial review loop (implement → adversarial review
→ fix → fresh re-review) reaching explicit consensus: **SHIP — 110/100, zero
issues**.

## Design

### Session model: sliding window + absolute cap + rotation family

Two additive, nullable columns were added to `sessions`:

- `absolute_expires_at` — the hard ceiling on a session's lifetime.
  - Fresh **refreshable** sessions (bootstrap / OIDC / invite redemption) set
    it to `created_at + sessionMaxLifetime` (30 days). `expires_at` stays the
    7-day sliding window.
  - **Recovery** sessions and **legacy** rows (created before this migration)
    leave it `NULL`, which means **not refreshable** — refresh returns
    `ErrSessionNotRefreshable` → HTTP 403.
- `lineage_id` — the rotation **family root** session id (`NULL` = this row is
  its own root). A successor inherits the original root, keeping lineage flat
  so the whole family is reachable from any member via one indexed query.

On refresh, the successor's `expires_at = min(now + sessionTTL,
absolute_expires_at)` and it inherits the same `absolute_expires_at`, so a
session can be slid forward indefinitely within — but never beyond — its
absolute lifetime, after which the caller must fully re-authenticate.

### Rotation (single transaction)

`SessionRepository.Rotate(currentID, successor, now)`:

1. Guarded revoke of the current row: `UPDATE ... WHERE id = ? AND revoked_at
IS NULL`. `RowsAffected() != 1` → `ErrNotFound` and **no** successor is
   inserted (a concurrent refresh race collapses to one winner).
2. Insert the successor `RETURNING id`.
3. Commit.

An 8-goroutine fan-out contract test proves exactly one winner, all losers
`ErrNotFound`, a net `sessions` delta of exactly **+1**, and the current row
revoked exactly once (mirrors the invitation-redemption concurrency proof).

### Reuse detection (centralized in the auth path)

Reuse detection lives in `IdentityService.AuthenticateBearerToken` (the single
centralized auth path — rule 38 forbids handlers from re-authenticating raw
bearer tokens). When a presented token resolves to a **revoked** session, the
service calls `SessionRepository.RevokeFamily(root, now)` to revoke every still
active member of that rotation family, then returns `ErrUnauthenticated`. This
catches a stolen-then-rotated token replayed against _any_ endpoint, not just
the refresh endpoint. Expired-but-not-revoked tokens take a separate branch and
issue no write.

`RevokeFamily` matches the family with the **index-friendly**
`WHERE (lineage_id = ? OR id = ?)` form (both placeholders bound to the family
root). This is row-for-row equivalent to `COALESCE(lineage_id, id) = root` —
the root row matches via its unique PK `id = root`, successors via `lineage_id =
root` — but avoids a function-wrapped column so SQLite (OR-by-union over the
`lineage_id` partial index + integer PK) and Postgres (BitmapOr) can use
indexes on the hot reuse-detection path.

### Error taxonomy

- Missing / invalid / expired / past-absolute-cap session → `ErrUnauthenticated`
  → **401**.
- Recovery / legacy non-refreshable session → `ErrSessionNotRefreshable` →
  **403** (generic `"forbidden"` body per the forbidden-message contract; the
  403-vs-401 status is the only signal, which is what OpenAPI documents).
- Over the per-user cooldown → **429**.

### Rate limiting

The refresh endpoint is authenticated, so it is bucketed **per user**
(`user:<id>`), not per IP — the route is unreachable without a valid principal
(middleware 401s first), so the precise abuse subject is the principal, and
per-user keying avoids NAT/proxy neighbours throttling each other. 2s cooldown
via the shared `resetRateLimiter`.

### Client-side contract (documented trade-off)

Rotation invalidates the previous token immediately on success. Clients MUST
single-flight refresh and swap the stored token before issuing further
requests; a concurrent request carrying the superseded token triggers reuse
detection and a full logout. This is disclosed in the handler/service comments,
the OpenAPI description, the CHANGELOG, and rule 42. A dropped refresh response
therefore fails closed (the user re-authenticates) — acceptable and no worse
than the pre-refresh behavior.

## Files

### New

- `internal/db/migrations/029_session_refresh.sql` (SQLite, additive ALTER +
  partial index)
- `internal/db/migrations/postgres/031_session_refresh.sql` (Postgres, additive
  ALTER `IF NOT EXISTS` + partial index)
- `internal/db/session_refresh_contract_test.go` — SQLite+Postgres harness
  coverage for `GetByID`, `Rotate` (happy + concurrent fan-out), `RevokeFamily`
  (family collapse, idempotent, never touches unrelated families)
- `internal/services/auth_service_refresh_test.go` — `RefreshSession` (rotate +
  cap clamp + non-refreshable + terminal/missing) and `AuthenticateBearerToken`
  reuse detection, including multi-generation flat-lineage family collapse
- `internal/api/auth_refresh_test.go` — handler 201 / 401 / 403 / 429

### Modified

- `internal/models/identity.go` — `Session.LineageID` (`json:"-"`),
  `Session.AbsoluteExpiresAt`
- `internal/db/identity.go` — session SQL sites carry the two new columns;
  `SessionRepository.GetByID`, `RevokeFamily`, `Rotate`
- `internal/services/auth_service.go` — `sessionTTL` / `sessionMaxLifetime`;
  `ErrSessionNotRefreshable`; refreshable-session `absolute_expires_at` on
  bootstrap / OIDC / redeem; recovery left non-refreshable; reuse detection in
  `AuthenticateBearerToken`; `RefreshSession`; `SessionView.AbsoluteExpiresAt`
- `internal/api/auth.go` — `RefreshSession` handler, per-user refresh limiter,
  `refreshSessionPayload`, `authSessionPayload.AbsoluteExpiresAt`
- `internal/api/router.go` — registers `POST /api/auth/session/refresh`
- `internal/api/errors.go` (+ `errors_test.go`) — `ErrSessionNotRefreshable` →
  403 generic
- `internal/api/auth_principal_contract_test.go` — pins `RefreshSession` in the
  rule-38 `requiredHandlers` contract
- `docs/openapi.yaml` — `/api/auth/session/refresh` path + `RefreshSessionPayload`
  / `RefreshSessionResponse` schemas + `absoluteExpiresAt` on `AuthSessionPayload`
- `docs/permissions/route-classification.yaml` — new `authenticated` route row
- `packages/api-client`, `packages/domain` — regenerated; export `refreshSession`
  - refresh DTOs
- `web/src/lib/auth-api.ts` (+ test) — `refreshSession` adapter mirroring `logout`
- `.llm/context.md` — Go rule 42 (rotation/reuse invariants); 281/300 lines
- `CHANGELOG.md` — `[Unreleased] ### Added` entry

## Adversarial review loop

1. **Implement** → full feature + tests.
2. **Adversarial review** → 0 BLOCKING, 1 IMPORTANT (no concurrent fan-out test
   for `Rotate`), 3 NIT (pin new handler in rule-38 contract; multi-generation
   lineage test; unindexed `COALESCE` family-revoke scan).
3. **Fix** → added the 8-goroutine `Rotate` concurrency test; pinned
   `RefreshSession`; added multi-generation lineage/collapse test; rewrote
   `RevokeFamily` to the indexable `(lineage_id = ? OR id = ?)` form (better than
   the reviewer's "leave it" — zero schema cost, removes the scan concern).
4. **Fresh re-review** → 1 NIT (one stale doc comment still referencing the old
   `COALESCE` predicate). Fixed.
5. **Final confirmation** → **CONSENSUS: SHIP — 110/100, zero issues.**

## Validation

All run independently by the orchestrator (not just trusted from sub-agents):

- `gofmt -l` — no drift
- `go build ./...` — OK
- `go vet ./...` — OK
- `go test ./... -count=1` — PASS (Postgres contract subtests SKIP without a DSN)
- `go test ./internal/db/... -run SessionRefresh -race -count=1` — PASS, race-clean
- `npm run check:api-client` — generated client fresh
- `make lint-skill-sizes` — OK (context.md 281/300)
- `make lint-llm-instructions` — OK
- `make lint-plan-checkboxes` — OK

## Follow-ups (out of scope this session)

- Web/mobile session flow on top of the generated client (consumes
  `refreshSession`, implements single-flight + token swap).
- CSRF strategy is only relevant if cookie sessions are adopted; the platform
  remains bearer-token based, so it stays N/A for now.
- `.llm/context.md` is at 281/300 lines — the next `.llm` rule addition should
  trigger the documented skill-splitting process.
