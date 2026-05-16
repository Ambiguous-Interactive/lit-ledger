# Session 042 - User Rating, User Review, and Reading Status Postgres Contracts

## Scope

Continued Phase 3 Postgres/database portability work by expanding the
dual-database repository contract harness to three more slices covering
the user-content repositories in `internal/db/user_content.go`:

- **Slice 16** — `UserRatingRepository`
- **Slice 17** — `UserReviewRepository`
- **Slice 18** — `ReadingStatusRepository`

`PersonalRecommendationRepository` and `RecommendationCacheRepository`
(also in `user_content.go`) are intentionally deferred to a later
session.

## Completed

### Source conversions (`internal/db/user_content.go`)

- Routed every SQL statement in the three target repositories through
  `r.db.Dialect().RewritePlaceholders(...)` with the standard `#nosec G701`
  comment matching the style established in `internal/db/recommendations.go`.
- Replaced `result.LastInsertId()` in `UserRatingRepository.Create` and
  `UserReviewRepository.Create` with portable `INSERT ... RETURNING id`
  - `QueryRowContext(...).Scan(&id)` because `lib/pq` does not implement
    `LastInsertId`. `ReadingStatusRepository` has no `Create` method —
    only `Upsert` — so no analogous change there.
- Collapsed the double `models.Now()` in `UserRatingRepository.Create`
  and `UserReviewRepository.Create` into a single shared
  `now := models.Now()` so `CreatedAt == UpdatedAt` byte-for-byte on
  first write across both dialects. This matches the existing pattern
  in `SourceConfigRepository.Create` and `UserRatingRepository.Upsert`.
- Updated `UserRatingRepository.Upsert` docstring to call out the
  caller-facing vs on-disk `CreatedAt` divergence: the implementation
  sets `rating.CreatedAt = now` regardless of insert vs update branch,
  while the stored `created_at` is preserved on the UPDATE branch
  because the `ON CONFLICT DO UPDATE SET` clause omits `created_at`.
  Callers that need the canonical stored value should re-fetch via
  `GetByBookID`.
- Left `ON CONFLICT(book_id) DO UPDATE SET ... = excluded.X` clauses
  unchanged; the `excluded.column` syntax is portable across SQLite
  and Postgres. The `ReadingStatusRepository.Upsert`
  `COALESCE(excluded.started_at, reading_status.started_at)` clause is
  also unchanged for the same reason.

### Contract tests (`internal/db/user_*_contract_test.go`)

- **`user_content_contract_helpers_test.go`** (new): shared
  `createUserContentContractBook(t, database, title)` helper that
  routes through the dialect placeholder rewriter and seeds a
  contract `books` row with deterministic fixed timestamps via the
  named constant `userContentContractBookTimestampMillis`. The
  docstring documents the deliberate divergence from
  `createEmbeddingBook` (deterministic past millis vs. wall clock) so
  the user-content slice family can evolve independently of the
  embedding slice.

- **`user_ratings_contract_test.go`** (new):
  `TestUserRatingRepositoryContract` covers
  `GetByBookID(missing)` / `Update(missing)` / `Delete(missing)`
  returning `ErrNotFound`; `Create` happy path returning id > 0,
  `rating.ID` set correctly, full field-for-field round-trip via
  `GetByBookID`, `CreatedAt == UpdatedAt` and both within 1s of wall
  clock; `UNIQUE(book_id)` collision rejection on `Create` with
  `collider.ID == 0` pinning the "Create is not an upsert" contract;
  `Update` happy path using a deterministic past-`created_at` /
  `-updated_at` raw injector (`forceUserRatingTimestamps`,
  RowsAffected==1 guarded) so the post-Update
  `UpdatedAt.After(CreatedAt)` assertion cannot silently regress when
  Create and Update fall in the same wall-clock millisecond, then a
  full field-for-field `assertUserRatingFields` re-assertion against
  the post-Update in-memory model; `Update(missing id)` →
  `ErrNotFound`; `Upsert` first-call insertion plus second-call update
  preserving `id` and `book_id` per the `ON CONFLICT` SET-list (id
  invariant verified by re-fetch); `List` baseline-delta total against
  a non-contract decoy with `ORDER BY created_at DESC` exercised via
  the deterministic injector across three named-constant millisecond
  values; offset+limit clamp coverage for negative limit / negative
  offset / limit > 1000; `Delete` happy path plus double-delete
  returning `ErrNotFound`; and `CHECK(rating >= 1 AND rating <= 5)`
  rejection of `Rating=0` and `Rating=6` Creates (exact error text
  intentionally not pinned because driver wrappers differ).

