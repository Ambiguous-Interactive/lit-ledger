# Session 083 — LibraryAdmin Principals + `admin_scope: library` Wiring

## Summary

Completed the highest-priority open Phase 6 follow-up: **wire LibraryAdmin
principals so `admin_scope: library` routes (source configs, imports) gate by
`library_admin` instead of failing closed to `instance_admin`.** This is the
dual-layer enforcement model from ADR 0002 §D7 — a coarse "administers some
library" gate at the route middleware, and resource-specific "administers _this_
library" enforcement at every handler.

The user opted into **full wiring this session**. Full wiring was feasible for
the two families the PLAN item named (source configs, imports) because their
resources already carried a `library_id` column. At the time, the other
`admin_scope: library` route families lacked that dimension, so there was no
per-library grant to enforce; they remained instance-admin-only at the
middleware, documented and pinned by a partition test, with a new deferred PLAN
follow-up to add the column and finish them. Session 085 later completed the
sync-config/event slice; enrichment jobs remain the deferred family.

## PLAN items advanced / completed

- **Phase 6 → "Wire LibraryAdmin principals …"** — marked `[x]` with a full
  acceptance note.
- Added a new deferred `[ ]` Phase 6 follow-up: add `library_id` to
  `ebook_sync_configs` + enrichment jobs, then move their routes into
  `libraryAdminScopedRoutes`.

## What changed

### Principal model (`internal/services/auth_service.go`)

- `AuthPrincipal` gained `LibraryRoles map[int64]string` (active, non-revoked
  per-library roles) plus nil-safe helpers:
  - `LibraryRole(id) (string, bool)`
  - `IsLibraryAdminOf(id)` — instance admin OR active `library_admin` of `id`.
  - `IsLibraryAdminOfAny()` — instance admin OR `library_admin` of ≥1 library.
  - `AdminLibraryIDs()` — sorted ids where role is `library_admin` (nil when
    none; instance admins are NOT enumerated here — their scope is "all").
- `IdentityService` gained `membershipRepo` + `WithMemberships(...)`, and
  `loadLibraryRoles` (excludes revoked memberships). Role loading is centralized
  in `principalForUserSession`, and `AuthenticateBearerToken` now routes through
  it so both principal-build paths populate `LibraryRoles` identically. A nil
  membership repo degrades safely to "no memberships" (instance-admin behavior
  unchanged).

### Middleware (`internal/api/auth_middleware.go`)

- New `libraryAdminScopedRoutes` set (10 source-config routes + 3 POST imports +
  DELETE import history) — a strict subset of `adminScopedRoutes`.
- New `routeRequiresLibraryAdminScopedSession` predicate.
- The admin gate now branches: library-scoped routes admit
  `IsLibraryAdminOfAny()`; everything else still requires `InstanceAdmin`.

### Handlers

- `internal/api/auth.go`: new `requireLibraryAdmin(c, libraryID)` helper
  (401 when unauthenticated, 403 when not an admin of that library).
- `internal/api/sources_handler.go`: every config route now resolves its target
  library and calls `requireLibraryAdmin` — create (defaults `libraryId` to
  `DefaultLibraryID`, validates positivity, authorizes target), get/update/
  delete/clear-schedule (fetch row → authorize its `LibraryID`), and
  test/sync/import/set-schedule (authorize inside `loadConnector` before any
  connector state is revealed). `ListConfigs` is SQL-filtered: instance admins
  see all (`repo.List`), library admins see only their libraries
  (`repo.ListByLibraryIDs(principal.AdminLibraryIDs())`).
- `internal/api/import_export.go`: `resolveImportTargetLibrary` reads the
  optional `libraryId` form field (default `DefaultLibraryID`), validates and
  authorizes it; csv/librarything/json now call the `*ToLibrary` service
  variants. `DeleteHistory` re-fetches the record and authorizes its own
  `LibraryID`.

### Repository / service

- `SourceConfigRepository.ListByLibraryIDs(ctx, ids)` — dialect-rewritten
  `WHERE library_id IN (...)`, empty set → empty (non-nil) slice with no query.
- `ImportService.ImportLibraryThingTSVToLibrary` — library-targeted analogue of
  the existing `ImportLibraryThingTSV`.

### Wiring (`internal/api/router.go`)

