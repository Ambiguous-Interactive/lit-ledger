# Session 067: Web Session / Auth Flow

## Summary

Implemented the **web session/auth flow on top of the generated API client**
(Phase 4 → "Implement OIDC login → Web session flow"), the last actionable
non-deferred item in Phase 4. The Go backend already gates every `/api/*` route
behind a bearer session except a small public set, so the web app was unusable
end-to-end: it sent no token and every data call would `401`. This session adds
the complete client-side session layer plus the login UI that mints sessions,
and a small supporting public backend endpoint so a fresh client can route
itself correctly at boot.

Two coherent slices, each driven through an implement → adversarial review →
fix loop to explicit consensus:

1. **Backend** — new public `GET /api/auth/status` endpoint. Adversarial review
   verdict: **SHIP** (0 blocking/important; 2 NITs addressed).
2. **Frontend** — the session foundation + login/bootstrap/invite/callback UI.
   Three review rounds (each surfaced a real, narrowing defect class) →
   final holistic re-review verdict: **SHIP — zero findings at every severity,
   110/100.**

User-selected decisions for this work: token persistence = **localStorage**;
scope = **OIDC + Bootstrap + Invite** (full set).

## Backend slice — `GET /api/auth/status`

A public, unauthenticated probe returning the instance's auth posture so an
anonymous client can route a fresh install to first-admin bootstrap vs. a
returning user to OIDC login:

```json
{ "data": { "bootstrapRequired": true, "oidcEnabled": false } }
```

- `bootstrapRequired = !IdentityService.BootstrapStatus(ctx)`.
- `oidcEnabled = IdentityService.OIDCEnabled()` — new accessor returning
  `oidcProvider != nil && oidcStateRepo != nil`, deliberately mirroring
  `StartOIDCLogin`'s not-configured precondition so a `true` result genuinely
  means an OIDC flow can be started (NIT-1 from review).
- No rate limiting: a trivial single PK-indexed read with no secrets/side
  effects, mirroring `/api/health`. The booleans are a strict subset of oracle
  signals already exposed by `POST /api/auth/bootstrap` (409 once done) and
  `GET /api/auth/oidc/start` (503 when unconfigured) — confirmed acceptable by
  review.

Wired across every contract surface: route registration, public-route
middleware (`routeAuthenticationIsPublic`), `route-classification.yaml`
(`public`), OpenAPI path + `AuthStatusPayload`/`AuthStatusResponse` schemas,
hand-written `@lit-ledger/domain` exports (the generator asserts
schema↔domain parity), and the regenerated `getAuthStatus` client function.

## Frontend slice — session flow

### Layers (framework-agnostic where possible, thin React on top)

- **`web/src/lib/session-storage.ts`** — `localStorage` persistence (key
  `lit-ledger.session`, value `{token, expiresAt?, absoluteExpiresAt?}`),
  try/catch with an in-memory fallback, corrupt-JSON → null. The principal is
  **not** persisted; it is re-fetched via `getAuthMe` on boot for freshness.
- **`web/src/lib/auth-token.ts`** — dependency-free token singleton + the
  **single-flight refresh** (`refreshAuthTokenOnce` coalesces concurrent `401`s
  onto one in-flight promise so the token rotates exactly once — critical
  because the backend invalidates the presented token on rotation and a
  replayed rotated-out token trips server reuse detection).
- **`web/src/lib/auth-context.tsx`** — `AuthProvider` + `useAuth`. Owns session
  state; boot-validates the stored token; `applySession` adopts a freshly
  minted grant; proactive refresh scheduling (skew, absolute-cap, 32-bit
  `setTimeout` clamp) plus `visibilitychange`/`focus` recovery for
  backgrounded-tab timer drift; cross-tab `storage` sync; `logout` does
  best-effort server logout + `queryClient.clear()` + teardown.
- **`web/src/lib/api.ts`** — 401 interceptor added to the legacy `fetchApi`:
  injects the bearer token when the caller supplied none, and on a `401`
  single-flights a refresh and retries the request **exactly once** (`isRetry`
  flag bounds recursion; a failed refresh surfaces the original `401`). Auth
  calls go through the generated client / `auth-api.ts`, never `fetchApi`, so
  the refresh call itself can't loop.
- **`web/src/components/RequireAuth.tsx`** — global login gate: `loading` →
  spinner, `unauthenticated` → `<Navigate to="/login" state={{from}}>`,
  `authenticated` → children.
- **Pages** (`web/src/pages/auth/`): `LoginPage` (bootstrap form when
  `bootstrapRequired`, else OIDC sign-in + invite link), `OidcCallbackPage`
  (one-use code/state exchange, StrictMode-guarded), `InviteRedeemPage`.
