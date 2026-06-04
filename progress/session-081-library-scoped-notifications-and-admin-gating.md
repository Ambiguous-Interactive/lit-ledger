# Session 081 - Library-Scoped Notifications & Admin-Surface Gating Closeout

Date: 2026-06-03

## PLAN Items Advanced (Phase 6: Library Membership Authorization)

- `Add membership-aware query filters for: Notifications` — completed (the last
  remaining sub-item, so the parent filter item is now fully closed).
- `Gate admin/operator surfaces` — verified comprehensive and closed.
- Phase 6 Tests: `Admin surface access tests` and notification membership-scope
  tests — closed; `Search/list leakage tests` advanced.
- Two honest deferred follow-ups recorded (notification fan-out filtering;
  LibraryAdmin principal wiring).

## Completed

### 1. Library-scoped notifications (large)

Notifications were global-broadcast rows (every authenticated user saw every
notification; only per-user read/hide *state* was tracked). They are now
library-scoped per an explicit product decision (library-scoped + admin-only
system notifications):

- **Schema**: nullable `library_id` added to `notifications` via SQLite
  migration `041_notification_library_scope.sql` and Postgres
  `045_notification_library_scope.sql` (`REFERENCES libraries(id) ON DELETE
  CASCADE`, index, guarded one-time backfill of pre-existing rows to the
  default library). **Deliberately no NULL→1 repair trigger** (unlike the
  ownership columns in migration 040): for notifications, NULL is a *meaningful*
  value (SYSTEM / instance-admin-only), so a repair trigger would leak
  admin-only notifications into a library's member views.
- **Visibility model**: a non-NULL `library_id` notification is visible only to
  active members (role library_admin/contributor/reader, `revoked_at IS NULL`)
  of that library; a NULL `library_id` is a SYSTEM notification visible only to
  instance admins; instance admins bypass the filter and see everything.
- **Repository** (`internal/db/notifications.go`): `GetByID`, `List`,
  `UnreadCount`, `MarkAsRead`, `MarkAllAsRead`, `HideForUser`, and the
  existence probe `notificationVisibleForUser` thread an `unrestricted bool`
  and apply a membership `EXISTS` when `!unrestricted`, reusing the book
  pattern's `bookVisibleToUserCondition("n.library_id")` /
  `appendBookVisibleToUserArgs`. Because the `EXISTS` compares
  `lm.library_id = n.library_id`, a NULL library row never matches → SYSTEM
  notifications are excluded for non-admins by SQL semantics. Read AND write
  paths fail closed with indistinguishable `ErrNotFound`.
- **Service** (`internal/services/notification_service.go`): principal-aware
  `*ForPrincipal` methods resolve scope through the shared
  `catalogScopeForPrincipal`; `StreamVisibilityForPrincipal` +
  `membershipGrantsStreamVisibility` compute the per-subscriber visible-library
  set for the SSE path.
- **Handler / SSE** (`internal/api/notifications.go`): handlers call the
  principal-aware methods; `/api/notifications/stream` filters each delivered
  frame to the caller's active memberships (admins see all, SYSTEM is
  admin-only), failing closed if the principal is absent.
- **Surfaces updated**: model `LibraryID *int64`, `web/src/lib/types.ts`,
  `docs/permissions/route-classification.yaml` rationales, and `CHANGELOG.md`.

### 2. Admin/operator surface gating closeout (small)

All seven operator surfaces were already gated; this session verified and
formally closed the item:

- Confirmed source configs, imports (writes/deletes), filesystem browser,
  backups, dependency management, and observability exports are
  `admin-scoped`, and the unsafe admin endpoints are gated by the
  `unsafeAdmin` token/loopback middleware.
- Broadened the end-to-end matrix `TestAdminScopedRoutesRejectNonAdminBearer`
  to add filesystem (`/api/fs/roots`, `/api/fs/browse`) and backups
  (`/api/backups`, `/api/backups/:id`): 401 (no bearer) / 403 (non-admin) /
  allow (instance admin) through the real router.
- The pre-existing parametrized
  `TestRouteAuthenticationMiddlewareRejectsNonAdminForEveryAdminScopedRoute`
  already proves 403-for-non-admin across *every* admin-scoped route, with the
  fixture-sync and registration-coverage contracts proving the gate is wired.

