# Lit Ledger North Star Action Plan

> A prioritized implementation roadmap for evolving lit-ledger from a
> local-first library manager into a secure, self-hosted family library
> platform with web, iOS, Android, OPDS/plugin integrations, AWS production
> deployment, and safe media storage.

## North Star

Lit Ledger should become a self-hosted library platform that feels as easy to
use as Plex, but is built around books, reading progress, family/friend access,
trusted private libraries, open protocols, and strong operator control.

The platform should support:

- Web, iOS, and Android apps in this monorepo.
- OIDC account login plus invite-based membership.
- Library/collection sharing with explicit roles.
- Per-user reading status, progress, reviews, recommendations, notifications,
  and preferences.
- Safe upload, storage, scanning, browsing, search, and download of personal
  library files.
- Book variants: one canonical work with multiple uploaded digital variants,
  physical holdings, Calibre imports, and source-specific editions.
- OPDS and progress-sync surfaces for reader apps and plugins.
- AWS deployment with Postgres, S3, CI/CD, health checks, rollback, backups,
  and zero-downtime-compatible migrations.

Public positioning should be: **a self-hosted/open-protocol library client and
server that connects to libraries users control**. Avoid positioning that
sounds like public media redistribution or app-store-hostile content sharing.

## Locked Decisions

| Area                | Decision                                                                                                  |
| ------------------- | --------------------------------------------------------------------------------------------------------- |
| Monorepo            | Keep backend, web, mobile apps, shared TypeScript packages, docs, and IaC in this repository.             |
| Mobile framework    | Expo / React Native, located at `apps/mobile`.                                                            |
| Shared API client   | Generate TypeScript clients from `docs/openapi.yaml` into `packages/api-client`.                          |
| Shared domain types | Add `packages/domain` for TypeScript roles, enums, DTO helpers, feature flags, and client-safe constants. |
| Authentication      | OIDC account login with invite-based membership. Native/mobile auth uses authorization code with PKCE.    |
| Identity key        | Store OIDC issuer + subject as the stable identity. Email is mutable profile/contact metadata.            |
| Sharing model       | Libraries are the root shareable resource. Collections are optional groupings inside libraries.           |
| Access model        | Membership roles: instance admin, library admin, contributor, reader, revoked.                            |
| Production DB       | Postgres on AWS. SQLite can remain local/single-node only if parity tests stay green.                     |
| Production storage  | S3 for media and backups on AWS; local filesystem provider for development/self-hosted single-node mode.  |
| Deployment          | AWS ALB + ECS service + RDS Postgres + S3 + Secrets Manager/SSM + Route53/ACM + CloudWatch/OTEL.          |
| Upload safety       | Uploaded files must pass background validation/scanning before appearing anywhere user-visible.           |
| Ereader interop     | OPDS for catalog/download; separate progress-sync/plugin APIs for reader integrations.                    |

## Current Baseline

The existing system already has substantial local-first functionality:

- Go backend with Echo routes for books, authors, contacts, loans, categories,
  tags, config, search, metadata enrichment, imports/exports, backups,
  Calibre sync, recommendations, notifications, activity, filesystem browsing,
  and observability.
- React web app under `web/`.
- SQLite schema with migrations and a rich local data model.
- Calibre integration with safe local file streaming and edition groundwork.
- Recommendation, user rating/review/reading-status, Web Push, and SNS device
  registration functionality.
- Docker Compose, release image publishing, local dependency supervisor, and
  operational guardrails.

The major gaps are:

- No general user/account/auth system.
- No service-wide authorization boundary for internet-facing deployment.
- User content is not truly per-user.
- Contacts are not authenticated users.
- Digital files are local/Calibre-path oriented, not durable object-store
  assets.
- Uploads are not first-class or quarantined/scanned.
- Existing `editions` are source/format oriented, not full ownership/access
  variants.
- OpenAPI coverage is only a minimal health/status seed, not a complete
  authoritative contract for all public API surfaces.
- No monorepo mobile app.
- No AWS production infrastructure or Postgres path.

## Priority Order

Implement in this order. Later phases depend on earlier ones and should not be
started broadly until their prerequisites are stable.

1. Monorepo and API-contract foundation.
2. Resource, permission, and authorization design.
3. Postgres/database portability.
4. Identity, invites, sessions, and auth middleware.
5. Per-user profile and content migration.
6. Library memberships and authorization enforcement.
7. Storage abstraction, uploads, scanning, and background jobs.
8. Variants, assets, editions, and physical holdings.
9. OPDS, progress sync, and plugin APIs.
10. AWS production walking skeleton.
11. Mobile app v1.
12. Public release and app-store readiness.

## Phase 1: Monorepo And API Contract Foundation

### Goal

Prepare the repository so web and mobile apps consume the same public API
contract and shared domain definitions.

### Implementation

- [x] Convert the root JavaScript setup to npm workspaces.
- [x] Keep `web/` as the existing Vite/React app workspace.
- [x] Add `apps/mobile/` as an Expo Router app workspace.
- [x] Add `packages/api-client/` for generated TypeScript API clients.
- [x] Add `packages/domain/` for shared TypeScript domain constants and types:
      roles, permissions, media types, upload states, reading status, library
      source types, import/export states, and dependency health states.
- [x] Create `docs/openapi.yaml` as the source of truth for external API
      surfaces, starting with health and system status.
- Add OpenAPI generation scripts:
  - [x] Generate `packages/api-client`.
  - [x] Check generated client freshness locally.
  - [x] Compile generated client in CI.
  - [x] Fail CI when generated output is stale.
- [x] Add registration checks proving documented `docs/openapi.yaml` routes
      are wired into Echo.
- Start moving web API calls toward `packages/api-client` for new surfaces.
  Do not rewrite all existing web client code in one large refactor.

### Public Interfaces

- `docs/openapi.yaml`: authoritative API contract.
- `packages/api-client`: generated TS client for web and mobile. ✅ Initial
  health/status client added.
- `packages/domain`: shared TS constants/types. ✅ Initial Phase 1 enum and
  health/status response types added.

### Acceptance Criteria

- `npm install` installs all workspaces from the root. ✅
- Existing web app still builds and tests. ✅
- Mobile workspace can typecheck with an empty shell app. ✅
- A minimal OpenAPI contract exists for health/status and future auth/resource
  endpoints. ✅ Health/status foundation added.
- CI validates generated client freshness. ✅

### Tests

- Workspace install/build smoke test. ✅ Root workspace install and package
  build/typecheck validated.
- OpenAPI generation freshness test. ✅
- Generated client TypeScript compile test. ✅
- Documented OpenAPI route registration test. ✅
- Mobile typecheck enforced in CI via `npm run typecheck:mobile`. ✅

## Phase 2: Resource, Permission, And Authorization Design

### Goal

