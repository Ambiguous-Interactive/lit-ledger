# Session 072: Per-User Preferences & Profile APIs

## Summary

Continued **Phase 5 (Per-User Profiles And Data Migration)** by delivering the
**full backend + API stack** for **per-user profiles, preferences, data export,
and self-service account deactivation**. This single slice spans every layer:

- **Migrations** — net-new `user_preferences` table (SQLite `034` / Postgres
  `036`).
- **Models** — `internal/models/preferences.go` (`NotificationPreferences`,
  `ReadingPreferences`, `UserPreferences`, enum constants, and the default
  constructors). `UserPreferences.CreatedAt`/`UpdatedAt` are zero for the
  default no-row case and (via `models.UnixTime`) marshal to JSON `null`.
- **DB** — `internal/db/user_preferences.go` (`UserPreferenceRepository`
  Get/Upsert), `internal/db/identity.go` additions
  (`UserRepository.DeactivateGuardingLastActiveAdmin`, the atomic last-admin
  guard), and `internal/db/user_content.go` `ListAllByUser` reads used by the
  export.
- **Service** — `internal/services/profile_service.go` (`ProfileService`:
  GetProfile / UpdateProfile / ExportData / DeactivateAccount) plus the
  `ErrLastInstanceAdmin` sentinel.
- **Contracts** — the `profile_service.go`/`UpdateProfile` entry in the
  event-bus emission allowlist.
- **API / OpenAPI** — the four `/api/profile*` routes, payload/request types,
  `ErrLastInstanceAdmin` → 409 mapping, route-classification entries, OpenAPI
  schemas, and the hand-written domain types + regenerated API client.

(An earlier implementing agent framed this as an API-only session "without
modifying `internal/db/**` / `internal/services/**` / `internal/models/**` /
`internal/contracts/**`"; that was a narrow per-agent view. The whole
backend+API stack above is the deliverable of this one change.)

Four new authenticated, principal-scoped routes:

- `GET /api/profile` — the caller's profile + resolved preferences (defaults on a
  no-row account: every notification channel enabled, `system` theme, `grid`
  view).
- `PUT /api/profile` — update display name and/or either preference namespace
  (a present namespace replaces it wholesale; empty display name / out-of-range
  theme / out-of-range default book view → 400 naming the field).
- `GET /api/profile/export` — a caller-scoped export of profile, preferences,
  ratings, reviews, and reading status (empty collections emitted as `[]`).
- `POST /api/profile/deactivate` — self-service deactivation: status=disabled +
  all sessions revoked, refusing to remove the last active instance admin (409).

This delivers the Phase 5 acceptance criterion _"Each user can read and edit
their own profile and preferences and export their own data, and can
self-deactivate where allowed."_ It checks off the `preferences.` migration
sub-item, the four profile-API sub-items (get/update profile, notification
preferences, reading preferences, export own data), the deactivation sub-item,
and the profile export/deactivation test item in `PLAN.md`. Hard data-erasure
account deletion remains a deferred follow-up (kept `[ ]`).

The preferences table is **net-new** (additive `user_preferences`, SQLite
migration `034` / Postgres migration `036`); there is **no backfill** because no
prior global preferences data exists.

## Process

Driven through the required **implement → adversarial review → fix → re-review**
loop to consensus at the 110/100 bar; the orchestrator independently ran every
verification gate before review, after fixes, and at the end (per the
orchestrator verify-gates memory: gates are re-run independently and destructive
git is barred in sub-agent loops).

1. **Implement** — `internal/api/profile.go` handler + payload/request types and
   mapper; `services.ErrLastInstanceAdmin` → 409 mapping in `errors.go`; route
   wiring in `router.go` reusing existing repos; four `authenticated`
   route-classification entries; four OpenAPI paths + the supporting component
   schemas; matching hand-written domain types; regenerated + verified the API
   client; end-to-end handler tests; changelog; PLAN; this progress note.
2. **Adversarial review + fix loop** — verified the 409 (not 403) decision
   against the forbidden-message contract, the closed-`allOf` OpenAPI guard
   (schemas `$ref` whole objects, never extend a closed schema), schema↔domain
   parity, and non-vacuous cross-user export isolation.