- **`user_reviews_contract_test.go`** (new):
  `TestUserReviewRepositoryContract` covers
  `GetByBookID(missing)` / `Update(missing)` / `Delete(missing)`
  returning `ErrNotFound`; `Create` happy path with both
  `ContainsSpoilers=true` and `ContainsSpoilers=false` rows including
  a raw-SQL probe (`assertUserReviewContainsSpoilersOnDisk`) that
  scans `contains_spoilers` as `int64` so a regression to a
  text-shaped `'true'`/`'false'` encoding would be caught immediately
  (the Go read path normalizes `!= 0` and would still hand callers a
  bool); long review text (4 KiB) round-trip with the reachable pad
  branch verified by a final `len >= 4096` assertion; empty review
  text round-trip (`review_text TEXT NOT NULL` accepts `""` on both
  dialects); `Create` rejecting a duplicate `book_id` with
  `collider.ID == 0`; `Update` happy path that flips
  `ContainsSpoilers` from true → false via
  `forceUserReviewTimestamps` (RowsAffected==1 guarded) and the raw
  probe pinning the resulting on-disk `0` byte, followed by full
  field-for-field `assertUserReviewFields` re-assertion; `List`
  baseline-delta total + `ORDER BY created_at DESC` with deterministic
  timestamps across three named-constant rows; offset+limit clamp
  coverage; `Delete` happy path plus double-delete returning
  `ErrNotFound`.

- **`reading_status_contract_test.go`** (new):
  `TestReadingStatusRepositoryContract` is structurally different
  because the repo is Upsert-only. Coverage pins the documented
  status auto-set rules — `status="reading"` auto-sets `StartedAt`
  when nil; `status="read"` and `status="abandoned"` auto-set
  `FinishedAt` when nil; a caller-provided non-nil `StartedAt` wins
  over the auto-set because the implementation only auto-sets `if
status.StartedAt == nil`. The `COALESCE(excluded.started_at,
reading_status.started_at)` preservation contract is pinned by a
  full transition matrix:
  - `reading → read`: uses `forceReadingStatusStartedAt` to inject a
    deterministic past `started_at`, then transitions without
    supplying a new `StartedAt` — the existing value must survive,
    asserted by exact-equality re-fetch.
  - `abandoned → reading`: explicit non-nil `StartedAt` wins over the
    auto-set.
  - `want_to_read → reading`: pre-transition NULL `started_at`
    verified by raw probe; post-transition auto-set verified by
    wall-clock proximity within 1s.
  - `reading → abandoned`: re-fetched auto-set `started_at` from the
    seed Upsert is asserted exact-equal after the second Upsert that
    supplies nil `FinishedAt`, simultaneously confirming the
    `finished_at` auto-set fires and that `COALESCE` preserves the
    prior `started_at`.

  Raw probes (`assertReadingStatusStartedAtIsNULL` /
  `assertReadingStatusFinishedAtIsNULL`) shape their query as
  `CASE WHEN col IS NULL THEN 1 ELSE 0 END` so both dialects return
  a portable integer (SQLite `(col IS NULL)` is integer but Postgres
  is boolean; the CASE normalizes). This pins the on-disk NULL branch
  of `unixTimeToNullInt64` — a regression that wrote a `0` sentinel
  would still round-trip as nil via `sql.NullInt64`, so only the raw
  probe catches it.

  `ListByStatus("reading", ...)` baseline-delta total plus
  deterministic `ORDER BY updated_at DESC` pinned via
  `forceReadingStatusUpdatedAt` (RowsAffected==1 guarded) across two
  forced contract rows, plus a positive assertion that `bookWantID`
  surfaces after the `want_to_read → reading` transition, plus
  set-membership isolation against a `status="want_to_read"` decoy
  that must NOT appear in the `reading` filter.

  `List` baseline-delta total + deterministic `ORDER BY updated_at
DESC` across three forced contract rows that DOES include the
  decoy (List has no status filter). Offset+limit clamp coverage on
  both `List` and `ListByStatus`.

  `CountByStatus` baseline-delta accounting across the final
  mixed-status contract (`want_to_read`:+0 because `bookWantID`
  transitions out while the decoy stays in baseline, `reading`:+2,
  `read`:+2, `abandoned`:+1).

  `Delete(missing)` returning `ErrNotFound`, and CHECK rejection of
  `status="invalid_status"` (exact error text not pinned).

### Test infrastructure niceties