Define the security and sharing model before auth middleware and route gates are
implemented.

### Implementation

- [x] Add a short architecture decision record for the resource model.
      (`docs/adr/0002-resource-permission-authz.md`)
- [x] Define `libraries` as the root shareable object.
- [x] Define optional `collections` as user/admin-curated subsets inside libraries.
- [x] Define memberships and roles:
  - `instance_admin`: manages the whole server.
  - `library_admin`: manages one library, members, collections, and settings.
  - `contributor`: can upload and edit allowed metadata in a library.
  - `reader`: can browse and download authorized clean files.
  - `revoked`: cannot access the library but remains in audit history.
- [x] Define permission checks for:
      viewing metadata, searching/browsing, viewing covers, downloading files,
      uploading files, editing metadata, creating collections, inviting members,
      managing source configs/imports, managing backups, viewing
      observability/activity, managing instance settings.
      Codified in `docs/permissions/permission-matrix.yaml`.
- [x] Keep contacts separate from users. Contact states:
      `unlinked`, `invited`, `claimed`, `merged`, `revoked`.
      Codified in `docs/permissions/permission-matrix.yaml`.
- [x] Define authorization as both:
  - Request-level middleware for authentication.
  - Service/repository-level filtering for resource access.

  ADR `0002` Decision §D7 + Route Classification §"TARGET vs current"
  encode the dual-layer rule that Phase 6 wiring must enforce.

### Data Model Additions (deferred to Phase 4-6 implementation)

- `libraries`
- `collections`
- `collection_books`
- `library_memberships`
- `audit_events`
- Contact-to-user link fields or a separate `contact_user_links` table.

### Acceptance Criteria

- Every major action has a defined required role/permission. ✅
  (`docs/permissions/permission-matrix.yaml`)
- Every existing route is classified as public, authenticated, library-scoped,
  admin-scoped, or unsafe/dev-only. ✅
  (`docs/permissions/route-classification.yaml` — 195 routes across
  `internal/api/router.go::RegisterRoutes` and `cmd/server/main.go::run`.)
- The plan identifies which list/search/detail endpoints require repository
  filtering rather than only handler checks. ✅ The YAML rationales call out
  service-layer filter requirements per route.

### Tests

- Static route classification contract test. ✅
  (`internal/api/route_classification_contract_test.go::TestRouteClassificationCoversEveryRegisteredRoute`)
- Permission matrix fixture that future authz tests can consume. ✅
  Internally consistent and superset-validated by
  `TestPermissionMatrixFixtureIsInternallyConsistent` (Go) and
  `scripts/check-permission-matrix.mjs` (Node).

Phase 2 surfaces are documentation/fixture-level, not HTTP. The canonical
artifacts are `docs/adr/0002-resource-permission-authz.md`,
`docs/permissions/permission-matrix.yaml`,
`docs/permissions/route-classification.yaml`, and the
`LibraryRole` / `LibraryPermission` / `ContactState` /
`ROUTE_CLASSIFICATIONS` TypeScript exports in `packages/domain`.

## Phase 3: Postgres And Database Portability

### Goal

Make Postgres the AWS production database while preserving SQLite only where it
is explicitly supported and tested.

### Implementation

- [x] Introduce a database portability strategy:
  - [x] Codify the current SQLite migration baseline and require future
        migrations to declare their portability status.
        (`docs/adr/0003-database-portability-strategy.md`,
        `scripts/check-db-portability-policy.sh`)
  - [x] Document query portability expectations in ADR 0003. This is guidance
        only until a repository/query contract harness is added.
- [x] Add a small dialect layer over `database/sql`. ✅ Implemented in
      `internal/db/dialect/` with `Dialect` interface, `NewSQLite()`,
      `NewPostgres()`, placeholder rewriting that understands E-strings and
      dollar-quoted blocks, dialect-name constants, and a concurrency-safe
      registry.
- [x] Wire Postgres-capable connection support into `internal/db.NewDBWithDialect`
      with a bounded open timeout (`pgx` driver centralized via blank import in
      `internal/db/db.go`, mirrored by a shell-level `pgx-driver-registration-contract.test.sh`).
- [x] Adopt expand/contract migration rules.
      (`docs/db-portability/migration-rules.md`)
- [x] Add executable checks that prevent hidden SQLite-only behavior in new
      shared repository queries (beyond the migration-marker guardrail already
      in place). ✅ `internal/db/sqlite_only_query_contract_test.go` freezes
      known SQLite-only repository SQL as explicit Phase 3 debt and rejects new
      unreviewed FTS5, SQLite JSON aggregate, scalar `MAX`/`MIN`,
      `COLLATE NOCASE`, SQLite `INSERT OR` conflict algorithms, `PRAGMA`,
      `STRICT`, and related constructs. Allowlist entries are scoped to exact
      detector matches inside approved snippets, so a whole string literal is
      not exempted by one approved construct.
- [x] Add a dialect-aware migration-runner scaffold and layout contract. ✅
      `RunMigrations` remains the SQLite compatibility wrapper, while
      `RunMigrationsWithDialect` selects a per-dialect migration stream, emits
      dialect-specific `schema_migrations` metadata SQL, rewrites migration
      record placeholders through the selected dialect, and fails before
      mutation when a dialect stream is invalid or empty. The runner also
      supports an explicit non-transactional migration directive for future
      Postgres operations such as concurrent index creation, with portability
      policy coverage for dialect substreams and explicit Postgres-only
      migration approvals.
- [x] Add a Postgres migration baseline for the full existing schema through
      migration 026. ✅ `internal/db/migrations/postgres/027_postgres_schema_baseline.sql`
      creates the fresh-install Postgres schema, category seed data,
      Postgres full-text search index, and Postgres equivalents for current
      views/triggers.
- [x] Wire CI-provisioned Postgres migration-up coverage. ✅ The
      `postgres-migrations` CI job starts an explicit `postgres:17-alpine`
      service and runs `TestPostgresMigrationUpWithDSN`, making the dedicated
      Postgres stream execute against a live database before build artifacts.
- [x] Add the first dual-DB repository contract slice. ✅
      `internal/db/authors_contract_test.go::TestAuthorRepositoryContract`
      runs `AuthorRepository` create/get/list/update/delete behavior against
      SQLite on every local run and against the CI-provisioned Postgres service
      when `LIT_LEDGER_TEST_POSTGRES_DSN` is set. `AuthorRepository` now routes
      placeholders through the selected dialect and uses portable
      `INSERT ... RETURNING id`.
- [x] Add a reusable dual-DB repository contract harness plus a second
      repository slice. ✅ `internal/db/repository_contract_test.go` now owns
      the SQLite/Postgres setup, isolated Postgres schema creation, DSN
      search-path hardening, and disposable-database guard. `TagRepository`
      now uses dialect placeholder rewriting plus portable
      `INSERT ... RETURNING id`, and `TestTagRepositoryContract` covers
      create/get/list/update/delete behavior across SQLite locally and the
      CI-provisioned Postgres service.
