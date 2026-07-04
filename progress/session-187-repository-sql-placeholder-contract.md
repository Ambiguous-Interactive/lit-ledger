# Session 187: Repository SQL Placeholder Contract

## Scope

- Completed the Phase 3 repository SQL placeholder-rewriter item and current
  `ON CONFLICT ... DO NOTHING` helper conversion.
- Kept the broader Phase 3 portability behavior review open for separate
  `DO UPDATE`, JSON, boolean/time, transaction, unique-null, and ordering
  semantics.

## Changes

- Added an AST-based `internal/db` contract that rejects production
  `database/sql` `Exec`/`Query`/`QueryRow`/`Prepare` calls when their query
  argument carries raw bindable `?` placeholders without a dialect rewrite.
- Covered direct string literals, concatenated literals, package constants, and
  simple local query variables, plus `fmt.Sprintf` wrappers.
- Allowed the existing `Dialect().RewritePlaceholders(...)` boundary and the
  approved local repository `r.rewrite(...)` helpers used by `BookRepository`
  and `CalibreRepository`.
- Used the Postgres dialect placeholder rewriter itself for detection, so `?`
  inside SQL string literals/comments is not treated as a bind placeholder.
- Hardened the placeholder detector after implementation and adversarial review
  so local query variables are tracked in statement order, `+=` preserves raw
  placeholder taint, `if`/`switch`/type-switch/select branch-local raw
  overrides propagate to later calls, a later rewrite assignment cannot hide an
  earlier raw call, and fake `RewritePlaceholders` receivers do not count as
  the dialect boundary.
- Added a contract proving allowed repository `r.rewrite(...)` helpers return
  `Dialect().RewritePlaceholders(query)` for their input parameter.
- Converted current production `ON CONFLICT ... DO NOTHING` fragments to
  compose through `Dialect().OnConflictDoNothing(...)`.
- Added a companion AST contract that rejects future raw production
  `ON CONFLICT ... DO NOTHING` literals, including constant string
  concatenations.
- Addressed PR review feedback by seeding that contract with package-wide
  constants, including constants composed in other files, and by normalizing
  `OnConflictDoNothing` conflict-target spacing.
- Added a focused contract that keeps literal `OnConflictDoNothing` targets
  either empty or in the documented leading-space form.
- Updated `PLAN.md` to mark the repository placeholder-rewriter conversion
  and current `DO NOTHING` helper conversion complete while leaving `DO UPDATE`
  helper policy open.

## Red-Green

- Red: detector smoke fixtures prove raw literal, concatenated, package-const,
  local-variable, `+=`, `if`/`switch` branch-override, unapproved `rewrite`,
  fake `RewritePlaceholders`, and `fmt.Sprintf` placeholder query calls are
  rejected.
- Red: detector smoke fixtures prove raw `ON CONFLICT ... DO NOTHING` literals
  are rejected, including when placeholders are otherwise rewritten and when
  the raw conflict fragment is supplied by a package constant from another
  file.
- Green: existing production repository SQL either uses a rewritten query value
  or contains no bindable `?` placeholders at the direct call site.
- Green: current production `DO NOTHING` upserts compose their conflict
  fragments through the dialect helper.

## Verification

- `gofmt -w internal/db/collections.go internal/db/editions.go internal/db/identity.go internal/db/notifications.go internal/db/recommendations.go internal/db/repository_sql_placeholder_contract_test.go`
  passed.
- `go test ./internal/db -run 'TestRepositorySQL(CallPlaceholdersGoThroughDialectRewriter|DoNothingUpsertsUseDialectHelper|RawPlaceholderCallDetectorSmoke|RawDoNothingUpsertDetectorSmoke)'`
  passed.
- `go test ./internal/db -run 'TestRepositorySQLRawPlaceholderCallDetectorSmoke/(fake_rewrite_placeholders_rejected|raw_local_before_later_rewrite_rejected)|TestRepositorySQLRawDoNothingUpsertDetectorSmoke/raw_concatenated_conflict' -count=1 -v`
  passed.
- `go test ./internal/db -run 'TestRepositorySQL(CallPlaceholdersGoThroughDialectRewriter|DoNothingUpsertsUseDialectHelper|RewriteHelpersDelegateToDialect|RawPlaceholderCallDetectorSmoke|RawDoNothingUpsertDetectorSmoke)' -count=1`
  passed.
- `go test ./internal/db -run 'TestRepositorySQLRawPlaceholderCallDetectorSmoke/(raw_local_plus_assign_rejected|rewritten_then_branch_raw_rejected)|TestRepositorySQLRewriteHelperDetectorSmoke' -count=1 -v`
  passed.
- `go test ./internal/db -run 'Test(CollectionRepositoryContract|EditionsRepositoryContract|IdentityBootstrapRepository|NotificationRepository|RecommendationRepository|RecommendationsRepository)'`
  passed.
- `go test -timeout=2m ./internal/db -run 'Test(CollectionRepositoryContract|EditionsRepositoryContract|IdentityBootstrapRepository|NotificationRepository|RecommendationRepository|RecommendationsRepository)' -count=1`
  passed.
- `go test -timeout=2m ./internal/db -run 'TestRepositorySQL(CallPlaceholdersGoThroughDialectRewriter|DoNothingUpsertsUseDialectHelper|RewriteHelpersDelegateToDialect|RawPlaceholderCallDetectorSmoke|RawDoNothingUpsertDetectorSmoke|RewriteHelperDetectorSmoke)|TestNoNewSQLiteOnlyRepositorySQL|TestNoDuplicateMultiLineSQLLiterals' -count=1`
  passed.
- `go test -timeout=2m ./internal/db -run 'TestRepositorySQL(DoNothingUpsertsUseDialectHelper|DoNothingConflictTargetsIncludeLeadingSpace|RawDoNothingUpsertDetectorSmoke|RawDoNothingUpsertDetectorPackageConstantsSmoke)' -count=1 -v`
  passed.
- `go test -timeout=2m ./internal/db -run 'Test(CollectionRepositoryContract|RepositorySQL(CallPlaceholdersGoThroughDialectRewriter|DoNothingUpsertsUseDialectHelper|DoNothingConflictTargetsIncludeLeadingSpace|RewriteHelpersDelegateToDialect|RawDoNothingUpsertDetectorSmoke|RawDoNothingUpsertDetectorPackageConstantsSmoke))' -count=1`
  passed.
- `go test ./internal/db` passed before the final test-only adversarial
  hardening. A later full-package rerun after that hardening was stopped after
  more than six minutes with no output; the final changed-contract and affected
  repository behavior test slices above passed.
- `npm run check:plan-checkboxes` passed.
- `npm run preflight:changelog` passed.
- `git diff --check` passed.
