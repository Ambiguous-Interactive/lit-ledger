# Session 075 — Per-user personal recommendations

## Problem

`personal_recommendations` was the **last** global user-content table that had
not been migrated to per-user ownership in Phase 5 (PLAN.md line 2048). The
table was keyed by `UNIQUE(book_id, contact_id)` with no `user_id`, and its five
API handlers — although already behind the bearer-session middleware
(`internal/api/router.go:234`) — simply **ignored** the authenticated principal.
The result was a privacy gap: any authenticated user could read, list, and
delete every other user's personal recommendations.

## Decision

Make `personal_recommendations` truly per-user using the **session-068 pattern**
(the same one that scoped `user_ratings` / `user_reviews` / `reading_status`):

- Add a **nullable** `user_id` column referencing `users(id) ON DELETE CASCADE`.
  Nullable (not `NOT NULL`) at the DB level is deliberate — it lets the
  fresh-install dual-path backfill stamp rows later, and the composite `UNIQUE`
  treats NULLs as distinct so no migration-time collision is possible.
- Replace `UNIQUE(book_id, contact_id)` with the per-user
  `UNIQUE(user_id, book_id, contact_id)` so two different users can each
  recommend the same book to the same contact.
- Dual-path backfill of pre-existing single-user rows:
  1. **Already-bootstrapped, then migrate** — stamp each row with
     `(SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)`.
  2. **Migrate, then bootstrap** (fresh install) — leave `user_id = NULL`;
     `IdentityBootstrapRepository.BootstrapFirstAdmin` stamps the orphans inside
     the same transaction that creates the first admin.

This is a **breaking, restart-required** migration (documented in both migration
headers): the prior binary's writes target the old `UNIQUE(book_id, contact_id)`
index, which no longer exists. Strict rolling-deploy expand/contract for
uniqueness-key changes stays a Phase 10 concern, matching session 068.

## Migrations

| Dialect  | File                                                             | Mechanism                                          |
| -------- | ---------------------------------------------------------------- | -------------------------------------------------- |
| SQLite   | `migrations/036_personal_recommendation_user_scope.sql`          | Table rebuild (leaf table; both FKs + STRICT kept) |
| Postgres | `migrations/postgres/038_personal_recommendation_user_scope.sql` | In-place `ADD COLUMN` → backfill → constraint swap |

SQLite must rebuild because it cannot drop the implicit index backing an inline
`UNIQUE`. The new table preserves both foreign keys
(`book_id → books`, `contact_id → contacts`, both `ON DELETE CASCADE`), both
`NOT NULL`s, and `STRICT`, adding only `user_id` and the swapped composite
unique. `personal_recommendations` is a **leaf table** (verified: nothing
`REFERENCES personal_recommendations`), so the DROP/RENAME inside the
single-statement migration transaction cannot orphan child rows.

Postgres confirms the baseline (migration 027) auto-names the old constraint
`personal_recommendations_book_id_contact_id_key` (column order matches the
inline declaration), so the `DROP CONSTRAINT IF EXISTS` is a real drop, not a
silent no-op.

## Code changes

- **`internal/models/user_content.go`** — `PersonalRecommendation` intentionally
  gains **no** `UserID` JSON field: the owner is always the authenticated caller
  and `UserRating` exposes none either, so the model/TS/OpenAPI surface is
  unchanged.
- **`internal/db/user_content.go`** — `PersonalRecommendationRepository` threads
  `userID` through all five methods (`Create`, `GetByID`, `ListByBookID`,
  `ListByContactID`, `Delete`). Each opens with
  `requirePositiveUserID("PersonalRecommendationRepository", userID)` (rule 43).
  `GetByID`/`Delete` add `AND user_id = ?` so cross-user access returns
  `ErrNotFound` (404, no info leak); lists filter `WHERE user_id = ?` and keep
  the `ORDER BY created_at DESC, id DESC` unique tie-breaker (rule 34).
- **`internal/services/user_content_service.go`** — the five recommendation
  methods take `userID` first.