3. **Final gates** — full Go suite, targeted contract suites, golangci-lint,
   the API-client freshness + package typecheck, the plan + changelog linters,
   and a prettier pass with a re-check of client freshness.

## Design decisions (locked)

- **Typed-JSON preferences, defaults on a missing row.** Preferences are a typed
  document (`notificationPreferences` + `readingPreferences`) persisted in the
  net-new `user_preferences` table. A user with no row resolves to
  `models.DefaultUserPreferences()` (all notifications on, `system`/`grid`), so
  `GET /api/profile` is correct before the first `PUT`. The timestamps are zero
  for the default no-row case and therefore serialize as JSON `null`.
- **Nullable preference timestamps.** `createdAt`/`updatedAt` are always-present
  JSON keys whose value is `null` until the user first customizes preferences
  (no `user_preferences` row → `models.DefaultUserPreferences()` with zero
  timestamps → `null`). OpenAPI (3.1) types them as the `["string", "null"]`
  union — kept in `required` because the key is always present — and the domain
  type is `string | null`. After the first `PUT` they are real RFC3339
  date-times. `UpdateProfile` re-reads the persisted row after writing so the
  PUT response reports the durable `created_at` (the repository's `Upsert`
  intentionally clobbers the in-memory `created_at` on the conflict branch while
  the on-disk value is preserved by the omitted `ON CONFLICT` SET-list).
- **No backfill.** `user_preferences` is net-new; there is no pre-existing global
  preferences data to migrate, so — unlike sessions 068–071 — there is no
  dual-path backfill and no bootstrap-claim path.