- [x] Add a third dual-DB repository contract slice. ✅ `CategoryRepository`
      now routes CRUD placeholders through the selected dialect, uses portable
      `INSERT ... RETURNING id`, and `TestCategoryRepositoryContract` covers
      create, get by ID, get by slug, ordered list behavior, nullable parent
      updates, delete, and missing-row behavior across SQLite locally and the
      CI-provisioned Postgres service.
- [x] Add a fourth dual-DB repository contract slice. ✅ `ConfigRepository`
      now routes SQL through the selected dialect, uses portable
      `INSERT ... ON CONFLICT(key) DO UPDATE SET value = excluded.value`, and
      `TestConfigRepositoryContract` covers missing gets, single and bulk
      upserts, ordered listing, deletion, and missing-row behavior across
      SQLite locally and Postgres when `LIT_LEDGER_TEST_POSTGRES_DSN` is set.
- [x] Add a fifth dual-DB repository contract slice. ✅ `EmbeddingRepository`
      now has SQLite/Postgres contract coverage through
      `TestEmbeddingRepositoryContract`, covering insert/update upsert behavior,
      get by book/model, model-scoped listing isolation, count by model,
      deletion, and missing-row behavior across SQLite locally and Postgres when
      `LIT_LEDGER_TEST_POSTGRES_DSN` is set.
- [x] Add a sixth dual-DB repository contract slice. ✅ `ContactRepository`
      now routes CRUD placeholders through the selected dialect, uses portable
      `INSERT ... RETURNING id`, and `TestContactRepositoryContract` covers
      missing gets, create with all nullable fields populated, create with only
      Name, pagination across contract rows after a non-contract decoy, update
      including clearing a nullable field, missing-row update, delete, and
      delete-missing behavior across SQLite locally and the CI-provisioned
      Postgres service.
- [x] Add a seventh dual-DB repository contract slice. ✅
      `PushSubscriptionRepository` now routes CRUD placeholders through the
      selected dialect, uses portable `INSERT ... RETURNING id`, and
      `TestPushSubscriptionRepositoryContract` covers missing endpoint lookup,
      create with and without UserAgent, list set-membership isolation against
      a non-contract decoy, delete by ID, delete-by-endpoint, and the
      delete-missing behavior across SQLite locally and the CI-provisioned
      Postgres service.
- [x] Add an eighth dual-DB repository contract slice. ✅
      `ImportHistoryRepository` now routes CRUD placeholders through the
      selected dialect, uses portable `INSERT ... RETURNING id`, and
      `TestImportHistoryRepositoryContract` covers missing gets, create with
      mixed nullable fields and record counts, deterministic
      `ORDER BY imported_at DESC` pagination across contract rows after a
      non-contract decoy, update of status/errors/record_count, missing-row
      update, delete, and delete-missing behavior across SQLite locally and the
      CI-provisioned Postgres service.
- [x] Add a ninth dual-DB repository contract slice. ✅
      `DeviceRegistrationRepository` now routes CRUD placeholders through the
      selected dialect, uses portable `INSERT ... RETURNING id`, and
      `TestDeviceRegistrationRepositoryContract` covers missing
      token/ID lookup, create with all nullable fields populated, create with
      only required fields, list set-membership isolation against a
      non-contract decoy, platform-scoped `ListByPlatform` filtering,
      `Update` of SNSEndpointARN with a deterministic past-`updated_at` injector
      that proves the DB write actually advanced `updated_at`, missing-row
      update, delete by ID, `DeleteByToken`, and delete-missing behavior across
      SQLite locally and the CI-provisioned Postgres service.
- [x] Add a tenth dual-DB repository contract slice. ✅
      `NotificationRepository` now routes CRUD placeholders through the
      selected dialect (including the dynamically-built `List` count and page
      queries that branch on `unreadOnly`), uses portable
      `INSERT ... RETURNING id`, and `TestNotificationRepositoryContract`
      covers missing gets, create with mixed nullable
      body/metadata/`IsRead`, exact-count assertions for both
      `List(..., unreadOnly=false)` and `List(..., unreadOnly=true)`,
      list set-membership isolation against a non-contract decoy,
      `UnreadCount` baseline + delta, `MarkAsRead` flipping `IsRead` and
      decrementing `UnreadCount`, `MarkAllAsRead` flipping all unread rows while
      leaving already-read rows untouched (validated by re-fetch), and a
      deterministic `DeleteOlderThan` exercise that uses a test-only
      `created_at` injector, asserts exactly one row deleted, re-fetches every
      survivor and re-asserts full field content (so an accidental
      `DELETE → UPDATE` regression cannot pass a presence-only check), and
      verifies a cutoff older than every row returns affected = 0 without
      `ErrNotFound`, all across SQLite locally and the CI-provisioned Postgres
      service.
- [x] Add an eleventh dual-DB repository contract slice. ✅
      `BookFormatRepository` now routes every SQL template (the `Replace`
      transaction's `DELETE` + prepared bulk-`INSERT`, `ListByBook`, and
      `GetByBookAndFormat`) through the selected dialect's placeholder
      rewriter, and `TestBookFormatRepositoryContract` covers missing book
      lookups (`ListByBook` empty slice + nil error, `GetByBookAndFormat`
      ErrNotFound), `Replace` with three out-of-order formats verifying the
      alphabetical-format `ORDER BY` contract, atomic swap on a second
      `Replace` with a different set verifying that prior IDs are not reused
      (so old rows must be deleted, not updated in place), the "0 means size
      unknown" sentinel + empty `RelativePath` round-trip, set-membership
      isolation against a non-contract decoy book that survives every
      `Replace` on the contract book, transaction-rollback contract on a
      duplicate-format input (uniqueness conflict; prior state survives
      re-fetch), `Replace` with an empty slice deleting all rows for a book
      and committing cleanly, all across SQLite locally and the
      CI-provisioned Postgres service.
- [x] Add a twelfth dual-DB repository contract slice. ✅
      `RecommendationRepository` now routes CRUD placeholders through the
      selected dialect (including the dynamically-built `ListByBookID`
      `includeDismissed` branch and the `ListRecent` `countQuery`/`listQuery`
      with optional `source` filter and mandatory `LIMIT ? OFFSET ?` suffix),
      uses portable `INSERT ... RETURNING id`, and
      `TestRecommendationRepositoryContract` covers missing gets, create on
      two books across two sources with `nullString`-driven empty
      `Author`/`Reason` round-trip, `ListByBookID(false)` ordered by
      confidence DESC, `Dismiss` flipping `dismissed` (with
      `ListByBookID(true)` continuing to surface the dismissed row),
      `Dismiss(missing)` returning `ErrNotFound`, baseline-delta isolation on
      `ListRecent` against a non-contract decoy book + decoy recommendation,
      `ListRecent` with the contract-prefixed source filter returning only
      matching rows, `ListRecent` with a missing-source filter returning
      total=0, `ListRecent(0, -1, "")` clamping to the default
      limit=20 / offset=0 page, `DeleteByBookIDAndSource` removing only the
      matching source on the matching book, `DeleteByBookID` removing all
      remaining rows for a book, and the documented zero-rows-affected
      behavior of `DeleteByBookID` / `DeleteByBookIDAndSource` on missing
      IDs (no `ErrNotFound`), all across SQLite locally and the
      CI-provisioned Postgres service.