- Every force-injector
  (`forceUserRatingTimestamps`, `forceUserReviewTimestamps`,
  `forceReadingStatusStartedAt`, `forceReadingStatusUpdatedAt`) is
  `t.Helper()`-marked, routes through `RewritePlaceholders`, and
  asserts `RowsAffected == 1` so a no-op write driven by a wrong
  `book_id` would fail loudly instead of being absorbed by a
  downstream timestamp comparison.
- Every deterministic millisecond literal is named at top-of-file
  (`userRatingForcedAlphaMillis/Beta/Gamma`,
  `userReviewForcedAlphaMillis/Beta/Gamma`,
  `readingStatusForcedAlphaMillis/Beta/Gamma`,
  `readingStatusExplicitStartedAtMillis`,
  `readingStatusTransitionStartedAtMillis`,
  `userContentContractBookTimestampMillis`) so a call site reads
  intent-by-name rather than bare magic numbers.
- Cleanup helpers wipe the dependent table first (with an
  explanatory comment about future migrations that might drop the FK
  cascade) before deleting the `books` rows that own them.

### CI workflow integration

- Appended `TestSourceConfigRepositoryContract`,
  `TestUserRatingRepositoryContract`,
  `TestUserReviewRepositoryContract`, and
  `TestReadingStatusRepositoryContract` to the `repository_contracts`
  regex in `.github/workflows/ci.yml` and to all 42 occurrences in
  `scripts/workflow-contracts.test.sh`. The workflow-contracts
  fixture asserts byte-for-byte regex equality, so every callsite
  was updated; the slice 15 (Source Config) entry was carried in
  together with slice 16-18 because the source_configs contract test
  file from session 041 had not yet propagated into CI.

### PLAN.md

- Added new `[x]`-checked items for slices 16, 17, and 18 under Phase
  3 Implementation, matching the verbosity established in
  slices 13/14/15.
- Extended the "Refactor repository SQL" bullet to list
  `UserRatingRepository`, `UserReviewRepository`, and
  `ReadingStatusRepository` as converted slices.
- Extended the "Initial dual-DB repository contracts" paragraph in
  Tests with three new descriptive blocks covering the deterministic
  past-`created_at` / `-updated_at` injectors, raw-SQL on-disk probes
  for `contains_spoilers` and `started_at` / `finished_at` NULL,
  status auto-set rules, the full transition matrix, and the
  `COALESCE` preservation contract.

## Adversarial review loop

Used three sub-agent rounds to reach 110/100 quality:

1. **Implementation agent**: built the initial slices including
   source conversion, contract tests, helper file, CI regex updates,
   and PLAN.md edits. All local SQLite validation green.
2. **First adversarial reviewer**: identified 4 Major issues (M1-M4)
   plus several Minor stylistic items (m2/m4/m6/m8 + magic-number
   named-constant refactor).
3. **Fix agent**: addressed every Major and the selected Minor items.
4. **Second adversarial reviewer**: verified every previous-round fix
   landed correctly and flagged two non-blocking stylistic deviations
   (asymmetric `RowsAffected==1` checks across the four force
   injectors, and one function-scoped const).
5. **Final polish agent**: addressed the two stylistic deviations,
   producing a clean second-pass review with no remaining issues.

## Validation

- `go build ./...` — clean
- `go vet ./internal/db/` — clean
- `gofmt -l internal/db/user_*.go internal/db/reading_*.go` — no output
- `go test ./internal/db/ -run 'TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract' -count=1` — PASS (SQLite locally; Postgres branch skips without `LIT_LEDGER_TEST_POSTGRES_DSN`)
- `go test ./internal/db/ -run 'TestNoNewSQLiteOnlyRepositorySQL' -count=1` — PASS (no new SQLite-only constructs introduced; no allowlist entries retired)
- `bash scripts/workflow-contracts.test.sh` — PASS (regex update mirrored consistently across the 42 occurrences)
- `go test ./... -count=1` — entire repository passes

## Files Created

- `internal/db/user_content_contract_helpers_test.go`
- `internal/db/user_ratings_contract_test.go`
- `internal/db/user_reviews_contract_test.go`
- `internal/db/reading_status_contract_test.go`

## Files Modified

- `internal/db/user_content.go` (three repositories converted)
- `.github/workflows/ci.yml` (repository_contracts regex)
- `scripts/workflow-contracts.test.sh` (42 regex occurrences)
- `PLAN.md` (slices 16-18 added; converted-repository list extended;
  Tests section extended)