## Tests Added / Extended

- `internal/db/notifications_contract_test.go` — dual-DB contract extended with
  library-scope coverage, raw on-disk `library_id` NULL probe, and a
  `List(unreadOnly=true, unrestricted=false)` composition assertion; function
  name `TestNotificationRepositoryContract` preserved (CI mirror unchanged).
- `internal/api/notifications_authz_test.go` — end-to-end HTTP: non-member
  cannot see/probe another library's notifications (404), member sees only own
  library, instance admin sees all incl. SYSTEM.
- `internal/api/notifications_stream_internal_test.go` — live SSE: a member
  receives only their library's frame, not other-library or SYSTEM frames.
- `internal/services/notification_producer_guard_contract_test.go` —
  `TestNoUnscopedNotificationProducerUntilFanoutFiltered` source tripwire (AST,
  with 11-case self-test) that fails if a production notification *producer* is
  wired before the Web Push / SNS / `/api/events` fan-out is membership-aware.
- `internal/services/notification_forprincipal_scope_contract_test.go` —
  statically pins every `NotificationService.*ForPrincipal` resolves scope via
  `catalogScopeForPrincipal` (justified skip for `StreamVisibilityForPrincipal`).
- Repo/service unit tests, the rule-48 / rule-57 contract tests, and the admin
  end-to-end matrix updated accordingly.

## Sub-Agent Review Loop

1. **Explore (×2)** mapped the notifications subsystem and the admin-surface
   gating; established that notifications had no production producer, no
   `library_id`, and that all admin surfaces were already gated — so the
   notification scoping was the genuine remaining Phase 6 implementation and a
   directional decision (escalated to the user, who chose library-scoped +
   admin system).
2. **Implementer** delivered the full change (schema → tests → web → changelog).
3. **Adversarial reviewer** verified arg-order, fail-closed reads/writes,
   stream filtering, instance-admin bypass, migration safety, and that the
   contract tests were not weakened — verdict ship-able, no blocker/high — and
   raised two MEDIUM latent fan-out leaks (dormant; no producer), a LOW
   (unread+visibility composition), and NITs.
4. **Fixer** added the producer tripwire + precise `Create` doc comment, the
   composition test, an independently-pinned revoked-guard test, and the
   ForPrincipal→scope static contract.
5. **Final consensus reviewer** (fresh eyes) re-ran the full suite + all gates +
   a mutation test (removing the `List` filter makes the assertions fail,
   proving they are load-bearing) and reached **CONSENSUS: zero-defect,
   ship-ready**, with a single cosmetic NIT (stale YAML rationale prose), which
   was then fixed.

## Verification

- `go build -tags fts5 ./...`
- `go test -tags fts5 ./internal/...` (full internal suite green)
- `go vet -tags fts5 ./internal/{db,services,api,models,contracts}`
- `staticcheck` + `golangci-lint` (gosec medium) on the changed packages — 0
  issues
- `go run ./cmd/generate-postgres-contract-step -check`
- `scripts/check-db-portability-policy.sh`
- `make lint-plan-checkboxes` (0 warnings), `npm run check:permissions`
- Route-classification contract + `TestAdminScopedRoutesRejectNonAdminBearer`
- `npm run build --workspace web` (tsc + vite)
- Mutation check: removing the `List` membership filter fails the contract and
  HTTP visibility tests (assertions are load-bearing).

## Notes / Deferred (tracked in PLAN.md)

- **Notification Create-time fan-out** (Web Push, SNS, `/api/events` bus frame)
  is not yet membership-filtered. This is safe today only because there is no
  production notification producer; the new source tripwire fails the build if
  one is wired before the fan-out is scoped. Filtering the fan-out is a tracked
  follow-up.
- **LibraryAdmin principals** are not yet represented in `AuthPrincipal`, so the
  two `admin_scope: library` surfaces (source configs, imports) fail *closed* to
  instance_admin rather than gating by library_admin. Tracked follow-up.
- No live Postgres locally: the Postgres migration/contract legs are covered by
  the SQLite leg plus the generated CI mirror (contract name preserved).