- **`web/src/components/Layout.tsx`** — `AccountControl`: signed-in identity
  (`displayName` → email → "Account") + a `Sign out` button wired to
  `useAuth().logout()` (added during the fix loop; review #2 BLOCKING).

### Routing integration (`App.tsx`)

`QueryClientProvider > BrowserRouter > AuthProvider > AppBody`. `AppBody`
renders `/login`, `/auth/callback`, `/invite` as **public** routes and wraps
everything else in `<RequireAuth>` (which then renders the unchanged
`ThemeInitializer` + `RealtimeBootstrap` + `WizardGate` + `OnboardGate` +
`AppRoutes`). The auth gate sits **outside** the wizard/onboard gates so an
unauthenticated user never triggers their (now bearer-gated) config queries.

### How refresh + retry + reuse-detection interact

A `401` on a data call triggers `refreshAuthTokenOnce()`, which dedups
concurrent `401`s onto one rotation. Success swaps the stored + in-memory token
and retries the original request once; failure (rotated/revoked family →
server `401`/`403`) tears down locally (no server logout with a dead token) and
the original `401` surfaces, flipping the gate to `unauthenticated`. A dropped
refresh therefore fails closed (re-login), exactly as the backend's rotation
contract requires.

## Adversarial review loop (the interesting part)

The recurring, progressively-narrowed defect class was **stale async
validation**: an `await`ed `getAuthMe`/`refreshSession` whose continuation
mutates session state for a token that is no longer current.

- **Round 1** (full review): 2 BLOCKING — cross-tab adoption cleared _shared_
  `localStorage` on a transient `getAuthMe` failure (logging out every tab);
  no logout/identity UI. 2 IMPORTANT — a `delay-0` near-absolute-cap timer; a
  cross-tab adoption success race. Fixed: status-gated storage clearing
  (`isDefinitiveAuthFailure` = `ApiError` 401/403 only), an `AccountControl`
  sign-out + identity in `Layout`, near-cap teardown instead of a doomed
  refresh, and a success-path token-currency guard.
- **Round 2** (fresh re-review): the success guard was added but the **catch**
  paths weren't → a stale validation _rejection_ could still tear down a newer
  session. Fixed cross-tab + boot catches.
- **Round 3** (final confirmation): two more same-class paths — the
  `refreshHandler` **catch** (wiped shared storage on a stale refresh failure)
  and the boot **success** path (token-equality unchecked). Fixed both.
- **Round 4** (holistic): enumerated all six async paths (boot success+catch,
  cross-tab success+catch, refresh success+catch) and confirmed each is
  staleness-guarded (logout's unconditional teardown is the documented
  intentional exception). **Consensus: SHIP, zero findings.**

Each fix shipped a non-vacuous regression test (verified by reverting the guard
and observing the test fail).

## Files

### Backend — new

- `internal/api/auth_status_test.go` — handler matrix (bootstrap×oidc 2×2) +
  real-middleware public/no-bearer proof.
- `internal/services/auth_service_oidc_enabled_test.go` — `OIDCEnabled()`.

### Backend — modified

- `internal/services/auth_service.go` — `OIDCEnabled()` accessor.
- `internal/api/auth.go` — `authStatusPayload` + `AuthStatus` handler.
- `internal/api/router.go` — registers `GET /api/auth/status`.
- `internal/api/auth_middleware.go` — public-route case.
- `docs/permissions/route-classification.yaml` — `public` entry (+ dropped a
  stale "future OIDC start/callback" legend note).
- `docs/openapi.yaml` — path + `AuthStatusPayload`/`AuthStatusResponse`.
- `packages/domain/src/index.ts` — `AuthStatusPayload`/`AuthStatusResponse`.
- `packages/api-client/src/index.ts` — regenerated (`getAuthStatus`).

### Frontend — new

- `web/src/lib/session-storage.ts`, `web/src/lib/auth-token.ts`,
  `web/src/lib/auth-context.tsx`, `web/src/components/RequireAuth.tsx`,
  `web/src/pages/auth/{LoginPage,OidcCallbackPage,InviteRedeemPage}.tsx`, and
  their tests (`session-storage`, `auth-token`, `auth-context`,
  `api.interceptor`, `RequireAuth`, the three auth pages).

### Frontend — modified

- `web/src/lib/auth-api.ts` — `getAuthStatus`/`startOidcLogin`/
  `completeOidcCallback` adapters.
- `web/src/lib/api.ts` — 401 interceptor.
- `web/src/App.tsx` — `AuthProvider` + `RequireAuth` gate + public routes.
- `web/src/components/Layout.tsx` — `AccountControl` (identity + sign out).
- `web/src/test/{test-utils.tsx,setup.ts,msw-handlers.ts}` —
  authenticated-by-default render, `seedAuthenticatedSession`, token-singleton
  reset, default auth MSW handlers.
- 5 existing tests updated for the global gate
  (`WizardGate`, `OnboardGate`, `Library`, `Settings`, `route-reachability`).

## Validation (all run independently by the orchestrator)

- `gofmt -l internal/` — clean
- `go build ./...` / `go vet ./...` — OK
- `go test ./... -count=1` — PASS (Postgres subtests SKIP without a DSN)
- `npm run check:api-client` — generated client fresh
- `cd web && npm run lint:eslint` — clean (`--max-warnings=0`)
- `cd web && npm run build` (`tsc -b && vite build`) — OK (dist artifact
  reverted; `web/dist/index.html` is tracked but its assets are gitignored)
- `cd web && npm run test` — **952 passed (109 files)**
- `make lint-plan-checkboxes` / `make lint-llm-instructions` /
  `make lint-skill-sizes` — OK
- `make changelog-check` — OK (entry added under `[Unreleased] ### Added`)

## Follow-ups (out of scope this session)

- Native/mobile authorization-code + PKCE app handoff (Phase 4 leaf; Phase 11).
- OIDC invite binding / invite-specific subject+audience constraints
  (Phase 4 deferred items) and library-membership filtering (Phase 6).
- Web build could code-split the >500 kB bundle (pre-existing advisory).