- [x] Add a thirteenth dual-DB repository contract slice. ✅
      `LoanRepository` now routes CRUD placeholders through the selected
      dialect (including the `ListActive` count + page queries inside the
      read-only snapshot transaction and the `Return` UPDATE plus EXISTS
      probe), uses portable `INSERT ... RETURNING id` (replacing
      `LastInsertId`, which lib/pq does not support), and
      `TestLoanRepositoryContract` covers missing gets, create across two
      contacts and two book_instances with mixed populated/nil
      `ExpectedReturnDate`/`ActualReturnDate` and a `nullString`-driven empty
      `Notes` round-trip, raw-SQL `NULL` probes for
      `expected_return_date` / `actual_return_date` / `notes` that pin both
      branches of `nullUnixTime` / `nullString` (a regression to NULL → 0 or
      "" would still pass a Go-level field comparison via
      `sql.NullInt64` / `sql.NullString`, so only the raw probe catches it),
      `ListByContact` ordered by `date_out DESC` with set-membership
      isolation against a non-contract decoy contact + decoy loan,
      `ListActive` baseline-delta total accounting that excludes the
      already-returned contract loan, deterministic `date_out DESC` ordering
      across the contract page slice, offset + limit clamp coverage for
      negative limit/offset and limit > 1000, `Return` setting
      `actual_return_date` and decrementing the active total, `Return` on
      an already-returned loan returning `ErrAlreadyReturned` (distinct from
      the missing-loan branch via the EXISTS probe), and `Return` on a
      missing id returning `ErrNotFound` wrapped with the id, all across
      SQLite locally and the CI-provisioned Postgres service.
- [x] Add a fourteenth dual-DB repository contract slice. ✅
      `EditionsRepository` now routes every CRUD placeholder through the
      selected dialect, uses portable `INSERT ... RETURNING id` for
      `Create` (replacing `LastInsertId`, which lib/pq does not support),
      and replaces the previous SQLite-only `INSERT OR IGNORE` upsert
      with portable `INSERT ... ON CONFLICT (book_id, source_id,
    COALESCE(NULLIF(TRIM(format), ''), 'other')) WHERE source_id IS
    NOT NULL DO NOTHING RETURNING id` plus a fallback SELECT keyed on
      the same canonical expression so the row resolves correctly when
      `DO NOTHING` suppresses the RETURNING row. The corresponding
      `editions.go INSERT OR IGNORE` entry is REMOVED from
      `sqliteOnlyQueryAllowList`. `TestEditionsRepositoryContract`
      covers `Create` rejection of empty / whitespace-only `source_id`
      (matching the `UpsertByBookSourceFormat` validation), `Create`
      happy path with raw-SQL `NULL` probes on `external_id` that pin
      both branches of the empty/whitespace-only → NULL write (a
      regression to "" or NULL via `sql.NullString` would still pass a
      Go-level field comparison), `Create` format canonicalization for
      `""` and `"   "` resolving to `"other"` (verified by re-fetch),
      `IsPhysical=true` round-trip, `Create` duplicate-tuple rejection
      that pins the "Create is not an upsert" contract from the
      docstring, `UpsertByBookSourceFormat` first-call insertion,
      "edition identity is fixed at first write" contract verified by
      a same-key upsert with different `IsPhysical` / `ExternalID` /
      `CreatedAt` followed by a re-fetch that asserts the FIRST write's
      values survive, upsert format canonicalization across `""` /
      `"   "` / `"other"` all resolving to the same id, the
      `UpsertByBookSourceFormat` empty-source guard,
      `ListByBookID(missing book)` returning empty / nil error,
      `ORDER BY created_at ASC, id ASC` verified by deterministic
      timestamps including a raw-injected NULL-`created_at` row that
      sorts first per the docstring, `DeleteByBookAndSource` removing
      only the matching `(book, source)` pair while other source rows
      on the same book survive, the documented zero-rows-affected
      behavior of `DeleteByBookAndSource` on missing pairs (no
      `ErrNotFound`), and decoy isolation that survives every `Delete`
      on the contract book, all across SQLite locally and the
      CI-provisioned Postgres service.
- Add Postgres migrations for new platform resources as Phase 4-8 auth,
  membership, upload, asset, and variant schemas are introduced.
- Add a repository/service contract test harness that runs against:
  - SQLite.
  - Postgres test container/service in CI.
    Initial author, tag, category, config, embedding, contact, push
    subscription, import history, device registration, notification, book
    format, recommendation, loan, and edition coverage exists through a
    reusable repository contract harness; service-layer parity remains
    open.
- Replace SQLite FTS5 assumptions with a Postgres-compatible search strategy:
  - Use Postgres full-text search for core catalog search.
  - Add trigram/fuzzy matching only where needed for dedupe/search quality.
- Refactor repository SQL to use the dialect's placeholder rewriter and upsert
  helpers (`AuthorRepository`, `TagRepository`, `CategoryRepository`,
  `ConfigRepository`, `EmbeddingRepository`, `ContactRepository`,
  `PushSubscriptionRepository`, `ImportHistoryRepository`,
  `DeviceRegistrationRepository`, `NotificationRepository`,
  `BookFormatRepository`, `RecommendationRepository`, `LoanRepository`,
  and `EditionsRepository` are converted slices; most repositories are
  still SQLite-shaped and explicitly deferred — see ADR 0003 status log).
- Review remaining behavior for portability:
  - `STRICT` table assumptions.
  - `ON CONFLICT` syntax and unique-null behavior.
  - Boolean/time serialization.
  - JSON handling.
  - Transaction isolation.
  - Pagination and ordering.

### Public Interfaces

- Production config must include database driver/DSN mode.
- Existing local SQLite config remains available only for supported modes.

### Acceptance Criteria

- Core repository/service tests pass against SQLite and Postgres.
- Migrations can create a fresh Postgres schema. ✅ Schema baseline and
  CI-provisioned live migration-up coverage added; local live coverage remains
  available by setting `LIT_LEDGER_TEST_POSTGRES_DSN` to a disposable database.
- Search works on Postgres for title, author, tags, source, media type, and
  reading status filters.