- **`internal/api/user_content.go`** — the five handlers call
  `requireAuthenticatedPrincipal(c)` and pass `principal.User.ID`, preserving
  parent-existence 404 behavior (rule 51).
- **`internal/db/identity.go`** — `personal_recommendations` added to
  `BootstrapFirstAdmin`'s `user_id IS NULL` backfill loop.
- **`internal/db/rolling_deploy_compat_contract_test.go`** — three narrow
  allowlist entries (SQLite 036 `DROP TABLE` + `RENAME`, Postgres 038
  `DROP CONSTRAINT`), each scoped to this migration with breaking-change
  rationale.

## Tests

- **`internal/db/personal_recommendations_contract_test.go`** rewritten to the
  per-user signatures with dual-DB (`runRepositoryContract`) coverage:
  per-user isolation with a decoy owned by a second user, cross-user
  `GetByID`/`Delete` returning `ErrNotFound` while the victim row survives,
  composite-uniqueness (same user collides; two different users sharing the same
  `(book, contact)` both succeed), and `userID <= 0` guards.
- **`internal/db/migration_036_personal_rec_user_scope_backfill_test.go`** (new)
  — replays the real migrations strictly before 036, then asserts both upgrade
  orderings: already-bootstrapped stamps the admin; not-yet-bootstrapped leaves
  `NULL`.
- **`internal/db/identity_bootstrap_backfill_contract_test.go`** extended to
  assert the fresh-install bootstrap stamps the orphaned recommendation.
- **`internal/api/personal_recommendation_user_scope_test.go`** (new) — owner
  success, cross-user 404 (GET + DELETE with victim survival), per-book and
  per-contact list isolation in both directions, two users sharing a
  `(book, contact)`, and unauthenticated 401 on all five routes.

## Verification

Independently re-run by the orchestrator (caches redirected per repo norms):

| Gate                                                                   | Result       |
| ---------------------------------------------------------------------- | ------------ |
| `go build ./...`                                                       | clean        |
| `go test ./internal/db/... ./internal/services/... ./internal/api/...` | `ok`         |
| `staticcheck` (db/services/api)                                        | clean        |
| `golangci-lint run` (db/services/api)                                  | `0 issues`   |
| `make lint-plan-checkboxes`                                            | `0 warnings` |
| `scripts/check-db-portability-policy.sh`                               | `PASS`       |
| `TestPersonalRecommendationRepositoryContract` (sqlite)                | PASS         |
| `TestMigration036…` (both orderings)                                   | PASS         |
| `TestIdentityBootstrapBackfillContract` (sqlite)                       | PASS         |
| `TestPersonalRecommendationsAreUserScoped` (api)                       | PASS         |

**Postgres caveat (honest):** this environment has no Postgres / Docker / psql,
so the `/postgres` contract subtests **skip** locally. Migration 038 was authored
to mirror migration 032 exactly and reviewed statically (constraint name verified
against baseline 027). It **is** exercised against real Postgres in CI:
`TestPersonalRecommendationRepositoryContract` is already in the
`postgres-migrations` job regex (`.github/workflows/ci.yml:534`).

## Review loop

Implementer → adversarial reviewer (independent diff read + full gate re-run).
The reviewer enumerated every CRITICAL-risk area (SQLite FK/STRICT/NOT NULL
preservation, leaf-table DROP safety, INSERT column alignment, Postgres
constraint-name match, backfill non-collision, cross-user 404 no-leak,
positive-userID guards, dual-path backfill, ORDER BY tie-breaker, narrow
allowlist) and found **zero defects** (one non-blocking indexing NIT consistent
with prior sessions). Consensus reached in one round; nothing required a fix.

## PLAN.md

- Checked `personal recommendations` (line 2048) and its now-complete parent
  ("Migrate existing global user-content tables to include `user_id`").
- Updated the backfill-parent and uniqueness narrative so every checked parent's
  body is consistent with `make lint-plan-checkboxes`.

Remaining Phase 5 work: hard data-erasure account delete (session 076) and
admin-visible audit trails (largely Phase 6/7 dependent).
