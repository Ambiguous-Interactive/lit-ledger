# Session 188: DO UPDATE Upsert Helper

## Scope

- Completed the Phase 3 `ON CONFLICT ... DO UPDATE` helper-policy item.
- Kept broader portability review open for unique-null, boolean/time, JSON,
  transaction-isolation, pagination, and ordering behavior.

## Changes

- Added `Dialect().OnConflictDoUpdate(target, updateClause)` to the SQLite and
  Postgres dialect implementations.
- Converted current production repository `DO UPDATE` upserts to compose their
  conflict fragments through the dialect helper.
- Extended the repository SQL AST contract so future production raw
  `ON CONFLICT ... DO UPDATE SET` fragments are rejected.
- Added detector smoke coverage for raw literals, placeholder-rewritten raw
  literals, concatenated raw fragments, cross-file package constants, and the
  allowed dialect-helper path.
- Updated `PLAN.md` to mark the helper policy complete and narrow the remaining
  portability review list.

## Red-Green

- Red: detector smoke fixtures prove raw `DO UPDATE` upserts are rejected even
  when hidden behind placeholder rewriting, concatenation, or package constants.
- Green: production repository upserts use `OnConflictDoUpdate`, and the focused
  repository contract suite passes.

## Verification

- `gofmt -w internal/db/config.go internal/db/embeddings.go internal/db/libraries.go internal/db/user_content.go internal/db/user_preferences.go internal/db/calibre.go internal/db/books.go internal/db/source_configs.go internal/db/dialect/dialect.go internal/db/dialect/sqlite.go internal/db/dialect/postgres.go internal/db/dialect/dialect_test.go internal/db/db_postgres_test.go internal/db/repository_sql_placeholder_contract_test.go` passed.
- `go test -timeout=2m ./internal/db/dialect ./internal/db -run 'TestRepositorySQL(CallPlaceholdersGoThroughDialectRewriter|DoNothingUpsertsUseDialectHelper|DoUpdateUpsertsUseDialectHelper|ConflictTargetsIncludeLeadingSpace|RewriteHelpersDelegateToDialect|RawPlaceholderCallDetectorSmoke|RawDoNothingUpsertDetectorSmoke|RawDoUpdateUpsertDetectorSmoke|RawDoNothingUpsertDetectorPackageConstantsSmoke|RawDoUpdateUpsertDetectorPackageConstantsSmoke|RewriteHelperDetectorSmoke)|Test(ConfigRepositoryContract|EmbeddingRepositoryContract|LibraryMembershipRepository|UserRatingRepositoryContract|ReadingStatusRepositoryContract|RecommendationCacheRepositoryContract|UserPreferencesRepositoryContract|CalibreRepositoryContract|BookRepositoryContract|SourceConfigRepositoryContract)' -count=1` passed.
- `go test -timeout=8m ./internal/db` passed in 144.609s.
- Implementation review found two actionable contract gaps: empty
  `OnConflictDoUpdate` targets were allowed, and incremental `+=` raw
  `DO UPDATE` assembly was not detected.
- Remediation added differentiated target validation plus local string-state
  tracking for raw upsert detection.
- `go test -timeout=8m ./internal/db -run 'TestRepositorySQL(DoNothingUpsertsUseDialectHelper|DoUpdateUpsertsUseDialectHelper|ConflictTargetsIncludeLeadingSpace|ConflictTargetSpacingDetectorSmoke|RawDoNothingUpsertDetectorSmoke|RawDoUpdateUpsertDetectorSmoke|RawDoNothingUpsertDetectorPackageConstantsSmoke|RawDoUpdateUpsertDetectorPackageConstantsSmoke)' -count=1`
  passed.
- CI `Lint Backend` initially failed on staticcheck `U1000` for an unused
  helper left behind by remediation. Removed the dead helper.
- `staticcheck -tags fts5 ./internal/db` passed.
- `go test -timeout=8m ./internal/db` passed in 50.478s after the CI fix.
- GitHub Copilot review found two actionable contract gaps: helper-call
  arguments were not scanned for raw conflict fragments, and whitespace-only
  conflict targets were accepted. Fixed both and added smoke coverage for
  helper-argument smuggling plus whitespace-only `DO NOTHING`/`DO UPDATE`
  targets.
- `go test -timeout=8m ./internal/db -run 'TestRepositorySQL(DoNothingUpsertsUseDialectHelper|DoUpdateUpsertsUseDialectHelper|ConflictTargetsIncludeLeadingSpace|ConflictTargetSpacingDetectorSmoke|RawDoNothingUpsertDetectorSmoke|RawDoUpdateUpsertDetectorSmoke|RawDoNothingUpsertDetectorPackageConstantsSmoke|RawDoUpdateUpsertDetectorPackageConstantsSmoke)' -count=1`
  passed after the Copilot fixes.
- `staticcheck -tags fts5 ./internal/db` passed after the Copilot fixes.
- `go test -timeout=8m ./internal/db` passed in 80.532s after the Copilot
  fixes.
- Focused adversarial review found one remaining target-validation false
  negative: whitespace-only targets routed through constants or local strings
  were not checked. Replaced the target-spacing scan with a statement-order
  static-target scanner and fail-closed handling for non-static helper targets.
