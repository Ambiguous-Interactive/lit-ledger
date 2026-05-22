# Session 068: Per-User Reading Data (Ratings, Reviews, Reading Status)

## Summary

Implemented the first slice of **Phase 5 (Per-User Profiles And Data
Migration)**: the three core "reading data" tables — `user_ratings`,
`user_reviews`, and `reading_status` — are now **per-user**, scoped by
`user_id`. This fully delivers the PLAN item _"Change uniqueness from `book_id`
to `user_id + book_id` for reading status, ratings, and reviews"_ and the
headline acceptance criterion _"Two users can have different reading status and
ratings for the same book."_ It also satisfies _"Existing single-user data
remains visible to the bootstrap admin after migration."_

The other Phase 5 user-content tables (personal recommendations, recommendation
cache/dismissals, notification read state, device registrations, push
subscriptions, preferences) and the profile APIs are intentionally **out of
scope** for this session and remain follow-ups.

The work was driven through the required **implement → adversarial review → fix**
loop to explicit consensus:

1. **Implement** — migrations, repo/service/handler threading, bootstrap
   backfill, contract tests, changelog.
2. **Adversarial review (round 1)** — verdict **REVISE**: 1 BLOCKING + 2
   IMPORTANT findings.
3. **Fix** — all three addressed with non-vacuity verification.
4. **Adversarial review (round 2)** — verdict **REVISE (barely)**: 0
   blocking/important, 1 test-only consistency NIT.
5. **Fix NIT** — scoped four `reading_status` test helpers by `user_id`.
6. **Final consensus review (round 3)** — verdict **SHIP — zero findings at
   every severity, 110/100, no revisions needed.**

A user decision was taken on the one genuine architectural trade-off: the
uniqueness-key change is **documented as a deliberate breaking migration**
(full stop/start restart required) rather than split into a multi-release
expand/contract — appropriate at the current single-node/pre-production stage.

## What changed

### Schema migrations (new)

- **SQLite `030_user_content_user_scope.sql`** — leaf-table **rebuild** for each
  of the three tables (SQLite cannot drop the auto-index backing an inline
  `UNIQUE(book_id)`): create `<t>_new` with a nullable
  `user_id INTEGER REFERENCES users(id) ON DELETE CASCADE` and
  `UNIQUE(user_id, book_id)`, copy rows, drop the old table, rename into place,
  recreate every original index plus `idx_<t>_user_id` (and
  `idx_reading_status_user_status (user_id, status)` for per-user
  `CountByStatus`). The rebuild is transaction-safe with `PRAGMA foreign_keys
ON` because all three are **leaf tables** (nothing references them). Carries
  the `db-portability sqlite-only-approved ADR-0003` marker.
- **Postgres `032_user_content_user_scope.sql`** — in-place
  `ALTER TABLE ADD COLUMN user_id BIGINT ...` → backfill `UPDATE` → drop the
  auto-named `<t>_book_id_key` (`IF EXISTS`) → add composite
  `UNIQUE(user_id, book_id)` → add matching indexes. Mirrors the SQLite outcome
  exactly. Carries the `db-portability postgres-only-approved ADR-0003` marker.

### Dual-path backfill of pre-existing single-user rows

The bootstrap admin is created at runtime, **after** migrations run, so a pure
migration-time backfill cannot always reach it. Two upgrade orderings are each
handled by a complementary path so legacy rows are never orphaned:

1. **Already-bootstrapped, then migrate** (common upgrade): the migration itself
   stamps every copied/updated row with
   `(SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)`.
   `identity_bootstrap` is created by SQLite migration 027 / Postgres 029
   (before 030/032), so it is safe to reference.
2. **Migrate, then bootstrap** (fresh install): the subquery yields `NULL`, the
   rows stay orphaned, and `IdentityBootstrapRepository.BootstrapFirstAdmin`
   (`internal/db/identity.go`) `UPDATE`s every `user_id IS NULL` row to the new
   admin's id **inside the same transaction** that creates that admin.

The subquery returning `NULL` when bootstrap is incomplete is exactly what
defers case 2 to `BootstrapFirstAdmin`; the two paths never collide because each
only touches rows the other left untouched. Neither path can violate
`UNIQUE(user_id, book_id)`: the legacy `UNIQUE(book_id)` guaranteed ≤1 row per
book, so stamping all rows to one owner (or leaving them all `NULL`, which is
DISTINCT in a unique index) always yields distinct tuples.

> The "already-bootstrapped, then migrate" path was the **BLOCKING** finding
> from review round 1 — the original implementation only backfilled in
> `BootstrapFirstAdmin`, which never re-runs, so an already-bootstrapped instance
> would have silently orphaned (invisible) all legacy ratings/reviews/statuses.

### Repository / service / handler

- `internal/db/user_content.go` — every method of `UserRatingRepository`,
  `UserReviewRepository`, `ReadingStatusRepository` now takes `userID int64` and
  threads it into the SQL: `WHERE user_id = ? AND book_id = ?` on
  read/update/delete, `user_id` in inserts, `ON CONFLICT(user_id, book_id)` on
  upserts, `WHERE user_id = ?` on List/CountByStatus. A `userID <= 0` guard
  fails fast before touching the DB. `PersonalRecommendation*` /
  `RecommendationCache*` are deliberately untouched.
- `internal/services/user_content_service.go` — `userID` threaded through the
  rating/review/reading-status methods.
- `internal/api/user_content.go` — handlers fetch the principal via
  `requireAuthenticatedPrincipal(c)` and pass `principal.User.ID` (defense in
  depth; the routes are already bearer-session gated).
