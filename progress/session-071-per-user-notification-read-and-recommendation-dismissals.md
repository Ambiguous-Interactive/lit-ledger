# Session 071: Per-User Notification Read State & Recommendation Dismissals

## Summary

Continued **Phase 5 (Per-User Profiles And Data Migration)** by making the two
remaining unblocked "global boolean flag" columns per-user:

- **Notification read state** — `notifications.is_read` (a single global column)
  is now per-user via a new `notification_read_state` join table.
- **Recommendation dismissals** — `recommendations.dismissed` (a single global
  column) is now per-user via a new `recommendation_dismissals` join table.

This delivers the Phase 5 acceptance criterion _"One user cannot see another
user's private … notification state"_ for notification read state and adds the
analogous guarantee for recommendation dismissals. It checks off the
`- [ ] notification read state` and `- [ ] recommendation dismissals` migration
sub-items and the previously-deferred `- [ ] Notification read-state ownership
tests` test item in `PLAN.md`.

Like sessions 069/070 (push/device) — and unlike session 068's deliberately
breaking uniqueness swap — this slice is **purely additive and rolling-deploy
safe**: notifications and recommendations stay **global broadcast rows**; only
the read/dismiss **state** becomes per-user. The migrations only ADD two join
tables; the existing `notifications.is_read` / `recommendations.dismissed`
columns and their indexes are **retained intact** for old-binary compatibility.
No `DROP` / `RENAME` / `DROP COLUMN` / `DROP INDEX` / trigger is performed, so an
old binary that still reads/writes the global flags keeps working during a
rolling deploy.

Per-user TARGETING/OWNERSHIP of notification/recommendation rows themselves
(e.g. per-user notification deletion, per-user notification routing) is a **Phase
6 authorization concern** and was explicitly left out of scope.

## Process

Driven through the required **implement → adversarial review → fix → re-review**
loop to explicit consensus at the 110/100 bar:

1. **Implement** — additive join-table migrations (SQLite `033`, Postgres `035`),
   dual-path backfill, repo/service/handler threading of `userID`, dual-DB
   contract + handler + migration + bootstrap-backfill tests, changelog, PLAN.
2. **Adversarial review (round 1, ~10 attack vectors + self-derived)** — verdict
   **SHIP** with a single cosmetic Nit (the `publishToBus` event payload still
   carried a now-meaningless global `read` field). Reviewer independently re-ran
   all eight gates and proved two highest-value isolation assertions non-vacuous
   via break→fail→restore.
3. **Fix** — removed the dead `read` field from the notification fan-out payload
   and rewrote the doc comment to explain read state is per-user and
   intentionally omitted (consumers refetch their own state via the
   `WithInvalidate` hints). Verified no Go/frontend consumer depended on it.
4. **Final independent zero-knowledge review (round 2)** — verdict **SHIP**, zero
   findings; re-ran all gates, validated the Nit fix, and proved an isolation
   assertion non-vacuous (broke `UnreadCount`'s per-user JOIN → cross-user read
   leak failure → restored byte-clean).
5. **Orchestrator** independently ran every gate before review, after the fix,
   and at the end.

Two independent adversarial passes plus orchestrator gate verification reached
consensus with no revisions required.

## Design decisions (locked)

- **Join-table-per-flag, not a per-user column.** A notification/recommendation
  is one global row; the per-user flag is the existence of a row in the join
  table. `is_read` for `(notification, user)` = a `notification_read_state` row
  exists; `dismissed` = a `recommendation_dismissals` row exists.
- **Additive / rolling-deploy safe.** Global columns + indexes retained;
  vestigial for new reads (the per-user join is authoritative) but kept so an old
  binary keeps working through a rollout. The transient mixed-version divergence
  (old binary marks the global column; new binary ignores it for reads) is
  documented in the migration headers and CHANGELOG and is acceptable for
  low-stakes read/dismiss state.
- **Timestamps in Unix millis.** `read_at` / `dismissed_at` match the parent
  timestamp convention (`models.UnixTime`; `notifications.created_at` and
  `recommendations.generated_at` are both millis), so backfilling them from the
  parent row's own timestamp is unit-consistent.
- **Idempotent writes.** `MarkAsRead` / `MarkAllAsRead` / `Dismiss` use
  `INSERT … ON CONFLICT DO NOTHING` against the composite PK, so a repeat call is
  a no-op rather than an error. `MarkAsRead` / `Dismiss` first verify the parent
  row exists so they still return `ErrNotFound` → HTTP 404 exactly as before.