- **Deactivate = status=disabled + session revocation + single-statement
  last-admin guard.** Deactivation is non-destructive: it sets `status=disabled`
  and revokes every active session (so the caller's current bearer is
  immediately rejected 401), and is idempotent on an already-disabled/deleted
  account. The **last active instance admin** guard is a single count-and-flip
  `UPDATE … WHERE status = active AND (not an admin OR another active admin
exists)` in `UserRepository.DeactivateGuardingLastActiveAdmin`. Under SQLite's
  single-writer model this fully serializes against concurrent deactivations
  (the second write sees the first's committed effect), closing the
  check-then-act window the earlier non-atomic `CountActive`-then-flip path had.
  Under Postgres READ COMMITTED a narrow residual write-skew window remained — two
  simultaneous self-deactivations of two _different_ admins lock only their own
  target rows and each `EXISTS` snapshot can still see the other as active. That
  window was **later hardened**: the production deactivation
  (`UserRepository.DeactivateAndRevokeSessionsGuardingLastActiveAdmin`) now runs
  the guard inside a SERIALIZABLE transaction with serialization-failure
  (SQLSTATE 40001) retry through the shared `withSerializableTx` helper, so a
  conflicting concurrent deactivation aborts and retries rather than slipping
  through; the flow also stayed recoverable via the emergency recovery-session
  path. A guarded
  zero-row result is re-read: a concurrently-disabled user is idempotent success,
  a still-active user is `ErrLastInstanceAdmin`, which the API maps to **409 with
  a descriptive literal** rather than the 403 "forbidden" branch — the
  forbidden-message contract requires every 403 body to say "forbidden", which
  would erase the reason; 409 preserves it safely. (The earlier non-atomic
  `CountActive`-then-flip path and its repository method were removed.)
- **Lenient request binding.** PUT ignores unknown JSON fields despite the
  closed (`additionalProperties: false`) OpenAPI schema. This matches the
  established codebase convention for request binding and is intentional.
- **Export scope = profile + preferences + ratings + reviews + reading status.**
  These are the user's own first-class content rows. Excluded, deliberately:
  - `personal_recommendations` — still global / not yet `user_id`-scoped (a
    Phase 5 follow-up + Phase 6 authorization concern), so it has no clean
    per-user ownership to export yet.
  - push subscriptions / device registrations — operational delivery endpoints,
    not user-authored content; exporting them would leak transport secrets.
  - notification read state / recommendation dismissals — per-user _state_ over
    global broadcast rows, not user-authored content.
- **Reuse, not duplication.** The profile user block reuses `authUserPayload`
  (so `/api/profile` and `/api/auth/me` share one user representation) and
  `StatusPayload` for the deactivate envelope; `profilePayloadFromView` mirrors
  `principalPayload`'s user mapping.
- **OpenAPI: no closed-`allOf` extension.** Every new schema is
  `additionalProperties: false` and composes via property `$ref`s to whole
  objects (e.g. `ProfilePayload.user` → `AuthUserPayload`), never by extending a
  closed schema through `allOf` — satisfying the closed-`allOf` guard test.
- **Middleware: authenticated-by-default.** The new `/api/profile*` routes are
  not in the public/unsafe lists, so `routeRequiresBearerSession` gates them
  automatically; no `auth_middleware.go` change was needed.

## What changed (by file)

### New

- `internal/db/migrations/034_user_preferences.sql` /
  `internal/db/migrations/postgres/036_user_preferences.sql` — net-new
  `user_preferences` table.
- `internal/models/preferences.go` — `NotificationPreferences`,
  `ReadingPreferences`, `UserPreferences`, the enum constants, and the default
  constructors.
- `internal/db/user_preferences.go` — `UserPreferenceRepository` (Get/Upsert),
  with `created_at` preserved on the `ON CONFLICT` branch.
- `internal/db/user_preferences_contract_test.go` — dual-DB
  (SQLite + Postgres) repository contract.
- `internal/services/profile_service.go` — `ProfileService`
  (GetProfile/UpdateProfile/ExportData/DeactivateAccount) and
  `ErrLastInstanceAdmin`.
- `internal/services/profile_service_test.go` — service-level tests (defaults,
  wholesale-replace, validation, created-at preservation, the atomic deactivate
  scenarios).
- `internal/api/profile.go` — `ProfileHandler` + `NewProfileHandler`; the
  notification/reading/user preferences, profile, update-request, and export
  payload types; `profilePayloadFromView` mapper; `Get` / `Update` / `Export` /
  `Deactivate` handlers.
- `internal/api/profile_test.go` — end-to-end handler tests (real DB + router,
  authenticated principal) — see Tests.
- `progress/session-072-per-user-preferences-and-profile-apis.md` — this note.

### Modified

- `internal/db/identity.go` — added the atomic
  `UserRepository.DeactivateGuardingLastActiveAdmin` (single guarded UPDATE) and
  removed the now-unused `InstanceAdminRepository.CountActive`.
- `internal/db/instance_admin_session_contract_test.go` — replaced the
  `CountActive` contract with a dual-DB `DeactivateGuardingLastActiveAdmin`
  contract (non-admin, sole admin, second-admin, already-disabled, userID guard);
  kept the `RevokeAllByUserID` contract.
- `internal/db/user_content.go` — `ListAllByUser` reads consumed by the export.
- `internal/contracts/eventbus_emission_contract_test.go` — the
  `profile_service.go`/`UpdateProfile` event-bus allowlist entry (no bus
  dependency; the owning session refetches).
- `internal/api/errors.go` — added `lastInstanceAdminMessage` literal and the
  `services.ErrLastInstanceAdmin` → 409 case (placed near the in-house conflict
  sentinels, not the 403 branch).
- `internal/api/router.go` — in the user-content block, constructed
  `preferenceRepo` + `profileSvc` (reusing `userRepo`, `sessionRepo`,
  `ratingRepo`, `reviewRepo`, `statusRepo`; the last-admin guard is now atomic in
  `userRepo`, so no instance-admin repo is threaded into the profile service) and
  registered the four routes.
- `docs/permissions/route-classification.yaml` — four `authenticated` entries in
  a new "Profile / self-service" group.
- `docs/openapi.yaml` — four paths (`getProfile`, `updateProfile`,
  `exportProfile`, `deactivateAccount`) tagged `profile`, plus component schemas
  `NotificationPreferencesPayload`, `ReadingPreferencesPayload`,
  `UserPreferencesPayload` (with `["string", "null"]` `createdAt`/`updatedAt`),
  `ProfilePayload`, `ProfileResponse`, `UpdateProfileRequest`, `UserRatingExport`,
  `UserReviewExport`, `ReadingStatusExport`, `ProfileExportPayload`,
  `ProfileExportResponse`, `DeactivateAccountResponse`; and the wholesale-replace
  semantics on the `updateProfile` operation description.
- `packages/domain/src/index.ts` — one matching exported TS type per new schema
  (parity asserted by the generator), reusing `ItemResponse<T>` and
  `AuthUserPayload`; `UserPreferencesPayload.createdAt`/`updatedAt` are
  `string | null`.
- `packages/api-client/src/index.ts` — regenerated; now exports `getProfile`,
  `updateProfile`, `exportProfile`, `deactivateAccount`.
- `CHANGELOG.md` — `### Added` entry under `[Unreleased]`.
- `PLAN.md` — checked off the Phase 5 preferences/profile/export/deactivation
  items and the profile export+deactivation test item, split out the deferred
  hard-delete items, and updated the Public Interfaces + Acceptance Criteria
  prose.

## Tests

DB contracts (`user_preferences_contract_test.go`,
`instance_admin_session_contract_test.go`) and service tests
(`profile_service_test.go`) cover the backend; the service-level
`UpdateProfile` test seeds a known old `created_at` and asserts the response
preserves it (not now), and the deactivate scenarios exercise the atomic guard
(non-admin success + session revocation, sole admin → `ErrLastInstanceAdmin`,
second-active-admin success, already-disabled idempotency). The handler-level
tests in `internal/api/profile_test.go`:

- **GET /api/profile** — 200 with default preferences on a no-row account; stored
  preferences reflected after a PUT. A dedicated test asserts (against the raw
  body) that `createdAt`/`updatedAt` are present and `null` on a fresh account
  and become non-null RFC3339 strings after a preferences PUT.
- **PUT /api/profile** — display-name update reflected in the response and a
  follow-up GET; notification-only and reading-only updates with partial-update
  isolation (untouched namespace unchanged, earlier update persisted); 400 for
  invalid theme, invalid default book view, and empty display name, each with an
  error message referencing the field.
- **GET /api/profile/export** — non-null empty arrays asserted against the raw
  JSON body (so a `null` regression cannot hide behind Go null→nil coercion);
  after seeding the admin a rating/review/reading-status they appear; a second
  user's content does **not** appear in the admin's export, and the second user's
  own export contains only their own review — cross-user isolation proven in both
  directions (non-vacuous: each user owns distinct content).
- **POST /api/profile/deactivate** — non-admin self-deactivate → 200 `{status:
"ok"}`, status becomes `disabled`, and a subsequent request on the same
  session is 401 (session revoked); last active instance admin → 409 with the
  literal message and unchanged status (no partial deactivation); after granting
  a second instance admin the previously-last admin deactivates successfully.
- **Unauthenticated** — all four routes return 401 without a valid bearer.

## Validation (run independently)

- `gofmt -l` / `goimports -l` on changed Go files — empty.
- `go build ./...` — clean. `go vet ./...` — clean.
- `go test ./internal/api/... -count=1` — pass.
- `go test ./... -count=1` — pass (Postgres subtests SKIP without a DSN, as
  expected).
- `golangci-lint run ./internal/api/...` — 0 issues.
- `go test ./internal/api/ -run
'RouteClassification|Pagination|LogFormat|ValidationError|Forbidden|AuthPrincipal'
-count=1` — pass.
- `npm run generate:api-client` then `npm run check:api-client` — fresh.
- `npm run typecheck:packages` — pass.
- `make lint-plan-checkboxes` — 0 warnings. `make changelog-check` /
  `npm run preflight:changelog` — pass.
- `npx prettier --write` on the OpenAPI / route-classification / domain /
  api-client files, then re-ran `check:api-client` — still fresh.

## Files

See **What changed (by file)** above for the full new/modified file list across
the migrations, models, DB, service, contracts, and API/OpenAPI layers.

## Follow-ups (out of scope this session)

- Hard data-erasure account delete (`POST /api/profile/delete-request` or
  equivalent) + its tests — kept `[ ]` in PLAN.
- ~~Phase 10 production hardening: close the residual Postgres READ COMMITTED
  write-skew window in the last-active-instance-admin deactivation guard.~~
  **Done (later hardening):** `DeactivateAndRevokeSessionsGuardingLastActiveAdmin`
  now runs the guard in a SERIALIZABLE transaction with SQLSTATE 40001 retry via
  the shared `withSerializableTx` helper. SQLite was already fully serialized by
  its single-writer model.
- `personal_recommendations` per-user migration (Phase 5) and its inclusion in
  the export once it has per-user ownership.
- Phase 6 library-membership authorization for any cross-library data surface.