- New migration rules are documented and enforced for future schema changes.

### Tests

- Database portability policy guardrail. ✅
  (`scripts/check-db-portability-policy.sh` and
  `scripts/check-db-portability-policy.test.sh`)
- Dialect abstraction unit tests covering placeholder rewriting (E-strings,
  dollar quoting, backtick precondition), registry concurrency, and dialect
  name constants. ✅ (`internal/db/dialect/dialect_test.go`)
- pgx driver centralization contract (Go + shell). ✅
  (`internal/api/driver_registration_contract_test.go`,
  `scripts/pgx-driver-registration-contract.test.sh`)
- `NewDBWithDialect` Postgres error-path tests (empty DSN, unresolvable host,
  unknown dialect, nil dialect). ✅ (`internal/db/db_postgres_test.go`)
- SQLite-only repository SQL drift contract. ✅
  (`internal/db/sqlite_only_query_contract_test.go`)
- Dialect-aware migration runner scaffold and Postgres stream discovery tests. ✅
  (`internal/db/migrate_test.go::TestRunMigrationsWithDialectSQLiteUsesExistingStream`,
  `TestRunMigrationsWithDialectPostgresUsesDedicatedStream`,
  `TestPostgresSchemaBaselineShape`,
  `TestPostgresMigrationUpWithDSN` gated by `LIT_LEDGER_TEST_POSTGRES_DSN`,
  `TestValidateMigrationStreamPostgresRejectsEmptySQLSet`,
  `TestMigrationsTableSQLIsDialectAware`,
  `TestMigrationRecordSQLIsDialectAware`, and
  `TestRunMigrationFromFSWithDialectNonTransactionalDirective`)

- Live Postgres migration-up test. ✅ SQLite migration-up coverage remains in
  the backend suite, and CI now runs the dedicated Postgres migration stream
  against a live service. This is not the full dual-DB repository/service
  contract harness.
- Initial dual-DB repository contracts. ✅
  `TestAuthorRepositoryContract` covers create/get/list/update/delete on
  SQLite locally and Postgres in CI. `TestTagRepositoryContract` reuses the
  shared contract harness for tag create/get/list/update/delete coverage.
  `TestCategoryRepositoryContract` adds category create/get/list/update-parent/
  delete coverage, including slug lookup and nullable parent behavior.
  `TestConfigRepositoryContract` covers missing gets, Set and SetMany upserts,
  ordered lists, delete, and delete-missing behavior.
  `TestEmbeddingRepositoryContract` covers insert/update upsert behavior, get by
  book/model, model-scoped listing isolation, count by model, deletion, and
  missing-row behavior. `TestContactRepositoryContract`,
  `TestPushSubscriptionRepositoryContract`, and
  `TestImportHistoryRepositoryContract` extend the harness to contact CRUD with
  nullable-field round-trips, push subscription CRUD with endpoint-keyed list
  set-membership and DeleteByEndpoint, and import history CRUD with
  deterministic `imported_at DESC` pagination.
  `TestDeviceRegistrationRepositoryContract` and
  `TestNotificationRepositoryContract` extend the harness further: device
  registration CRUD with token-keyed lookups, platform-scoped list filtering,
  `DeleteByToken`, and a deterministic past-`updated_at` injector that proves
  `Update` actually advances `updated_at` in the DB; notification CRUD with
  dynamic-`unreadOnly` count/page coverage, exact `UnreadCount` baseline +
  delta assertions, `MarkAsRead` / `MarkAllAsRead` field-preservation checks
  for already-read rows, and a deterministic `DeleteOlderThan` exercise that
  injects `created_at` directly so cutoff semantics are tested without clock
  reliance and so accidental `DELETE → UPDATE` regressions on survivors are
  caught by full-field re-assertion.
  `TestBookFormatRepositoryContract` and
  `TestRecommendationRepositoryContract` extend the harness further: book
  format `Replace` atomicity (transaction-rollback on a duplicate-format
  input keeps the prior state intact, verified by re-fetch), alphabetical
  ORDER BY format contract, "0 means size unknown" / empty `RelativePath`
  round-trip, atomic swap that proves prior IDs are not reused (so old
  rows must be deleted, not updated in place), and FK-isolated decoy
  survival across every `Replace` on the contract book; recommendation
  CRUD across two books and two sources with `Author`/`Reason`
  `nullString` round-trip, dynamic `ListByBookID` `includeDismissed`
  branch coverage, `Dismiss` round-trip, baseline-delta `ListRecent`
  isolation against a non-contract decoy book + decoy recommendation,
  optional source-filter and missing-source paths, default-page clamp on
  `ListRecent(0, -1, "")`, and the documented zero-rows-affected behavior
  of `DeleteByBookID` / `DeleteByBookIDAndSource` on missing IDs.
  `TestLoanRepositoryContract` extends the harness further: loan CRUD
  across two contacts and two `book_instances` with mixed populated/nil
  `ExpectedReturnDate` / `ActualReturnDate` and empty `Notes`, raw-SQL
  `NULL` probes for `expected_return_date` / `actual_return_date` /
  `notes` that pin both branches of `nullUnixTime` / `nullString` (a
  regression to NULL → 0 or "" would still pass a Go-level field
  comparison via `sql.NullInt64` / `sql.NullString`), `ListByContact`
  `date_out DESC` ordering with set-membership isolation against a
  non-contract decoy loan, baseline-delta `ListActive` accounting that
  excludes already-returned rows, offset + limit clamp coverage including
  limit > 1000, `Return` round-trip with `ActualReturnDate` populated
  via re-fetch, and `ErrAlreadyReturned` vs. `ErrNotFound` branch
  distinguishment driven by the EXISTS probe that fires when the UPDATE
  affects 0 rows.
  `TestEditionsRepositoryContract` extends the harness further: editions
  CRUD across two contract books with a non-contract decoy that survives
  every contract `DeleteByBookAndSource`, `Create` rejection of empty /
  whitespace-only `source_id` (matching `UpsertByBookSourceFormat`'s
  validation), raw-SQL `NULL` probes on `external_id` that pin both
  branches of the empty/whitespace-only → NULL write, `Create` format
  canonicalization for `""` and `"   "` resolving to `"other"` verified
  by re-fetch, `Create` duplicate-tuple rejection that pins the
  "Create is not an upsert" contract from the docstring,
  `UpsertByBookSourceFormat` first-call insertion and the
  "edition identity is fixed at first write" contract verified by a
  same-key upsert with different `IsPhysical` / `ExternalID` /
  `CreatedAt` followed by a re-fetch that asserts the FIRST write's
  values survive, upsert format canonicalization across `""` / `"   "` /
  `"other"` all resolving to the same id, `ORDER BY created_at ASC, id
ASC` verified by deterministic timestamps including a raw-injected
  NULL-`created_at` row that sorts first per the docstring,
  `DeleteByBookAndSource` removing only the matching `(book, source)`
  pair while other source rows on the same book survive, and the
  documented zero-rows-affected behavior of `DeleteByBookAndSource` on
  missing pairs (no `ErrNotFound`). The migration to portable
  `INSERT ... ON CONFLICT (...) WHERE source_id IS NOT NULL DO NOTHING
RETURNING id` retires the `editions.go INSERT OR IGNORE` allowlist
  entry in `sqliteOnlyQueryAllowList`.