- **Read paths don't FK-validate `userID`.** `List` / `UnreadCount` / `GetByID` /
  `ListRecent` / `ListByBookID` LEFT JOIN on `userID`, so an unknown positive
  user simply sees everything as unread/undismissed; write paths hit the FK and
  error. All routes always carry a real authenticated principal, so a bogus
  `userID` is unreachable in production. Every new `userID` method still
  fail-fasts on `userID <= 0` via `requirePositiveUserID` (CLAUDE.md Rule 43).
- **Lifecycle invalidation stays global.** `publishNotificationLifecycle` /
  `publishToBus` emit global `WithInvalidate` hints; each client refetches its
  own per-user state. Slightly chatty (user B is told to refetch when user A
  marks read) but always correct and never leaks another user's state. The dead
  global `read` field was removed from the fan-out payload (now `{id, type,
category}`).

## What changed

### Schema migrations (new, additive / rolling-deploy safe)

- **SQLite `033_user_content_read_dismiss_user_scope.sql`** — creates
  `notification_read_state(notification_id, user_id, read_at, PRIMARY KEY(...))`
  and `recommendation_dismissals(recommendation_id, user_id, dismissed_at,
PRIMARY KEY(...))` STRICT tables with `ON DELETE CASCADE` FKs to the parent +
  `users(id)`, a per-user index on each, and the dual-path backfill
  `INSERT … SELECT … WHERE flag = 1 AND EXISTS(identity_bootstrap) ON CONFLICT DO
NOTHING`. Carries the `db-portability sqlite-only-approved ADR-0003` marker +
  `-- Postgres:` cross-reference.
- **Postgres `035_user_content_read_dismiss_user_scope.sql`** — identical
  outcome with `BIGINT` columns and `CREATE TABLE/INDEX IF NOT EXISTS` for
  idempotent re-runs. Carries the `postgres-only-approved ADR-0003` marker +
  `-- SQLite:` cross-reference.

### Dual-path backfill of the pre-existing single-user flags

Identical reasoning to sessions 068/069:

1. **Already-bootstrapped, then migrate** — the migration stamps a join row for
   the completed `identity_bootstrap` admin for every `is_read = 1` /
   `dismissed = 1` parent row, copying the parent's timestamp into
   `read_at` / `dismissed_at`.
2. **Migrate, then bootstrap** (fresh install) — the `EXISTS` guard makes the
   migration backfill a no-op; `IdentityBootstrapRepository.BootstrapFirstAdmin`
   (`internal/db/identity.go`) `INSERT … SELECT`s the join rows for the new admin
   in the **same transaction** that creates that admin.

`ON CONFLICT DO NOTHING` on the composite PK keeps both paths idempotent if they
ever overlap; the `EXISTS` guard makes them mutually exclusive in practice.

### Repository / service / handler

- `internal/db/notifications.go` — `GetByID` / `List` / `UnreadCount` /
  `MarkAsRead` / `MarkAllAsRead` now take `userID` (with `requirePositiveUserID`
  guards), compute per-user `IsRead` via LEFT JOIN, qualify `n.id` in `ORDER BY`
  to keep the unique tie-breaker unambiguous (Rule 34), and write via
  `INSERT … ON CONFLICT DO NOTHING`. New private `notificationExists` preserves
  the `ErrNotFound` contract. `Create` / `Delete` / `DeleteOlderThan` stay
  global; join rows cascade via FK.
- `internal/db/recommendations.go` — same treatment for `GetByID` /
  `ListByBookID` / `ListRecent` / `Dismiss`; `dismissed_at` bound as millis.
  `Create` / `DeleteByBookID` / `DeleteByBookIDAndSource` stay global.
- `internal/db/identity.go` — `BootstrapFirstAdmin` extended with the
  fresh-install join-row backfill `INSERT … SELECT`s.
- `internal/services/notification_service.go` /
  `internal/services/recommendation_service.go` — thread `userID`; dropped the
  dead `read` field from `publishToBus`; documented global-invalidation rationale.
- `internal/api/notifications.go` / `internal/api/recommendations.go` — handlers
  fetch `requireAuthenticatedPrincipal(c)` and pass `principal.User.ID`. The SSE
  `Stream` handler reads no per-user state and stays a global broadcast. The
  recommendation `?engine=` dispatch branch (live provider suggestions, no
  persisted per-user state) returns before the principal fetch.

The notification/recommendation response DTO JSON shapes are **unchanged** (the
`isRead` / `dismissed` values are simply per-user-derived on the backend), so no
frontend change and no generated-API-client change were needed; these endpoints
are not in `docs/openapi.yaml`.

## Tests