- `identitySvc` now chains `.WithMemberships(libraryMembershipRepo)` (the repo
  already existed).

### Docs

- `route-classification.yaml`: added interim-enforcement notes to the enrichment
  and folder-watch-sync section headers explaining they stay instance-admin-only
  pending a `library_id` column.

## Tests added

- `internal/services/auth_principal_library_roles_test.go`
  - `TestAuthPrincipalLibraryRoleHelpers` — pure decision logic (nil principal,
    instance admin, library admin, reader/contributor-only).
  - `TestAuthenticateBearerTokenLoadsLibraryRoles` — end-to-end membership load,
    revoked exclusion, and the "no membership repo wired → nil" degrade path.
- `internal/db/source_configs_contract_test.go` — `ListByLibraryIDs` sub-test
  added to the existing dual-DB contract (SQLite locally + CI Postgres):
  empty-set short-circuit, single-library scope, default-library set (incl.
  decoy presence), and full id set parity with `List`.
- `internal/api/library_admin_scope_test.go`
  - `TestLibraryAdminScopedRoutesAreLibraryClassified` — subset + fixture
    `admin_scope: library` invariants.
  - `TestLibraryClassifiedRoutesArePartitioned` — every fixture
    `admin_scope: library` route is in exactly one bucket (enforced now vs.
    instance-pending), union covers the fixture exactly.
  - `TestRouteAuthenticationMiddlewareLibraryAdminGate` — over every
    admin-scoped route: a library_admin is admitted (204) to library-scoped
    routes and rejected (403) from instance-only routes.
  - `TestSourcesHandler_LibraryAdminPerLibraryEnforcement` — A allowed / B
    forbidden across get/update/delete/test/sync, create gated on target
    library, list SQL-filtered to A.
  - `TestImportHandler_DeleteHistoryPerLibraryEnforcement` — cross-library
    delete-history 403 (record survives) vs. admin-of-B 204; POST import to B
    forbidden for a non-admin-of-B even with a valid multipart file.
- Updated the legacy `sources_handler_test.go` rig to inject a default
  instance-admin principal (handlers now require an authenticated principal).

## Verification

- `go build ./...` — clean.
- `go vet ./internal/api/... ./internal/services/... ./internal/db/...` — clean.
- `gofmt -l` over all changed files — clean.
- `go test ./internal/api/ ./internal/services/ ./internal/db/` — all pass.
- Route/permission contract tests (`TestRouteClassification*`,
  `TestRouteAuthenticationMiddlewareMatchesClassificationFixture`,
  `TestPermissionMatrix*`, `TestAdminScopedRoutesRejectNonAdminBearer`) — pass.
- `make lint-plan-checkboxes` — 0 warnings.

## Notes / deferred

- **At the time: some admin-scope route families still lacked `library_id`.**
  This was the reason those `admin_scope: library` routes were not yet
  library-admin-gated in Session 083. Session 085 later completed the sync
  config/event migration and route move; enrichment jobs remain a tracked PLAN
  follow-up.
- **Existence hidden on cross-library resource lookups.** A `library_admin` of A
  who requests a source config / import-history id belonging to B receives the
  same 404 as a genuinely missing id (`authorizeExistingLibraryResource` →
  `db.ErrNotFound`), so resource ids cannot be enumerated across the library
  boundary — matching the catalog read convention. Caller-named target writes
  (create source config, import-to-library) keep returning 403 via
  `requireLibraryAdmin`, since the caller chose the library and no pre-existing
  resource's existence is revealed.

## Adversarial review

Two-round adversarial sub-agent review reached consensus at the 110/100 bar.
Round 1 confirmed the security boundary is airtight (zero cross-library
authorization bypass on any of the 14 routes) and raised LOW/NIT findings:
validation-before-authz in `CreateConfig` (LOW-2), a four-route per-library
denial test gap (LOW-4), a cross-DB autoincrement assumption in a test (NIT-1),
and the 404-vs-403 existence oracle (LOW-1). Round 2 confirmed the fixes:
`CreateConfig` now authorizes before body validation; the denial matrix now
covers every library-scoped route (source-config import/schedule + all three
POST imports); the source-config authz rig uses a single DB; and the existence
oracle was closed by hiding cross-library resource existence behind 404. Final
verdict: zero must-fix issues remaining.