- Broader dual-DB repository contract tests.
- Search parity tests.
- Old-app/new-schema compatibility tests for rolling deploy readiness.

## Phase 4: Identity, Invites, Sessions, And Auth

### Goal

Add real accounts and sessions while preserving self-hosted operator recovery.

### Implementation

- Add `users` with profile fields:
  - display name.
  - email.
  - avatar URL or local avatar asset reference.
  - status: active, disabled, deleted.
  - created/updated timestamps.
- Add `external_identities`:
  - user ID.
  - provider/issuer.
  - subject.
  - email snapshot.
  - last login time.
- Add `sessions` or equivalent token/session records:
  - session ID.
  - user ID.
  - expiry.
  - revocation timestamp.
  - device/client metadata.
- Add `invitations`:
  - target email or open invite label.
  - library scope.
  - role.
  - token hash.
  - expiry.
  - single-use redemption.
  - revoked timestamp.
  - created by.
- Add first-admin bootstrap:
  - First launch can create the first instance admin.
  - After bootstrap, admin creation requires an existing instance admin.
- Add emergency self-hosted recovery:
  - Local-only recovery mode or operator-provided emergency token.
  - Must be disabled or highly constrained for public requests.
- Implement OIDC login:
  - Web session flow.
  - Native/mobile authorization code with PKCE.
  - Do not use email as stable identity.
- Implement invite redemption:
  - Accept invite.
  - Authenticate via OIDC.
  - Bind user to membership.
  - Mark invite redeemed.
- Add auth middleware:
  - Public routes stay public: health, static assets, OIDC callback/start,
    invite landing, selected discovery metadata.
  - All other API routes require an authenticated principal.
- Add CSRF/session strategy for web if using cookies.
- Add rate limits for login, invite redemption, and token refresh.

### Public Interfaces

- `GET /api/auth/me`
- `POST /api/auth/logout`
- OIDC start/callback endpoints.
- Invitation creation/list/revoke/redeem endpoints.
- Admin bootstrap endpoint or first-run wizard extension.

### Acceptance Criteria

- A first admin can bootstrap the server.
- An admin can invite a user to a library role.
- Invited user can sign in through OIDC and redeem membership.
- Revoked/expired/reused invites fail safely.
- All non-public routes reject unauthenticated requests.

### Tests

- OIDC callback tests with mocked provider.
- Invite redemption tests:
  - valid.
  - expired.
  - reused.
  - revoked.
  - wrong audience/email when constrained.
  - concurrent redemption.
- Session revocation tests.
- Route authentication contract test.
- CSRF tests if cookie sessions are used.

## Phase 5: Per-User Profiles And Data Migration

### Goal

Make progress, preferences, notifications, reviews, and recommendations truly
per-user.

### Implementation

- Migrate existing global user-content tables to include `user_id`:
  - ratings.
  - reviews.
  - reading status.
  - personal recommendations.
  - recommendation dismissals.
  - notification read state.
  - device registrations.
  - push subscriptions.
  - preferences.
- Backfill existing rows to the bootstrap admin user.
- Change uniqueness from `book_id` to `user_id + book_id` for reading status,
  ratings, and reviews.
- Add profile APIs:
  - get/update profile.
  - notification preferences.
  - reading preferences.
  - export own data.
  - delete/deactivate own account where allowed.
- Keep admin-visible audit trails for membership, uploads, downloads, and
  security events.

### Public Interfaces

- `GET /api/profile`
- `PUT /api/profile`
- `GET /api/profile/export`
- `POST /api/profile/delete-request` or equivalent account deletion flow.
- User-scoped reading status/rating/review endpoints.

### Acceptance Criteria

- Two users can have different reading status and ratings for the same book.
- One user cannot see another user's private progress or notification state.
- Existing single-user data remains visible to the bootstrap admin after
  migration.
- Device registrations and push notifications are user-owned.

### Tests

- Migration backfill tests from old global rows.
- Cross-user privacy tests.
- Notification ownership tests.
- Profile export/delete tests.

## Phase 6: Library Membership Authorization

### Goal

Enforce library-scoped access everywhere catalog or media data can leak.

### Implementation

- Add library ownership to books and source/import results.
- Add membership-aware query filters for:
  - book lists.
  - search.
  - detail.
  - covers.
  - formats.
  - downloads.
  - recommendations.
  - reading status views.
  - notifications.
  - contacts/loans where applicable.
- Gate admin/operator surfaces:
  - source configs.
  - imports.
  - filesystem browser.
  - backups.
  - dependency management.
  - observability exports.
  - unsafe admin endpoints.
- Make authorization service-level, not only handler-level.
- Ensure list endpoints never fetch all rows then filter in memory for
  security-sensitive resources.

### Public Interfaces

- Library CRUD and membership APIs.
- Collection CRUD and membership-aware book assignment APIs.
- Membership management endpoints.

### Acceptance Criteria

- A non-member receives no metadata or search result leakage for a library.
- A reader can browse/download clean authorized files but cannot upload/edit.
- A contributor can upload and edit allowed metadata.
- A library admin can manage members and collections.
- Instance admin can manage global server settings.

### Tests

- Endpoint authz matrix:
  - unauthenticated.
  - authenticated non-member.
  - reader.
  - contributor.
  - library admin.
  - instance admin.
  - revoked member.
- Search/list leakage tests.
- Download and cover authorization tests.
- Admin surface access tests.

## Phase 7: Background Jobs, Storage, Uploads, And Media Safety

### Goal

Support safe uploads and downloads of personal library files across local and
S3 storage.

### Implementation

- Add a background job system for:
  - upload finalization.
  - hash computation.
  - MIME/type validation.
  - malware scanning hook.
  - metadata extraction.
  - cover extraction/generation.
  - OPDS/feed refresh.
  - cleanup of failed uploads.
- Add storage provider interface:
  - `Put`
  - `Get`
  - `Delete`
  - `Stat`
  - `ReadRange`
  - `CreateMultipartUpload`
  - `CompleteMultipartUpload`
  - `AbortMultipartUpload`
  - `PresignUploadPart`
  - `PresignDownload` where appropriate.
- Implement local provider for dev/single-node.
- Implement S3 provider for AWS.
- Add upload sessions with states:
  - `uploading`
  - `uploaded`
  - `scanning`
  - `clean`
  - `infected`
  - `failed`
  - `quarantined`
  - `rejected`