- `go test -timeout=8m ./internal/db -run 'TestRepositorySQL(DoNothingUpsertsUseDialectHelper|DoUpdateUpsertsUseDialectHelper|ConflictTargetsIncludeLeadingSpace|ConflictTargetSpacingDetectorSmoke|RawDoNothingUpsertDetectorSmoke|RawDoUpdateUpsertDetectorSmoke|RawDoNothingUpsertDetectorPackageConstantsSmoke|RawDoUpdateUpsertDetectorPackageConstantsSmoke)' -count=1`
  passed after the target scanner hardening.
- `staticcheck -tags fts5 ./internal/db` passed after the target scanner
  hardening.
- `go test -timeout=8m ./internal/db` passed in 199.784s after the target
  scanner hardening.
- Cleaned up Copilot's Calibre SQL concatenation readability comment and reran
  `go test -timeout=8m ./internal/db -run 'Test(CalibreRepositoryContract|RepositorySQL(DoNothingUpsertsUseDialectHelper|DoUpdateUpsertsUseDialectHelper|ConflictTargetsIncludeLeadingSpace|ConflictTargetSpacingDetectorSmoke|RawDoNothingUpsertDetectorSmoke|RawDoUpdateUpsertDetectorSmoke|RawDoNothingUpsertDetectorPackageConstantsSmoke|RawDoUpdateUpsertDetectorPackageConstantsSmoke))' -count=1`,
  which passed.
- `staticcheck -tags fts5 ./internal/db` passed after the Calibre formatting
  cleanup. A final local `go test -timeout=8m ./internal/db` rerun was
  interrupted after exceeding the useful wait window with no output; CI remains
  the full-matrix validation for the pushed reviewer-fix commit.
- Follow-up Copilot review found stale-state and receiver-identity gaps in the
  contract scanner: branch merges retained last-writer constants, loop/range
  assignments could leave stale targets, and non-dialect receivers named `d`
  could be mistaken for approved helpers. Hardened the scanner to retain only
  identical branch constants, invalidate loop-mutated tracked targets, and
  verify dialect/DB helper receivers.
- Additional adversarial passes found scoped-shadowing and fake-receiver edge
  cases. Added lexical restoration for block/control-init declarations, scoped
  loop/range mutation tracking, dialect import-alias validation, repository
  receiver tracking for `r.db.Dialect()`, and matching smoke fixtures for fake
  dialect imports, fake `.Dialect()` receivers, fake `.db` selectors, and
  placeholder rewrite exemptions.
- `go test -timeout=8m ./internal/db -run 'TestRepositorySQL(CallPlaceholdersGoThroughDialectRewriter|DoNothingUpsertsUseDialectHelper|DoUpdateUpsertsUseDialectHelper|ConflictTargetsIncludeLeadingSpace|ConflictTargetSpacingDetectorSmoke|RewriteHelpersDelegateToDialect|RawPlaceholderCallDetectorSmoke|RawDoNothingUpsertDetectorSmoke|RawDoUpdateUpsertDetectorSmoke|RawDoNothingUpsertDetectorPackageConstantsSmoke|RawDoUpdateUpsertDetectorPackageConstantsSmoke|RewriteHelperDetectorSmoke)' -count=1`
  passed after the receiver/scope hardening.
- `staticcheck -tags fts5 ./internal/db` passed after removing dead helpers
  left by scanner refactors.
- Copilot's final review generated no new formal comments but included one
  low-confidence suppressed note about nested verified rewrite calls being
  treated as raw placeholders. Restored verified-rewrite skipping inside the
  placeholder fragment walker while preserving fake-rewrite detection, with
  smoke coverage for both cases.
- `go test -timeout=8m ./internal/db -run 'TestRepositorySQL(CallPlaceholdersGoThroughDialectRewriter|DoNothingUpsertsUseDialectHelper|DoUpdateUpsertsUseDialectHelper|ConflictTargetsIncludeLeadingSpace|ConflictTargetSpacingDetectorSmoke|RewriteHelpersDelegateToDialect|RawPlaceholderCallDetectorSmoke|RawDoNothingUpsertDetectorSmoke|RawDoUpdateUpsertDetectorSmoke|RawDoNothingUpsertDetectorPackageConstantsSmoke|RawDoUpdateUpsertDetectorPackageConstantsSmoke|RewriteHelperDetectorSmoke)' -count=1`
  passed after the nested-rewrite cleanup.
- `staticcheck -tags fts5 ./internal/db` passed after the nested-rewrite
  cleanup.
- A subsequent Copilot review found that raw upsert fragments split between a
  `for` loop body and post statement could be missed because each side used a
  separate local string-state map. Reused one loop-local map for body/post scans
  and added `DO NOTHING` plus `DO UPDATE` smoke coverage for the split-fragment
  case.
- CI run 590 then surfaced an unrelated Windows frontend timeout in the
  project-backed ESLint rule fixtures:
  `eslint-rules/__tests__/type-aware-rules.test.js` timed out in the
  `no-raw-tab-roles` row at Vitest's global 15s limit. Kept the fixture table
  data-driven, but changed the test to lint all type-aware fixtures in one
  ESLint invocation and gave that specific project-backed lint pass a bounded
  45s timeout instead of raising the global Vitest timeout.
- `npm run test --workspace web --
  eslint-rules/__tests__/type-aware-rules.test.js` passed after the timeout
  fix.
- `npm run test --workspace web -- eslint-rules/__tests__` passed after the
  timeout fix.
- `npm run lint --workspace web` passed after the timeout fix.
- `npm run preflight:all-early` passed before staging the timeout fix.