- The response **JSON shape is unchanged** (no `user_id` field added to the
  models), so the generated API client and the web app need no changes. These
  endpoints are not in `docs/openapi.yaml`.

### Cross-cutting consumer fix (`BookRepository.List`)

`GET /api/books?readingStatus=...` joined `reading_status` with no `user_id`
predicate — safe under the old `UNIQUE(book_id)`, but a cross-user leak +
duplicate/over-counted rows once the table became per-user (**IMPORTANT** finding
from round 1). Fixed by adding `BookFilter.UserID`, scoping the join with
`AND rs.user_id = ?`, and threading the principal's id in
`internal/api/books.go`. No `DISTINCT` needed (composite UNIQUE ⇒ ≤1 rs row per
book per user). All other `BookRepository.List` callers pass an empty filter, so
behavior is unchanged for them.

### Honest breaking-change documentation

Per the user decision, the uniqueness swap is documented as a deliberate
breaking change rather than made rolling-deploy safe:

- `internal/db/rolling_deploy_compat_contract_test.go` — the 9 allowlist
  `reason` strings (3 `DROP TABLE` + 3 `RENAME TABLE` for SQLite, 3
  `DROP CONSTRAINT` for Postgres) now accurately state this is NOT
  rolling-deploy safe (the old binary's `ON CONFLICT(book_id)` upsert has no
  matching unique index after the swap), requires a restart, and is acceptable
  at the single-node/pre-production stage with strict expand/contract deferred
  to Phase 10.
- Both migration headers and the `CHANGELOG.md` `### Changed` entry carry the
  same `**BREAKING:**` banner and rationale.

## Tests

- **Contract tests** (`user_ratings`, `user_reviews`, `reading_status`,
  dual-DB SQLite + Postgres) rewritten for the new signatures and extended with
  **cross-user isolation** (two users, same book, independent values), **composite
  uniqueness** (same user blocked, different user allowed), **cross-user
  negatives** (`GetByBookID`/`Delete` for another user's book → `ErrNotFound`;
  delete leaves the other user's row intact), and per-user **`CountByStatus`
  isolation**. The decoy row belongs to a second user so List isolation is
  meaningful. A shared `createUserContentContractUser` helper was added.
- **Migration-time backfill** (`migration_030_user_scope_backfill_test.go`,
  new) — replays the real migrations strictly before 030, seeds a completed
  bootstrap + legacy rows, runs the real migration 030, and asserts every row is
  stamped with the admin id (plus a no-bootstrap case asserting rows stay
  `NULL`, deferring to `BootstrapFirstAdmin`). Faithful (runs the real migration)
  and non-vacuous.
- **Bootstrap-time backfill** (`identity_bootstrap_backfill_contract_test.go`,
  new, dual-DB) — seeds orphan rows, runs `BootstrapFirstAdmin`, asserts they
  are stamped with the new admin id (NULL-before / id-after).
- **`BookRepository.List` user-scoping** — positive (owner's status matches)
  and negative (another user's status does not surface/double-count) cases.
- Each new isolation/scoping assertion was confirmed **non-vacuous** by
  temporarily reverting the production scoping and observing the test fail.

## Validation (all run independently by the orchestrator)

- `gofmt -l internal/` — clean
- `go build ./...` — OK
- `go vet ./...` — OK
- `go test ./... -count=1` — PASS (Postgres subtests SKIP without
  `LIT_LEDGER_TEST_POSTGRES_DSN`, as expected)
- `make check-db-portability-policy` — PASS (both migration markers in policy)
- `make lint-plan-checkboxes` — PLAN.md ok (0 warnings)
- `npm run check:api-client` — generated client fresh (no contract change)
- `make changelog-check` — clean (entry present under `[Unreleased] ### Changed`)

## Files

### New

- `internal/db/migrations/030_user_content_user_scope.sql`
- `internal/db/migrations/postgres/032_user_content_user_scope.sql`
- `internal/db/migration_030_user_scope_backfill_test.go`
- `internal/db/identity_bootstrap_backfill_contract_test.go`

### Modified

- `internal/db/user_content.go`, `internal/services/user_content_service.go`,
  `internal/api/user_content.go` — `user_id` threading.
- `internal/db/identity.go` — `BootstrapFirstAdmin` backfill (not-yet-bootstrapped
  path).
- `internal/db/books.go`, `internal/api/books.go` — user-scoped `readingStatus`
  filter.
- `internal/db/rolling_deploy_compat_contract_test.go` — accurate breaking-change
  allowlist reasons.
- `internal/db/repository_contract_list_isolation_contract_test.go` — drop the 3
  now-per-user repos from the repository-wide-List baseline check.
- `internal/db/user_ratings_contract_test.go`,
  `internal/db/user_reviews_contract_test.go`,
  `internal/db/reading_status_contract_test.go`,
  `internal/db/user_content_contract_helpers_test.go` — per-user contract
  coverage + helper.
- `internal/db/books_contract_test.go`, `internal/db/books_test.go`,
  `internal/db/pagination_additional_test.go` — seeded users / threaded `userID`.
- `CHANGELOG.md` — `**BREAKING:**` per-user entry.
- `PLAN.md` — Phase 5 progress.

## Follow-ups (out of scope this session)

- Per-user migration of the remaining user-content tables: personal
  recommendations, recommendation cache/dismissals, notification read state,
  device registrations, push subscriptions, preferences.
- Profile APIs (`GET/PUT /api/profile`, notification/reading preferences,
  `GET /api/profile/export`, account delete/deactivate).
- Admin-visible audit trails for membership/uploads/downloads/security events.
- Strict expand/contract (rolling-deploy-safe) uniqueness-key changes — revisit
  with the Phase 10 AWS multi-instance work.