- Add `storage_assets` or equivalent:
  - storage provider.
  - storage key.
  - hash.
  - size.
  - MIME/sniffed type.
  - original filename.
  - uploader user ID.
  - library ID.
  - scan status.
  - created/updated timestamps.
- Ensure only clean, authorized assets appear in:
  - web UI.
  - mobile app.
  - search.
  - OPDS.
  - downloads.
  - recommendations.
  - plugin APIs.
- Add download handling:
  - membership authorization.
  - clean-state check.
  - range support.
  - content-disposition sanitization.
  - no raw local path/storage key leakage.
- Add quotas and upload size limits per server/library role.

### Public Interfaces

- Create upload session.
- Get upload session.
- Complete upload.
- Abort upload.
- List assets for a book/edition.
- Download authorized clean asset.

### Acceptance Criteria

- A contributor can upload a file to an authorized library.
- The file is invisible until processing marks it clean.
- Failed/infected/quarantined files cannot be downloaded or indexed.
- S3 uploads do not proxy large file bodies through the Go server.
- Local provider works in development.

### Tests

- Storage conformance suite for local and S3.
- Multipart upload cleanup tests.
- Hash verification tests.
- Range read tests.
- Key/path traversal resistance tests.
- Quarantine visibility tests.
- Failed scanner/metadata extractor tests.
- Authorization tests for every upload/download state.

## Phase 8: Variants, Editions, Assets, And Holdings

### Goal

Support one canonical work with multiple digital variants, physical copies,
Calibre imports, and user uploads.

### Implementation

- Keep `books` as canonical work-like records.
- Keep and extend `editions` for format/source-specific edition metadata.
- Add a separate asset/copy layer:
  - digital assets for uploaded/imported files.
  - physical holdings for owned copies.
- Track for digital variants:
  - asset ID.
  - edition ID.
  - uploader.
  - owning library.
  - source.
  - storage key.
  - file hash.
  - format.
  - quality metadata.
  - scan status.
  - superseded-by relationship.
  - duplicate-of relationship.
- Track for physical holdings:
  - edition ID.
  - owning user/library.
  - condition.
  - location.
  - acquisition metadata.
  - availability/lending state.
- Extend ingestion:
  - Compute work key.
  - Match existing work when confidence is high.
  - Create new book only when no safe match exists.
  - Attach uploads/imports as variants/assets.
- Preserve Calibre and LibraryThing source-aware dedupe.

### Public Interfaces

- Edition list/detail APIs.
- Asset list/detail APIs.
- Physical holding APIs.
- Variant supersession/duplicate APIs for admins/contributors.

### Acceptance Criteria

- Two users can upload different files for the same book without duplicate
  canonical book rows.
- A book detail view shows available digital variants and physical holdings
  according to the viewer's permissions.
- A library admin can mark one variant as superseded or duplicate.
- Calibre re-sync remains idempotent.

### Tests

- Work-key matching tests.
- Duplicate/supersession tests.
- Cross-source dedupe tests.
- Permission-aware variant visibility tests.
- Calibre/LibraryThing regression tests.

## Phase 9: OPDS, Progress Sync, And Plugin APIs

### Goal

Make Lit Ledger useful to modern ereaders and integrations through stable,
scoped protocols.

### Implementation

- Add OPDS catalog endpoints:
  - root catalog.
  - library catalog.
  - collection catalog.
  - search.
  - recently added.
  - acquisition/download links for clean authorized assets.
- Add progress-sync APIs:
  - get progress.
  - update progress.
  - reading status.
  - last-read timestamp.
  - device/client metadata.
- Add scoped integration tokens:
  - library-scoped.
  - capability-scoped.
  - revocable.
  - auditable.
- Design Readest/KOReader/Crosspoint integrations around:
  - OPDS for discovery/download.
  - progress-sync endpoint for reading progress.
  - minimal plugin-specific glue.
- Document protocol surfaces in OpenAPI where JSON/HTTP API applies.
- Add separate protocol docs for OPDS behavior.

### Public Interfaces

- OPDS catalog routes.
- Progress-sync routes.
- Integration token routes.

### Acceptance Criteria

- A reader app can browse authorized catalog entries through OPDS.
- OPDS never exposes unauthorized or unclean assets.
- Progress updates are user-owned and device-aware.
- Revoking an integration token blocks future plugin access.

### Tests

- OPDS XML/feed validation tests.
- OPDS authorization tests.
- Progress conflict/idempotency tests.
- Integration token scope/revocation tests.

## Phase 10: AWS Production Walking Skeleton

### Goal

Deploy a minimal authenticated production stack early enough to validate real
operational constraints before feature breadth is complete.

### Implementation

- Add IaC for:
  - ALB.
  - ECS service/task.
  - RDS Postgres.
  - S3 media bucket.
  - S3 backup bucket or bucket prefix.
  - Secrets Manager/SSM.
  - Route53.
  - ACM certificate.
  - CloudWatch logs/metrics.
  - OTEL collector/export path.
  - IAM roles with least privilege.
- Add CI/CD:
  - Build image.
  - Run checks.
  - Apply migrations safely.
  - Deploy to staging.
  - Run smoke tests.
  - Promote to production.
  - Roll back automatically on failed health checks.
- Use health-checked rolling or blue/green deploys.
- Ensure migration flow is compatible with zero downtime:
  - additive migration before app rollout.
  - app supports old and new schema during rollout.
  - destructive migrations only after old version is gone.
- Replace local Docker supervisor assumptions:
  - Calibre and Ollama are local/dev features by default.
  - AWS uses separate workers/services only when explicitly built.
  - The app must not control a Docker socket in production.
- Add backup/restore:
  - RDS snapshots/PITR.
  - S3 versioning/lifecycle.
  - restore drill documentation.
  - tested reconstruction of library membership and asset metadata.

### Public Interfaces

- Production configuration for DB, storage, OIDC, sessions, allowed origins,
  proxy trust, secrets, and observability.

### Acceptance Criteria

- Staging deploy works from CI.
- Authenticated health/smoke test passes behind ALB/TLS.
- Failed deploy rolls back.
- Restore drill can recover DB and assets into a test environment.
- Public deployment exposes no filesystem browser, observability export, backup,
  source config, or admin surface without proper authz.

### Tests

- IaC validation.
- Deployment smoke tests.
- Migration compatibility tests.
- Rollback tests.
- Restore drill tests.
- Trusted proxy/header tests behind ALB.

## Phase 11: Mobile App V1

### Goal

Ship a useful Expo mobile app from the monorepo that validates the north-star
client experience.

### Implementation

- Build `apps/mobile` with:
  - Expo Router.
  - React Query.
  - generated API client from `packages/api-client`.
  - shared types from `packages/domain`.
  - secure token storage.
  - push notification support.
