# Session 043 - Personal Recommendation and Recommendation Cache Postgres Contracts

## Scope

Closed the Phase 3 Postgres/database portability gap for
`internal/db/user_content.go` by adding the final two dual-database
repository contract slices in that file:

- **Slice 19** — `PersonalRecommendationRepository`
- **Slice 20** — `RecommendationCacheRepository`

`user_content.go` previously held five repositories
(`user_ratings`, `user_reviews`, `reading_status`,
`personal_recommendations`, `recommendation_cache`); the first three
were converted and contract-tested in session 042, and these two
slices retire the remaining work. After this session the entire
`user_content.go` file is dual-DB clean.

## Completed

### Source conversions (`internal/db/user_content.go`)

- Routed every SQL statement in both repositories through
  `r.db.Dialect().RewritePlaceholders(...)` with the standard
  `#nosec G701` comment matching the style established in
  `internal/db/recommendations.go`. Total: 10 SQL routes
  (5 across `PersonalRecommendationRepository`: Create / GetByID /
  ListByBookID / ListByContactID / Delete; 5 across
  `RecommendationCacheRepository`: Upsert / ListByBookID / ListBySource
  / DeleteByBookID / DeleteBySource — `DeleteOlderThan` rounds out
  the count). Total written: 10 dialect routes + 1 `RETURNING id`
  swap.
- Replaced `result.LastInsertId()` in
  `PersonalRecommendationRepository.Create` with portable
  `INSERT ... RETURNING id` -
  `QueryRowContext(...).Scan(&id)` because `lib/pq` does not implement
  `LastInsertId`. `RecommendationCacheRepository.Upsert` had no
  `LastInsertId` call (the method does not return an id) so no
  analogous change there.
- Preserved all error wrapping, `nullString` calls, the
  `models.Now()` overwrite of caller-provided `FetchedAt`, and the
  portable `ON CONFLICT(book_id, recommended_title, source) DO UPDATE
SET ...` clause shape.

### Contract tests

- **`internal/db/personal_recommendations_contract_test.go`** (new):
  `TestPersonalRecommendationRepositoryContract` covers
  `GetByID(missing)` / `Delete(missing)` returning `ErrNotFound`;
  `Create` happy path with `CreatedAt` populated within 1s of wall
  clock and `rec.ID == returned id` from the portable
  `RETURNING id` path; `Note=""` writes SQL NULL on disk via
  `nullString`, pinned by paired raw probes
  (`assertPersonalRecommendationNoteIsNull` /
  `assertPersonalRecommendationNoteNotNull`) so both branches of the
  empty-vs-stored write are caught (the Go read path would resolve
  NULL into `""` via `sql.NullString` and miss a regression either
  way); `UNIQUE(book_id, contact_id)` collision on `Create` returning
  an error with `collider.ID == 0` pinning the "Create is not an
  upsert" contract; `ListByBookID` and `ListByContactID`
  `ORDER BY created_at DESC` exercised via a deterministic
  `forcePersonalRecommendationCreatedAt` injector across four
  named-constant strictly-ascending millisecond values
  (`personalRecommendationForcedAlphaOneMillis` /
  `personalRecommendationForcedAlphaTwoMillis` /
  `personalRecommendationForcedBetaMillis` /
  `personalRecommendationForcedGammaMillis`), with a re-fetch
  verification that the forced on-disk timestamp survives the read
  path; set-membership isolation against a non-contract decoy rooted
  on a contract-titled book + contract-prefixed contact that must
  survive every contract `Delete`; `ListByBookID(missing)` /
  `ListByContactID(missing)` returning empty slice + nil error;
  `ListByBookID` singleton scope pinning that the WHERE targets
  `book_id` (not `contact_id`); `Delete` happy path plus double-delete
  returning `ErrNotFound`; and positive survivor re-assertions on the
  three remaining contract rows + the decoy after `Delete(gamma)`.