- **Repo contract tests** (`notifications_contract_test.go`,
  `recommendations_contract_test.go`, dual-DB) — per-user `is_read` / `dismissed`
  isolation with a **decoy row read/dismissed by a genuine second user**;
  cross-user invisibility (userA mark/dismiss leaves userB's view unchanged);
  `MarkAsRead` / `MarkAllAsRead` / `Dismiss` idempotency; per-user `UnreadCount`
  baseline+delta; per-user `ListByBookID` / `ListRecent` filtering; `userID <= 0`
  guards on every new method; raw-SQL probes confirming the **vestigial global
  column stays untouched** by per-user writes; Rule 32 list isolation (decoy +
  per-user baseline, no hardcoded repository-wide totals).
- **Migration-time backfill** (`migration_033_read_dismiss_backfill_test.go`,
  new) — replays the real migrations strictly before `033`, seeds a completed
  bootstrap + `is_read = 1` / `dismissed = 1` (and unflagged) parent rows, runs
  the **real** migration `033`, and asserts join rows exist only for flagged rows
  and only for the admin; plus a no-bootstrap case asserting no join rows
  (deferring to `BootstrapFirstAdmin`).
- **Bootstrap-time backfill** — `identity_bootstrap_backfill_contract_test.go`
  extended (dual-DB) to seed orphan `is_read = 1` / `dismissed = 1` rows and
  assert NULL-before / admin-owned-after join rows.
- **End-to-end handler tests** (`notification_recommendation_user_scope_test.go`,
  new) — per-user read-state / dismiss isolation, cross-user non-leakage,
  unauthenticated → 401.
- **Contract-analyzer update** — `repository_contract_list_isolation_contract_test.go`
  AST analyzer shifted its `List` / `ListRecent` offset/filter argument indices
  by one (the new leading `userID`) with a bounds guard, and its embedded
  fixtures updated to the new signatures.
- Each isolation assertion was confirmed **non-vacuous** in review (revert the
  production scoping → observe the specific cross-user-leak failure → restore).

## Validation (run independently by the orchestrator)

- `gofmt -l internal/` — clean
- `goimports -l` over tracked Go files — clean
- `go build ./...` — OK
- `go vet ./...` — OK
- `go test ./... -count=1` — PASS (Postgres subtests SKIP without
  `LIT_LEDGER_TEST_POSTGRES_DSN`; Postgres `035` validated by
  statement-by-statement simulation against the `027` baseline + `029` identity
  schema in review)
- `make check-db-portability-policy` — PASS (both new markers in policy)
- `make lint-plan-checkboxes` — PLAN.md ok (0 warnings)
- `make changelog-check` — entry present under `[Unreleased] ### Changed`
- `golangci-lint run ./internal/db/... ./internal/services/... ./internal/api/...`
  — 0 issues

## Files

### New

- `internal/db/migrations/033_user_content_read_dismiss_user_scope.sql`
- `internal/db/migrations/postgres/035_user_content_read_dismiss_user_scope.sql`
- `internal/db/migration_033_read_dismiss_backfill_test.go`
- `internal/api/notification_recommendation_user_scope_test.go`

### Modified

- `internal/db/notifications.go`, `internal/db/recommendations.go` — `user_id`
  threading + per-user join reads + idempotent writes.
- `internal/db/identity.go` — `BootstrapFirstAdmin` join-row backfill.
- `internal/services/notification_service.go`,
  `internal/services/recommendation_service.go` — `userID` threading; dead
  `read` field removed from the bus payload.
- `internal/api/notifications.go`, `internal/api/recommendations.go` — principal
  threading.
- `internal/db/notifications_contract_test.go`,
  `internal/db/recommendations_contract_test.go`,
  `internal/db/notifications_test.go`,
  `internal/db/identity_bootstrap_backfill_contract_test.go`,
  `internal/db/repository_contract_list_isolation_contract_test.go`,
  `internal/db/pagination_additional_test.go`,
  `internal/services/eventbus_emit_review_test.go`,
  `internal/services/notification_service_test.go` — coverage + signature updates.
- `CHANGELOG.md` — additive per-user read/dismiss entry.
- `PLAN.md` — Phase 5 progress (migration sub-items + test items checked off).

## Follow-ups (out of scope this session)

- Per-user migration of the remaining user-content tables: `personal
recommendations` (keyed by `contact_id`; depends on the Phase 6 "contacts
  become authenticated users" decision) and `preferences` (net-new feature +
  APIs).
- Profile APIs (`GET/PUT /api/profile`, notification/reading preferences,
  `GET /api/profile/export`, account delete/deactivate) and their tests.
- Per-user notification TARGETING/OWNERSHIP (per-user notification rows,
  per-user delete) — a Phase 6 authorization concern.
- Admin-visible audit trails for membership/uploads/downloads/security events.