- Initial app flows:
  - configure server URL.
  - redeem invite.
  - OIDC login using native auth with PKCE.
  - browse authorized libraries.
  - browse collections.
  - search catalog.
  - view book details.
  - view available variants/assets.
  - download/open clean authorized files in external reader apps.
  - update reading status/progress.
  - view notifications/activity.
  - edit profile/preferences.
- V1.5 flows:
  - barcode/ISBN scan.
  - upload personal files.
  - recommendation browsing.
  - offline metadata cache.
  - queued offline progress updates.
- Add deep links:
  - invite redemption.
  - auth callback if needed.
  - book detail.
  - notification target.
- Add EAS preview builds in CI after app skeleton is stable.

### Public Interfaces

- Mobile consumes only OpenAPI/generated-client surfaces where possible.
- Mobile-specific endpoints must be added to OpenAPI before use.

### Acceptance Criteria

- A user can install a preview build, connect to a self-hosted server, sign in,
  browse an authorized library, open a book detail, and update progress.
- Mobile cannot access unauthorized libraries or unclean assets.
- Expired/revoked sessions fail cleanly and return the user to login.
- Push device registration is user-owned and revocable.

### Tests

- Typecheck/lint/unit tests for mobile.
- Generated client compile test.
- Auth expiry tests.
- Invite redemption tests.
- Progress sync tests.
- Offline queue tests when implemented.
- Download/open-in-reader behavior tests.
- Expo config validation.

## Phase 12: Public Release And App Store Readiness

### Goal

Make the platform and mobile apps safe to publish and operate.

### Implementation

- Add app-store materials:
  - app name.
  - icon/splash.
  - screenshots.
  - support URL.
  - privacy policy.
  - account deletion URL/process.
  - app review notes.
- Use store-safe language:
  - “connect to your self-hosted Lit Ledger server.”
  - “manage and read from libraries you control.”
  - “open-protocol library client.”
  - Avoid “share our library with friends” as a public value prop.
- Add compliance workflows:
  - account deletion.
  - data export.
  - abuse/reporting posture if user-generated uploads are exposed.
  - operator-controlled sharing policy.
- Add release gates:
  - HTTPS production server.
  - auth/session revocation.
  - private data deletion.
  - upload safety.
  - no public unauthenticated media access.
  - app privacy manifest where required.
- Add EAS Submit only after release gates are satisfied.

### Acceptance Criteria

- App can be submitted with accurate privacy details.
- A user can delete/export their account data.
- Store copy does not imply unauthorized content distribution.
- Public API surfaces are versioned and documented.

### Tests

- Account deletion tests.
- Privacy/export tests.
- Release checklist CI gate.
- App build/submission dry run.

## Cross-Cutting Requirements

### Security

- Authorization must be enforced in service/repository queries for all
  resource-scoped data.
- List/search endpoints must not fetch unauthorized rows and filter in memory.
- Download endpoints must check membership, asset cleanliness, and capability.
- Filesystem browsing must be admin-only and should be disabled or highly
  constrained in hosted/public deployments.
- Observability exports must be protected as admin-only.
- Invite tokens, integration tokens, and sessions must be revocable and audited.
- Logs must not expose secrets, raw tokens, filesystem paths to unauthorized
  clients, or private user content.

### Privacy

- Reading progress, reviews, ratings, recommendations, notifications, device
  tokens, upload history, and preferences are user-owned private data.
- Account export and deletion must exist before public mobile release.
- User data should be scoped by library membership and profile privacy settings.

### Operations

- Every production deploy must have:
  - health checks.
  - rollback.
  - migration compatibility.
  - backup/restore path.
  - secret rotation path.
  - audit trail for admin/security events.
- AWS production must avoid Docker socket control from the app.
- Calibre/Ollama auto-hosting remains local/dev until explicitly redesigned as
  separate production workers/services.

### Product Positioning

- Family/friend access is invite-based, scoped, and operator-controlled.
- Public mobile positioning is self-hosted/open-protocol client.
- Upload wording should be “upload personal library files to your own server.”
- Avoid marketplace, public sharing, or redistribution framing.

## Global Test Matrix

### Backend

- Dual SQLite/Postgres repository tests.
- Dual SQLite/Postgres migration tests.
- Authn/authz middleware tests.
- Service-level authorization tests.
- Route classification contract tests.
- Leakage tests for list/search/detail/download/progress/notifications.
- Invite/session/token revocation tests.
- Audit-log tests.

### Storage

- Local provider conformance.
- S3 provider conformance.
- Multipart lifecycle tests.
- Failed upload cleanup.
- Hash verification.
- Range reads.
- MIME/type validation.
- Quarantine enforcement.
- Download authorization.

### API Contracts

- Documented OpenAPI route registration.
- Generated client freshness.
- Generated client compile tests.
- Backward compatibility checks for public/mobile/plugin APIs.

### Web

- Invite redemption.
- Login/logout.
- Library membership UX.
- Upload lifecycle.
- Variant display.
- Progress/reviews/ratings per user.
- Admin membership/source/storage screens.

### Mobile

- Expo config validation.
- Typecheck/lint/unit tests.
- Auth with PKCE.
- Secure storage.
- Invite redemption.
- Library browse/search.
- Book detail.
- Progress sync.
- Push registration.
- Download/open-in-reader.
- Offline queue once implemented.

### Deployment

- IaC validation.
- Staging deploy smoke test.
- Health check and rollback test.
- Migration compatibility test.
- Restore drill.
- Trusted proxy/TLS/header tests.

## End-State Acceptance Criteria

- An instance admin can deploy Lit Ledger to AWS through CI/CD with TLS,
  Postgres, S3, secrets, monitoring, backup, and rollback.
- An admin can invite a trusted user to a library with a scoped role.
- The invited user can sign in through OIDC from web or mobile.
- The user can browse/search only authorized libraries.
- The user can download/open only clean authorized assets.
- The user can maintain private reading progress, ratings, reviews, and
  recommendations.
- A contributor can upload personal library files; files remain invisible until
  clean processing completes.
- Multiple variants of the same work can coexist without duplicating the
  canonical book unnecessarily.
- OPDS and progress-sync integrations work with scoped revocable tokens.
- Web and mobile clients share generated API contracts from the monorepo.
- Public app-store language and compliance workflows are ready for review.

## Implementation Notes

- Do not implement mobile-only APIs outside OpenAPI.
- Do not expose an endpoint publicly before it has authz matrix tests.
- Do not add storage behavior without local and S3 conformance coverage.
- Do not add schema changes without Postgres and SQLite migration consideration.
- Do not use raw email as a durable identity key.
- Do not expose unscanned uploads through any user-facing surface.
- Do not make Docker socket access part of the AWS production architecture.
- Do not frame the mobile app as a way to redistribute someone else's private
  media collection.