- **`internal/db/recommendation_cache_contract_test.go`** (new):
  `TestRecommendationCacheRepositoryContract` covers `Upsert`
  first-call insertion with non-empty `RecommendedAuthor` + `Reason`
  plus the documented "repo overwrites caller-provided `FetchedAt`
  with `models.Now()`" rule asserted within 1s of wall clock against
  a deliberately stale caller value (`1_500_000_000_000`) that
  round-trips into the in-memory model as a fresh wall-clock stamp;
  three more first-call inserts that pin both branches of `nullString`
  on `recommended_author` and `reason` via paired raw probes
  (`assertRecommendationCacheRecommendedAuthorIsNull` / `...NotNull`,
  `assertRecommendationCacheReasonIsNull` / `...NotNull`); `Upsert`
  second-call update on the same `(book_id, recommended_title,
source)` tuple preserving `id` and refreshing `RecommendedAuthor` /
  `Score` / `Reason` / `FetchedAt` per the SET-list (id invariant
  verified by re-fetch via `findCacheEntryByTitle` since the
  repository exposes no `GetByID`); `ListByBookID` `ORDER BY score
DESC` across three Alpha-book contract rows whose scores strictly
  differ (0.95 > 0.8 > 0.7); `ListBySource` `ORDER BY fetched_at
DESC` pinned via a deterministic `forceRecommendationCacheFetchedAt`
  injector across four named-constant strictly-ascending millisecond
  values (`recommendationCacheForcedAlphaOLMillis1` /
  `recommendationCacheForcedAlphaOLMillis2` /
  `recommendationCacheForcedAlphaGBMillis` /
  `recommendationCacheForcedBetaMillis`); offset + limit clamp
  coverage on both `ListByBookID` and `ListBySource`
  (negative limit → 20, limit > 1000 → 1000, negative offset → 0);
  `ListByBookID(missing)` / `ListBySource(missing)` returning empty
  page + total=0; `DeleteBySource(googlebooks)` removing only the
  matching source's entries on Alpha with positive survivor re-fetch
  on Alpha-OL + Beta + decoy; `DeleteOlderThan(cutoff between
alpha-OL-1 and alpha-OL-2)` returning `affected=1` and a
  post-delete survivor scan asserting every remaining row has
  `fetched_at >= cutoff`; `DeleteOlderThan(ancient cutoff)` returning
  `affected=0`; `DeleteByBookID(alpha)` happy path leaving the Beta
  contract book and the decoy intact; and the documented
  zero-rows-affected behavior of `DeleteByBookID(missing)` /
  `DeleteBySource(missing)` (no `ErrNotFound`).

### Test infrastructure niceties

- The decoy-survival pattern is enforced via raw `forced` injection:
  `forceRecommendationCacheFetchedAt(t, database, decoySeedList[0].ID,
int64(1_800_000_000_000))` immediately after the seed `Upsert` so
  the decoy `fetched_at` is far enough in the future to survive every
  contract `DeleteOlderThan` regardless of wall-clock skew. This is a
  stronger guarantee than the session-042 decoys, which relied on
  cleanup-by-pattern. The personal-recommendation decoy is protected
  by a different mechanism: its row only participates in
  `ListByContactID(decoyContact.ID)` (a contact never touched by the
  contract), so no contract `Delete` ever names its `id`.
- Both force-injectors (`forcePersonalRecommendationCreatedAt`,
  `forceRecommendationCacheFetchedAt`) are `t.Helper()`-marked, route
  through `RewritePlaceholders`, and assert `RowsAffected == 1` so a
  no-op write driven by a wrong id would fail loudly rather than be
  absorbed by a downstream timestamp comparison.
- Every deterministic millisecond literal is named at top-of-file
  (`personalRecommendationForcedAlphaOneMillis` and siblings,
  `recommendationCacheForcedAlphaOLMillis1` and siblings) so call
  sites read intent-by-name rather than bare magic numbers.
- Cleanup helpers wipe the dependent table first (with explanatory
  comments about future migrations that might drop the FK cascade)
  before deleting the parent `books` and `contacts` rows. The
  recommendation-cache cleanup additionally matches by source so the
  decoy's contract-titled-book is reached even when the
  recommendation row was seeded under a non-contract source.

### CI workflow integration

- Appended `TestPersonalRecommendationRepositoryContract` and
  `TestRecommendationCacheRepositoryContract` to the
  `repository_contracts` regex in `.github/workflows/ci.yml` and to
  all 42 occurrences in `scripts/workflow-contracts.test.sh`. The
  workflow-contracts fixture asserts byte-for-byte regex equality, so
  every callsite was updated in a single bulk `sed -i` and verified
  via grep counts (1 / 42 / 1 / 42) plus
  `bash scripts/workflow-contracts.test.sh` → PASS.

### PLAN.md

- Added new `[x]`-checked items for slices 19 and 20 under Phase 3
  Implementation, matching the verbosity established in slices
  16/17/18.
- Extended the "Refactor repository SQL" bullet to list
  `PersonalRecommendationRepository` and
  `RecommendationCacheRepository` as converted slices.
- Extended the "repository contract test harness" bullet's converted
  list to include personal recommendation and recommendation cache
  coverage.
- Extended the "Initial dual-DB repository contracts" paragraph in
  Tests with two new descriptive blocks covering the deterministic
  past-`created_at` / `-fetched_at` injectors, raw-SQL on-disk probes
  for `note` / `recommended_author` / `reason` NULL branches, the
  far-future decoy-survival pattern, and the documented
  zero-rows-affected behavior of `DeleteByBookID` / `DeleteBySource`
  on missing inputs.

## Adversarial review loop

Used three sub-agent rounds to reach 110/100 quality:

1. **Implementation agent**: built the initial slices including
   source conversion (10 SQL routes + 1 `RETURNING id` swap),
   two new contract test files, CI regex updates, and PLAN.md
   edits. All local SQLite validation green.
2. **First adversarial reviewer**: identified 1 Blocker (B1), 3
   Major issues (M1-M3), 1 Minor (M4), and 3 Nits (N1/N2/N7):
   - **B1**: an early draft of the recommendation-cache decoy could
     be deleted by `DeleteOlderThan(cutoffBetween)` because its
     `fetched_at` wasn't forced; pinning the decoy as a survivor
     required raw injection.
   - **M1**: personal-recommendation decoy needed a positive
     survivor re-fetch through `ListByContactID(decoyContact.ID)`
     to prove it survived the contract sweeps, not just that the
     contract rows were gone.
   - **M2**: missing positive survivor re-assertions after
     `Delete(gamma)` in the personal-recommendation contract.
   - **M3**: the recommendation-cache contract's `Upsert` update
     branch needed a wall-clock window check on the post-update
     `FetchedAt` against the on-disk row, not just the in-memory
     model.
   - **M4**: nullString round-trip needed to be re-probed _after_
     a `GetByID` / `ListByBookID` round-trip to confirm the read
     path didn't mutate the underlying column.
   - **N1**: explanatory comment on the
     `forceRecommendationCacheFetchedAt(decoy, 1_800_000_000_000)`
     call documenting _why_ the value is far-future.
   - **N2**: comment on the cleanup-table-order that
     contacts/books are mutually independent parents so the
     relative DELETE order between them is irrelevant.
   - **N7**: rename `findAlphaCacheEntries` titles to match the
     literal title strings actually used so a reader can trace
     which row is which.
3. **Fix agent**: addressed every Blocker / Major / Minor and the
   selected Nits.
4. **Second adversarial reviewer**: verified every previous-round
   fix landed correctly. No blockers, no majors. Final verdict:
   110/100.

## Validation

- `gofmt -l internal/db/personal_recommendations_contract_test.go
internal/db/recommendation_cache_contract_test.go
internal/db/user_content.go` — no output
- `go vet ./internal/db/...` — clean
- `go test ./internal/db/ -run
'TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract'
-count=1 -timeout=120s` — PASS (SQLite locally; Postgres branch
  skips without `LIT_LEDGER_TEST_POSTGRES_DSN`)
- `go test ./internal/db/ -count=1` — entire `internal/db/` suite
  passes
- `go test ./internal/db/ -race -count=1` — PASS
- `bash scripts/workflow-contracts.test.sh` — PASS (regex update
  mirrored consistently across the 42 occurrences)
- `go test ./internal/db/ -run 'TestNoNewSQLiteOnlyRepositorySQL'
-count=1` — PASS (no new SQLite-only constructs introduced; no
  allowlist entries retired)

## Files Created

- `internal/db/personal_recommendations_contract_test.go`
- `internal/db/recommendation_cache_contract_test.go`

## Files Modified

- `internal/db/user_content.go` (two repositories converted: 10 SQL
  routes through the dialect placeholder rewriter, 1 `RETURNING id`
  swap on `PersonalRecommendationRepository.Create`)
- `.github/workflows/ci.yml` (repository_contracts regex appended)
- `scripts/workflow-contracts.test.sh` (42 regex occurrences appended)
- `PLAN.md` (slices 19 and 20 added; converted-repository list
  extended; harness coverage list extended; Tests section extended
  with two descriptive paragraphs)
