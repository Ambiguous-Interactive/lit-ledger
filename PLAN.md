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

| Area                   | Decision                                                                                                                              |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| Monorepo               | Keep backend, web, mobile apps, shared TypeScript packages, docs, and IaC in this repository.                                         |
| Mobile framework       | Expo / React Native, located at `apps/mobile`.                                                                                        |
| Shared API client      | Generate TypeScript clients from `docs/openapi.yaml` into `packages/api-client`.                                                      |
| Shared domain types    | Add `packages/domain` for TypeScript roles, enums, DTO helpers, feature flags, and client-safe constants.                             |
| Authentication         | OIDC account login with invite-based membership. Native/mobile auth uses authorization code with PKCE.                                |
| Identity key           | Store OIDC issuer + subject as the stable identity. Email is mutable profile/contact metadata.                                        |
| Sharing model          | Libraries are the root shareable resource. Collections are optional groupings inside libraries.                                       |
| Access model           | Membership roles: instance admin, library admin, contributor, reader, revoked.                                                        |
| Production DB          | Postgres on AWS RDS. SQLite can remain local/single-node only if parity tests stay green.                                             |
| Production storage     | S3 for media and backups on AWS; local filesystem provider for development/self-hosted single-node mode.                              |
| Production persistence | Production app runtime is disposable: no durable app state on host; durable records live in RDS and durable blobs/backups live in S3. |
| Deployment             | AWS low-cost EC2 bootstrap in `us-west-1` with private RDS Postgres, S3, SSM, Route53, Caddy, and optional ECS/Fargate/ALB scale-up.  |
| Upload safety          | Uploaded files must pass background validation/scanning before appearing anywhere user-visible.                                       |
| Ereader interop        | OPDS for catalog/download; separate progress-sync/plugin APIs for reader integrations.                                                |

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

## Current Milestone Progress

- [x] Make Dependabot dependency-image updates reproducible across every
      supervisor, Compose, Dockerfile, and operator-documentation anchor.
      `cmd/generate-dep-image-tags` now derives all pinned Calibre/Ollama tags
      from the supervisor defaults, with `make generate-dep-image-tags`, a
      byte-equality check, and agent-preflight/full-gate wiring. This closes
      the recurring drift described by issue #128.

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
- The Claude Design export under `design-system/` has not been fully accepted
  and migrated into production web/mobile UI.
- No complete visual regression gate exists for the canonical design system
  across web desktop, web mobile widths, and the Expo app.
- No monorepo mobile app.
- No complete AWS production infrastructure, RDS operational runbook, or
  S3-backed media/backup runtime.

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

Phase 6.5, Product UX and Design System Foundation, is a required bridge
between Phase 6 and Phase 7 so new upload, variant, OPDS, and mobile surfaces
land on stable UI patterns instead of expanding the legacy visual system.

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
- [x] Add OpenAPI generation scripts:
  - [x] Generate `packages/api-client`.
  - [x] Check generated client freshness locally.
  - [x] Compile generated client in CI.
  - [x] Fail CI when generated output is stale.
- [x] Add registration checks proving documented `docs/openapi.yaml` routes
      are wired into Echo.
- [x] Start moving web API calls toward `packages/api-client` for new surfaces.
      ✅ Added a focused `web/src/lib/auth-api.ts` adapter for the generated
      auth/session client (`bootstrapFirstAdmin`, `redeemInvitation`,
      `getAuthMe`, and `logout`) with explicit bearer-header handling. Existing
      legacy web API calls remain intentionally untouched.

### Public Interfaces

- `docs/openapi.yaml`: authoritative API contract.
- `packages/api-client`: generated TS client for web and mobile. ✅ Initial
  health/status client added; web now consumes the generated auth/session
  client through a focused adapter.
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
- Focused web auth/session adapter tests for generated-client request wiring,
  bearer headers, response unwrapping, and `ApiError` propagation. ✅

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
- [x] Add a fifteenth dual-DB repository contract slice. ✅
      `SourceConfigRepository` now routes every statement through the
      selected dialect (config CRUD, schedule CRUD, and the clock-skew
      clamp), uses portable `INSERT ... RETURNING id` for `Create`
      (replacing `LastInsertId`, which lib/pq does not support), binds
      `created_at` / `updated_at` / `last_run` / `next_run` as
      Go-formatted `YYYY-MM-DD HH:MM:SS` UTC strings so the stored TEXT
      is byte-identical to the Postgres baseline 027 column DEFAULT and
      remains `parseSQLiteTime`-parseable on read, and replaces the
      previous SQLite-only scalar
      `SET last_run = MAX(COALESCE(last_run, ''), ?)` clamp with a
      portable atomic `CASE WHEN existing.last_run IS NULL OR
existing.last_run < ? THEN ? ELSE existing.last_run END`
      self-referencing subquery (works on both dialects because the
      fixed-width TEXT layout makes lexicographic comparison equivalent
      to chronological comparison). The corresponding
      `source_configs.go SET last_run = MAX(COALESCE(last_run, ''), ?)`
      entry is REMOVED from `sqliteOnlyQueryAllowList`.
      `TestSourceConfigRepositoryContract` covers missing-row paths
      (`Get(0)`, `Get(unknown)`, `GetSchedule(unknown)`,
      `ClearSchedule(unknown)`, `Delete(unknown)`, `Update(unknown)` all
      returning `ErrNotFound`), `Create` validation (nil cfg, empty
      SourceID, empty Label all rejected with `cfg.ID == 0` post-error),
      `Create` happy path with empty-Settings → canonical `"{}"` sentinel
      round-trip and non-empty JSON round-trip, `CreatedAt` /
      `UpdatedAt` populated within 1s of the wall clock and equal on
      first write, `UNIQUE(source_id, label)` collision returning an
      error with `collider.ID == 0`, `Get` field-for-field round-trip,
      `List` ORDER BY `(source_id ASC, label ASC)` across two source_ids
      with set-membership isolation against a non-contract decoy row,
      `ListBySource` ORDER BY `label ASC` with source-id filter
      correctness, `Update` happy path using a deterministic past-
      `created_at`/`updated_at` injector (`forceSourceConfigTimestamps`)
      so the post-Update `UpdatedAt.After(CreatedAt)` assertion cannot
      silently regress when Create and Update fall in the same second,
      `Update` validation (nil cfg, ID=0), `SetSchedule` insert path
      with `LastRun == NextRun == nil` on fresh row, `SetSchedule` empty
      cron rejected, `SetSchedule` upsert preserving `last_run` across
      cron changes (pinning the `ON CONFLICT(config_id) DO UPDATE SET
cron = excluded.cron` contract), `UpdateScheduleRun` round-trip
      with nil and populated `nextRun`, a raw-SQL `CAST(last_run AS
TEXT)` probe pinning the on-disk `YYYY-MM-DD HH:MM:SS` UTC format
      so a regression to RFC3339 / fractional seconds / timezone-suffixed
      representation is caught immediately (the modernc SQLite driver
      auto-parses DATETIME affinity values into time.Time before Scan,
      so only the affinity-stripping CAST probe makes the actual stored
      bytes visible from Go), `UpdateScheduleRun` clock-skew clamp
      `t=100, t=50→clamp@100, t=200→advance` sequence, the
      `assertSourceConfigScheduleNextRunIsNULL` raw probe pinning the
      docstring contract that `next_run` is unconditionally written
      (including NULL on a skewed call with `nextRun=nil`) so a
      regression that conditionally wraps `next_run` in the same CASE
      WHEN would be caught immediately, `ListWithSchedules`
      set-membership isolation with one scheduled row and three
      unscheduled rows, `ClearSchedule` happy path and missing →
      `ErrNotFound`, `Delete` happy path and double-delete → `ErrNotFound`,
      and the FK CASCADE contract (schedule rows die with their parent
      config), all across SQLite locally and the CI-provisioned Postgres
      service.
- [x] Add a sixteenth dual-DB repository contract slice. ✅
      `UserRatingRepository` now routes every CRUD placeholder through
      the selected dialect (Create / Get / Update / Upsert / Delete /
      List), uses portable `INSERT ... RETURNING id` for `Create`
      (replacing `LastInsertId`, which lib/pq does not support), and
      collapses the previous double `models.Now()` in `Create` into a
      single shared `now` so `CreatedAt == UpdatedAt` on first write
      across both dialects. `TestUserRatingRepositoryContract` covers
      `GetByBookID(missing)` / `Delete(missing)` / `Update(missing)`
      returning `ErrNotFound`, `Create` happy path with id + model
      population and `CreatedAt == UpdatedAt` within 1s of wall clock,
      `UNIQUE(book_id)` collision on `Create` returning an error with
      `collider.ID == 0` (pinning the "Create is not an upsert"
      contract), `Update` happy path using a deterministic past
      `created_at` / `updated_at` raw injector
      (`forceUserRatingTimestamps`) so the post-Update
      `UpdatedAt.After(CreatedAt)` assertion cannot silently regress,
      `Upsert` first-call insertion plus a second-call update that
      preserves `id` and `book_id` per the `ON CONFLICT DO UPDATE` SET
      list, `List` baseline-delta total against a non-contract decoy
      with `ORDER BY created_at DESC` exercised via the deterministic
      injector, offset + limit clamp coverage for negative limit /
      negative offset / limit > 1000, `Delete` happy path plus
      double-delete returning `ErrNotFound`, and `CHECK(rating >= 1
AND rating <= 5)` rejection of `Rating=0` and `Rating=6` Creates
      (exact error text intentionally not pinned because driver
      wrappers differ), all across SQLite locally and the CI-provisioned
      Postgres service.
- [x] Add a seventeenth dual-DB repository contract slice. ✅
      `UserReviewRepository` now routes every CRUD placeholder through
      the selected dialect, uses portable `INSERT ... RETURNING id`
      for `Create`, and shares a single `now` across `CreatedAt` /
      `UpdatedAt` on first write so the timestamps round-trip equal
      byte-for-byte. `TestUserReviewRepositoryContract` covers
      `GetByBookID(missing)` / `Delete(missing)` / `Update(missing)`
      returning `ErrNotFound`, `Create` happy path with both
      `ContainsSpoilers=true` and `ContainsSpoilers=false` rows
      including a raw-SQL on-disk probe
      (`assertUserReviewContainsSpoilersOnDisk`) that scans
      `contains_spoilers` as `int64` so a regression to a text-shaped
      `'true'`/`'false'` encoding would be caught immediately (the Go
      read path normalizes `!= 0` and would still hand callers a bool),
      long review text (4 KiB) round-trip, empty review text round-
      trip (`review_text TEXT NOT NULL` accepts `""` on both dialects),
      `Create` rejecting a duplicate `book_id` with `collider.ID == 0`,
      `Update` happy path that flips `ContainsSpoilers` from true →
      false via a deterministic past-`created_at` injector
      (`forceUserReviewTimestamps`) and the raw probe pinning the new
      on-disk 0 byte, `List` baseline-delta total + `ORDER BY
created_at DESC` with deterministic timestamps across three
      forced rows, offset + limit clamp coverage, and `Delete` happy
      path plus double-delete returning `ErrNotFound`, all across
      SQLite locally and the CI-provisioned Postgres service.
- [x] Add an eighteenth dual-DB repository contract slice. ✅
      `ReadingStatusRepository` now routes every statement through the
      selected dialect (Upsert / Get / Delete / ListByStatus / List /
      CountByStatus). The repository has no `Create` method — Upsert
      is the only write path — and `TestReadingStatusRepositoryContract`
      pins the documented auto-set rules and `COALESCE` preservation
      contract: `Upsert` with `status="want_to_read"` and nil
      `StartedAt` / `FinishedAt` leaves both columns SQL NULL on disk
      (verified by raw probes `assertReadingStatusStartedAtIsNULL` /
      `assertReadingStatusFinishedAtIsNULL`, shaped as `CASE WHEN col
IS NULL THEN 1 ELSE 0 END` so both dialects return a portable
      integer because SQLite's `(col IS NULL)` is integer but Postgres
      is boolean — the CASE normalizes), `status="reading"` auto-sets
      `StartedAt`, `status="read"` and `status="abandoned"` auto-set
      `FinishedAt`, a caller-provided non-nil `StartedAt` wins over
      the auto-set because the implementation only auto-sets `if
status.StartedAt == nil`, the full transition matrix `reading →
read` (pre-transition `started_at` preserved via
      `forceReadingStatusStartedAt` and exact-equality re-fetch),
      `abandoned → reading` (explicit non-nil `StartedAt` wins over
      auto-set), `want_to_read → reading` (pre-transition NULL
      `started_at` verified by raw probe, post-transition auto-set
      verified by wall-clock proximity), and `reading → abandoned`
      (auto-set `finished_at` + `COALESCE`-preserved auto-set
      `started_at` captured via re-fetch and asserted exact-equal on
      the second Upsert), all routed through
      `COALESCE(excluded.started_at, reading_status.started_at)` so a
      regression that overwrites a populated column with the new row's
      NULL would be caught. `ListByStatus("reading", ...)` baseline-
      delta total with set-membership isolation against a
      `status="want_to_read"` decoy that must NOT leak into the
      `reading` filter, deterministic DESC ordering across two contract
      rows pinned via `forceReadingStatusUpdatedAt`, a positive
      assertion that `bookWantID` is surfaced after the
      `want_to_read → reading` transition, `List` baseline-delta total + deterministic DESC ordering across three forced contract rows
      that DOES include the decoy, offset + limit clamp coverage on
      both,
      `CountByStatus` baseline-delta accounting across the mixed-status
      contract after the `want_to_read → reading` and `reading →
abandoned` transition exercises (`want_to_read`:+0,
      `reading`:+2, `read`:+2, `abandoned`:+1; the `want_to_read`
      delta is intentionally 0 because `bookWantID` transitions out
      while the decoy stays in baseline), `Delete(missing)` returning
      `ErrNotFound`, and CHECK rejection of `status="invalid_status"`
      (exact error text not pinned), all across SQLite locally and the
      CI-provisioned Postgres service.
- [x] Add a nineteenth dual-DB repository contract slice. ✅
      `PersonalRecommendationRepository` now routes every CRUD placeholder
      through the selected dialect (Create / GetByID / ListByBookID /
      ListByContactID / Delete) and uses portable `INSERT ... RETURNING
id` for `Create` (replacing `LastInsertId`, which lib/pq does not
      support). `TestPersonalRecommendationRepositoryContract` covers
      `GetByID(missing)` / `Delete(missing)` returning `ErrNotFound`,
      `Create` happy path with `CreatedAt` populated within 1s of wall
      clock and `rec.ID == returned id`, `Note=""` → `nullString` →
      SQL NULL on disk pinned by raw probes
      (`assertPersonalRecommendationNoteIsNull` /
      `assertPersonalRecommendationNoteNotNull`) so both branches of
      the empty-vs-stored write are caught (the Go read path would
      resolve NULL into `""` via `sql.NullString` and miss a regression
      either way), `UNIQUE(book_id, contact_id)` collision on `Create`
      returning an error with `collider.ID == 0` pinning the
      "Create is not an upsert" contract, `ListByBookID` and
      `ListByContactID` `ORDER BY created_at DESC` exercised via a
      deterministic `forcePersonalRecommendationCreatedAt` injector
      across four named-constant millisecond values (alpha-one /
      alpha-two / beta / gamma) with re-fetch verification that the
      forced on-disk timestamp survives the read path, set-membership
      isolation against a non-contract decoy rooted on a contract-titled
      book + contract-prefixed contact that must survive every contract
      `Delete`, `ListByBookID(missing)` / `ListByContactID(missing)`
      returning empty slice + nil error, `ListByBookID` singleton scope
      pinning that the WHERE targets `book_id` (not `contact_id`),
      `Delete` happy path plus double-delete returning `ErrNotFound`,
      and positive survivor re-assertions after `Delete(gamma)`, all
      across SQLite locally and the CI-provisioned Postgres service.
- [x] Add a twentieth dual-DB repository contract slice. ✅
      `RecommendationCacheRepository` now routes every CRUD placeholder
      through the selected dialect (Upsert / ListByBookID / ListBySource /
      DeleteByBookID / DeleteBySource / DeleteOlderThan). The repository
      has no `Create` method (Upsert is the only write path) and the
      `Upsert` SQL never relied on `LastInsertId`, so no `RETURNING id`
      swap was needed; the `ON CONFLICT(book_id, recommended_title,
  source) DO UPDATE SET ...` clause is portable across both
      dialects. `TestRecommendationCacheRepositoryContract` covers
      `Upsert` first-call insertion with non-empty
      `RecommendedAuthor` + `Reason` plus the documented "repo overwrites caller-provided
      `FetchedAt` with `models.Now()`" rule asserted within 1s of wall
      clock against a deliberately stale caller value, three more
      first-call inserts that pin both branches of `nullString` on
      `recommended_author` and `reason` via raw probes
      (`assertRecommendationCacheRecommendedAuthorIsNull` /
      `...NotNull`, `assertRecommendationCacheReasonIsNull` /
      `...NotNull`), `Upsert` second-call update on the same
      `(book_id, recommended_title, source)` tuple preserving `id`
      and refreshing `RecommendedAuthor` / `Score` / `Reason` /
      `FetchedAt` per the SET-list (id invariant verified by re-fetch
      via `findCacheEntryByTitle`), `ListByBookID` `ORDER BY score
DESC` with three contract rows on the Alpha book whose scores
      strictly differ, `ListBySource` `ORDER BY fetched_at DESC` pinned
      by a deterministic `forceRecommendationCacheFetchedAt` injector
      across four named-constant strictly-ascending millisecond values
      (alpha-OL-1 / alpha-OL-2 / alpha-GB / beta) so the DESC ordering
      is unambiguous, offset + limit clamp coverage on both
      `ListByBookID` and `ListBySource` (negative limit → 20, limit >
      1000 → 1000, negative offset → 0), `ListByBookID(missing)` /
      `ListBySource(missing)` returning empty page + total=0,
      `DeleteBySource` removing only the matching source's rows with
      positive survivor re-fetch on Alpha-OL + Beta + decoy,
      `DeleteOlderThan(cutoff between alpha-OL-1 and alpha-OL-2)`
      returning `affected=1` and a post-delete survivor scan asserting
      every remaining row has `fetched_at >= cutoff`,
      `DeleteOlderThan(ancient cutoff)` returning `affected=0`,
      `DeleteByBookID` happy path leaving the other contract book and
      decoy intact, and the documented zero-rows-affected behavior of
      `DeleteByBookID(missing)` / `DeleteBySource(missing)` (no
      `ErrNotFound`). The decoy is rooted on a contract-titled book +
      non-contract source and its `fetched_at` is forced via
      `forceRecommendationCacheFetchedAt` to a deterministic-far-future
      millis (`1_800_000_000_000`) so it survives every contract
      `DeleteOlderThan` regardless of wall-clock skew, all across
      SQLite locally and the CI-provisioned Postgres service.
- [x] Add a twenty-first dual-DB repository contract slice. ✅
      `BackupRepository` now routes every CRUD placeholder through the
      selected dialect (Create / Update / GetByID / List count + page /
      Delete) and uses portable `INSERT ... RETURNING id` for `Create`
      (replacing `LastInsertId`, which `lib/pq` does not support). The
      `Status` validation switch, the `nullUnixTimePtr` / `nullString`
      wrapping, the `Reader()` read-only transaction in `List`, and the
      `ErrNotFound` wrapping on `Update` / `Delete` are preserved
      verbatim. `TestBackupRepositoryContract` covers `GetByID(-1)`
      returning `ErrNotFound`, `Create(nil)` rejected with id=0,
      `Create` with a disallowed `Status` rejected with id=0 plus a
      DB-level `SELECT COUNT(*) FROM backup_history WHERE filename = ?`
      probe that pins zero rows leaked (catches a regression that moved
      the validation switch below the INSERT), empty-`Status` auto-correction to
      `BackupStatusRunning` round-tripped through `GetByID`, three
      contract rows with strictly-descending `started_at` derived from
      `minBackupStartedAtMillis(database) - 1, -2, -3` so contract rows
      sort AFTER pre-existing rows under `ORDER BY started_at DESC`
      (making `offset = baselineTotal` land on the contract page) and
      so DESC yields `third > second > first` even after Update bumps
      `second.StartedAt = secondStartedAt + 1`, the
      `minBackupStartedAtMillis` helper scanning into `sql.NullInt64`
      and failing explicitly when `!Valid` so the empty-table branch
      surfaces a clear error instead of an opaque scan-failure,
      `assertBackupFields` covering every `BackupRecord` field
      including pointer-nilness + millis-equality on `CompletedAt`,
      paired raw probes `assertBackupColumnIsNull` /
      `assertBackupColumnIsNotNull` shaped as
      `SELECT CASE WHEN <col> IS NULL THEN 1 ELSE 0 END FROM backup_history WHERE id = ?`
      so SQLite (integer) and Postgres (boolean→int via CASE) both
      return a portable integer (`sql.NullString.String == ""` would
      otherwise normalize a regression to `""` away in the Go read
      path) — both branches exercised: IS NULL on the freshly-created
      empty-fields row, IS NOT NULL on the populated row after the
      happy-path `Update` sets `CompletedAt` non-nil, `ErrorMessage`,
      and `Notes`, then IS NULL again after a second `Update` clears
      all three back to nullables, `Update(missing)` returning
      `ErrNotFound` via `errors.Is`, two-page pagination with
      `total == baselineTotal + 3` on both pages and the documented
      DESC ordering across pages, clamp coverage with
      `List(ctx, -1, -1)` asserting `len(clamped) == baselineTotal + 3`
      (negative limit clamps to 20, negative offset clamps to 0) and
      `List(ctx, 5000, 0)` asserting `len(upperPage) == baselineTotal + 3`
      and `len(upperPage) <= 1000` (clamp intent pinned even if the
      table grows), `Delete` happy path plus double-delete returning
      `ErrNotFound`, all across SQLite locally and the CI-provisioned
      Postgres service.
- [x] Add a twenty-second dual-DB repository contract slice. ✅
      `MetadataRepository` now routes every CRUD placeholder through
      the selected dialect (`CreateSource` / `GetSourcesByBookID` /
      `DeleteSourcesByBookID` / `ReplaceSourcesByBookID` inner DELETE
      AND prepared INSERT / `GetIdentifiersByBookID` /
      `CreateIdentifier` / `GetIdentifierByTypeAndValue`) and uses
      portable `INSERT ... RETURNING id` for both `CreateSource` and
      `CreateIdentifier` (replacing `LastInsertId`, which `lib/pq` does
      not support). The `nullString` wrapping on `ExternalID` and
      `RawData`, the transaction semantics in `ReplaceSourcesByBookID`
      (Begin → defer Rollback → DELETE → Prepare → defer Close → loop
      Exec → Commit), and all error wrapping are preserved. The
      production `ReplaceSourcesByBookID` now gates
      `tx.PrepareContext`, the loop body, and `defer stmt.Close()`
      behind `if len(sources) > 0` so the empty-slice path (which must
      still run the inner DELETE + Commit unconditionally) does not
      waste a prepare. `TestMetadataRepositoryContract` covers, via a
      `books`-rooted cleanup helper that relies on `ON DELETE CASCADE`
      to take dependent rows out: `MetadataSource` lifecycle —
      `GetSourcesByBookID(missingBookID = -1)` returning empty slice +
      nil error, `CreateSource` happy path with populated `ExternalID`
      / `RawData` plus paired raw probes
      `assertMetadataSourceExternalIDIsNULL` /
      `...NotNULL` and `assertMetadataSourceRawDataIsNULL` /
      `...NotNULL` shaped as
      `SELECT CASE WHEN <col> IS NULL THEN 1 ELSE 0 END FROM metadata_sources WHERE id = ?`
      (dialect-portable integer return; the Go read path normalizes
      NULL into `""` via `sql.NullString` so only the raw probe
      catches a regression that wrote "" instead of NULL),
      `CreateSource` with empty `ExternalID` AND empty `RawData`
      writing SQL NULL on disk per `nullString("") = nil` (pinned by
      both IS NULL probes plus `nullable.ID == nullableID` after
      `RETURNING id`), `GetSourcesByBookID(alpha)` returning sources
      ordered by `id` ASC with strictly-ascending ids, cross-book
      isolation against a `beta` contact (an `isbndb` source on beta
      must not leak into alpha's read), duplicate `Source` allowed on
      the same `book_id` with different `ExternalID`s (no UNIQUE
      constraint on `metadata_sources`), `ReplaceSourcesByBookID`
      happy path replacing 3 alpha sources with 3 new entries — one of
      which has empty `ExternalID` AND empty `RawData` so the
      prepared-loop `nullString` wiring is pinned by raw NULL probes
      on disk (a regression that dropped `nullString` from the loop
      body would write "" instead and pass any Go-level field
      comparison), `assertMetadataSourceFields` called on EVERY
      replacement row so `ExternalID`, `RawData`, and `FetchedAt` are
      also pinned (not just `Source`), beta's row untouched after the
      replace, empty-slice `ReplaceSourcesByBookID(alpha, [])`
      deletes all of alpha's sources and re-fetch returns empty + nil
      error with beta still intact, empty-prior + non-empty-new
      Replace path exercised (insert-only path) by replacing a known-empty
      alpha with a 2-row slice, asserting field-equality on every
      row, then collapsing alpha back to empty before the rollback
      test — pins that a regression that conditionally skipped the
      inner DELETE on empty-prior or skipped the prepared insert
      block on empty-new would be caught,
      `ReplaceSourcesByBookID` transaction-rollback contract with a
      seeded `isbndb` row in alpha + a 2-element slice containing a
      valid `google` entry and a CHECK-violating `not_in_check`
      entry: expects non-nil error, then re-fetches alpha and
      asserts `len == 1 && Source == "isbndb" && ExternalID == "seed"`
      survives (proves the inner DELETE + the valid INSERT both
      rolled back), then re-fetches beta and asserts
      `len == 1 && Source == "manual" && ExternalID == "beta-ext"`
      survives (pins the cross-book contract on the failure path so
      a regression that DELETEd from a wider scope and rolled back
      would still be caught), `DeleteSourcesByBookID(alpha)` happy
      path pre-seeds alpha with `>= 2` rows and asserts the
      pre-condition count (pins that Delete actually wiped multiple
      rows, not zero), `DeleteSourcesByBookID(missingBookID = -1)`
      returning nil error per the documented no-`ErrNotFound`
      behavior; `Identifier` lifecycle —
      `GetIdentifierByTypeAndValue("isbn13", metadataContractMissingIdentifierValue)`
      returning `nil, ErrNotFound`,
      `GetIdentifiersByBookID(missingBookID = -1)` returning empty
      slice + nil error, `CreateIdentifier` happy path with
      `ident.ID == returnedID` for `identAlpha`, `identBeta`,
      `identBetaSameValue`, and `identAlphaSameValue`,
      `CreateIdentifier` rejecting a duplicate `(book_id, type, value)`
      UNIQUE collision with `collider.ID == 0` pinning the
      "Create is not an upsert" contract, same `value` accepted on a
      different `book_id` (UNIQUE is composite, not `(type, value)`),
      `GetIdentifierByTypeAndValue` correctly returning each book's
      row when alpha and beta have different values for the same type
      (deterministic lookup via distinct values), and
      `GetIdentifiersByBookID(alpha)` ordered by id ASC with full
      field round-trip via `assertIdentifierFields`; plus an explicit
      CASCADE sub-test that creates a fresh `cascade` book with one
      source + one identifier, sanity-checks both child reads, runs
      a dialect-routed `DELETE FROM books WHERE id = ?`, and re-asserts
      both `GetSourcesByBookID(cascadeID)` and
      `GetIdentifiersByBookID(cascadeID)` return empty slices —
      pinning that `ON DELETE CASCADE` actually fires for both child
      tables on both dialects, all across SQLite locally and the
      CI-provisioned Postgres service.
- [x] Add a twenty-third dual-DB repository contract slice. ✅
      `SyncRepository` now routes every CRUD placeholder through the
      selected dialect (`CreateConfig` / `GetConfig` / `ListConfigs` /
      `UpdateConfig` / `DeleteConfig` / `CreateEvent` / `UpdateEvent` /
      `GetEvent` / `ListEvents` count + page) and uses portable
      `INSERT ... RETURNING id` for both `CreateConfig` and `CreateEvent`
      (replacing `LastInsertId`, which `lib/pq` does not support). The
      `CompletedAt *UnixTime` binding now flows through
      `nullUnixTimePtr(evt.CompletedAt)` on both `CreateEvent` and
      `UpdateEvent` so a nil pointer never crashes under `lib/pq`'s
      value-coercion path. `TestSyncRepositoryContract` covers
      `GetConfig(missing)` / `GetEvent(missing)` / `UpdateConfig(missing)`
      / `UpdateEvent(missing)` / `DeleteConfig(missing)` returning
      `ErrNotFound`, `CreateConfig` happy path with paired raw probes
      `assertSyncConfigColumnIsNull` / `...IsNotNull` shaped as
      `SELECT CASE WHEN <col> IS NULL THEN 1 ELSE 0 END FROM ebook_sync_configs WHERE id = ?`
      (dialect-portable integer return; the Go read path normalizes
      NULL into `""` via `sql.NullString`, so only the raw probe
      catches a regression that wrote `""` instead of NULL) on
      `folder_path` and `webhook_secret` — both branches exercised,
      raw `is_active` BIGINT 0/1 probe scanning into int64 with both
      branches pinned, `CreateConfig` preserve-when-non-zero contract
      asserting that an explicit caller-supplied `CreatedAt`/`UpdatedAt`
      survives both the in-memory struct AND the read-back through
      `GetConfig`, `ListConfigs` baseline-delta total + `ORDER BY id`
      with set-membership isolation against a non-contract decoy that
      must survive every contract operation, `UpdateConfig` flip+clear
      +repopulate cycle (paired raw probes pinning both `NULL` and
      `NOT NULL` on disk after both directions), `forceSyncConfigUpdatedAt`
      deterministic past-`updated_at` injector so the post-Update
      `UpdatedAt.After(pre)` assertion cannot silently pass when Create
      and Update fall in the same wall-clock millisecond, explicit
      `CreatedAt` preservation across Update verified by re-fetch (a
      regression that added `created_at = ?` to the UPDATE SET list
      would be caught immediately); `CreateEvent` happy path with
      `nullUnixTimePtr` / `nullString` pinning on `config_id`,
      `book_id`, `file_path`, `error_message`, `completed_at` via paired
      `IS NULL` / `IS NOT NULL` raw probes — both branches exercised,
      `CreateEvent` with empty `Status` ("") writing `""` on disk via
      raw status probe (the schema's `DEFAULT 'pending'` does NOT fire
      because Go binds the empty string explicitly; the contract is
      pinned), `UpdateEvent` populate+clear cycle with both directions
      probed, `ListEvents(configID=0)` baseline-delta total +
      deterministic `forceSyncEventCreatedAt` past-`created_at` injector
      eliminating the same-ms-Create race that would otherwise let DESC
      ordering pass non-deterministically, `ListEvents(configID=fullID)`
      filter correctness with cross-config and cross-event isolation
      against a second contract config + event under a non-contract
      config (the decoy lives under `decoyCfgID` whose name is NOT
      prefixed by `syncContractConfigNamePrefix`, so it stays out of
      the contract config's `ListEvents` page),
      `ListEvents(missing configID)` returning empty page + total=0,
      offset+limit clamp coverage (negative limit → 20, negative offset
      → 0, limit > 1000 → 1000) with `len <= 1000 AND len == total`
      pinned for the upper clamp, and a two-page traversal at
      `(0, 2, 1)` and `(0, 2, 3)` that pins the documented `LIMIT ? OFFSET ?`
      argument order — a regression that swapped LIMIT/OFFSET binding
      would return wrong rows on the second page. `ON DELETE SET NULL`
      pinned for BOTH `config_id` (create event with config FK, delete
      the config, re-fetch event, assert `evt.ConfigID == nil`) and
      `book_id` (create event with book FK, delete the book, re-fetch
      event, assert `evt.BookID == nil`), all across SQLite locally and
      the CI-provisioned Postgres service.
- [x] Add a twenty-fourth dual-DB repository contract slice. ✅
      `MegaBackupRepository` now routes every CRUD placeholder through
      the selected dialect (`CreateHistory` / `UpdateHistory` /
      `GetHistory` / `ListHistory` count + page / `DeleteHistory` /
      `CreateManifestEntry` / `CreateManifestEntries` prepared bulk
      insert with SQL rewritten BEFORE `tx.PrepareContext` /
      `GetManifestEntries` / `GetLatestManifest`) and uses portable
      `INSERT ... RETURNING id` for both `CreateHistory` and
      `CreateManifestEntry` (replacing `LastInsertId`, which `lib/pq`
      does not support). `nullUnixTimePtr(record.CompletedAt)` is
      preserved on both `CreateHistory` and `UpdateHistory`; the NOT
      NULL DEFAULT '' columns (`verification_status` /
      `verification_details` / `error_message` / `sha256_hash`) are
      bound as plain strings and NOT wrapped in `nullString` because
      they are not nullable on either dialect. `TestMegaBackupRepositoryContract`
      covers `GetHistory(-1)` / `UpdateHistory(missing)` /
      `DeleteHistory(missing)` returning `ErrNotFound` via `errors.Is`,
      `GetLatestManifest` on an empty DB returning `(nil, nil)`,
      `CreateHistory` round-tripping `MetadataDBBackedUp=true` and
      `=false` (raw int64 probe `assertMegaBackupMetadataDBBackedUpOnDisk`
      pinning the on-disk 0/1 encoding for both branches), `CreateHistory`
      with nil `CompletedAt` writing SQL NULL on disk via paired raw
      probes `assertMegaBackupCompletedAtIsNull` /
      `assertMegaBackupCompletedAtIsNotNull` shaped as
      `SELECT CASE WHEN completed_at IS NULL THEN 1 ELSE 0 END FROM mega_backup_history WHERE id = ?`,
      `CreateHistory` with empty `Status` ("") writing `""` on disk via
      raw status probe (the schema's `DEFAULT 'pending'` does NOT fire),
      `GetHistory` field-for-field round-trip via
      `assertMegaBackupHistoryFields`, `ListHistory` baseline-delta
      total + `ORDER BY started_at DESC` across three contract rows
      whose `started_at` is derived from
      `minMegaBackupStartedAtMillis(database) - 1, -2, -3` so contract
      rows sort AFTER pre-existing rows (the helper scans into
      `sql.NullInt64` and fails explicitly when `!Valid` so the
      empty-table branch surfaces a clear error rather than an opaque
      scan failure), two-page pagination with `total == baselineTotal + 3`
      on both pages and pinned per-page IDs, clamp coverage on both
      ends asserting full row count is returned (`(-1, -1)` clamps
      `len == min(20, total)`, `(5000, 0)` clamps `len <= 1000` AND
      `len == total`), `UpdateHistory` three-stage cycle —
      populate-and-flip-`MetadataDBBackedUp`-false (full
      `assertMegaBackupHistoryFields` round-trip), clear `CompletedAt`
      back to nil (full `assertMegaBackupHistoryFields` round-trip
      covering the IS NULL branch + every other column to catch a
      regression in column-binding order on the second Update),
      flip-`MetadataDBBackedUp`-back-true (full
      `assertMegaBackupHistoryFields` round-trip plus raw int64 probe
      pinning the Update path's 0→1 encoding — a regression that broke
      bool→int64 only on the Update flip-up path would be caught here),
      `DeleteHistory` happy path + double-delete returning `ErrNotFound`
      via `errors.Is`, `CreateManifestEntry` single-entry happy path,
      `CreateManifestEntries` empty-slice (`nil` and `[]{}`) → nil
      error and no rows, `CreateManifestEntries` 3-entry batch inserted
      in deliberately OUT-OF-SORT order (`c.epub`, `a.epub`, `b.pdf`)
      so the `ORDER BY relative_path` ASC contract is actually exercised
      (insertion order ≠ natural sort order), transaction rollback
      contract via `CreateManifestEntries(ctx, -999, [2 entries])` —
      FK violation on the shared `backupID = -999` rolls the whole
      transaction back; pre-seeded entry under a real parent survives
      unchanged, `GetManifestEntries(freshEmptyParentID)` returning
      empty slice + nil error against a freshly-allocated parent that
      has zero manifest children of its own (pinning the
      "valid but empty parent id" branch distinct from the
      "id that never existed" rollback re-probe), cross-backup
      isolation (manifest from backup A does not surface in
      `GetManifestEntries(B)`), an explicit CASCADE sub-test that
      creates a fresh parent + child, sanity-checks pre-delete, runs
      `DeleteHistory(parent)`, and re-asserts `GetManifestEntries(child)`
      returns empty (pinning `ON DELETE CASCADE` actually fires for
      `mega_backup_manifest` on both dialects), and a `GetLatestManifest`
      "latest completed" adversarial phase that creates three
      `status="completed"` parents with strictly-ascending `started_at`
      plus a `status="running"` parent with a NEWER `started_at` plus a
      `status="pending"` parent with an EVEN NEWER `started_at` — both
      adversarial parents have their own marker manifest entries — and
      asserts `GetLatestManifest` returns ONLY the third completed
      parent's marker (pinning the WHERE filter is strict equality to
      `'completed'`, not a negative `!= 'failed'` match), all across
      SQLite locally and the CI-provisioned Postgres service.
- [x] Add a twenty-fifth dual-DB repository contract slice. ✅
      `EnrichmentJobsRepository` now routes every CRUD placeholder
      through the selected dialect (`CreateJob` parent INSERT and the
      prepared bulk child INSERT, `MarkRunning`, `MarkBookProcessed`
      child + parent counter UPDATEs, `MarkJobCompleted`, `CancelJob`,
      `GetActiveJob`, `GetJob`, `ListJobs` count + page, `ListJobBooks`
      count + page, `ListPendingBookIDs`, `RepairOrphans` parent +
      finished-at-scoped child sweep, `MarkRemainingSkipped` child +
      parent UPDATEs, `statusOf`) and uses portable
      `INSERT ... RETURNING id` for `CreateJob` (replacing
      `LastInsertId`, which `lib/pq` does not support). The
      `CreateManifestEntries`-style prepared-statement bulk child
      INSERT routes its SQL through `RewritePlaceholders` BEFORE
      `tx.PrepareContext` (this slice is the harness's third
      prepared-statement contract after metadata's
      `ReplaceSourcesByBookID` and mega backup's
      `CreateManifestEntries`). `IsUniqueConstraintErr` is extended to
      recognize the Postgres `pgconn.PgError` SQLSTATE 23505 typed
      branch (with the substring fallback gated on the absence of a
      typed driver error) so the `CreateJob` `idx_enrichment_jobs_one_active`
      partial unique index path correctly returns `ErrDuplicate` on
      Postgres — the helper previously only recognized SQLite
      `SQLITE_CONSTRAINT_UNIQUE` (2067), silently breaking the
      single-active-job contract on Postgres. The new typed Postgres
      branch is unit-tested by `TestIsUniqueConstraintErrPostgresTyped`
      across nil, wrapped 23505 (via `errors.As`), three sibling
      23-class codes (23503 FK, 23514 CHECK, 23502 NOT NULL) that
      must NOT classify as unique, an adversarial worst case
      (typed 23503 whose Message embeds the unique-violation phrase —
      the typed-error-gated fallback prevents misclassification), the
      Postgres English substring fallback for un-typed drivers, two
      SQLite English fallback shapes, and two negative cases.
      `TestEnrichmentJobsRepositoryContract` covers missing-row paths
      (`GetJob(missing)` / `MarkRunning(missing)` /
      `MarkJobCompleted(missing, terminal)` /
      `CancelJob(missing)` all returning `ErrNotFound`,
      `MarkJobCompleted(missing, non-terminal)` returning the
      terminal-rejection error rather than `ErrNotFound` so the
      precedence of the terminal gate before `statusOf` is pinned,
      `GetActiveJob(empty)` returning `(nil, nil)`); `CreateJob`
      validation rejecting nil job / nil bookIDs / empty bookIDs /
      zero-or-negative bookIDs before any DB call, with a follow-up
      baseline-delta `ListJobs` total assertion proving the validation
      aborted BEFORE any row leaked; `CreateJob` happy path with caller-
      supplied `Status='running'` forced to `queued`, counters all
      zeroed, caller-supplied `CreatedAt` preserved when non-zero,
      `StartedAt` / `FinishedAt` / `LastError` forced to nil, paired
      raw probes `assertEnrichmentJobColumnIsNull` /
      `assertEnrichmentJobColumnIsNotNull` shaped as
      `SELECT CASE WHEN <col> IS NULL THEN 1 ELSE 0 END FROM enrichment_jobs WHERE id = ?`
      (dialect-portable integer return) pinning all five nullable
      columns (`started_at`, `finished_at`, `last_error`,
      `confidence_floor`, `merge_strategy`) on both populated and nil
      branches; default-clock branch populating `CreatedAt` within 1s
      of wall clock; nil `ConfidenceFloor` / nil `MergeStrategy` and
      empty-string `MergeStrategy` (`MergeStrategy: &""` → SQL NULL on
      disk per the `*MergeStrategy != ""` guard) writing SQL NULL on
      disk plus a `GetJob` round-trip pinning that NULL round-trips
      as `*MergeStrategy == nil` (not `&""`); `ConfidenceFloor=0.0`
      explicit round-trip with paired on-disk NOT-NULL probe AND
      `GetJob` round-trip confirming `*float64(0)` is non-NULL with
      value `0.0` (a regression that switched the CreateJob branch
      from `!= nil` to `> 0` would silently flip 0.0 to NULL — only
      this explicit zero case catches it); child-row count + atomicity
      across `len(bookIDs)` rows each at `status='pending'` with NULL
      `error` / NULL `processed_at` on disk; full state-transition
      matrix exercising `queued → running` (stamps `started_at` within
      1s of wall clock, verified by re-fetch),
      `queued → completed via MarkJobCompleted` rejected (must go
      through running first), `queued → failed` direct via
      `MarkJobCompleted` AND `queued → cancelled` direct via
      `CancelJob` both allowed by `legalTransition` (pinning the
      direct-to-terminal paths with raw `started_at IS NULL` probes
      confirming neither path stamps `started_at`), `running → failed`
      with non-nil `lastErr` (raw `last_error` NOT NULL probe),
      `running → failed` with empty-string `&""` `lastErr` AND nil
      `lastErr` (both leave `last_error` NULL on disk pinning the
      `errVal.Valid = false` branch in `MarkJobCompleted`),
      `running → completed` with non-nil `lastErr` (raw NOT NULL
      probe + `GetJob` round-trip confirming the in-memory model
      surfaces the wrap-up message), `running → cancelled` via
      `CancelJob`, `completed → running` rejected, `failed → cancelled`
      rejected, terminal-to-terminal rejected, same-state rejected,
      and a `MarkRunning` race-loss path via the `forceEnrichmentJobStatus`
      raw injector that flips a job to `running` out-of-band so
      `statusOf` sees `running` and `legalTransition(running, running)`
      rejects; `MarkBookProcessed` validation (invalid status, pending
      status rejected), happy-path `succeeded` with NULL `error` on
      disk + parent `processed_books+1, succeeded_books+1`, `failed`
      with non-empty `errStr` pinning child `error` NOT NULL + parent
      `processed_books+1, failed_books+1`, `skipped` with non-empty
      `errStr` pinning that skipped rows ALSO use the `error` column
      for the reason string AND that the parent `succeeded_books` /
      `failed_books` counters do NOT advance (only `processed_books`
      does), `failed` with empty `errStr` leaving `error` NULL on disk,
      no-op short-circuit on missing bookID (returns nil, no parent
      counter advance, no child row inserted), no-op short-circuit on
      missing jobID (the WHERE clause filter rejects, returns nil, no
      parent counter advance), no-op short-circuit on already-processed
      row (re-marking a `succeeded` row to `failed` returns nil with no
      parent counter advance because the WHERE `status='pending'`
      filter rejects); `MarkRemainingSkipped` single-pending row + bulk
      3-pending-row paths transitioning to `skipped` with `processed_at`
      NOT NULL on disk AND `error` STILL NULL on disk (the bulk UPDATE
      explicitly does NOT touch the `error` column), parent
      `processed_books` bumped by the affected count while
      `succeeded_books` / `failed_books` UNCHANGED, idempotent re-run
      on a fully-processed job returning 0 with no counter drift;
      `RepairOrphans` covering empty-running-set returning 0, single
      `running → failed` orphan with all pending children transitioning
      to `skipped` and the parent's `last_error` set to the documented
      `'interrupted by process restart'` string, `queuedSurvivor` and
      `completedSurvivor` companions UNTOUCHED by a second sweep that
      has nothing to repair, AND a child-sweep-scope contract that
      stands up a `forceEnrichmentJobStatus`-flipped `failed` job with a
      far-past `finished_at` (deliberately distinct from any plausible
      sweep wall-clock timestamp) and one pending child row, then runs
      `RepairOrphans` with a fresh `running` orphan in the same DB —
      the scope filter `WHERE status='failed' AND finished_at=?` MUST
      exclude the pre-existing failed job's pending child, which the
      contract pins explicitly (a regression that broadened the scope
      to `WHERE status='failed'` alone would sweep the legitimate prior-
      failure job's children into `skipped` and the test would catch it);
      `GetActiveJob` queued-then-running-then-terminal lifecycle;
      `ListJobs` baseline-delta total with deterministic descending
      `created_at` and `id` ordering via the
      `forceEnrichmentJobCreatedAt` deterministic
      far-future injector across three page jobs (so DESC ordering is
      race-free), two-page pagination with pinned per-page IDs, clamp
      coverage on both ends (negative limit → 20, negative offset → 0,
      oversized limit returns at most 1000 with `len == total` when
      total <= 1000); `ListJobBooks` ASC ordering exercised across an
      OUT-OF-SORT `[5003, 5001, 5002]` insertion that proves natural
      sort order is not coincidentally exercised by insertion order,
      two-page pagination with pinned per-page IDs, default-limit-50
      clamp coverage, and `ListJobBooks(missing jobID)` returning
      empty + total=0; `ListPendingBookIDs` ASC ordering + post-process
      disappearance (processing a book moves it out of pending) +
      missing-jobID empty path; and the single-active-job partial
      unique index path (migration 024) covering `CreateJob` while a
      queued job is active returning `ErrDuplicate` via
      `errors.Is(err, ErrDuplicate)`, the same path while a running job
      is active also returning `ErrDuplicate`, `ListJobs` baseline-delta
      total proving the failed insert did NOT leak a parent row, and a
      post-terminal `CreateJob` succeeding (proving the partial index
      allows multiple terminal rows). The non-contract decoy job is
      registered with an explicit per-id `t.Cleanup` IMMEDIATELY after
      `CreateJob` success, has its `Filter.TitleContains` set to a
      marker that DOES NOT match the `filter_json LIKE '%<marker>%'`
      cleanup filter, and is transitioned to `completed` BEFORE any
      contract row is inserted so it never trips the partial unique
      index, all across SQLite locally and the CI-provisioned Postgres
      service.
- [x] Add a twenty-sixth dual-DB repository contract slice. ✅
      `CalibreRepository` now routes its library, sync-log, book-mapping,
      digital-file, presence, tombstone, and schedule SQL through the
      selected dialect placeholder rewriter and uses portable
      `INSERT ... RETURNING id` for every row-creating path that
      previously depended on `LastInsertId` (`CreateLibrary`,
      `CreateSyncLog`, `CreateBookMapping`, `InsertDigitalFileForEdition`,
      `CreateBookPresence`, `BulkCreateBookPresence`, `CreateSchedule`,
      and `UpsertSchedule`). Tombstone monotonic `last_seen_at`
      updates now select `MAX(...)` for SQLite and `GREATEST(...)` for
      Postgres, and version aggregation selects SQLite
      `json_group_array(DISTINCT library_id)` or Postgres
      `json_agg(DISTINCT library_id ORDER BY library_id)::TEXT`.
      The two Calibre scalar-`MAX` allowlist debts are removed from
      `sqliteOnlyQueryAllowList`; the remaining JSON aggregate allowlist
      entry is now an explicit dialect-branch allowance, not open
      portability debt. `TestCalibreRepositoryContract` covers the
      full slice across SQLite locally and Postgres when
      `LIT_LEDGER_TEST_POSTGRES_DSN` is set, including nullable raw
      probes, prepared bulk presence inserts with rollback, tombstone
      monotonicity, overlap/version JSON parsing, schedule duplicate
      classification, and schedule tick nullable-state clearing.
- [x] Add a twenty-seventh dual-DB repository contract slice. ✅
      `BookRepository` now routes parameterized catalog CRUD, list,
      publisher/series upsert, dedupe lookup, relationship, work-key,
      cover-generation, and source/media update SQL through the dialect
      placeholder rewriter, uses portable `INSERT ... RETURNING id` for
      book creation, and keeps catalog search dialect-selected: SQLite
      continues to use the existing FTS5 `books_fts MATCH` branch while
      Postgres uses a `to_tsvector` plus `plainto_tsquery` expression
      covered by the baseline GIN index. The `books.go`
      `COLLATE NOCASE` allowlist debts are
      removed; the remaining `books_fts MATCH` allowlist entry is an
      intentional SQLite branch paired with the Postgres full-text branch.
      `TestBookRepositoryContract` covers the full slice across SQLite
      locally and Postgres when `LIT_LEDGER_TEST_POSTGRES_DSN` is set,
      including nullable field round-trips, case-insensitive language
      filtering and title ordering, category/tag/status/source/media
      filters, publisher/series upsert id preservation, transaction
      creation, relationship replacement, work-key lookup, native search,
      counts, source reattribution, media-type updates, cover-generation
      bumps, and missing-row behavior.
- [x] Retire the bulk-enrichment filter SQLite-only query debt. ✅
      `BookRepository.ListBookIDsForEnrichmentFilter` now routes both the
      explicit `BookIDs` path and dynamic filter path through the dialect
      placeholder rewriter, and replaces `COLLATE NOCASE` title/author
      substring matching with portable `LOWER(...) LIKE LOWER(?)`
      expressions. The two `books_enrichment_filter.go` allowlist debts were
      removed from `sqliteOnlyQueryAllowList`. The filter contract now runs
      through the reusable SQLite/Postgres repository harness and covers
      explicit ID placeholder rewriting, title/author case-insensitive
      matching, author join deduplication, source/author AND semantics,
      media-type filtering, and missing-description filtering.
- [ ] Add Postgres migrations for new platform resources as Phase 4-8 auth,
      membership, upload, asset, and variant schemas are introduced. ✅ Phase 6
      library/membership foundation is now present in SQLite migration
      `039_libraries.sql` and Postgres migration `043_libraries.sql`, including
      a default library row for existing single-library installs and legacy
      library-role invitations; upload, asset, variant, and later
      membership-enforcement schema remains future work.
- Add a repository/service contract test harness that runs against:
  - SQLite.
  - Postgres test container/service in CI.
    Initial author, tag, category, config, embedding, contact, push
    subscription, import history, device registration, notification, book
    format, recommendation, loan, edition, source config, user rating,
    user review, reading status, personal recommendation,
    recommendation cache, backup, metadata (metadata sources +
    identifiers), ebook sync (configs + events with ON DELETE SET NULL
    semantics), mega backup (history + manifest CASCADE
    children + `GetLatestManifest` `status='completed'` filter), and
    enrichment jobs (parent + per-book child rows with
    `ON DELETE CASCADE` children, server-side state-machine validation,
    single-active-job partial unique index from migration 024, and
    `RepairOrphans` finished-at-scoped child sweep), and Calibre
    integration tables (libraries, sync logs, mappings, digital files,
    presence, tombstones, overlap/version projections, and schedules), core
    book catalog behavior (books, publishers, series, relationships,
    filtering, search, counts, work keys, and source/media updates), and
    bulk-enrichment book filtering coverage exists
    through a reusable repository contract harness. CI now runs every current
    live dual-DB repository contract slice in the `postgres-migrations` job;
    repository search parity is backed by focused pagination-normalization
    and SQLite ORDER BY assertions plus the dual-DB behavior checks;
    service-layer parity remains open beyond the first live service contract:
    `TestNotificationServicePrincipalVisibilityServiceDBContract` now runs
    `NotificationService` principal visibility against SQLite locally and the
    CI-provisioned Postgres service.
- [x] Replace SQLite FTS5 assumptions with a Postgres-compatible search strategy:
  - [x] Use Postgres full-text search for core catalog search. ✅ Initial
        `BookRepository.Search` dialect branch added.
  - [x] Add trigram/fuzzy matching only where needed for dedupe/search quality.
        ✅ Implemented narrowly for dedupe quality: `BookRepository` now keeps
        exact work-key/ISBN/title-author precedence, then applies a
        high-confidence fuzzy title+author fallback only for dedupe. Postgres
        gets optional `pg_trgm` candidate prefilter/index support when
        available; SQLite keeps portable repository-side scoring. General
        catalog search ranking is intentionally unchanged.
- [x] Refactor repository SQL to use the dialect's placeholder rewriter
      (`AuthorRepository`, `TagRepository`, `CategoryRepository`,
      `ConfigRepository`, `EmbeddingRepository`, `ContactRepository`,
      `PushSubscriptionRepository`, `ImportHistoryRepository`,
      `DeviceRegistrationRepository`, `NotificationRepository`,
      `BookFormatRepository`, `RecommendationRepository`, `LoanRepository`,
      `EditionsRepository`, `SourceConfigRepository`, `UserRatingRepository`,
      `UserReviewRepository`, `ReadingStatusRepository`,
      `PersonalRecommendationRepository`, `RecommendationCacheRepository`,
      `BackupRepository`, `MetadataRepository`, `SyncRepository`,
      `MegaBackupRepository`, `EnrichmentJobsRepository`, `CalibreRepository`,
      `BookRepository`, and the bulk-enrichment filter helper in
      `books_enrichment_filter.go` are converted slices). ✅ Added
      `TestRepositorySQLCallPlaceholdersGoThroughDialectRewriter`, an AST
      contract that rejects direct `database/sql` query calls with raw bindable
      `?` placeholders unless the query argument is routed through
      `Dialect().RewritePlaceholders` or the approved repository `r.rewrite`
      helper. The detector covers direct literals, concatenated literals,
      package constants, local query variables in statement order, `+=`
      concatenation, `if`/`switch`/type-switch/select branch raw overrides, and
      `fmt.Sprintf` wrappers, and reuses the Postgres placeholder rewriter to
      avoid flagging literal `?` characters in SQL string bodies.
- [x] Route current `ON CONFLICT ... DO NOTHING` upserts through the dialect
      helper. ✅ Collection membership inserts, identity bootstrap join
      backfills, notification read/hidden-state inserts, recommendation
      dismissals, and edition source-format idempotent inserts now compose
      their conflict fragment with `Dialect().OnConflictDoNothing(...)`.
      `TestRepositorySQLDoNothingUpsertsUseDialectHelper` rejects future raw
      production `DO NOTHING` conflict literals.
- [x] Define and enforce the `ON CONFLICT ... DO UPDATE` helper policy for the
      remaining portable upsert clauses. ✅ Added
      `Dialect().OnConflictDoUpdate(target, updateClause)` as the canonical
      shared SQLite/Postgres upsert fragment helper, converted current
      production repository `DO UPDATE` upserts to compose through it
      (`ConfigRepository`, `EmbeddingRepository`, `LibraryMembershipRepository`,
      user ratings/reading status/preferences, recommendation cache, Calibre
      tombstones/schedules, publisher/series upserts, and source-config
      schedules), and extended the repository SQL AST contract with
      `TestRepositorySQLDoUpdateUpsertsUseDialectHelper`. The detector rejects
      future raw production `ON CONFLICT ... DO UPDATE SET` literals even when
      they are passed through placeholder rewriting, assembled by string
      concatenation, or sourced from cross-file package constants.
- Review remaining behavior for portability:
  - `STRICT` table assumptions.
  - Unique-null behavior.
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
  `TestSourceConfigRepositoryContract` extends the harness further:
  source config CRUD plus the related `source_config_schedules`
  CRUD, validation rejection on `Create` (nil cfg, empty SourceID,
  empty Label all reject with `cfg.ID == 0` post-error), empty-Settings
  → canonical `"{}"` sentinel round-trip and non-empty JSON round-trip,
  `CreatedAt` / `UpdatedAt` populated within 1s of the wall clock and
  equal on first write, `UNIQUE(source_id, label)` collision returning
  an error with `collider.ID == 0`, `Update` happy path using a
  deterministic past-`created_at`/`updated_at` raw injector
  (`forceSourceConfigTimestamps`) so the post-Update
  `UpdatedAt.After(CreatedAt)` assertion cannot silently regress when
  Create and Update fall in the same wall-clock second, `SetSchedule`
  upsert preserving `last_run` across cron changes (pinning the
  `ON CONFLICT(config_id) DO UPDATE SET cron = excluded.cron` contract),
  `UpdateScheduleRun` round-trip with nil and populated `nextRun`, a
  raw-SQL `CAST(last_run AS TEXT)` probe pinning the on-disk
  `YYYY-MM-DD HH:MM:SS` UTC format so a regression to RFC3339 /
  fractional seconds / timezone-suffixed representation is caught
  immediately (the modernc SQLite driver auto-parses DATETIME affinity
  values into time.Time before Scan, so only the affinity-stripping
  CAST probe makes the actual stored bytes visible from Go),
  `UpdateScheduleRun` clock-skew clamp `t=100, t=50→clamp@100,
t=200→advance` sequence pinning the portable `CASE WHEN
existing.last_run IS NULL OR existing.last_run < ? THEN ? ELSE
existing.last_run END` self-referencing subquery clamp (replacing the
  SQLite-only `MAX(COALESCE(last_run, ''), ?)` scalar form), the
  `assertSourceConfigScheduleNextRunIsNULL` raw probe pinning the
  docstring contract that `next_run` is unconditionally written
  (including NULL on a skewed call with `nextRun=nil`) so a regression
  that conditionally wraps `next_run` in the same CASE WHEN would be
  caught immediately, `ListWithSchedules` set-membership isolation
  against a non-contract decoy with one scheduled row and three
  unscheduled rows, `ClearSchedule` happy path and missing →
  `ErrNotFound`, double-delete returning `ErrNotFound`, and the FK
  CASCADE contract (schedule rows die with their parent config). The
  migration to portable `RETURNING id` plus the `CASE WHEN` clamp
  retires the `source_configs.go SET last_run = MAX(COALESCE(...), ?)`
  allowlist entry in `sqliteOnlyQueryAllowList`.
  `TestUserRatingRepositoryContract` extends the harness further:
  `UserRatingRepository` CRUD with `Create` returning the auto-assigned
  id via portable `INSERT ... RETURNING id` (replacing `LastInsertId`,
  which lib/pq does not support), `CreatedAt` / `UpdatedAt` populated
  within 1s of wall clock and equal on first write (the Create path
  now uses a single `now := models.Now()` shared across both columns
  so dual-DB round-trip equality is byte-identical), `UNIQUE(book_id)`
  collision on `Create` returning an error with `collider.ID == 0`
  pinning the "Create is not an upsert" contract, `Update` happy path
  using a deterministic past-`created_at` raw injector
  (`forceUserRatingTimestamps`) so the post-Update
  `UpdatedAt.After(CreatedAt)` assertion cannot silently regress when
  Create and Update fall in the same wall-clock millisecond, `Upsert`
  first-call insertion plus a second-call update that preserves `id`
  and `book_id` per the `ON CONFLICT(book_id) DO UPDATE SET rating =
  excluded.rating, updated_at = excluded.updated_at` SET-list (id
  invariant verified by re-fetch), `List` baseline-delta total
  accounting against a non-contract decoy with `ORDER BY created_at
  DESC` exercised via the deterministic injector, offset+limit clamp
  coverage (negative limit → 20, limit > 1000 → 1000, negative offset
  → 0), `Delete` happy path plus double-delete returning `ErrNotFound`,
  and `CHECK(rating >= 1 AND rating <= 5)` rejection of `Rating=0` and
  `Rating=6` Creates (exact error text not pinned because different
  drivers wrap differently).
  `TestUserReviewRepositoryContract` extends the harness further:
  `UserReviewRepository` CRUD with portable `INSERT ... RETURNING id`,
  `Create` round-trip of both `ContainsSpoilers=true` and
  `ContainsSpoilers=false` rows, a raw-SQL probe
  (`assertUserReviewContainsSpoilersOnDisk`) that `SELECT
  contains_spoilers FROM user_reviews WHERE id = ?` into an int64 scan
  target to pin the on-disk 0/1 integer encoding (a regression to
  text-shaped `'true'`/`'false'` would be caught immediately because
  the Go read path normalizes `!= 0` and would still hand callers a
  bool), long review text (4 KiB) round-trip, empty review text round-
  trip (schema allows the empty string for `review_text TEXT NOT NULL`
  on both dialects), `Create` rejecting a duplicate `book_id` with
  `collider.ID == 0`, `Update` happy path that flips `ContainsSpoilers`
  from true → false via the deterministic past-`created_at` injector
  (`forceUserReviewTimestamps`) and the raw probe pins the resulting
  on-disk 0 byte, `List` baseline-delta total + `ORDER BY created_at
  DESC` with deterministic timestamps across three forced rows,
  offset+limit clamp coverage, and `Delete` happy path plus
  double-delete returning `ErrNotFound`.
  `TestReadingStatusRepositoryContract` extends the harness further:
  `ReadingStatusRepository` is Upsert-only (no `Create` method), so
  the contract leans on Upsert sequences. Coverage pins the documented
  status auto-set rules — `status="reading"` auto-sets `StartedAt`
  when nil, `status="read"` and `status="abandoned"` auto-set
  `FinishedAt` when nil, and a caller-provided non-nil `StartedAt`
  wins over the auto-set because the implementation only auto-sets
  `if status.StartedAt == nil`. The `COALESCE(excluded.started_at,
  reading_status.started_at)` preservation contract is pinned by a
  full transition matrix: `reading → read` (uses
  `forceReadingStatusStartedAt` to inject a deterministic past
  `started_at` then transitions without supplying a new `StartedAt`
  so the existing value must survive — exact-equality re-fetch),
  `abandoned → reading` (explicit non-nil `StartedAt` wins over
  auto-set), `want_to_read → reading` (pre-transition NULL
  `started_at` verified by raw probe, post-transition auto-set
  verified by wall-clock proximity within 1s), and `reading →
  abandoned` (re-fetched auto-set `started_at` from the seed Upsert
  is asserted exact-equal after the second Upsert that supplies nil
  `FinishedAt`, simultaneously confirming the `finished_at` auto-set
  fires and that `COALESCE` preserves the prior `started_at`). Raw
  probes (`assertReadingStatusStartedAtIsNULL` /
  `assertReadingStatusFinishedAtIsNULL`) shape their query as `CASE
  WHEN col IS NULL THEN 1 ELSE 0 END` so both dialects return a
  portable integer (SQLite `(col IS NULL)` is integer but Postgres is
  boolean; the CASE normalizes). This pins the on-disk NULL branch of
  `unixTimeToNullInt64` — a regression that wrote a 0 sentinel would
  still round-trip as nil via `sql.NullInt64`, so only the raw probe
  catches it. `ListByStatus("reading", ...)` baseline-delta total +
  deterministic `ORDER BY updated_at DESC` pinned via
  `forceReadingStatusUpdatedAt` across two forced contract rows, plus
  a positive assertion that `bookWantID` surfaces after the
  `want_to_read → reading` transition, plus set-membership isolation
  against a `status="want_to_read"` decoy that must NOT appear in the
  `reading` filter. `List` baseline-delta total + deterministic
  `ORDER BY updated_at DESC` across three forced contract rows that
  DOES include the decoy (List has no status filter). Offset+limit
  clamp coverage on both `List` and `ListByStatus`. `CountByStatus`
  baseline-delta accounting across the final mixed-status contract
  (`want_to_read`:+0 because `bookWantID` transitioned out while the
  decoy stays in baseline, `reading`:+2, `read`:+2, `abandoned`:+1).
  `Delete(missing)` returning `ErrNotFound`, and CHECK rejection of
  `status="invalid_status"` (exact error text not pinned).
  `TestPersonalRecommendationRepositoryContract` extends the harness
  further: `PersonalRecommendationRepository` CRUD with `Create`
  returning the auto-assigned id via portable `INSERT ... RETURNING id`
  (replacing `LastInsertId`, which lib/pq does not support),
  `GetByID(missing)` and `Delete(missing)` returning `ErrNotFound`,
  `Create` happy path with `CreatedAt` populated within 1s of wall
  clock and `rec.ID == returned id`, `Note=""` writes SQL NULL on disk
  via `nullString` pinned by paired raw probes
  (`assertPersonalRecommendationNoteIsNull` /
  `assertPersonalRecommendationNoteNotNull`) so both branches of the
  empty-vs-stored write are caught (the Go read path would resolve
  NULL into `""` via `sql.NullString` and miss a regression either
  way), `UNIQUE(book_id, contact_id)` collision on `Create` returning
  an error with `collider.ID == 0` pinning the "Create is not an
  upsert" contract, `ListByBookID` and `ListByContactID` `ORDER BY
  created_at DESC` exercised via a deterministic
  `forcePersonalRecommendationCreatedAt` injector across four
  named-constant strictly-ascending millisecond values
  (alpha-one / alpha-two / beta / gamma) with a re-fetch verification
  that the forced on-disk timestamp survives the read path,
  set-membership isolation against a non-contract decoy rooted on a
  contract-titled book + contract-prefixed contact that must survive
  every contract `Delete`, `ListByBookID(missing)` /
  `ListByContactID(missing)` returning empty slice + nil error,
  `ListByBookID` singleton scope pinning that the WHERE targets
  `book_id` (not `contact_id`), `Delete` happy path plus double-delete
  returning `ErrNotFound`, and positive survivor re-assertions on the
  three remaining contract rows + the decoy after `Delete(gamma)`.
  `TestRecommendationCacheRepositoryContract` extends the harness
  further: `RecommendationCacheRepository` Upsert-only writes (no
  `Create` method) routed through the dialect placeholder rewriter
  with the portable `ON CONFLICT(book_id, recommended_title, source)
  DO UPDATE SET ...` clause unchanged. The `Upsert` SQL never relied
  on `LastInsertId`, so no `RETURNING id` swap was needed. Coverage
  pins `Upsert` first-call insertion with non-empty
  `RecommendedAuthor` + `Reason`, plus the documented "repo overwrites caller-provided
  `FetchedAt` with `models.Now()`" rule asserted within 1s of wall
  clock against a deliberately stale caller value (`1_500_000_000_000`)
  that round-trips into the in-memory model as a fresh wall-clock
  stamp, three additional first-call inserts that pin both branches of
  `nullString` on `recommended_author` and `reason` via paired raw
  probes (`assertRecommendationCacheRecommendedAuthorIsNull` /
  `...NotNull`, `assertRecommendationCacheReasonIsNull` / `...NotNull`),
  `Upsert` second-call update on the same `(book_id,
  recommended_title, source)` tuple preserving `id` and refreshing
  `RecommendedAuthor` / `Score` / `Reason` / `FetchedAt` per the
  SET-list (id invariant verified by re-fetch via
  `findCacheEntryByTitle` since the repository exposes no `GetByID`),
  `ListByBookID` `ORDER BY score DESC` across three Alpha-book contract
  rows whose scores strictly differ (0.95 > 0.8 > 0.7), `ListBySource`
  `ORDER BY fetched_at DESC` pinned via a deterministic
  `forceRecommendationCacheFetchedAt` injector across four
  named-constant strictly-ascending millisecond values
  (alpha-OL-1 / alpha-OL-2 / alpha-GB / beta), offset + limit clamp
  coverage on both `ListByBookID` and `ListBySource` (negative limit
  → 20, limit > 1000 → 1000, negative offset → 0),
  `ListByBookID(missing)` / `ListBySource(missing)` returning empty
  page + total=0, `DeleteBySource` removing only the matching source's
  entries on Alpha (alphaGB) with positive survivor re-fetch on
  Alpha-OL + Beta + decoy, `DeleteOlderThan(cutoff between alpha-OL-1
  and alpha-OL-2)` returning `affected=1` and a post-delete survivor
  scan asserting every remaining row has `fetched_at >= cutoff`,
  `DeleteOlderThan(ancient cutoff)` returning `affected=0`,
  `DeleteByBookID` happy path leaving the other contract book and the
  decoy intact, and the documented zero-rows-affected behavior of
  `DeleteByBookID(missing)` / `DeleteBySource(missing)` (no
  `ErrNotFound`). The decoy is rooted on a contract-titled book +
  non-contract source and its `fetched_at` is forced via
  `forceRecommendationCacheFetchedAt` to a deterministic-far-future
  millis (`1_800_000_000_000`) immediately after the seed Upsert so it
  survives every contract `DeleteOlderThan` regardless of wall-clock
  skew.
  `TestBackupRepositoryContract` extends the harness further:
  `BackupRepository` CRUD with portable `INSERT ... RETURNING id` on
  `Create` (replacing `LastInsertId`, which `lib/pq` does not support),
  `Status` validation switch preserved ahead of any DB call (nil-record
  rejection and disallowed-status rejection both pinned with
  `record.ID == 0` AND a DB-level row-count probe that catches a
  regression which moved the validation switch below the INSERT),
  empty-`Status` auto-correction to `BackupStatusRunning` round-trip,
  paired raw probes (`assertBackupColumnIsNull` /
  `assertBackupColumnIsNotNull`) shaped as
  `SELECT CASE WHEN <col> IS NULL THEN 1 ELSE 0 END` so SQLite and
  Postgres both return a portable integer — both branches exercised on
  `completed_at` / `error_message` / `notes` after Create (IS NULL),
  after happy-path Update (IS NOT NULL), and after a follow-up clearing
  Update (IS NULL again), `minBackupStartedAtMillis` helper scanning
  into `sql.NullInt64` so an empty-table call surfaces a clear error
  rather than an opaque scan failure, three contract rows with
  strictly-descending `started_at` derived from
  `minBackupStartedAtMillis(database) - 1, -2, -3` so DESC order yields
  `third > second > first` and contract rows sort after pre-existing
  rows (making `offset = baselineTotal` land on the contract page),
  two-page pagination with `total == baselineTotal + 3` on both pages,
  and clamp coverage on both ends asserting full row count is returned
  (negative limit clamps to 20, negative offset to 0; oversized limit
  clamps to 1000 with both `len <= 1000` and exact-count assertions
  pinning intent).
  `TestMetadataRepositoryContract` extends the harness further:
  `MetadataRepository` CRUD across both `metadata_sources` and
  `identifiers` with portable `INSERT ... RETURNING id` on
  `CreateSource` and `CreateIdentifier`, the `ReplaceSourcesByBookID`
  prepared-statement loop now routes its SQL through
  `RewritePlaceholders` before `tx.PrepareContext` (the only
  prepared-statement contract in the harness so far), the
  prepared-loop `nullString` wiring on `ExternalID` / `RawData` pinned
  by paired raw NULL probes against an empty-fields replacement row
  (a regression that dropped `nullString` would write "" instead of
  NULL on disk and pass any Go-level equality check), happy-path
  Replace asserting field-equality on EVERY replacement row (not just
  `Source`) with cross-book isolation against beta, the empty-prior +
  non-empty-new insert-only Replace path exercised (insert-only path
  pins a regression that conditionally skipped the inner DELETE on
  empty-prior or skipped the prepared insert block on empty-new),
  empty-slice `ReplaceSourcesByBookID` deleting all of alpha's
  sources while beta survives, a transaction-rollback contract using
  a CHECK-violating `not_in_check` source value with
  exact-state-survival assertions on both alpha (seeded `isbndb`
  unchanged) and beta (cross-book contract on the failure path
  pinned), the documented no-`ErrNotFound` behavior of
  `DeleteSourcesByBookID(missing)` plus a pre-seeded `>= 2` row
  count before the happy-path Delete that pins multi-row wipe,
  identifier CRUD with `UNIQUE(book_id, type, value)` collision
  pinning the "Create is not an upsert" contract via `collider.ID == 0`,
  same `value` accepted on a different `book_id` proving the UNIQUE is
  composite, `ident.ID == returnedID` pinned for all four
  `CreateIdentifier` call sites, `GetIdentifierByTypeAndValue`
  deterministic per-book lookup driven by distinct values, an
  explicit CASCADE sub-test that creates a fresh book with one source
  and one identifier, runs a dialect-routed `DELETE FROM books WHERE id = ?`,
  and re-asserts both child reads return empty slices — pinning that
  `ON DELETE CASCADE` actually fires for both child tables on both
  dialects. The production `ReplaceSourcesByBookID` now gates
  `tx.PrepareContext`, the loop body, and `defer stmt.Close()` behind
  `if len(sources) > 0` so the empty-slice path runs DELETE + Commit
  unconditionally without preparing an unused statement.
  `TestSyncRepositoryContract` extends the harness further:
  `SyncRepository` CRUD across both `ebook_sync_configs` and
  `ebook_sync_events` with portable `INSERT ... RETURNING id` on
  both `CreateConfig` and `CreateEvent`, `nullUnixTimePtr(evt.CompletedAt)`
  wiring on both `CreateEvent` and `UpdateEvent` so a nil pointer
  never crashes under `lib/pq`'s value-coercion path, paired raw
  probes `assertSyncConfigColumnIsNull` / `...IsNotNull` (shaped as
  `SELECT CASE WHEN <col> IS NULL THEN 1 ELSE 0 END FROM ebook_sync_configs WHERE id = ?`)
  pinning both NULL and NOT NULL branches of every nullable column on
  configs (`folder_path`, `webhook_secret`) and events (`config_id`,
  `book_id`, `file_path`, `error_message`, `completed_at`), raw int64
  `is_active` BIGINT 0/1 probe with both branches, `CreateConfig`
  preserve-when-non-zero contract verifying that an explicit
  caller-supplied `CreatedAt`/`UpdatedAt` survives both the in-memory
  struct AND the read-back through `GetConfig`, `ListConfigs`
  baseline-delta total + `ORDER BY id` with set-membership isolation
  against a non-contract decoy, `UpdateConfig` flip+clear+repopulate
  cycle with paired raw probes both directions, `forceSyncConfigUpdatedAt`
  deterministic past-`updated_at` injector so the post-Update
  `UpdatedAt.After(pre)` assertion cannot silently pass when Create
  and Update fall in the same wall-clock millisecond, explicit
  `CreatedAt` preservation across Update verified by re-fetch (a
  regression that added `created_at = ?` to the UPDATE SET list
  would be caught immediately), `CreateEvent` with empty `Status`
  ("") writing `""` on disk via raw status probe (the schema's
  `DEFAULT 'pending'` does NOT fire because Go binds the empty
  string explicitly), `ListEvents` deterministic `forceSyncEventCreatedAt`
  past-`created_at` injector eliminating the same-ms-Create race,
  cross-config and cross-event isolation against a second contract
  config + event under a non-contract config, `ListEvents(missing)`
  returning empty page + total=0, offset+limit clamp coverage with
  pinned intent on the upper clamp (`len <= 1000 AND len == total`),
  a two-page traversal at `(0, 2, 1)` and `(0, 2, 3)` that pins the
  documented `LIMIT ? OFFSET ?` argument order — a regression that
  swapped LIMIT/OFFSET binding would return wrong rows on the second
  page, and `ON DELETE SET NULL` pinned for BOTH `config_id` and
  `book_id` (create event with FK populated, delete the parent,
  re-fetch event, assert the pointer becomes nil — pins the
  documented FK action on both dialects).
  `TestMegaBackupRepositoryContract` extends the harness further:
  `MegaBackupRepository` CRUD across both `mega_backup_history` and
  `mega_backup_manifest` with portable `INSERT ... RETURNING id` on
  both `CreateHistory` and `CreateManifestEntry`. The
  `CreateManifestEntries` prepared-statement bulk insert routes its
  SQL through `RewritePlaceholders` BEFORE `tx.PrepareContext` (this
  slice is the harness's second prepared-statement contract after
  metadata's `ReplaceSourcesByBookID`); `nullUnixTimePtr(record.CompletedAt)`
  preserved on both `CreateHistory` and `UpdateHistory`; the NOT
  NULL DEFAULT '' columns (`verification_status`,
  `verification_details`, `error_message`, `sha256_hash`) are bound
  as plain strings and NOT wrapped in `nullString`. Coverage
  includes paired raw `assertMegaBackupCompletedAtIsNull` /
  `...IsNotNull` probes pinning both branches on disk, raw int64
  `assertMegaBackupMetadataDBBackedUpOnDisk` probe pinning the
  bool→int64 0/1 encoding on both `Create` AND `Update` paths
  (via a three-stage Update cycle: populate-and-flip-false, clear
  CompletedAt, flip-back-true — full `assertMegaBackupHistoryFields`
  round-trip on every stage so a regression in column-binding order
  on any Update would be caught), `CreateHistory` with empty `Status`
  ("") writing `""` on disk via raw status probe (the schema
  `DEFAULT 'pending'` does NOT fire), `ListHistory` baseline-delta
  total + `ORDER BY started_at DESC` across three contract rows
  derived from `minMegaBackupStartedAtMillis(database) - 1, -2, -3`
  (the helper scans into `sql.NullInt64` and fails explicitly when
  `!Valid` so the empty-table branch surfaces a clear error rather
  than an opaque scan failure), two-page pagination with pinned
  per-page IDs, clamp coverage on both ends asserting full row count
  is returned, `CreateManifestEntries` empty-slice (`nil` and `[]{}`)
  → nil error and no rows, `CreateManifestEntries` 3-entry batch
  inserted in deliberately OUT-OF-SORT order so `ORDER BY
  relative_path` ASC is actually exercised (insertion order ≠
  natural sort order), transaction rollback contract via
  `CreateManifestEntries(ctx, -999, [2 entries])` — FK violation on
  the shared `backupID = -999` rolls the whole transaction back and
  pre-seeded entries under a real parent survive unchanged,
  `GetManifestEntries(freshEmptyParentID)` returning empty slice +
  nil error against a freshly-allocated parent that has zero
  manifest children (pinning the "valid but empty parent id"
  branch distinct from the "id that never existed" rollback
  re-probe), cross-backup isolation, an explicit CASCADE sub-test
  pinning that `ON DELETE CASCADE` fires for `mega_backup_manifest`
  on both dialects, and a `GetLatestManifest` "latest completed"
  adversarial phase that creates three `status="completed"` parents
  with strictly-ascending `started_at` plus a `status="running"`
  parent with a NEWER `started_at` plus a `status="pending"` parent
  with an EVEN NEWER `started_at` (both adversarial parents have
  their own marker manifest entries) — asserts `GetLatestManifest`
  returns ONLY the third completed parent's marker, pinning the
  WHERE filter is strict equality to `'completed'`, not a negative
  `!= 'failed'` match.
  `TestCalibreRepositoryContract` extends the harness further:
  `CalibreRepository` CRUD and projections across Calibre libraries,
  sync logs, book mappings, digital files, presence rows, tombstones,
  overlap/version projections, and schedules. Coverage pins portable
  `RETURNING id` row creation for all insert paths including prepared
  bulk presence inserts, raw NULL/NOT-NULL probes for nullable library,
  sync-log, digital-file, presence, tombstone, and schedule columns,
  latest-completed-sync selection, bulk presence transaction rollback,
  first-seen lookup, version aggregation across multiple libraries,
  tombstone monotonic `last_seen_at` preservation and clear semantics,
  overlap rows from the cross-library view, schedule duplicate
  `ErrDuplicate` classification, schedule upsert ID preservation,
  enabled-schedule filtering, tick nullable-state clearing, scoped
  schedule deletion, and missing-row `ErrNotFound` paths across SQLite
  locally and the CI-provisioned Postgres service.
  `TestBookRepositoryContract` extends the harness further:
  `BookRepository` CRUD, catalog search, list filters, counts,
  publisher/series upserts, relationship setters, work-key lookup,
  source/media updates, and cover-generation behavior. Coverage pins
  portable `RETURNING id` book creation, transaction-affine
  publisher/series/book creation, nullable field persistence, raw
  dialect placeholder rewriting across parameterized repository SQL,
  case-insensitive language filtering and title ordering without
  SQLite-only `COLLATE NOCASE`, dialect-selected SQLite FTS5 versus
  Postgres full-text search, source/media count baseline deltas, source
  reattribution window bounds, search page behavior, relationship
  replacement, and missing-row `ErrNotFound` paths across SQLite locally
  and the CI-provisioned Postgres service; focused unit tests separately pin
  search pagination normalization (`limit <= 0`, oversized limits, and
  negative offsets) and the SQLite equal-rank ORDER BY tie-breaker without a
  live database.
- Broader dual-DB repository contract tests. ✅ The CI
  `postgres-migrations` job now includes every current live repository
  contract slice: backup, metadata, sync, mega backup, enrichment jobs,
  Calibre, book catalog, and enrichment-filter coverage in addition to the
  earlier repository contracts.
- Search parity tests. ✅ `BookRepository.Search` now normalizes pagination
  before SQL execution, SQLite search adds `b.id ASC` as a deterministic
  equal-rank tie-breaker, focused unit/query-builder tests pin those exact
  normalization and ORDER BY contracts, and the dual-DB book repository
  contract covers page shape and empty-query behavior.
- Old-app/new-schema compatibility tests for rolling deploy readiness.
  ✅ Expanded guard slices added: dual-DB legacy insert contracts now prove old
  INSERT shapes that omit post-migration `books`, `editions`, and
  `enrichment_jobs` columns still work after all migrations. Coverage pins
  defaulted `books.source` / `books.media_type` / `books.cover_generation`,
  nullable legacy `editions.source_id` / `editions.external_id` /
  `editions.created_at` with `digital_files` and `book_instances` child FK
  compatibility, and nullable legacy `enrichment_jobs.confidence_floor` /
  `enrichment_jobs.merge_strategy` with `enrichment_job_books` child
  compatibility. A migration source contract now rejects obvious single-step
  destructive or tightening migration shapes (`DROP`, `RENAME`,
  `ALTER ... SET NOT NULL`, trigger additions in SQLite) unless narrowly
  allowlisted, requires `ADD COLUMN ... NOT NULL` to have a non-NULL default,
  and prevents repository SQL from using wildcard projections that are brittle
  under added columns. Broader frozen old-binary/new-schema compatibility
  fixtures across service write paths remain open.

## Phase 4: Identity, Invites, Sessions, And Auth

### Goal

Add real accounts and sessions while preserving self-hosted operator recovery.

### Implementation

- [x] Foundation schema/repository slice added. ✅ SQLite migration
      `027_identity.sql` and Postgres migration `029_identity.sql` create
      additive `users`, `instance_admins`, `identity_bootstrap`,
      `external_identities`, `sessions`, and `invitations` tables without
      migrating existing global user-content tables. `UserRepository`,
      `IdentityBootstrapRepository`, `InstanceAdminRepository`,
      `ExternalIdentityRepository`, `SessionRepository`, and
      `InvitationRepository` use dialect placeholder rewriting,
      UnixTime-millis storage, nullable pointer round-trips, and portable
      `INSERT ... RETURNING id`. `TestIdentityRepositoryContract` runs on
      the reusable SQLite/Postgres harness and covers profile updates, atomic
      first-admin bootstrap, stable provider issuer/subject identity lookup,
      canonical `sha256:<64 lowercase hex>` session/invitation token-hash
      storage and DB boundaries, raw token rejection/non-exposure, trusted-
      clock invite redemption/revocation state guards, locked invitation
      roles, uniqueness checks, and decoy-isolated list assertions.
- [x] Add `users` with profile fields:
  - display name.
  - email.
  - avatar URL or local avatar asset reference.
  - status: active, disabled, deleted.
  - created/updated timestamps.
- [x] Add `external_identities`:
  - user ID.
  - provider/issuer.
  - subject.
  - email snapshot.
  - last login time.
- [x] Add `sessions` or equivalent token/session records:
  - session ID.
  - user ID.
  - expiry.
  - revocation timestamp.
  - device/client metadata.
- [x] Add `invitations`:
  - target email or open invite label.
  - library scope.
  - role.
  - token hash.
  - expiry.
  - single-use redemption.
  - revoked timestamp.
  - created by.
- [x] Add first-admin bootstrap:
  - First launch can create the first instance admin. ✅
    `POST /api/auth/bootstrap` atomically creates a user, instance-admin
    grant, bootstrap completion marker, and initial bearer session.
  - After bootstrap, admin creation requires an existing instance admin. ✅
    Subsequent bootstrap calls return `409 Conflict` before body parsing;
    future non-bootstrap admin creation remains tied to the membership/admin
    APIs.
- [x] Add emergency self-hosted recovery:
  - Local-only recovery mode or operator-provided emergency token. ✅
    `POST /api/auth/recovery-session` is disabled unless `RECOVERY_TOKEN`
    is configured, requires `X-Recovery-Token`, and issues a short-lived
    bearer session for an existing active instance admin.
  - Must be disabled or highly constrained for public requests. ✅
    The route rejects non-loopback request sources with generic forbidden
    before issuing any session, rejects forwarded client headers, rate-limits
    local attempts, does not expose token hashes, and is documented with a
    reverse-proxy deny rule in `docs/runbooks/emergency-recovery.md`.
- [x] Implement OIDC login:
  - [x] Backend/API authorization-code + PKCE flow for already-bound
        identities. ✅ `GET /api/auth/oidc/start` creates a one-use state,
        nonce, and PKCE verifier; `POST /api/auth/oidc/callback` consumes the
        state, verifies the provider ID token, and mints a bearer session only
        for an existing `external_identities` issuer+subject binding.
  - [x] Web session flow on top of the generated client. ✅ A React
        `AuthProvider`/`useAuth` context persists the bearer token in
        `localStorage`, validates it via `GET /api/auth/me` on boot, and
        injects it into the legacy `fetchApi` data layer. A single-flight
        rotate-on-use refresh (`POST /api/auth/session/refresh`) swaps the
        token before expiry and on a `401`, retrying the original request once;
        a failed/reused refresh fails closed to a full logout. Every async
        session-validation path (boot, cross-tab `storage` adoption, refresh)
        is staleness-guarded so a slow stale result never clobbers a newer
        session or wipes shared storage. A global `<RequireAuth>` gate routes
        unauthenticated users to a `/login` page (first-admin **bootstrap** when
        `GET /api/auth/status` reports `bootstrapRequired`, otherwise OIDC
        sign-in when `oidcEnabled`), an `/auth/callback` page completes the
        one-use OIDC code/state exchange, and an `/invite` page redeems
        invitations — each minting a session and entering the app. The
        authenticated shell shows the signed-in identity and a sign-out control.
  - [x] Native/mobile authorization code with PKCE app handoff. ✅
        `POST /api/auth/oidc/start` accepts an exact-match
        `OIDC_NATIVE_REDIRECT_URLS` redirect URI, creates the normal one-use
        authorization-code + PKCE state, and returns a native handoff verifier
        that must be supplied to `POST /api/auth/oidc/callback`. The verifier
        is hashed on the server so intercepted custom-scheme `code`/`state`
        values are insufficient to mint a bearer session, and the Expo mobile
        shell now opens the provider flow, stores pending handoff/session data
        in SecureStore, and completes sign-in through the generated client.
  - [x] Do not use email as stable identity. ✅ OIDC login resolves stable
        issuer + subject; email is stored only as mutable profile/contact
        metadata from the verified token.
- [x] Add invitation management endpoints:
  - Authorized admins can create invitation records with a one-time raw invite
    token returned only on creation. ✅ `POST /api/auth/invitations` accepts an
    active instance-admin bearer session for any invitation, or a target
    library-admin bearer session for library-role invitations scoped to a
    library they administer. It validates `targetEmail` or `label`, rejects
    `revoked` invites, requires `libraryScope` for library roles, and rejects
    `libraryScope` for `instance_admin` invites.
  - Instance admins can list and revoke pending invitations. ✅
    `GET /api/auth/invitations` returns a token-hash-free `ListResponse`
    with typed `limit`/`offset` support in OpenAPI and the generated
    TypeScript client. `POST /api/auth/invitations/revoke` revokes by
    invitation ID without exposing token verifier material.
- Implement invite redemption:
  - [x] Accept invite. ✅ `POST /api/auth/invitations/redeem` is a public
        route gated by the invitation token itself; rate-limited via the
        canonical `requestRateLimitIdentifier` bucket key.
  - [ ] Authenticate via OIDC. (Deferred: invitation token is still the redeem
        credential; the backend OIDC login slice currently supports only
        already-bound external identities, and invite-specific OIDC binding
        remains open.)
  - [x] Bind user to instance-admin membership for instance_admin invites. ✅
        `instance_admin` invitations grant the new account `InstanceAdmin`
        (atomic with user+session insert).
  - [x] Bind user to library role/scope memberships. ✅ Library-role
        invitations now require canonical `library:<id>` scopes; creation
        validates the referenced library in the API wiring, migration 039/043
        rewrites legacy placeholder scopes to `library:1`, and redemption
        atomically inserts/updates `library_memberships` with the new
        user/session/invitation update.
  - [x] Mark invite redeemed. ✅ The guarded
        `UPDATE invitations ... WHERE redeemed_at IS NULL AND revoked_at IS NULL AND expires_at > ?`
        is atomic with user/session/admin inserts; concurrent redeemers
        collapse to one winner (loser sees ErrNotFound → service maps to
        `ErrInvitationAlreadyRedeemed`). Expired and revoked invites surface
        as HTTP 410, already-redeemed as HTTP 409, unknown tokens as HTTP 401.
- Add auth middleware:
  - [x] Public, principal-required, and unsafe-admin route gating. ✅ Public
        routes stay public: health, static assets, first-admin bootstrap, local
        recovery, and the ebook-ready webhook's payload-auth surface. All other
        current API routes require an authenticated bearer-session principal,
        except `unsafe-admin` break-glass routes, which remain delegated to the
        existing unsafe-admin token/loopback guard.
  - [x] OIDC callback/start public-route additions. ✅
        `GET /api/auth/oidc/start`, `POST /api/auth/oidc/start`, and
        `POST /api/auth/oidc/callback` are registered as public routes because
        provider state/token material plus the native handoff verifier are
        their credentials.
  - [ ] Invite landing public-route additions. (Deferred until frontend invite
        landing and OIDC invite binding land.)
  - [ ] Library membership filtering at service/repository layer. (Deferred
        to Phase 6.)
- [x] Add bearer-session refresh + rotation. ✅
      `POST /api/auth/session/refresh` rotates the caller's session (guarded
      revoke of the current row + successor insert in one transaction) with a
      sliding `expires_at` capped at an absolute lifetime (`absolute_expires_at`,
      30d; recovery/legacy sessions leave it NULL = non-refreshable → 403).
      Replaying a superseded token triggers reuse detection in
      `AuthenticateBearerToken`, collapsing the whole rotation family
      (`lineage_id`) via the indexable `RevokeFamily`. SQLite migration
      `029_session_refresh.sql` + Postgres `031_session_refresh.sql`; OpenAPI +
      generated TypeScript client + web adapter updated.
- [ ] Add CSRF/session strategy for web if using cookies. (N/A while the
      platform is bearer-token based; revisit only if cookie sessions are
      adopted.)
- [x] Add rate limits for login, invite redemption, and token refresh.
  - [x] Invite redemption + bootstrap rate limits: both
        `POST /api/auth/bootstrap` and `POST /api/auth/invitations/redeem`
        bucket through `requestRateLimitIdentifier` so loopback aliases and
        IPv6 `/64` neighbours share one cooldown window.
  - [x] OIDC login start/callback rate limits: `GET /api/auth/oidc/start`,
        `POST /api/auth/oidc/start`, and `POST /api/auth/oidc/callback` use
        the same proxy-aware canonical bucket key helper, with a separate
        callback limiter so provider round-trips do not consume the start
        bucket.
  - [x] Token refresh rate limit: `POST /api/auth/session/refresh` is bucketed
        per authenticated user (`user:<id>`, not per IP) — the route is
        unreachable without a valid principal, so the abuse subject is the
        principal and per-user keying avoids NAT/proxy neighbours throttling
        each other.

### Public Interfaces

- `GET /api/auth/status` ✅ Public auth-posture probe (`bootstrapRequired`,
  `oidcEnabled`) so an unauthenticated client routes to bootstrap vs. login.
- `POST /api/auth/bootstrap` ✅ Initial first-admin bootstrap route.
- `POST /api/auth/recovery-session` ✅ Local-only emergency recovery route
  gated by `RECOVERY_TOKEN` and `X-Recovery-Token`.
- `GET /api/auth/me` ✅ Bearer-session principal route.
- `POST /api/auth/logout` ✅ Bearer-session revocation route.
- `POST /api/auth/session/refresh` ✅ Rotates the caller's bearer session
  (sliding expiry capped at an absolute lifetime; reuse detection collapses the
  rotation family).
- `GET /api/auth/oidc/start` ✅ Starts backend OIDC login with one-use state,
  nonce, and PKCE challenge for configured providers.
- `POST /api/auth/oidc/start` ✅ Starts native/mobile OIDC login for an
  exact-match allowlisted redirect URI and returns a callback-time native
  handoff verifier.
- `POST /api/auth/oidc/callback` ✅ Completes backend OIDC login for existing
  bound issuer+subject identities and returns a bearer session; native/mobile
  starts must also present the one-use native handoff verifier.
- Invitation creation/list/revoke endpoints. ✅ Initial instance-admin
  management slice added.
- `POST /api/auth/invitations/redeem` ✅ Invitation redeem endpoint.
- Admin bootstrap endpoint or first-run wizard extension. (Future work — admin self-service tooling.)

### Acceptance Criteria

- A first admin can bootstrap the server. ✅
- An admin can invite a user to a library role. ✅ Initial invitation record
  creation/list/revoke APIs added; library-role invites use canonical
  `library:<id>` scopes backed by a real `libraries` row (with `library:1` as
  the default migration-created library for existing single-library installs),
  and redemption now grants the matching `library_memberships` row atomically.
- Invited user can sign in through OIDC and redeem membership. (Redeem path
  exists via `POST /api/auth/invitations/redeem` and now binds library
  membership for library roles; OIDC login exists for already-bound identities,
  but invite-specific OIDC subject binding remains deferred.)
- Revoked/expired/reused invites fail safely. ✅ Redemption endpoint maps
  expired/revoked → 410, already-redeemed → 409, unknown token → 401;
  repository concurrency test fans 8 goroutines through SQLite + Postgres and
  asserts exactly one winner with deferred-rollback cleanup of loser inserts.
- Current session-protected routes reject unauthenticated requests. ✅
  `unsafe-admin` break-glass routes remain gated by their existing
  token/loopback guard rather than bearer sessions; library-scoped filtering is
  still Phase 6.

### Tests

- [x] OIDC callback tests with mocked provider. ✅ Service/API tests cover
      start URL generation, one-use state replay rejection, nonce mismatch,
      unknown/unbound identities, disabled users, and bearer-session creation
      for existing issuer+subject bindings. Native/mobile coverage verifies the
      allowlisted redirect start route, callback-time handoff verifier
      requirement, rate limiting, and unconfigured/unallowlisted failures. The
      Expo mobile workspace has focused Vitest coverage for server URL
      normalization and SecureStore-backed session/native handoff persistence.
- [x] OIDC provider token verification tests. ✅ Provider tests cover discovery,
      PKCE token exchange, JWKS signature verification, issuer/audience/expiry
      validation, unknown key IDs, bad signatures, disallowed algorithms, and
      endpoint URL hygiene.
- [ ] Invite redemption tests.
  - [x] valid (library role + instance-admin role). ✅ Library-role redemption
        now asserts membership creation and rollback across SQLite/Postgres.
  - [x] expired. ✅
  - [x] reused / already-redeemed. ✅
  - [x] revoked. ✅
  - [x] targeted-invite email mismatch. ✅ Targeted invitations now
        require any caller-supplied redemption `email` to normalize to the
        stored invitation `targetEmail`; mismatches return a client-safe
        validation error before user/session creation or invite consumption.
  - [ ] OIDC subject/audience binding when constrained. (OIDC login verifies
        issuer, audience, nonce, and subject for already-bound identities;
        invitation-specific subject/audience constraints remain deferred.)
  - [x] concurrent redemption (8 goroutines, SQLite + Postgres). ✅
- [x] Invitation redemption rate-limit + bootstrap rate-limit tests. ✅
      Loopback-family bucket sharing, proxy-aware bucket separation, bootstrap
      refund on validation failure.
- [x] Invitation management tests. ✅ Create/list/revoke, instance-admin gating,
      validation, no token-hash leakage, generated client pagination, and dual-DB
      repository revoke-by-ID coverage added.
- [x] Session revocation tests. ✅ Initial bearer logout and invalid-session
      coverage added.
- [x] Session refresh + rotation tests. ✅ Repository `Rotate` (happy +
      8-goroutine concurrent fan-out asserting one winner / net +1 row),
      `RevokeFamily`, and `GetByID` on the SQLite+Postgres harness; service
      `RefreshSession` (rotate, absolute-cap clamp, non-refreshable → 403,
      terminal/missing → 401) and `AuthenticateBearerToken` reuse detection
      including multi-generation flat-lineage family collapse; API handler
      201/401/403/429; per-user rate-limit test; `ErrSessionNotRefreshable` →
      403 error-mapping test.
- [x] Route authentication contract test. ✅
- [ ] CSRF tests if cookie sessions are used. (N/A while bearer-token based.)

## Phase 5: Per-User Profiles And Data Migration

### Goal

Make progress, preferences, notifications, reviews, and recommendations truly
per-user.

### Implementation

- [x] Migrate existing global user-content tables to include `user_id`. ✅
      (session 075 completed the last table; every per-user content table now
      carries `user_id`):
  - [x] ratings. ✅ (session 068)
  - [x] reviews. ✅ (session 068)
  - [x] reading status. ✅ (session 068)
  - [x] personal recommendations. ✅ (session 075) `personal_recommendations`
        gains a nullable `user_id` (REFERENCES `users(id)` ON DELETE CASCADE);
        SQLite migration `036` rebuilds the leaf table, Postgres `038` adds the
        column in place. The 5 handlers, the service, and the repository
        (`Create`/`GetByID`/`ListByBookID`/`ListByContactID`/`Delete`) now thread
        the authenticated `principal.User.ID` and scope every query, so a
        recommendation is private to its owner and cross-user get/delete returns 404. This was the last remaining per-user content table.
  - [x] recommendation dismissals. ✅ (session 071)
  - [x] notification read state. ✅ (session 071)
  - [x] device registrations. ✅ (session 069)
  - [x] push subscriptions. ✅ (session 069)
  - [x] preferences. ✅ (session 072)
- [x] Backfill existing rows to the bootstrap admin user. ✅ for
      `user_ratings` / `user_reviews` / `reading_status` (session 068) and
      `push_subscriptions` / `device_registrations` (session 069) via a dual-path
      backfill (SQLite migrations `030`/`031` / Postgres migrations `032`/`033`
      stamp the completed `identity_bootstrap` admin on already-bootstrapped
      instances; `BootstrapFirstAdmin` stamps `user_id IS NULL` rows on fresh
      installs). Session 070 hardened the push/device rolling-deploy edge case:
      SQLite migration `032` / Postgres migration `034` add ownership-repair
      triggers and the repositories rerun the same repair before scoped
      list/delete/create calls, so late old-binary inserts without `user_id` are
      not permanently orphaned. Session 071 added the same dual-path backfill for
      notification read state and recommendation dismissals via per-user join
      tables (SQLite migration `033` / Postgres migration `035` stamp the
      bootstrap admin for every `is_read = 1` / `dismissed = 1` parent row on
      already-bootstrapped instances; `BootstrapFirstAdmin` INSERTs the join rows
      on fresh installs). Session 075 added the same dual-path backfill for
      `personal_recommendations` (SQLite migration `036` / Postgres migration
      `038` stamp the completed `identity_bootstrap` admin on already-bootstrapped
      instances; `BootstrapFirstAdmin` adds `personal_recommendations` to its
      `user_id IS NULL` UPDATE loop on fresh installs). All per-user content
      tables are now backfilled.
- [x] Change uniqueness from `book_id` to `user_id + book_id` for reading status,
      ratings, and reviews. ✅ (session 068) `user_ratings`, `user_reviews`, and
      `reading_status` now carry the composite `UNIQUE(user_id, book_id)`; SQLite
      migration `030` rebuilds each leaf table, Postgres `032` swaps the
      constraint in place. Documented as a breaking, restart-required migration
      (the prior binary's `ON CONFLICT(book_id)` upsert is incompatible with the
      swap); rolling-deploy-safe expand/contract for uniqueness-key changes is a
      Phase 10 concern. Session 075 made the analogous swap for
      `personal_recommendations`: `UNIQUE(book_id, contact_id)` becomes the
      per-user `UNIQUE(user_id, book_id, contact_id)` (SQLite migration `036`
      rebuilds the leaf table, Postgres `038` swaps the constraint in place),
      under the same breaking/restart-required rationale.
- [x] Add profile APIs (self-service get/update/export/deactivate/delete done).
      ✅ (session 076 completed the hard data-erasure account delete):
  - [x] get/update profile. ✅ (session 072) `GET`/`PUT /api/profile`.
  - [x] notification preferences. ✅ (session 072) via `PUT /api/profile`.
  - [x] reading preferences. ✅ (session 072) via `PUT /api/profile`.
  - [x] export own data. ✅ (session 072) `GET /api/profile/export` (profile,
        preferences, ratings, reviews, reading status; caller-scoped).
  - [x] deactivate own account (status=disabled; last-active-instance-admin
        guarded). ✅ (session 072) `POST /api/profile/deactivate` revokes all
        sessions.
  - [x] hard data-erasure account delete. ✅ (session 076)
        `POST /api/profile/delete` performs an anonymize-tombstone hard delete in
        one serializable transaction: the `users` row is kept but anonymized
        (status=deleted, display_name="Deleted user", email/avatar nulled) and
        every per-user content row (ratings, reviews, reading status, push
        subscriptions, device registrations, notification read/hidden state,
        recommendation dismissals, preferences, personal recommendations,
        external identities, sessions, instance-admin grant) is erased.
        Idempotent, last-active-instance-admin guarded (409), 204 on success; no
        migration needed (the `users.status` CHECK already allows `deleted`).
- [x] Add an admin-visible audit-trail foundation for security/session events,
      invitation lifecycle, membership grants produced by invite redemption, and
      authorized book-format downloads. ✅ SQLite migration
      `044_audit_events.sql` and Postgres migration `048_audit_events.sql`
      introduce an append-only `audit_events` table guarded by no-update /
      no-delete triggers. `AuditEventRepository` has dual-DB contract coverage,
      `GET /api/audit/events` is instance-admin-only, OpenAPI and the generated
      TypeScript client expose the list API, and initial producers record
      first-admin bootstrap, recovery session creation, OIDC start/completion,
      logout, session refresh, invitation create/revoke/redeem, invite-redemption
      membership grants, and authorized book-format download initiation without
      storing raw tokens, OIDC codes/state, authorization headers, or filesystem
      paths. Critical security/session success audit rows are written in the
      same transaction as bootstrap, invitation create/redeem/revoke, recovery
      and OIDC session creation, logout, and session refresh mutations; the book
      download audit row is recorded before response headers/body are streamed.
      High-value invitation/OIDC/recovery failures, including bootstrap, OIDC
      start/callback, invite redeem, and session-refresh rate-limit denials,
      emit coarse failure audit rows. Audit IP
      attribution honors trusted-proxy configuration, and user-agent values are
      capped before storage/exposure. Direct shared-library membership
      grant/revoke APIs now also write transaction-coupled
      `membership_granted` / `membership_revoked` audit rows.
- [ ] Extend audit trails to Phase 7 upload/asset scan lifecycle when those
      public mutation surfaces land.

### Public Interfaces

- `GET /api/profile` ✅ (session 072) profile + resolved preferences.
- `PUT /api/profile` ✅ (session 072) display name + notification/reading
  preference namespaces.
- `GET /api/profile/export` ✅ (session 072) caller-scoped profile, preferences,
  ratings, reviews, reading status.
- `POST /api/profile/deactivate` ✅ (session 072) self-service deactivation
  (status=disabled + session revocation, last-active-instance-admin guarded).
- `POST /api/profile/delete` ✅ (session 076) self-service GDPR right-to-erasure
  hard delete (anonymize-tombstone: users row kept but anonymized, all per-user
  content erased, sessions revoked; idempotent, last-active-instance-admin
  guarded, 204 on success).
- User-scoped reading status/rating/review endpoints.
- `GET /api/audit/events` ✅ instance-admin audit-event list with pagination and
  event/user/library filters.

### Acceptance Criteria

- Two users can have different reading status and ratings for the same book.
  ✅ (session 068) for ratings, reviews, and reading status.
- One user cannot see another user's private progress or notification state.
  ✅ for per-book reading status / ratings / reviews (cross-user reads return
  `ErrNotFound`; `GET /api/books?readingStatus=` is user-scoped), ✅ for web
  push subscriptions / SNS device registrations (session 069: `ListByUser`
  scoping, cross-user unsubscribe/delete return `ErrNotFound` → 404), and ✅ for
  notification read state / recommendation dismissals (session 071: per-user
  join tables `notification_read_state` / `recommendation_dismissals` derive the
  flag via LEFT JOIN, so one user's read/dismiss never changes another's unread
  count, list, or visibility). Notifications and recommendations themselves stay
  global broadcast rows; per-user targeting/ownership of those rows is a Phase 6
  concern.
- Existing single-user data remains visible to the bootstrap admin after
  migration. ✅ Dual-path backfill covers ratings / reviews / reading status
  (session 068) and push subscriptions / device registrations (session 069);
  session 070 also covers late old-binary push/device inserts after bootstrap
  through migration triggers plus runtime repair.
- Device registrations and push notifications are user-owned. ✅ (session 069)
  `push_subscriptions` / `device_registrations` gain a nullable `user_id`
  (additive migrations `031`/`033`, hardened by ownership-repair migrations
  `032`/`034`); subscribe/register stamp the caller, list/unsubscribe/delete are
  user-scoped, late legacy NULL-owner rows are claimed to the bootstrap admin,
  and system broadcasts stay global.
- Each user can read and edit their own profile and preferences and export their
  own data, and can self-deactivate where allowed. ✅ (session 072)
  `GET`/`PUT /api/profile` are principal-scoped (defaults on a no-row account;
  display-name and per-namespace preference updates with validation),
  `GET /api/profile/export` returns only the caller's own profile / preferences
  / ratings / reviews / reading status (cross-user content never appears),
  and `POST /api/profile/deactivate` disables the account and revokes all
  sessions while refusing to remove the last active instance admin (409). Typed
  preferences are backed by the additive `user_preferences` table (SQLite
  migration `034` / Postgres migration `036`); net-new, so no backfill is
  required. Hard data-erasure account deletion is done (session 076):
  `POST /api/profile/delete` anonymize-tombstones the users row and erases all
  per-user content in one serializable transaction (idempotent,
  last-active-instance-admin guarded, 204 on success); no migration required.

### Tests

- [x] Migration backfill tests from old global rows. ✅ (session 068)
      `migration_030_user_scope_backfill_test.go` (already-bootstrapped, replays
      the real migration) and `identity_bootstrap_backfill_contract_test.go`
      (fresh-install, dual-DB) cover both upgrade orderings for
      ratings / reviews / reading status.
- [x] Cross-user privacy tests. ✅ (session 068) Dual-DB contract coverage:
      cross-user isolation, composite uniqueness, cross-user `ErrNotFound`, and
      per-user `CountByStatus` for ratings / reviews / reading status, plus
      user-scoped `BookRepository.List` reading-status filtering.
- [x] Device / push ownership tests. ✅ (session 069) Dual-DB contract coverage
      for `push_subscriptions` / `device_registrations`: `Create` stamps
      `user_id`, `ListByUser` isolation (decoy row owned by a second user),
      cross-user `GetByIDForUser` / delete return `ErrNotFound` (victim row
      survives), `userID <= 0` guards, plus migration-time + bootstrap-time
      backfill tests, rolling-deploy additive-insert ownership-recovery guards,
      and runtime NULL-owner repair diagnostics. End-to-end handler tests assert
      per-user list isolation, cross-user 404, and unauthenticated 401.
- [x] Notification read-state ownership tests. ✅ (session 071) Dual-DB contract
      coverage in `notifications_contract_test.go`: per-user `is_read` isolation
      with a decoy notification read by a second user, cross-user invisibility
      (userA MarkAsRead/MarkAllAsRead leaves userB unread), `MarkAsRead`
      idempotency (ON CONFLICT no-op), per-user `MarkAllAsRead`, per-user
      `UnreadCount` baseline+delta, `userID <= 0` guards on every new method, the
      vestigial global `is_read` column staying untouched, plus migration-time
      (`migration_033_read_dismiss_backfill_test.go`) and bootstrap-time
      (`identity_bootstrap_backfill_contract_test.go`) join-row backfill tests.
      End-to-end handler tests
      (`notification_recommendation_user_scope_test.go`) assert per-user
      read-state isolation, cross-user non-leakage, and unauthenticated 401.
- [x] Recommendation dismissal ownership tests. ✅ (session 071) Dual-DB contract
      coverage in `recommendations_contract_test.go`: per-user `dismissed`
      isolation with a decoy recommendation dismissed by a second user,
      cross-user invisibility, `Dismiss` idempotency, per-user `ListByBookID` /
      `ListRecent` filtering, `userID <= 0` guards, and the vestigial global
      `dismissed` column staying untouched; plus the shared migration-time and
      bootstrap-time backfill tests and the end-to-end handler test.
- [x] Profile export + deactivation tests. ✅ (session 072) End-to-end handler
      coverage in `internal/api/profile_test.go`: default preferences on a
      no-row account, display-name + notification + reading preference updates
      (including partial-update isolation), validation 400s for empty display
      name / out-of-range theme / out-of-range default book view, export with
      non-null empty arrays plus seeded ratings/reviews/reading-status and
      cross-user isolation (a second user's content never appears, proven in
      both directions), self-deactivation (status=disabled + session
      revocation), the last-active-instance-admin 409 guard, a non-last-admin
      success path, and unauthenticated 401 on all four routes.
- [x] hard-delete tests. ✅ (session 076) `internal/db`
      `account_erasure_contract_test.go` is a dual-DB (`runRepositoryContract`)
      contract for `PurgeAndTombstoneAccountGuardingLastActiveAdmin`: it seeds a
      row in EVERY erase-list table for two users, asserts the users row survives
      as a tombstone (status=deleted, display_name="Deleted user",
      email/avatar nulled), every erase-list table has zero rows for the deleted
      user, the second user's rows in every table survive (cross-user safety),
      and invitation references to the tombstone are untouched; it also covers
      the last-active-admin guard with atomic rollback (a seeded rating
      survives), a non-last admin success, a disabled (already-deactivated) user
      not being blocked, idempotency (second call → AlreadyDeleted), the
      `userID <= 0` guard, and a cross-check that the test's erase list matches
      the production `purgeAccountChildTables` set. `internal/api`
      `profile_test.go` adds handler coverage: 204 on success with the user
      tombstoned and a previously-valid session token failing auth (401) on a
      follow-up request, 409 when the caller is the sole active admin (nothing
      erased), cross-user isolation, and 401 unauthenticated.
- [x] Audit trail foundation tests. ✅ `TestAuditEventRepositoryContract`
      covers append-only audit event recording, newest-first pagination,
      metadata round-trips, filters, validation, user-agent capping, direct
      update/delete trigger failures, and SQLite/Postgres contract discovery.
      `TestAuditEventTransactionalRollbackContract` proves audited invitation
      creation rolls back when the audit row cannot be written.
      API coverage asserts only instance admins can list audit events and
      verifies invitation create/revoke/redeem, invite-redemption membership
      grant, direct membership grant/revoke, book-format download,
      trusted-proxy IP attribution, and invitation/OIDC/recovery failure and
      rate-limit audit rows are emitted.

## Phase 6: Library Membership Authorization

### Goal

Enforce library-scoped access everywhere catalog or media data can leak.

### Implementation

- [x] Add library and membership foundation schema/repositories. ✅
      `libraries` and `library_memberships` now exist in SQLite/Postgres,
      with dual-DB repository contracts and invite-redemption membership
      binding.
- [x] Add library ownership to books and source/import results. ✅
      Books, source configs, import history, and Calibre library roots now carry
      default-library-backed ownership in SQLite/Postgres. LibraryThing TSV/RSS,
      scheduled source sync, JSON/CSV import paths, Calibre sync, and
      work-key/ISBN/title-author dedupe now keep ownership scoped to the target
      library; source config labels are unique per library rather than
      instance-wide.
- [x] Add membership-aware query filters for:
  - [x] Book lists, search, detail, relationships reads, source/media counts,
        recent feed, covers, formats, and downloads. ✅ BookService now exposes
        principal-aware list/search/detail/count methods backed by SQL-level
        `library_memberships` filters; media handlers preflight the same
        visibility check before serving files.
  - [x] Book metadata mutations and relationship mutations. ✅ Create/update/
        delete/relationship writes now require instance admin, library_admin, or
        contributor access to the owning library; readers can browse but cannot
        edit.
  - [x] User-content book surfaces. ✅ Ratings, reviews, reading-status lists
        and counts, personal recommendations, and recent generated
        recommendations are scoped to books visible to the caller.
  - [x] Calibre per-book overlap projections. ✅ Presence and version timelines
        now require principal-visible book access before exposing Calibre
        metadata.
  - [x] Contacts/loans where applicable. ✅ Active, by-contact, by-book, detail,
        create, and return loan routes now use membership-aware loan reads and
        book edit gates.
  - [x] Notifications. ✅ Notifications carry a nullable `library_id`
        (SQLite migration `041`, Postgres `045`): a library-scoped notification
        is visible only to active members of that library, a SYSTEM (NULL
        library) notification only to instance admins, and instance admins see
        all. `NotificationService` exposes principal-aware
        list/detail/unread-count/mark/hide methods backed by SQL-level
        `library_memberships` filters (reusing `bookVisibleToUserCondition`),
        and the SSE `/api/notifications/stream` filters each frame to the
        caller's active memberships. Per-user read/hide state is preserved.
- [x] Gate admin/operator surfaces. ✅ Every operator surface requires an
      admin-scoped session via `adminScopedRoutes`
      (`route-classification.yaml` classification `admin-scoped`), enforced by
      `routeAuthenticationMiddleware`, kept in sync with the fixture by
      `TestRouteAuthenticationMiddlewareMatchesClassificationFixture`, proven
      for every admin-scoped route by
      `TestRouteAuthenticationMiddlewareRejectsNonAdminForEveryAdminScopedRoute`,
      and exercised end-to-end (401/403/allow) by
      `TestAdminScopedRoutesRejectNonAdminBearer`:
  - source configs — admin-scoped.
  - imports — admin-scoped (write/delete); per-library history reads are
    library-scoped.
  - filesystem browser — admin-scoped (instance).
  - backups — admin-scoped (instance).
  - dependency management — admin-scoped (instance).
  - observability exports — admin-scoped (instance).
  - unsafe admin endpoints — `unsafeAdmin` token/loopback middleware.
- [x] Make authorization service-level, not only handler-level. ✅ Book,
      user-content, recommendation-list, loan, notification, enrichment-job, and
      now `ActivityService` aggregation services all expose principal-aware
      methods. `ActivityService.List`/`Subscribe` take an `*AuthPrincipal` and
      apply the same audience policy as the underlying routes (enrichment jobs
      library-admin-scoped, instance-scoped kinds instance-admin-only), closing
      the last service-layer gap.
- [x] Ensure list endpoints never fetch all rows then filter in memory for
      security-sensitive resources. ✅ Catalog, user-content, recommendation,
      loan, notification, and enrichment-job list/count endpoints use SQL-level
      membership filters. The `ActivityService` aggregation is the one
      intentionally-in-memory exception: it is an unpaginated, bounded snapshot
      of the handful of in-flight jobs (not a row-backed list), so its
      per-entry audience filter runs in Go after the bounded fetch.
- [x] Membership-filter the notification Create-time fan-out (Web Push, SNS,
      and the `/api/events` bus frame) before wiring any production notification
      producer. ✅ `NotificationService.Create` now fans persisted notifications
      through audience-aware delivery paths: Web Push and SNS enumerate
      recipients with SQL-level `ListPushEnabledForNotification` filters
      (SYSTEM notifications → active instance admins only; library-scoped
      notifications → active instance admins plus active members of the target
      library, respecting disabled users, revoked memberships, and push
      preferences), while `/api/events` filters every notification SSE frame
      that names a notification resource by re-checking the live DB for active
      user status plus current instance-admin/library membership before writing
      bytes. Missing notification-service wiring, missing principals, malformed
      resources, revoked access, disabled users, and invisible notifications all
      fail closed. Async Web Push/SNS sends snapshot the persisted notification
      model before goroutine launch so a caller cannot mutate `LibraryID` after
      `Create` returns and redirect title/body fan-out. The old "no production
      producers while fan-out is unsafe" tripwire was retired in favor of
      contracts pinning the filtered fan-out seams:
      `TestNotificationDeliveryPreferencesContract`,
      `TestEventsHandlerStreamFiltersNotificationCreatedByPrincipalVisibility`,
      `TestEventsHandlerStreamDeliversSystemNotificationCreatedToInstanceAdmin`,
      `TestEventsHandlerStreamDropsNotificationCreatedWhenNotificationServiceMissing`,
      `TestEventsHandlerStreamFiltersNotificationLifecycleResourceIDs`,
      `TestEventsHandlerStreamRechecksSystemNotificationAudienceAfterAdminRevoked`,
      `TestEventsHandlerStreamRechecksLibraryNotificationAudienceAfterUserDisabled`,
      `TestRegisterRoutesWiresEventsHandlerWithNotificationService`, and
      `TestNotificationCreateUsesAudienceScopedPushFanout`, plus
      notification-package contracts proving `SendNotificationFromModel` uses
      the audience-scoped repositories.
- [x] Wire LibraryAdmin principals so `admin_scope: library` routes
      (source configs, imports) gate by library_admin instead of failing closed
      to instance_admin. ✅ `AuthPrincipal` now carries a `LibraryRoles`
      map of active (non-revoked) per-library roles, eager-loaded in
      `principalForUserSession`/`AuthenticateBearerToken` via the new
      `IdentityService.WithMemberships(libraryMembershipRepo)` wiring, with
      nil-safe helpers `IsLibraryAdminOf` / `IsLibraryAdminOfAny` /
      `AdminLibraryIDs` / `LibraryRole`. The route middleware now applies a
      dual-layer gate (ADR 0002 §D7): a `libraryAdminScopedRoutes` subset
      (the 10 source-config routes + the 3 POST imports + DELETE import
      history) admits any principal who can administer at least one library
      (`IsLibraryAdminOfAny`), and every handler narrows the grant to the
      resource's own library via `requireLibraryAdmin` — source-config
      create/get/update/delete/test/sync/import/schedule (the dispatch
      endpoints inherit the check from `loadConnector`), `ListConfigs`
      SQL-filtered to the caller's admin libraries via the new
      `SourceConfigRepository.ListByLibraryIDs`, and the import
      csv/librarything/json handlers resolving + authorizing a `libraryId`
      form field (defaulting to `DefaultLibraryID`) before routing through the
      `*ToLibrary` service variants, with `DeleteHistory` re-fetching the
      record to check its own library. Cross-library lookups of an existing
      resource by id hide existence (`authorizeExistingLibraryResource` →
      404, matching the catalog read convention) while caller-named target
      writes (create, import-to-library) return 403. Every other admin-scoped
      route remains gated to a full instance admin. Covered by `AuthPrincipal` helper unit
      tests, an `AuthenticateBearerToken` membership-load/revoked-exclusion
      test, the `ListByLibraryIDs` dual-DB contract slice, the
      `TestRouteAuthenticationMiddlewareLibraryAdminGate` admit/deny matrix
      over every admin-scoped route, the per-library handler enforcement
      matrices for source configs and imports, and the
      `TestLibraryAdminScopedRoutesAreLibraryClassified` /
      `TestLibraryClassifiedRoutesArePartitioned` fixture-partition guards.
      Sync configs joined this gate in a later slice (migration
      `042`/`046`), and enrichment jobs joined in a further slice (migration
      `043`/`047`), so EVERY `admin_scope: library` route group is now
      per-library library-admin enforced. The
      `TestLibraryClassifiedRoutesArePartitioned` `pendingInstanceEnforcement`
      bucket is now empty.
- [x] Give sync configs (`ebook_sync_configs`) a `library_id` dimension and
      move their `admin_scope: library` routes into per-library library-admin
      enforcement. ✅ SQLite migration `042_sync_library_scope.sql` / Postgres
      `046_sync_library_scope.sql` add a nullable `library_id` to BOTH
      `ebook_sync_configs` and `ebook_sync_events` (backfilled to
      `DefaultLibraryID`, with an SQLite `AFTER INSERT` repair trigger /
      Postgres `DEFAULT 1` so old binaries that do not bind the column keep
      working during rolling deploys). The 9 `/api/sync/*` routes now apply the
      ADR-0002 §D7 dual-layer gate: the middleware admits any
      `IsLibraryAdminOfAny` principal (`libraryAdminScopedRoutes`), and every
      handler narrows the grant to the resource's own library —
      `requireLibraryAdmin` (403) for the caller-named create target,
      `authorizeExistingLibraryResource` (404 existence-hiding) for
      config-by-id reads/updates/deletes and start/stop, and SQL-level filtering
      via `SyncRepository.ListConfigsByLibraryIDs` /
      `ListEventsByLibraryIDs` for the list/events surfaces. Ingested sync
      events inherit the triggering config's library. Covered by the
      `TestSyncHandler_LibraryAdminPerLibraryEnforcement` per-library matrix,
      the dual-DB `TestSyncRepositoryContract` library-scope slices (raw
      on-disk `library_id` probes for the default/explicit branches on both
      tables), and the `TestLibraryClassifiedRoutesArePartitioned` guard (sync
      routes moved out of the pending bucket).
- [x] Give enrichment jobs (`enrichment_jobs`) a `library_id` dimension and move
      their `admin_scope: library` routes into `libraryAdminScopedRoutes` with
      per-library `requireLibraryAdmin` handler enforcement, completing the
      library-admin gating for the LAST `admin_scope: library` route group. ✅
      SQLite migration `043_enrichment_library_scope.sql` / Postgres
      `047_enrichment_library_scope.sql` add a nullable `library_id` to
      `enrichment_jobs` (backfilled to `DefaultLibraryID`, with an SQLite
      `AFTER INSERT` repair trigger / Postgres `DEFAULT 1` for old-binary
      rolling-deploy compatibility). Every job belongs to exactly one library.
      Distinct from the sync slice because enrichment jobs MUTATE book metadata:
      `ListBookIDsForEnrichmentFilter` is now constrained to the authorized
      library on BOTH paths — the composite filter seeds `b.library_id = ?` as
      its first condition, and the explicit-`bookIds` path intersects the
      scanned rows with the library in Go (preserving the batch-helper AST
      contract by leaving `int64InClauseArgs` output unmodified) — so a library
      admin cannot enrich books in other libraries. The per-job global
      single-active-job index stays unchanged (one active job server-wide —
      decided 2026-06-06; the migrations leave `idx_enrichment_jobs_one_active`
      untouched). The 6 `/api/enrichment/jobs/*` routes now apply the ADR-0002
      §D7 dual-layer gate: the middleware admits any `IsLibraryAdminOfAny`
      principal, and every handler narrows the grant — `Enqueue`/`Preview`
      resolve+authorize the caller-named target (`requireLibraryAdmin`, 403);
      `GetJob`/`CancelJob` fetch then `authorizeExistingLibraryResource` (404
      existence-hiding); `List`/`GetActive` branch on `principal.InstanceAdmin`
      vs the SQL-filtered `ListJobsByLibraryIDs` / `GetActiveJobForLibraries`.
      The `Enqueue` 409 conflict echoes the active job id ONLY when the caller
      may administer that job's library (`activeJobIDVisibleTo`), else 0, so a
      cross-library active job id never leaks. The worker keeps using the
      GLOBAL `GetActiveJob` and processes the pre-resolved, already-scoped
      `enrichment_job_books` set. Covered by the dual-DB
      `TestEnrichmentJobsRepositoryContract` library-scope slices (on-disk
      `library_id` probe, scoped active/list reads), the
      `TestBookRepository_ListBookIDsForEnrichmentFilterContract` cross-library
      isolation cases, the `TestEnrichmentHandler_LibraryAdminPerLibraryEnforcement`
      per-library matrix (incl. the 409 id-hiding), the rolling-deploy
      legacy-insert backfill + trigger×one-active-index assertion, and the
      drained `TestLibraryClassifiedRoutesArePartitioned` bucket (now empty —
      every `admin_scope: library` route group is per-library enforced).
- [x] Membership-filter the `ActivityService` aggregation (`/api/activity` and
      its SSE stream). ✅ `ActivityService.List`/`Subscribe` now take an
      `*AuthPrincipal` and apply a per-entry audience filter
      (`entryVisibleTo`): the active enrichment job is surfaced only to a
      `library_admin` of `job.LibraryID` (instance admins see all), and the
      instance-scoped kinds (calibre sync, mega backup, deps) are
      instance-admin-only. The `/api/activity` and `/api/activity/stream`
      handlers resolve the principal first (401 for unauthenticated; the
      stream's check precedes any SSE byte), and the stream's initial snapshot
      reuses the same filtered `List`. Stream enrichment frames resolve the
      job's library via a new `activityEnrichmentRepo.GetJob` (resolves terminal
      jobs too, so a `completed` frame for a just-finished job still reaches its
      owning admin), memoized per-subscriber in a goroutine-local
      job-id→library-id cache so a burst of per-book progress frames costs at
      most one lookup. Every resolution failure (unparseable id, missing job,
      lookup error) and a nil principal fail closed. Covered by deterministic
      service-level tests (`TestActivityService_List_EnrichmentLibraryAudience`,
      `_List_InstanceScopedKindsAdminOnly`, `_Subscribe_FiltersByAudience` using
      a publish-order sentinel so the negative paths need no timing window) and
      HTTP-level tests (`TestActivityList_RejectsUnauthenticated`,
      `TestActivityList_HidesCrossLibraryEnrichmentJob`).
- [x] Add enrichment-dialog library-target parity (CLAUDE.md rule 61). ✅
      `EnrichmentFilterDialog` now derives finite administered-library targets
      from the auth context via `web/src/lib/library-targets.ts`, renders a
      Library selector for scoped library admins, and sends top-level
      `libraryId` on both preview and enqueue requests. Instance admins still
      omit `libraryId`, preserving the existing default-library behavior. The
      frontend `EnrichmentJob` type now includes the backend `libraryId` field
      for wire accuracy.
- [x] Add the first shared-library and direct membership-management API slice. ✅
      `GET /api/libraries` returns a SQL-filtered visible-library list
      (instance admins see all libraries; non-admin users see only active
      memberships). `GET /api/library-memberships?libraryId=...` lists
      membership rows plus user summary fields for an administered library.
      `PUT /api/library-memberships` grants, changes, or revokes an existing
      user's membership for an administered library, validates active target
      users for active grants, requires an existing row for revocation, and
      writes the membership mutation plus `membership_granted` /
      `membership_revoked` audit event in one DB transaction. The routes are
      documented in OpenAPI and exposed through the generated TypeScript client.
- [x] Add shared-library metadata create/update APIs. ✅
      `POST /api/libraries` creates shared libraries for instance admins, and
      `PUT /api/libraries` updates mutable metadata for instance admins or the
      target library's `library_admin`. Both writes validate trimmed names,
      update OpenAPI/generated TypeScript client contracts, and record
      transaction-coupled `library_created` / `library_updated` audit rows.

### Public Interfaces

- Visible shared-library discovery:
  - `GET /api/libraries` ✅ visible-library list for the current principal.
- Shared-library metadata management:
  - `POST /api/libraries` ✅ create a shared library as an instance admin.
  - `PUT /api/libraries` ✅ update shared-library metadata as an instance admin
    or target library admin.
  - Delete/archive shared libraries after retention and dependency semantics are
    defined.
- Direct existing-user membership management:
  - `GET /api/library-memberships?libraryId=...` ✅ member list for an
    administered library.
  - `PUT /api/library-memberships` ✅ grant/change/revoke an existing user's
    library role with transaction-coupled audit.
- Collection CRUD and membership-aware book assignment APIs. ✅
  `GET/POST/PUT/DELETE /api/collections` now list, create, update, and delete
  collections inside one library, while `GET/PUT/DELETE /api/collection-books`
  list and edit same-library book assignments. Reads are member-visible,
  writes require instance admin, library_admin, or contributor, readers are
  denied, and non-members/cross-library books are existence-hidden.

### Acceptance Criteria

- A non-member receives no metadata or search result leakage for a library.
- A reader can browse/download clean authorized files but cannot upload/edit.
- A contributor can upload and edit allowed metadata.
- A library admin can list, grant, change, and revoke existing-user memberships
  for libraries they administer. ✅
- A library admin can manage collections. ✅ Initial collection schema/API work
  is complete for metadata CRUD and same-library book assignments.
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
- Search/list leakage tests. ✅ Book list/search and notification
  list/detail/unread-count/stream leakage tests assert a non-member sees no
  rows from another library (and SYSTEM notifications stay admin-only).
- Download and cover authorization tests. ✅
- Book mutation role tests. ✅
- User-content, recent recommendation, Calibre presence/version, and loan
  membership-scope tests. ✅
- Notification membership-scope tests (repo contract, service, end-to-end HTTP,
  and live SSE frame filtering). ✅
- Admin surface access tests. ✅ Parametrized non-admin 403 over every
  admin-scoped route, the unsafe-admin token/loopback guard suite, and the
  end-to-end `TestAdminScopedRoutesRejectNonAdminBearer` 401/403/allow matrix
  across config, deps, source configs, sync, filesystem, and backups surfaces.
- Shared-library, direct membership-management, and collection tests. ✅
  `TestLibrariesListScopesToPrincipalMemberships` asserts member-visible
  library lists are SQL-filtered and instance admins see all libraries.
  `TestLibraryMembershipManagementPerLibraryAuthorizationAndAudit` asserts
  library admins can list/grant/revoke only inside administered libraries and
  that direct grant/revoke writes emit audit events.
  `TestCollectionRepositoryContract` covers SQLite/Postgres collection CRUD,
  visibility filtering, same-library assignment, idempotent duplicate adds, and
  cascade deletion. `TestCollectionAPIsMembershipAuthorizationAndBookAssignment`
  covers member reads, reader mutation denial, contributor writes,
  cross-library hiding, and same-library book assignment.

## Phase 6.5: Product UX And Design System Foundation

### Goal

Turn the Claude Design export into the canonical, accessible product design
system before broad upload, variant, OPDS, and mobile feature work expands the
UI surface area.

### Implementation

- [x] Add `.llm/design-system.md` as the production design contract for future UI
      generation and reviews. ✅ It documents the warm/paper/dusk theme family,
      typography, density, shell, primitives, cover behavior, and accessibility
      rules derived from the Claude Design export.
- [x] Start the web token bridge from the Claude Design export into
      `web/src/index.css`. ✅ The live Tailwind theme now exposes the warm,
      paper, and dusk semantic palette, density variables, serif/sans/mono
      stacks, and Claude-compatible aliases while preserving existing
      `--color-*` tokens.
- [x] Start adapting shared web primitives and shell chrome. ✅ Buttons, cards,
      badges, inputs, selects, tables, skeletons, realtime/status pills, cover
      placeholders, and the global admin shell now follow the new token and
      density model.
- [x] Add first design-system regression checks. ✅ Built-in primary action
      states now have AA contrast coverage, and active reading-status controls
      are guarded against low-contrast text/background pairings.
- [x] Decide the long-term role of `design-system/`: canonical reference,
      exploratory prototype, or generator input. ✅ `design-system/` is now a
      checked-in reference artifact only; `.llm/design-system.md`,
      `web/src/index.css`, `web/src/components/ui/`, and
      `apps/mobile/src/theme/` are the production sources of truth. The decision
      is captured in `docs/adr/0004-design-system-source-of-truth.md`, and
      `scripts/check-design-system-contracts.mjs` now rejects production
      JS/TS imports from `design-system/` so prototype globals cannot bypass
      typed primitives, token parity, or accessibility coverage.
- [x] Finish productionizing shared primitives. ✅ Added accessible,
      token-driven primitives under `web/src/components/ui/`, each with red-green
      Vitest coverage and a shared `status-tone.ts` (icon/color/role/surface) +
      `mergeRefs` (`@/lib/utils`) seam. Adoption across existing surfaces is the
      separate "Migrate high-value web surfaces" item below.
  - icon button — `IconButton` (`icon-button.tsx`) reuses the `Button` visual
    contract at square sizes and forces an accessible name via a required
    `label`.
  - avatar — `Avatar` (`avatar.tsx`) with an image → initials → person-icon
    fallback chain and a `role="img"` accessible name.
  - tabs/segmented controls — `Tabs`/`TabsList`/`TabsTrigger`/`TabsContent`
    (`tabs.tsx`): WAI-ARIA tablist, roving tabindex, arrow/Home/End automatic
    activation, `line`+`segmented` variants, controlled/uncontrolled value, and
    a keyboard entry point even when no value matches a tab.
  - menus/dropdowns — `DropdownMenu` family (`dropdown-menu.tsx`): WAI-ARIA menu
    button with arrow/Home/End navigation, first-character type-ahead,
    Escape/Tab close, outside-click dismissal, and focus restoration to the
    trigger.
  - toast/status banners — transient `ToastProvider`/`useToast` (`toast.tsx`)
    with two always-mounted live regions (polite + assertive) for reliable
    announcement, plus the inline `Banner` callout (`banner.tsx`).
  - upload/status/progress widgets — accessible determinate/indeterminate
    `Progress` (`progress.tsx`); file upload continues through the existing
    `FileUploadButton`, and status surfaces use `Banner`/`Toast`/`Pill`.
- [ ] Migrate high-value web surfaces to the new design system:
  - [x] Auth/login/invite/bootstrap/callback states. ✅ Public auth pages now
        render through a design-system auth shell with semantic warm/paper/dusk
        token surfaces, an eyebrow brand mark, serif accessible headings, and
        shared `Banner`-backed error states for bootstrap, invite redemption,
        and OIDC callback failures.
  - [x] Setup and library-seed onboarding. ✅ Added a shared production
        onboarding shell and step-intro primitive for setup and library seeding,
        with the `ll-eyebrow` brand treatment, `ll-serif` accessible current
        step headings, semantic token surfaces, and shared `Banner` status
        states for setup errors, warnings, and successes. Focused tests pin the
        shell contract, dependency-mode retry behavior, and stale delayed
        advance cleanup across wizard/seed navigation.
  - [x] Dashboard. ✅ Added a reusable production `PageShell` primitive and
        migrated the dashboard header onto the shared page-shell contract with
        an `ll-eyebrow` section label, token-scale `ll-serif` page title, and
        `Button`-backed header action while preserving the existing linked
        stat-card, data-error, empty-state, source/media strip, and density
        contracts. Focused tests pin the page-shell marker/header contract and
        zero-count reading-shelf badge links.
  - [x] Library page shell/header for grid/list/filtering. ✅ Migrated the
        Library surface onto the reusable `PageShell` contract with a
        standardized `ll-eyebrow` catalog label, token-scale `ll-serif`
        heading, and shared `Button` actions for search exit, enrichment, and
        add-book flows while preserving the existing search/filter/grid/list
        body behavior.
  - [x] Library empty catalog state. ✅ The unfiltered empty-library body now
        renders through shared `EmptyState` with the preserved title,
        description, and add-book action as an internal link.
  - [x] Library filtered empty-results state. ✅ The filtered zero-results body
        now renders through shared `EmptyState` with the preserved copy and a
        native clear-filters command button.
  - [x] Library search empty-results state. ✅ The full-text search zero-results
        body now renders through shared `EmptyState` with the preserved query
        copy and a native clear-search command button.
  - [x] Library loading states. ✅ Grid and list loading bodies now keep their
        existing skeleton layouts inside an accessible busy/live loading region
        with stable view-mode hooks and screen-reader labels.
  - [x] Library error states. ✅ Catalog and search fetch failures now render
        through a Library-scoped degraded-state wrapper around `DataErrorState`,
        preserving subtle status semantics and retry behavior with stable
        query/view-mode hooks.
  - [x] Library selected-action bar. ✅ Bulk selection now renders through a
        Library-scoped action bar with a dedicated polite selection status,
        named action group, stable selected-count hooks, and mobile-first
        stacked-to-inline layout while preserving Clear and Enrich selected
        behavior.
  - [x] Library filter controls. ✅ The Library filter panel now renders as a
        named design-system region with visible `FormField` labels for scalar
        controls, semantic fieldset/legend groups for source and media-type
        checkboxes, an active-filter marker, and a mobile-first stacked control
        layout while preserving URL-backed filter behavior.
  - [x] Library grid/list selection controls. ✅ Bulk selection now uses the
        shared `Checkbox` primitive in both grid cards and list rows, exposes
        stable selected-state hooks, highlights selected list rows through the
        shared table selected-state contract, and preserves row/card navigation
        prevention for checkbox clicks.
  - [x] Library list row/table density. ✅ List view now exposes a named
        `Library books` table with a stable list-table hook, comfortable density
        markers on the table and rows, selected-row state styling, compact
        cell-padding markers, and a responsive minimum table width for narrow
        viewports.
  - [x] Library grid card/body density. ✅ Grid view now exposes a stable
        `library-grid` hook with comfortable density markers, mobile-safe
        `auto-fill` card tracks, matching loading-skeleton grid spacing, and
        min-width-safe card wrappers while preserving the shared `BookCard`
        primitive and bulk-selection behavior.
  - [x] Library responsive mobile layout audit. ✅ Search controls now use
        labeled search semantics plus min-width-safe mobile-first wrappers, the
        view/pagination toolbar stacks on narrow screens with pressed-state view
        buttons and no empty search-mode placeholder, pagination controls can
        wrap, and the app shell main column is `min-w-0` so wide list tables
        scroll inside their table wrapper instead of widening the page. A
        Playwright audit covers catalog, list, and search modes at mobile,
        tablet, and desktop widths.
  - [x] Book Detail page shell/header. ✅ Migrated the Book Detail success
        state onto the shared `PageShell` contract with a design-system eyebrow,
        serif token-scale title, subtitle/source/media summary row, and shared
        `Button` actions for back, Calibre history, edit, and delete while
        preserving the existing detail body and dialogs.
  - [x] Book add/edit form page shell/header. ✅ Migrated the create/edit book
        form success states onto `PageShell` with a shared `Book form` eyebrow,
        serif token-scale title, loaded-book description in edit mode, and an
        accessible shared back action while preserving the existing form card,
        metadata editor, and submit/cancel behavior.
  - [x] Book add/edit core form fields. ✅ Added a shared `FormField` primitive
        for label/control/required/help/error wiring, migrated the BookForm core
        text/number/date/textarea controls onto it, and made the page/language
        metadata pair mobile-first with a `sm:grid-cols-2` layout.
  - [x] Book add/edit cover image path browser. ✅ Migrated the Cover Image Path
        field from a raw text-only path entry to `PathInputWithBrowser` in file
        mode, limited to common image extensions, and normalizes browser-picked
        files under the active Calibre root or its canonical filesystem path
        back to the Calibre-relative `coverImagePath` contract. The browser
        stays disabled while the active root/canonical-root queries are still
        loading, and absolute-path plus URL-shaped submit errors are announced
        on the cover field.
  - [x] Book add/edit form-level status errors. ✅ Migrated title/page-count and
        create/update mutation failures from a raw destructive paragraph to the
        shared `Banner` error status with `role="alert"` semantics and focused
        coverage for validation and API-failure paths.
  - [x] Book edit metadata editor status and control wiring. ✅ Migrated
        relationship save/quick-add failures to shared `Banner` error status
        and wrapped the author/category/tag select controls plus quick-add
        author input in `FormField` so labels, descriptions, and stable
        field markers are consistent with the rest of BookForm.
  - [x] Book edit metadata editor relationship-list/removal refinements.
        ✅ Linked authors, categories, and tags now render as semantic lists, and
        their remove affordances use the shared `IconButton` contract with
        accessible labels, hover titles, focus styling, and disabled state.
  - [x] Book Detail body relationship-list refinements. ✅ Linked authors,
        categories, and tags in the read-only detail body now render as named
        semantic lists with list items while preserving lookup fallbacks and tag
        color badges.
  - [x] Book Detail body row-list/action refinements. ✅ Available editions,
        edition copies, and populated loan history now render as explicitly
        named markerless lists, and their download/view-all row actions route
        through shared `Button` styling while preserving href/download behavior.
  - [x] Book Detail delete-dialog status refinements. ✅ Delete mutation
        failures now render through the shared `Banner` error status with
        `role="alert"` semantics while preserving the existing dialog copy and
        retry/cancel controls.
  - [x] Book Detail fallback-state shell refinements. ✅ Loading, load-error,
        invalid-ID, and missing-book states now render through the shared
        `PageShell` with the production back action while preserving existing
        loading skeleton, retry, and not-found copy.
  - [x] Book Detail empty body-state refinements. ✅ Empty Editions & Copies and
        Loan History card bodies now render through the shared `EmptyState`
        primitive while preserving existing empty-state copy.
  - [x] Book Detail relationship-query state refinements. ✅ The Authors,
        Categories & Tags card now remains visible during relationship loading
        and load failures, using skeleton rows and compact `DataErrorState`
        retry affordances while preserving linked, fallback, empty, and
        last-known relationship data during failed background refetches.
  - [x] Book Detail loan-history loading-state refinements. ✅ The Loan History
        card now exposes a named busy status with stable test hooks while
        preserving its existing skeleton layout before loans resolve.
  - [x] Book Detail enrichment-panel status refinements. ✅ Metadata fetch
        failures, apply validation failures, apply mutation failures, and apply
        success now render through shared `Banner` statuses while preserving
        existing copy, roles, and selection-preservation behavior.
  - [x] Book Detail enrichment-panel source-summary refinements. ✅ Current
        source results and previous enrichment sources now render as
        heading-labeled semantic lists with stable hooks while preserving source
        names, fetched timestamps, statuses, and expand controls.
  - [x] Book Detail enrichment-panel apply-table refinements. ✅ The Apply to
        Book selector now exposes a named, described table, per-field source
        selects announce both field and purpose, and apply/dismiss controls sit
        in a named action group while preserving dynamic apply counts and
        existing selection behavior.
  - [x] Contacts page shell/header. ✅ The Contacts list now uses the shared
        production `PageShell` with the design-system eyebrow, serif page title,
        stable shell/header hooks, and existing Add Contact dialog action while
        preserving search, loading/error/empty states, cards, and pagination.
  - [x] Loans page shell/header. ✅ Active Loans now uses the shared production
        `PageShell` with the design-system eyebrow, serif page title, stable
        shell/header hooks, and the existing successful-load summary while
        preserving loading/error/empty states, loan rows, return actions, and
        mutation-error behavior.
  - [x] Contact Detail loaded page shell/header. ✅ The loaded contact detail
        view now uses the shared production `PageShell` with the design-system
        eyebrow, serif contact title, stable shell/header hooks, Back/Edit
        actions, and the existing email/phone summary while preserving contact
        info, loans, edit dialog, return actions, and mutation-error behavior.
  - [x] Contact Detail fallback shells. ✅ Loading, load-error, invalid-ID, and
        missing-contact states now render inside the shared production
        `PageShell` with stable shell/header hooks, serif fallback titles, and a
        shared Back to Contacts action while preserving skeleton, retry, and
        not-found copy.
  - [x] Contact Detail information card. ✅ The Contact Information card now
        exposes a stable card/list hook and renders contact fields through the
        shared semantic `KVList`/`KV` primitive with heading semantics while
        preserving optional name, email, phone, address, and notes content.
  - [x] Contact Detail edit dialog. ✅ The Edit Contact dialog now routes its
        name, email, phone, address, and notes controls through the shared
        `FormField` primitive with stable edit-field hooks and required-state
        announcement, and update failures render through the shared error
        `Banner` while preserving prefill, submit, close, and mutation
        behavior.
  - [x] Contact Detail loans body. ✅ The loans card now exposes stable hooks,
        a named busy loading status, shared compact empty-state semantics, and a
        named table for populated loans while preserving View all loans,
        per-loan status badges, return actions, and mutation-error behavior.
  - [x] Active Loans body. ✅ The Active Loans page body now exposes a stable
        body hook, named busy loading status, shared empty-state coverage, and a
        named table for populated loans while preserving contact links, overdue
        highlighting, status badges, return actions, and mutation-error
        behavior.
  - [x] Loan return failure banners. ✅ Contact Detail and Active Loans return
        mutation failures now render through the shared error `Banner` with
        alert semantics while preserving row return actions, pending disabled
        states, query invalidation, and retry behavior.
  - [x] Contacts body. ✅ The Contacts list body now exposes stable hooks, a
        named busy loading status, shared empty/filtered-empty states under the
        body, and a named semantic contacts list while preserving search
        filtering, cards, Add Contact affordances, detail links, and pagination.
  - [x] Contacts card details. ✅ Contacts cards now render optional email,
        phone, and notes through the shared semantic `KVList`/`KV` primitive
        with stable per-card detail hooks and labelled contact-detail lists
        while preserving card titles, optional-row omission, detail links, and
        filtering behavior.
  - [x] Contacts filter control. ✅ The Contacts name filter now renders as a
        named search form with a shared `FormField` label, stable
        `contacts-filter` hook, searchbox semantics, and preserved placeholder,
        local filtering, and filtered-empty behavior.
  - [x] Contacts pagination controls. ✅ Contacts pagination now renders as a
        named navigation landmark with a live range status, stable pagination
        hooks, and a labelled Previous/Next action group while preserving
        limit/offset requests, disabled states, and page navigation behavior.
  - [x] Contacts add-contact dialog. ✅ The Add Contact dialog now routes its
        name, email, phone, address, and notes controls through the shared
        `FormField` primitive with stable field hooks and required-state
        announcement, and create failures render through the shared error
        `Banner` while preserving submit, reset, and close behavior.
  - [x] Remaining contacts and loans surfaces. ✅ Contacts, Contact Detail, and
        Active Loans now render through production page shells, shared form
        fields, semantic bodies/lists/tables/KV rows, shared empty/loading/error
        states, mutation failure banners, filter/search controls, pagination,
        and dialog contracts while preserving routing, mutations, cache
        invalidation, and existing accessible labels.
  - [x] Membership management UI. ✅ The route shell, existing-row role
        change/revoke controls, instance-admin and target library-admin
        library-invitation creation, existing-user discovery/search, and
        known-user-ID grants are shipped.
    - [x] Membership management web API wrappers. ✅ The web `fetchApi` layer
          now wraps `/api/libraries` and `/api/library-memberships` list/upsert
          operations with domain payload types, auth-refresh behavior, focused
          URL/body tests, and neutral MSW defaults for future routed membership
          UI tests.
    - [x] Membership management read-only route shell. ✅ `/settings/memberships`
          now renders through the production `PageShell`, appears in Tools
          navigation, lists managed libraries, loads the selected library's
          membership rows, and exposes a named membership table while preserving
          auth-refresh API behavior, route reachability, loading/error/empty
          states, and deferred mutation controls.
    - [x] Membership management role update controls. ✅ Membership rows now
          expose member-specific role selects and Save actions wired to
          `PUT /api/library-memberships`, allowing existing memberships to move
          between library admin, contributor, reader, and revoked roles while
          preserving selected-library scoping, auth-refresh API behavior, table
          semantics, disabled unchanged rows, mutation invalidation, and
          deferred invite/add-existing-user workflows.
    - [x] Membership management invite creation workflow. ✅ Instance admins and
          target library admins can create library-role invitations for the
          selected managed library directly from `/settings/memberships`, using
          the generated auth API client with bearer-session headers for
          `POST /api/auth/invitations`, library-scoped `library:<id>` request
          bodies, focused request tests, handler-level target-library
          authorization, and a one-time token field after creation.
    - [x] Membership management existing-user grant workflow. ✅ Library admins
          and instance admins can grant an active existing user to the selected
          managed library by known user ID and role through the existing
          `PUT /api/library-memberships` API, with a separate add-user mutation,
          focused request/error tests, membership-list invalidation on success,
          and backend rejection surfaced through a shared `Banner`.
    - [x] Membership management user discovery/search. ✅ The Memberships route
          now searches active non-member users for the selected administered
          library via `GET /api/library-membership-candidates`, lets admins
          select a candidate to fill the grant form, preserves the known-ID
          fallback, and pins the backend query plus UI request/selection flow
          with focused tests.
  - [x] activity and observability. ✅ Activity, drill-down, and Observability
        surfaces now use production page shells, shared progress/status/table
        contracts, named record tables, keyboardable route-filter controls, and
        context-specific status badges while preserving realtime behavior, OTel
        filters, diagnostics, empty/loading/error states, and query wiring.
    - [x] Activity and Observability page shells. ✅ The top-level Activity
          and admin Observability routes now render through the shared
          `PageShell` primitive with stable root/header hooks and design-system
          eyebrows/titles while preserving activity loading/error/SSE behavior,
          observability realtime invalidation, and panel composition.
    - [x] Activity drill-down page shell. ✅ The `/activity/:kind/:id` drill-down
          now renders through the shared `PageShell` primitive with stable
          root/header/title hooks, a shell-level Back action/status badge, and
          the existing progress affordance while preserving OTel filter params,
          tab fetching, empty/record states, and terminal polling-stop behavior.
    - [x] Activity drill-down signal states. ✅ The Logs/Spans/Events signal
          panels now expose named busy loading statuses, compact shared retry
          error states, and shared empty-state hooks while preserving lazy tab
          fetches, OTel activity filter params, record rendering, retry
          behavior, and terminal polling-stop behavior.
    - [x] Observability queue progress bars. ✅ The Active jobs
          `QueueDepthPanel` now renders each job meter through the shared
          `Progress` primitive with per-job accessible names and canonical
          clamping/ARIA semantics while preserving visible percent labels,
          status badges, empty/error states, and `/api/activity` query behavior.
    - [x] Activity jobs list progress bars. ✅ The shared `JobsPanel` used by
          Activity now renders each row meter through the shared `Progress`
          primitive with canonical clamping/indeterminate ARIA semantics while
          preserving row links, status badges, cancel controls, diagnostics, and
          finite visible percent labels.
    - [x] Activity drill-down header progress. ✅ The `/activity/:kind/:id`
          header progress meter now renders through the shared `Progress`
          primitive with canonical clamping/indeterminate ARIA semantics while
          preserving the stable progress hook, accessible label, page shell,
          status badge, tabs, and OTel query behavior.
    - [x] Activity drill-down signal record tables. ✅ The Logs, Spans, and
          Events populated record tables now expose explicit accessible names
          while preserving tab activation, OTel filter params, row rendering,
          table columns, and existing empty/loading/error states.
    - [x] Observability logs and event-tail record tables. ✅ The dashboard Logs
          and Live event tail populated record tables now expose explicit
          accessible names while preserving severity filters, export menus, row
          rendering, load-older behavior, realtime event ordering, and existing
          empty/error states.
    - [x] Observability latency route legend buttons. ✅ The route-grouped
          latency chart legend entries now use native buttons for drill-down
          selection while preserving non-interactive legend labels, swatch
          styling, route filter requests, keyboard activation, and clear-filter
          behavior.
    - [x] Observability latency route-filter clear action. ✅ The active route
          filter clear control now exposes a specific accessible name while
          preserving the visible Clear label, button type, route-filter badge,
          unfiltered request restoration, and chart legend state.
    - [x] Observability dependency aggregate status badges. ✅ The Dependency
          health panel's aggregate healthy/degraded status badges now expose
          specific accessible names while preserving visible badge text,
          per-dependency row statuses, reasons, empty/error states, and
          `/api/system/status` query behavior.
    - [x] Observability active-job status badges. ✅ The Active jobs
          `QueueDepthPanel` row status badges now expose job-specific accessible
          names while preserving visible status text, badge variants, progress
          bars, progress labels, empty/error states, and `/api/activity` query
          behavior.
    - [x] Activity jobs list status badges. ✅ The shared `JobsPanel` row status
          badges now expose job-specific accessible names with stable
          activity-key disambiguators while preserving visible status text,
          badge variants, drill-down links, cancel controls, progress meters,
          diagnostics, empty/loading/error states, and compact rendering.
  - [x] imports/exports, ebook sync, source configuration, and Calibre screens.
        ✅ Import/export history, Ebook sync, Calibre, Sources settings, and
        setup wizard rows/actions/badges now expose context-specific accessible
        names while preserving visible labels, status variants, mutation
        wiring, confirmations, file-selection flows, schedule controls, and
        existing empty/loading/error states.
    - [x] Import/export and ebook sync history status badges. ✅ Import history
          and Sync Events table status badges now expose row-specific
          accessible names with stable import/event id disambiguators while
          preserving visible status text, badge variants, semantic tone classes,
          filenames, record counts, format badges, deletion controls, pagination,
          and existing empty/loading/error states.
    - [x] Import history delete actions. ✅ Import History row delete controls
          now expose row-specific accessible names with stable import id
          disambiguators while preserving icon-only rendering, disabled
          mutation state, row filenames/fallback labels, status-badge names,
          pagination, and existing empty/loading/error states.
    - [x] Import file picker controls. ✅ LibraryThing TSV, CSV, and JSON import
          file inputs now expose explicit picker names while preserving dropzone
          copy, accepted file types, file-selection state, CSV header detection,
          mutation/reset behavior, import outcomes, history labels, and existing
          empty/loading/error states.
    - [x] CSV import column mapping controls. ✅ CSV import column mapping
          selects now expose column-specific accessible names while preserving
          visible column headers, auto-detected mappings, skip-field options,
          CSV file selection, import submission filtering, file-picker labels,
          import outcomes, history labels, and existing empty/loading/error
          states.
    - [x] Ebook sync config action controls. ✅ Ebook sync config
          Start/Stop/Delete controls, per-config webhook copy controls, and the
          Atom feed copy control now expose config/feed-specific accessible
          names while preserving visible labels, icon-only copy rendering,
          running/disabled states, confirmation flow, config cards, event
          status names, and existing empty/loading/error states.
    - [x] Ebook sync config status badges. ✅ Ebook sync config Active/Inactive,
          method, and Running badges now expose config-specific accessible names
          with stable config id disambiguators while preserving visible badge
          text, variants, folder/webhook cards, running-state rendering,
          action-control names, event status names, and existing
          empty/loading/error states.
    - [x] Calibre library status badges. ✅ Calibre library card and list-row
          status badges now expose library-specific accessible names with stable
          library id disambiguators while preserving visible Synced/Never
          synced/Inactive text, badge variants, icons, grid/list toggles, sync
          actions, detail navigation, schedule summaries, and existing
          empty/loading/error states.
    - [x] Calibre library sync actions. ✅ Calibre library grid and list sync
          controls now expose library-specific accessible names with stable
          library id disambiguators while preserving visible grid labels,
          icon-only list rendering, disabled/spinner states, sync mutation
          routing, detail actions, grid/list toggles, and existing status-badge
          names.
    - [x] Calibre library detail status badges. ✅ Calibre library detail
          overview Active/Inactive badges and sync-history row status badges now
          expose library/run-specific accessible names with stable library and
          sync-run id disambiguators while preserving visible badge text,
          variants, overview metadata, recent/history table rendering, detail
          sync controls, schedule validation, tabs, and existing
          empty/loading/error states.
    - [x] Calibre library detail schedule controls. ✅ Calibre library detail
          sync/backup schedule mode toggles, create/update actions, delete
          actions, and delete-dialog controls now expose schedule-kind-specific
          accessible names while preserving visible button text, selected-mode
          variants, interval/cron editing, enabled toggles, mutation states,
          validation errors, schedule badges, tabs, and existing
          empty/loading/error states.
    - [x] Calibre library detail schedule status badges. ✅ Calibre library
          detail sync/backup schedule Enabled/Paused/Not configured badges now
          expose schedule-kind-specific accessible names with stable library id
          disambiguators while preserving visible badge text, variants, schedule
          cards, mode controls, create/update/delete labels, validation errors,
          tabs, and existing empty/loading/error states.
    - [x] Calibre library detail sync action. ✅ Calibre library detail page
          Sync now action now exposes a library-specific accessible name with a
          stable library id disambiguator while preserving visible button text,
          loading/disabled state, sync mutation routing, cache invalidation,
          detail tabs, schedule controls, and existing empty/loading/error
          states.
    - [x] Calibre overlap row badges and history actions. ✅ Calibre overlap
          library-count badges, per-library presence badges, and View history
          links now expose book/library-specific accessible names with stable
          book and library id disambiguators while preserving visible badge/link
          text, title resolution, sorting, history URLs, table columns, and
          existing empty/loading/error states.
    - [x] Source configuration status badges. ✅ The Sources settings enabled
          and disabled badges now expose config-specific accessible names with
          stable config id disambiguators while preserving visible badge text,
          connector labels, source action buttons, import upload controls,
          delete affordances, add-source dialog behavior, and existing
          empty/loading states.
    - [x] Source configuration action controls. ✅ The Sources settings
          Test/Sync/Import/Delete controls now expose config-specific accessible
          names with stable config id disambiguators while preserving visible
          button text, upload-button semantics, connector capability gating,
          mutation disabled states, toast messages, status badges, delete
          confirmation, add-source dialog behavior, and existing empty/loading
          states.
    - [x] Setup wizard Calibre draft status badges. ✅ The Calibre setup draft
          Pending/Success/Failed badges now expose row-specific accessible
          names while preserving visible badge text, variants, multi-library
          draft rendering, save/skip behavior, failure acknowledgement, warning
          banners, schedules, and existing race guards.
    - [x] Setup wizard completion summary badges. ✅ The final setup summary
          Done/Skipped badges now expose step-specific accessible names while
          preserving visible badge text, variants, icons, summary row labels,
          finish persistence, error handling, and wizard-completion cache
          behavior.
  - [ ] settings.
    - [x] Settings page shell/header. ✅ The Settings route now renders through
          the shared production `PageShell` contract with an `ll-eyebrow`
          administration label, token-scale `ll-serif` page title, a shell
          description that replaces the duplicated "Application Settings"
          title card, and the Reset-all action in the shell action slot.
    - [x] Settings search zero-results state. ✅ The registry-driven search
          no-match body now renders through the shared compact `EmptyState`
          with a Reset filter command action instead of a dashed one-off box.
    - [x] Settings inline status callouts. ✅ Theme save, backup create/verify,
          Calibre backup run/verify/config-save, Calibre restore (including the
          per-run error list), library add/sync-trigger, data-directory
          validation/restart, and the Calibre enable toggle now render through
          the shared `Banner` primitive with tone-correct surfaces and
          `alert`/`status` live regions.
    - [x] Settings empty bodies. ✅ Empty backups, empty Calibre backup
          history, and empty per-library sync history now use `EmptyState`.
    - [ ] Settings section bodies: theme picker/custom-color grid, backup and
          Calibre history tables, mega-backup schedule controls, and the
          restore/delete dialogs still render their legacy layouts.
- [x] Define the mobile token/theme module for `apps/mobile` so Expo screens
      share the same semantic palette, typography intent, spacing, and density
      rules instead of re-creating web styles by hand. ✅ Added
      `apps/mobile/src/theme/` (`tokens.ts` + `ThemeProvider.tsx`): the
      warm/paper/dusk palette, radius scale, density spacing, primary font
      families, motion durations, and an RN elevation scale, all mirrored from
      the web token bridge `web/src/index.css`. `buildTheme(name, density)`
      returns a fully-cloned `Theme`; `ThemeProvider`/`useTheme` resolve the
      active theme from the system color scheme (warm light / dusk dark) with
      optional theme/density overrides. The auth/connect/callback Expo screens
      now consume the theme instead of ad-hoc hex. `theme-parity.test.ts`
      parses `web/src/index.css` and asserts the mobile module mirrors every
      color/radius/density/motion/font/shadow-tint token, so the two clients
      cannot drift.
- [x] Define reader-facing mobile/web screen patterns. ✅ The canonical
      `.llm/design-system.md` now defines shared reader patterns for web and
      mobile across catalog browse/search, book detail, checkout/request/hold,
      shelf/progress, loans, notifications, and settings/profile. The
      design-system contract checker requires the section and each named flow,
      so future design-doc edits cannot silently drop the reader-facing
      guidance while Phase 6.6 app-screen migration remains open.
  - [x] catalog browse/search.
  - [x] book detail.
  - [x] checkout/request/hold flows.
  - [x] shelf/progress.
  - [x] loans.
  - [x] notifications.
  - [x] settings/profile.
- [x] Replace legacy raw semantic color classes in production UI with design
      tokens or shared tone components. ✅ Migrated all 20 production web
      surfaces off raw Tailwind palette classes (`text-emerald-500`,
      `bg-green-100`, solid `bg-green-600 text-white` status badges, `gray-*`
      chrome, etc.) onto the semantic token vocabulary
      (`text-success`/`bg-success-bg`, `text-warning`/`bg-warning-bg`,
      `text-destructive`/`bg-destructive/10`, `text-info`/`bg-info-bg`, and
      neutral `bg-card`/`border-border`/`text-foreground`/`text-muted-foreground`)
      plus the shared `Button`/`Badge` primitives. Status surfaces follow the
      vetted `status-tone.ts` convention (tone-tinted background + `text-foreground`
      body + tone-colored icon). This also fixes a latent theme bug: raw `dark:`
      variants key off `prefers-color-scheme`, never the app's selected
      `data-theme`, so they ignored the warm/paper/dusk choice — the semantic
      tokens are theme-aware via `applyTheme()`. Dead `coverColor` helper removed.
      A regression guard (`web/src/__tests__/no-raw-palette-color-classes.test.ts`)
      fails the build on any raw chromatic palette utility class across all 22
      Tailwind hue families, with detector self-checks and a vacuous-pass guard.
- [x] Give the observability charts (`RequestRatePanel`, `LatencyPanel`,
      `LogsPanel`) a theme-aware categorical color palette. ✅ Replaced raw
      Recharts `fill`/`stroke` hex literals with a shared
      `chart-palette.ts` seam backed by dedicated `--ll-chart-*` CSS variables
      in `web/src/index.css` and runtime `applyTheme()` values. Built-in and
      custom dark themes use luminance-aware dark chart colors; request-rate
      and latency charts add non-color stroke cues; raw observability chart
      color literals are guarded by
      `web/src/components/observability/__tests__/chart-colors.contract.test.ts`.
- [x] Darken the warm/paper `warning` token (`--ll-warn-500`) so amber status
      icons/dots clear the WCAG 1.4.11 non-text 3:1 floor on light warning
      tints. ✅ Warm/Paper now use `#966800` across the web CSS bridge,
      runtime theme definitions, and mobile theme mirror; Dusk warning
      foreground now uses the light foreground on warning tints; legacy
      persisted built-in theme JSON with old warning values canonicalizes to
      the corrected built-ins.
- [x] Add the first visual route layout contract for critical production routes
      at desktop and mobile widths. ✅ `web/e2e/visual-route-contract.spec.ts`
      now runs the dashboard, library, book detail, memberships, activity, and
      observability routes across mobile (`390x844`) and desktop (`1280x900`)
      viewports, asserting applied theme tokens, visible production shell
      landmarks, no unexpected API calls, and no document-level horizontal
      overflow with reduced motion. The first run caught and fixed real mobile
      overflow in the observability latency controls by making `PanelShell`
      actions, percentile controls, and the selected-route badge wrap instead of
      widening the page.
- [ ] Add screenshot-baseline visual-regression coverage before declaring the
      overhaul complete, and expand route coverage to auth/onboarding, upload
      lifecycle, imports/exports, ebook sync, Calibre/source config,
      settings/profile, forced-colors, and reduced-motion-specific interactive
      states.

### Public Interfaces

- `.llm/design-system.md`: canonical design-system guidance for agents and reviewers.
- `web/src/index.css`: production web token bridge and density variables.
- `web/src/components/ui/*`: accessible production primitives.
- `apps/mobile/src/theme/*`: mobile token/theme module (`buildTheme`,
  `ThemeProvider`, `useTheme`) mirroring `web/src/index.css`. ✅

### Acceptance Criteria

- A contributor can implement a new UI surface without reading the Claude
  prototype code directly.
- The web shell, core primitives, and page headings share the same warm/paper/
  dusk token model.
- Auth, onboarding, catalog, detail, upload, membership, activity,
  observability, and settings flows are visually coherent at mobile and desktop
  widths.
- Mobile screens use the same semantic tokens and interaction patterns as web.
- No critical flow relies on raw status colors, ad hoc button styling, or
  untested custom interactive controls.

### Tests

- Token contract tests for web and mobile theme parity.
- Contrast checks for semantic foreground/background pairs.
- Playwright screenshots for auth, dashboard, library, book detail, upload,
  membership, activity, observability, and settings routes.
- Axe checks for the same critical routes.
- Keyboard/focus-order tests for shell navigation, dialogs, menus, tabs, and
  forms.
- Reduced-motion and forced-colors smoke checks for interactive states.

## Phase 6.6: Design System Re-baseline

### Goal

Re-align the production design system onto the reworked Claude Design export
(`design-system/`) as the single source of truth: ship the new `dispatch` theme,
adopt the export's revised token values, rebuild the export's behavior contracts,
and migrate the new and deferred surfaces — without regressing the accessibility
and parity gates established in Phase 6.5.

### Context

After Phase 6.5 productionized the warm/paper/dusk system, the design export was
reworked into a higher-fidelity, store-driven artifact (new file layout, a fourth
`dispatch` theme, tighter density, revised dusk/muted values, a paginated reader,
patron/shelf/recommendation surfaces, and full mobile parity). Production drifted
from it, and the export structurally broke the existing contract checker. This
phase treats the reworked export as canonical and brings production back into
alignment. Decisions: ship `dispatch` to production, adopt the export's token
values, pull patron/reader/mobile surfaces forward, and record the work here
rather than re-opening Phase 6.5.

### Implementation

- [x] Rebuild the design-system contract checker for the reworked export
      structure. ✅ `scripts/check-design-system-contracts.mjs` dropped the
      removed canvas/`screens-admin-2.jsx` contracts, re-points the loans
      contract at `admin-loans.jsx` (store `.loans.filter(...)` derived rows, no
      unfiltered `st.loans.map`), detects the active tweak state from
      `useTweaks(...)` instead of a hardcoded identifier, and keeps the
      controlled-input and production-import-ban contracts. The export's HTML
      entrypoint was renamed to kebab-case `lit-ledger.html`. Self-tests
      (`check-design-system-contracts.test.mjs`) were rewritten to the new
      structure; `make lint-design-system-contracts` and
      `make test-design-system-contracts` pass.
- [x] Re-baseline the web token bridge (`web/src/index.css`) onto the export
      values. ✅ Density adopts the export scale (compact 42/16/`8 14`,
      comfortable 52/22/`12 16`, spacious 64/30/`16 20`); dusk accent moves to
      `#c4742f`; warm/paper/dusk `--ll-fg-3` ship as `#805936`/`#7a614b`/`#a89173`;
      per-theme `--ll-heading-transform`/`--ll-heading-weight` vars were added and
      consumed by `.ll-serif`.
- [x] Add `dispatch` as a fourth production built-in theme. ✅ `web/src/index.css`
      gains a `[data-theme="dispatch"]` block (signal-red palette, Geist
      stacks, tighter radii, lowercase headings), and `web/src/lib/themes.ts`
      gains the `Dispatch` built-in plus a `ThemeAppearance` model
      (`web/src/lib/types.ts`) carrying per-theme fonts/radii/heading.
      `applyTheme(colors, appearance)` applies those at runtime and resets to the
      default look for themes without an appearance; the three call sites
      (`App.tsx`, `Settings.tsx`, `SetupWizard.tsx`) pass the appearance.
- [x] Keep every built-in primary action above WCAG AA after the accent rework.
      ✅ `getPrimaryActionColors` now lightens hover/pressed on dark themes
      (darkening sinks the dark label below AA) and darkens on light themes; the
      bright export accents stay as the identity color while dusk (4.91/5.83/6.53)
      and dispatch (5.32/5.92/6.43 with a dark label) clear 4.5:1 on every state.
      Persisted pre-rework dusk/muted values canonicalize to the new built-ins.
- [x] Mirror the reworked tokens and the dispatch theme into the mobile theme
      module and parity test. ✅ `apps/mobile/src/theme/tokens.ts` adds the
      dispatch theme, makes radii and fonts per-theme (Geist + tight radii for
      dispatch), and adopts the new density/accent/fg values;
      `theme-parity.test.ts` covers all four themes, reads per-theme radii/fonts
      with `:root` fallback, and encodes the compact-density divergence.
- [x] Resolve the export-vs-accessibility conflicts the rework surfaced. ✅ Web
      compact rows use the export's 42px while mobile pins compact `rowHeight` to
      the 44px WCAG touch-target floor (the single intentional web/mobile
      divergence, encoded in `theme-parity.test.ts`); button accents are computed
      AA-safe as above.
- [x] Update `.llm/design-system.md` for the four-theme model, the revised
      density table, the dispatch typography/heading treatment, and the
      identity-accent-vs-AA-button-shade rule. ✅
- [x] Promote `Stars` (rating) from the reworked export into a typed,
      accessible `web/src/components/ui/` primitive with red-green coverage. ✅
      `Stars` now supports read-only rating images, interactive radio-group
      rating, hover previews, disabled state, and keyboard changes; the legacy
      `RatingWidget` delegates to it while preserving rate/clear/read-only
      behavior.
- [x] Promote `Switch`/`Toggle` from the reworked export into a typed,
      accessible `web/src/components/ui/` primitive with red-green coverage. ✅
      `Switch` renders `role="switch"` with checked/disabled semantics, click
      and keyboard activation, theme-token track/thumb styling, and the generic
      `SettingField` bool branch now uses it instead of checkbox semantics.
- [x] Promote standalone `Segmented` from the reworked export into a typed,
      accessible `web/src/components/ui/` primitive with red-green coverage. ✅
      `Segmented` renders an accessible radio group with roving focus,
      Arrow/Home/End keyboard changes, disabled options, and theme-token
      segmented styling; `DependencyModeToggle` now uses it for auto/external
      dependency mode selection.
- [x] Promote standalone `KV` from the reworked export into a typed, accessible
      `web/src/components/ui/` primitive with red-green coverage. ✅ `KVList`
      renders semantic description-list markup, `KV` renders `dt`/`dd`
      key/value rows with AA-guarded token-driven value tones and monospace
      numeric support, and the Book Detail metadata grid now uses it.
- [x] Promote standalone `BookCard` from the reworked export into a typed,
      accessible `web/src/components/ui/` primitive with red-green coverage. ✅
      `BookCard` now owns the uniform clickable catalog-card shell with a
      stable 2:3 cover lane, minimum-height title/subtitle/footer lanes,
      optional non-interactive footer override, and the existing SSRF-hardened
      `/api/books/{id}/cover` route.
- [x] Promote the multi-style `BookCover` from the reworked export into a typed,
      accessible `web/src/components/ui/` primitive with red-green coverage. ✅
      Real covers still render only through `/api/books/{id}/cover` with cache
      busting; fallback/errored covers now use deterministic generated art
      styles (`classic`, `bold-type`, `starfield`, `epic`, `watercolor`,
      `nature`, `minimal`, `classic-tech`, `vintage-tech`, `portrait`) under
      the promoted UI import path.
- [x] Add a typed `FormField` primitive for form label/control/help/error
      wiring. ✅ `FormField` owns stable `label htmlFor`, required-state
      announcement, `aria-describedby` composition, error `role="alert"`, and
      invalid-state propagation while preserving existing control props.
- [x] Migrate the Book Detail success header onto the production `PageShell`
      contract. ✅ Book Detail now uses the shared page-shell eyebrow/title/action
      layout, keeps source/media badges in the header summary, and preserves the
      existing detail body, history dialog, edit link, and delete dialog
      behavior under focused tests.
- [x] Migrate the Book add/edit form header onto the production `PageShell`
      contract. ✅ `BookForm` now uses the shared page-shell eyebrow/title/action
      layout in create and edit modes, shows the loaded book title as edit-mode
      context, and preserves the existing form card, metadata editor,
      submit/cancel flow, and route targets under focused tests.
- [x] Migrate the Book add/edit core form fields onto shared form-field
      structure. ✅ BookForm's title, subtitle, description, page count,
      language, publication date, and cover path controls now use `FormField`,
      and the page/language group uses a mobile-safe single-column layout that
      only becomes two columns at `sm`.
- [x] Migrate the Book add/edit cover image path to the filesystem browser.
      ✅ `BookForm` now uses `PathInputWithBrowser` for `coverImagePath` in file
      mode with image-extension filtering. Focused tests cover selecting a
      cover file through the browser, storing/submitting it as a path relative
      to the active Calibre root, including a symlink/canonical-root case, and
      opening edit-mode browsing at that root instead of the saved relative
      value. Pending Calibre-root/canonical-root queries disable browsing rather
      than falling back to the saved relative path, and absolute-path plus
      URL-shaped value validation are wired into the field's accessible error
      state.
- [x] Migrate the Book add/edit form-level status errors to `Banner`.
      ✅ Title/page-count validation failures and create/update API failures now
      render through the shared error `Banner` instead of a raw destructive
      paragraph, giving the form consistent status styling and alert live-region
      semantics. Focused tests pin both validation and mutation failure paths.
- [x] Migrate the Book edit metadata editor status and controls to shared form
      primitives. ✅ `MetadataEditor` now renders relationship save and quick-add
      author failures through the shared error `Banner`, and its add-author,
      quick-add-author, add-category, and add-tag controls use `FormField`
      labels/descriptions with focused component coverage.
- [x] Migrate the Book edit metadata editor linked relationship lists and remove
      affordances. ✅ Linked authors, categories, and tags now render as semantic
      lists, and every remove affordance uses the shared `IconButton` contract
      with a stable accessible label, hover title, focus styling, and disabled
      state under focused component coverage.
- [x] Migrate the Book Detail linked relationship body groups. ✅ The read-only
      authors, categories, and tags section now renders each linked group as a
      named semantic list with `li` items, preserving async lookup labels,
      fallback IDs, and tag color dots under focused page coverage.
- [x] Migrate the Book Detail edition/copy/loan row lists and actions. ✅ The
      Available as, Editions & Copies, and populated Loan History bodies now
      expose explicitly named `role="list"` groups for markerless-list
      accessibility, and the download plus view-all affordances use shared
      `Button` styling while preserving their existing link targets and
      `download` behavior.
- [x] Migrate the Book Detail delete-dialog failure status. ✅ Delete mutation
      failures now render via the shared error `Banner` with alert live-region
      semantics, preserving the existing failure copy and dialog controls under
      focused page coverage.
- [x] Migrate the Book Detail fallback states to the production `PageShell`.
      ✅ Loading, load-error, invalid-ID, and missing-book branches now share the
      same page-shell/back-action contract as the success state while preserving
      retry/not-found messages and loading skeleton affordances.
- [x] Migrate Book Detail empty body states to the shared empty-state primitive.
      ✅ Empty Editions & Copies and Loan History bodies now use `EmptyState`
      with compact card-body presentation while preserving their existing copy.
- [x] Migrate Book Detail relationship-query states to shared loading/error
      primitives. ✅ The Authors, Categories & Tags card now stays visible while
      relationship data loads or fails, using skeleton rows and a compact retry
      error state while preserving linked, fallback, empty, and last-known
      relationship data during failed background refetches.
- [x] Migrate the Library empty catalog state to the shared empty-state
      primitive. ✅ The unfiltered empty-library body now uses `EmptyState` with
      preserved title/description copy and an internal add-book link.
- [x] Migrate the Library filtered empty-results state to the shared empty-state
      primitive. ✅ `EmptyState` now supports typed command actions rendered as
      native buttons, and the filtered Library zero-results body uses that path
      for Clear Filters while preserving the existing copy and behavior.
- [x] Migrate the Library search empty-results state to the shared empty-state
      primitive. ✅ `NoSearchResults` now delegates to `EmptyState` with the
      preserved query title and a Clear search command button; `EmptyState`
      action links/buttons also support optional Lucide icons.
- [x] Migrate the Library loading states to the shared accessibility contract.
      ✅ Grid and list loading skeletons now sit inside an `aria-busy` /
      `aria-live` loading region with screen-reader labels and view-mode hooks
      while preserving their existing shapes.
- [x] Migrate the Library error states to the shared degraded-state primitive.
      ✅ Catalog/list/search fetch failures now render through a Library-scoped
      wrapper around `DataErrorState`, preserving `role="status"` semantics,
      retry behavior, and stable query/view-mode hooks.
- [x] Migrate the Library selected-action bar to an accessible responsive
      contract. ✅ Bulk selection now exposes a polite selection status, a named
      action group for Clear / Enrich selected actions, a stable selected-count
      hook, and a mobile-first stacked-to-inline layout while preserving
      disabled job behavior.
- [x] Unify inline status callouts on the shared `Banner` primitive across every
      production surface. ✅ Import outcomes, Calibre library/detail errors,
      recommendation errors, ebook-sync and source-config admin notices,
      enrichment-filter and dependency-mode warnings, dependency remediation
      hints, and the truncated directory-listing notice previously hand-rolled
      three different tinted surfaces with inconsistent icons and live-region
      roles. `web/src/__tests__/no-handrolled-status-callouts.test.ts` fails the
      build on any new hand-rolled tone-tinted callout outside
      `components/ui/`, with detector self-checks and a vacuous-pass guard.
- [ ] Migrate the remaining Phase 6.5 deferred admin surfaces to the production
      design system: contacts/loans/membership, imports/exports + ebook sync +
      Calibre/source config, and activity/observability are done; settings has
      its shell, search zero-results, empty bodies, and status callouts
      migrated, and still needs its theme picker, history tables, mega-backup
      schedule controls, and restore/delete dialogs.
- [ ] Migrate the patron/reader surfaces pulled forward from later phases:
      catalog browse/search, book detail, checkout/request/hold flows, shelves
      (reading/want/finished), loans, recommendations, notifications,
      settings/profile, the paginated reader, and the audiobook player. Surfaces
      that depend on later-phase backends (progress sync, uploads) are built
      against the api-client contract behind feature gating, with the missing
      endpoints tracked as explicit dependencies.
- [ ] Build the mobile patron parity screens in `apps/mobile/` (browse, detail,
      checkout, hold, shelf, loans, recommendations, reader, audiobook, settings)
      on the shared theme module.
- [x] Add the first four-theme Playwright visual route layout contract across
      desktop and mobile widths. ✅ The dashboard, library, book detail,
      memberships, activity, and observability route set now runs against Warm,
      Paper, Dusk, and Dispatch with production `builtInThemes`, bounded visual
      stabilization, applied-token assertions, visible-shell checks,
      unexpected-API guards, and document-overflow guards.
- [x] Extend the four-theme visual route contract to the Settings route. ✅
      `/settings` now runs alongside dashboard, library, book detail,
      memberships, activity, and observability across Warm/Paper/Dusk/Dispatch
      at mobile and desktop widths. Wiring it up caught real gaps in the shared
      route fixture: `/api/backup/calibre/history` was served the item envelope
      of the `/api/backup/calibre/**` catch-all (an object where the page
      iterates an array, which threw during render and blanked the route),
      `/api/backup/calibre/status` lacked its nested `config`, and `/api/fs/roots`
      plus `/api/fs/stat` were unstubbed. All four are fixed with real envelopes.
- [ ] Add screenshot-baseline visual-regression coverage and expand four-theme
      route coverage across the remaining critical routes and modalities
      (auth/onboarding, upload lifecycle, imports/exports, ebook sync,
      Calibre/source config, profile, forced-colors, and reduced-motion-specific
      interaction states).
- [ ] Remove the `design-system-old/` reference tree and `design-system.zip`
      once the surface migration has consumed them.

### Public Interfaces

- `scripts/check-design-system-contracts.mjs`: contracts for the reworked export
  structure (store-driven harness, `admin-loans.jsx`, kebab-case entrypoint). ✅
- `web/src/index.css`: four-theme token bridge incl. `[data-theme="dispatch"]`. ✅
- `web/src/lib/themes.ts` / `web/src/lib/types.ts`: `Dispatch` built-in and the
  `ThemeAppearance` model applied by `applyTheme`. ✅
- `apps/mobile/src/theme/*`: four-theme mobile mirror with per-theme radii/fonts. ✅

### Acceptance Criteria

- The reworked export passes `make lint-design-system-contracts`. ✅
- All four themes share one semantic token model across web and mobile, and
  web/mobile cannot drift except the documented compact-density floor. ✅
- Every built-in theme's primary action and muted text clear WCAG AA. ✅
- New and deferred admin/patron/reader surfaces render through production
  primitives and tokens at mobile and desktop widths.
- Critical routes have visual-regression coverage across all four themes.

### Tests

- `check-design-system-contracts.test.mjs`: contract checker self-tests. ✅
- `web/src/lib/__tests__/themes.test.ts`: dispatch built-in, appearance
  apply/reset, AA primary-action guard, and legacy canonicalization. ✅
- `apps/mobile/src/theme/theme-parity.test.ts` + `tokens.test.ts`: four-theme
  parity, per-theme radii/fonts, and the compact-density floor. ✅
- `web/src/__tests__/no-handrolled-status-callouts.test.ts`: bans hand-rolled
  tone-tinted status callouts outside `components/ui/`, with detector
  self-checks (padding discriminates a callout surface from a badge/pill tint;
  variant-prefixed and solid-fill tones are spared) and a vacuous-pass guard. ✅
- `web/src/pages/__tests__/Settings.shell.test.tsx`: Settings page-shell
  marker/eyebrow/serif-title/action contract, removal of the duplicate title
  card, and the shared empty-state search zero-results body. ✅
- Primitive unit/keyboard/a11y tests land with the surface-migration items
  above. Initial four-theme Playwright visual route layout coverage now exists
  for dashboard, library, book detail, memberships, activity, and observability;
  screenshot-baseline regression plus broader route and modality coverage
  remains open.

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
- Add storage configuration and environment contracts:
  - explicit `local` vs. `s3` provider selection.
  - S3 bucket, region, prefix, endpoint override for tests, optional KMS key,
    and presign TTL settings.
  - production/AWS mode must reject `local` storage unless an operator enables
    an explicit single-node escape hatch outside the managed AWS deployment.
  - credentials come from AWS task roles/instance identity, not persisted
    access keys in app config.
- [ ] Implement local provider for dev/single-node.
- Implement S3 provider for AWS:
  - private buckets with public access blocked.
  - least-privilege IAM for object read/write/delete/list by configured prefix.
  - server-side encryption through SSE-S3 or SSE-KMS.
  - multipart upload with presigned part URLs so large uploads bypass the Go
    server data path.
  - lifecycle cleanup for orphaned multipart uploads, quarantined objects, and
    failed-session scratch keys.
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
- [ ] Keep durable asset metadata in the database and durable bytes in the storage
  provider:
  - RDS/Postgres stores upload sessions, asset rows, ownership, authorization,
    scan state, checksums, sizes, and provider keys.
  - S3/local stores only blob bytes and derived blob objects.
  - user-facing APIs never depend on absolute filesystem paths for uploaded
    assets.
- Add a legacy local-file migration/backfill plan:
  - discover existing `digital_files.file_path` and Calibre-oriented rows.
  - dry-run copy to the selected storage provider.
  - verify size/hash before committing `storage_assets` links.
  - resume safely after interruption.
  - keep original local paths hidden from non-admin users during and after
    migration.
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
- [x] Keep legacy Calibre media resolution scoped to the libraries mapped to
      the book. Inactive mappings must not enter the unmapped-book fallback;
      only a book with no mapping row may use the first active library. ✅
      Regression coverage: `internal/api/books_multi_library_test.go`,
      `internal/api/calibre_library_roots_test.go`, and
      `internal/db/calibre_library_roots_test.go` (session 190).
- [ ] Add quotas and upload size limits per server/library role.
- [ ] Decide how the browser authenticates a media request (owner decision, blocks
  range support above). Bearer-only auth means an `<img src>` / `<a href>` /
  `window.open` cannot reach an authenticated route at all. Session 190 fixed
  the resulting broken downloads and covers by fetching the bytes and
  rendering/saving from a blob; that works, but it gives up native
  lazy-loading and HTTP caching for library-file covers and cannot express a
  range request, since a blob fetch reads the whole object. The alternative is
  a short-lived signed media URL — minted by an authenticated call, accepted
  as a query parameter on media routes only. That changes the auth boundary,
  so it is deferred here rather than assumed.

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
- AWS production refuses to boot with task-local persistent storage for media,
  backups, upload sessions, or asset metadata; RDS and S3 are the durable
  stores.
- A stopped/replaced production app runtime loses no uploaded asset bytes,
  scan state, library ownership, or backup history.
- Legacy local-path digital files can be migrated to the configured storage
  provider with a dry run, resumable execution, and hash verification.
- Web and mobile upload lifecycle UI uses the design-system status/progress
  patterns for `uploading`, `scanning`, `clean`, `failed`, `quarantined`, and
  `rejected` states.

### Tests

- Storage conformance suite for local and S3.
- Storage config contract tests rejecting local persistence in AWS production
  mode.
- S3 integration tests against an S3-compatible test endpoint plus an opt-in
  real AWS smoke test for IAM/presign/encryption behavior.
- Multipart upload cleanup tests.
- Hash verification tests.
- Range read tests.
- Key/path traversal resistance tests.
- Legacy local-file migration dry-run/resume/hash-verification tests.
- Quarantine visibility tests.
- Failed scanner/metadata extractor tests.
- Authorization tests for every upload/download state.
- UI tests for upload lifecycle state transitions, retry affordances, and
  quarantined/failed visibility.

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
- Variant, asset, and holding UI follows the design-system book-detail pattern:
  secure cover, primary action rail, availability summary, and dense
  permission-aware variant tables.

### Tests

- Work-key matching tests.
- Duplicate/supersession tests.
- Cross-source dedupe tests.
- Permission-aware variant visibility tests.
- Calibre/LibraryThing regression tests.
- Web/mobile visual and interaction tests for variant selection, supersession,
  holding availability, and empty-state behavior.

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

## Phase 10: Right-Sized AWS Production Skeleton

### Goal

Deploy a low-cost authenticated AWS production bootstrap early enough to
validate real operations without paying for a conventional high-availability
stack before the product needs it.

Primary region is `us-west-1`. The default target is light-use `<$35/month`,
not a guarantee. Current checked estimate is `$34.73/month` before taxes,
domain registration, paid support, free-tier credits, large media growth,
internet egress, CPU-credit overage on burstable T4g resources, and usage above
the documented caps. A strict `<$30/month` profile is experimental until it
passes the same deploy, rollback, light-load, Docker, Caddy, app, agent, and
two-container deployment validation as the default profile.

### Implementation

- Add Terraform under `infra/aws-lowcost` with two steps:
  - bootstrap creates a versioned/SSE-S3 Terraform state bucket/prefix plus a
    DynamoDB `PAY_PER_REQUEST` lock table.
  - main stack uses S3 remote state and the DynamoDB lock for every CI or
    operator apply.
- Use one production environment by default:
  - one public subnet for the EC2 host.
  - two private subnets in different AZs for the RDS DB subnet group.
  - no permanent staging stack.
  - ephemeral restore-drill/test resources must be tagged and auto-destroyed.
- Run the app on one Graviton EC2 `t4g.micro` host with:
  - one Elastic IP / public IPv4 address.
  - 20 GiB gp3 root volume.
  - Docker/Compose or systemd-managed app container.
  - Caddy as the HTTPS reverse proxy and TLS terminator.
  - Let's Encrypt HTTP-01 over ports 80/443.
  - Caddy cert/account state backed up to S3, but safe to regenerate on host
    rebuild.
  - SSM Session Manager for admin shell access; SSH disabled by default or
    restricted to an operator CIDR when explicitly enabled.
- Use managed durable services:
  - private RDS PostgreSQL `db.t4g.micro`, Single-AZ, 20 GiB gp3.
  - RDS is private and not publicly accessible; only the EC2 security group can
    connect to Postgres.
  - one S3 bucket with `media/`, `backup/`, `restore-drills/`, and `deploy/`
    prefixes.
  - S3 uses SSE-S3 by default; RDS storage encryption uses the AWS-managed key
    where supported.
  - EC2 instance role grants least privilege for configured S3 prefixes, ECR
    pull, SSM, CloudWatch logs, and Parameter Store Standard/SecureString
    reads.
  - no AWS access keys live in app config.
- Keep the default exclusions explicit:
  - ALB, ECS/Fargate, NAT Gateway, Multi-AZ RDS, Aurora, CloudFront, WAF, EFS,
    VPC interface endpoints, customer-managed KMS keys, Secrets Manager
    rotation, paid AWS Support, permanent staging, always-on OTEL/Grafana/Loki/
    Tempo/Mimir, Calibre/Ollama production workers, separate worker services,
    public RDS, cross-region replication, snapshot export to S3, EBS fast
    snapshot restore, and provisioned IOPS/throughput above gp3 baselines.
  - Any item in this list is a separate scale-up/HA decision, not part of the
    low-cost bootstrap.
- Track the `us-west-1` bill of materials in `PLAN.md` and update it whenever
  defaults change:

  | Item                                      | Monthly estimate   |
  | ----------------------------------------- | ------------------ |
  | EC2 `t4g.micro`, 730 hours                | `$7.30`            |
  | Public IPv4 / Elastic IP                  | `$3.65`            |
  | EC2 20 GiB gp3 root volume                | `$1.92`            |
  | RDS PostgreSQL `db.t4g.micro`, 730 hours  | `$15.33`           |
  | RDS 20 GiB gp3                            | `$2.76`            |
  | S3 Standard 20 GiB cap                    | `$0.52`            |
  | Route53 hosted zone                       | `$0.50`            |
  | ECR + Terraform state + DynamoDB lock cap | `<= $0.75`         |
  | CloudWatch logs/alarms cap                | `<= $1.50`         |
  | RDS backup overage cap                    | `<= $0.50`         |
  | **Checked estimate**                      | **`$34.73/month`** |

- Keep the strict `<$30/month` profile opt-in:
  - EC2 `t4g.nano`.
  - smaller EC2 root/S3 allocations.
  - tighter CloudWatch/ECR/state caps.
  - promote only after successful runtime validation under the real
    two-container deploy shape.
- Add Postgres production runtime readiness before any AWS deployment claim:
  - `DB_DIALECT=postgres`.
  - `DATABASE_URL`.
  - open through `db.NewDBWithDialect`.
  - run `RunMigrationsWithDialect`.
  - add a one-shot migration command for deploys.
  - app startup may verify migrations but must not be the only production
    migration path.
  - SQLite hot-backup APIs are disabled or replaced under Postgres; operator
    restore uses RDS automated backups/PITR and optional manual logical dumps,
    not SQLite tarball backup.
- Add deploy automation:
  - GitHub Actions builds an immutable image digest and pushes to ECR.
  - GitHub OIDC assumes a deploy role.
  - production Terraform apply uses the remote backend, locking, and a protected
    GitHub Environment/manual approval.
  - deploy concurrency is one-at-a-time.
  - SSM Run Command invokes an idempotent host deploy script.
  - deploy script pulls the image digest, starts the candidate container on
    `127.0.0.1:$candidate_port`, and checks health directly on that port.
  - after candidate health passes, reload Caddy atomically to the candidate
    upstream and run a public HTTPS smoke test.
  - if pre-switch health fails, keep the old upstream; if post-switch smoke
    fails, immediately reload Caddy back to the old upstream.
  - if migrations succeeded but app health fails, roll back app only and rely on
    forward-compatible migration policy.
- Add DB-backed leases/advisory locks so the old and new containers cannot
  double-run side effects during deploy:
  - upload finalization/scanning.
  - metadata extraction.
  - OPDS/feed refresh.
  - failed-upload cleanup.
  - enrichment jobs.
  - backup/restore tasks.
  - source sync.
  - notification fan-out.
  - scheduled maintenance.
- Bound host-local state:
  - no durable app state on host.
  - host-local state is limited to Docker image layers, proxy TLS cache, logs,
    temp files, and optional swap.
  - all host-local state must be bounded and rebuildable from IaC/runbook.
  - no Docker socket, supervisor, bundled Grafana/OTLP, public filesystem
    browser, unauthenticated observability export, or recovery route is exposed
    through the public proxy.
- Add backup/restore and reliability limits:
  - RDS backup/PITR retention is 7 days and RDS backup overage is capped at
    `$0.50` in the low-cost budget.
  - deletion protection is on for the prod DB.
  - final snapshot is required on DB deletion.
  - maintenance window is documented.
  - S3 versioning is enabled.
  - lifecycle aborts multipart uploads after 7 days.
  - temp/quarantine scratch objects expire by product policy.
  - noncurrent S3 versions expire after 30-90 days to stay within the 20 GiB
    low-cost cap.
  - optional `pg_dump` to S3 is manual or ephemeral-drill-only by default.
  - no atomic DB+S3 point-in-time restore is promised; DB recovery uses RDS PITR
    and object recovery uses S3 versioning within their separate retention
    windows.
  - this profile is not high availability; Host, EC2 hardware, or AZ failure is
    rebuild/restore from IaC/runbook and may take hours.
- Add cost and drift guardrails:
  - CloudWatch uses 7-day retention and a `$1.50` cap.
  - no always-on OTEL collector by default.
  - keep standard alarms to instance health, disk, app health, RDS CPU/storage/
    connections, backup failure, and budget.
  - EC2 T4g Unlimited CPU credits and RDS T4g/T3 CPU credits can create overage
    charges above the checked estimate; alarms track EC2 CPU credit usage, EC2
    CPU credit balance, RDS CPU credit usage, and RDS CPU credit balance.
  - create one AWS Budget with `$20`, `$25`, and `$30` alert thresholds.
  - ECR lifecycle keeps the last 5 prod images and deletes untagged images
    after 7 days.
  - CI/IaC guard checks fail if the default stack enables NAT, ALB, Multi-AZ,
    public RDS, provisioned IOPS, unbounded logs, or idle extra EIPs.
- Cite pricing and service constraints in the implementation docs:
  - AWS RDS PostgreSQL pricing, including T4g/T3 CPU-credit overage semantics.
  - AWS EC2, EBS, S3, VPC public IPv4, Route53, ECR, SSM, Budgets, and
    CloudWatch pricing, including EC2 T4g Unlimited CPU-credit semantics.
  - AWS Price List Bulk API data used for exact `us-west-1` instance/storage
    rates.
  - RDS DB subnet group/VPC documentation.

### Public Interfaces

- Production configuration for DB, storage, OIDC, sessions, allowed origins,
  proxy trust, secrets, observability, and AWS region.
- New runtime DB config:
  - `DB_DIALECT=postgres`.
  - `DATABASE_URL`.
- New deployment/IaC surface:
  - `infra/aws-lowcost`.
  - SSM deploy command.
  - ECR image digest input.
  - Caddy upstream switch configuration.

### Acceptance Criteria

- `us-west-1` low-cost Terraform plan creates only the default bootstrap
  services and passes the cost-contract guard.
- Authenticated health/smoke test passes behind Caddy/TLS.
- Candidate-container health passes before Caddy switches traffic.
- Failed deploy rolls back within 5 minutes of a failed health check when the
  old container is still compatible with the migrated schema.
- Restore drill can recover DB and assets into an ephemeral tagged test
  environment without leaving always-on resources.
- Replacing the app host preserves books, memberships, upload sessions, assets,
  scans, backup history, and object bytes through RDS/S3 only.
- AWS production config fails closed if media, backups, upload sessions, scan
  state, or asset metadata point at host-local durable storage.
- Public deployment exposes no filesystem browser, observability export,
  backup, source config, recovery, or admin surface without proper authz.
- Budget/drift checks reject NAT, ALB, Multi-AZ RDS, public RDS, unbounded
  CloudWatch retention, and extra idle public IPv4 addresses in the default
  low-cost profile.

### Tests

- `PLAN.md` low-cost AWS cost-contract test.
- IaC validation and drift/cost guard tests.
- Postgres runtime smoke test using `DB_DIALECT=postgres` and `DATABASE_URL`.
- Migration command smoke test.
- Migration compatibility tests.
- Candidate-container deploy smoke test.
- Caddy switch and rollback tests.
- DB-backed job lease tests proving old/new containers do not double-run side
  effects.
- Restore drill tests with auto-destroyed ephemeral resources.
- Stateless host replacement test proving RDS/S3 durability.
- Production config validation tests for RDS/S3 required settings and local
  durable storage rejection.
- Trusted proxy/TLS/header tests behind Caddy.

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
  - shared design-system tokens and mobile component patterns from Phase 6.5.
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
- Mobile screens visually match the web design paradigm: warm/paper/dusk token
  family, dense catalog/detail patterns, accessible touch targets, and the same
  status/empty/error semantics.

### Tests

- Typecheck/lint/unit tests for mobile.
- Generated client compile test.
- Auth expiry tests.
- Invite redemption tests.
- Progress sync tests.
- Offline queue tests when implemented.
- Download/open-in-reader behavior tests.
- Expo config validation.
- Mobile visual smoke screenshots for auth, catalog, detail, shelf/progress,
  loans, notifications, and settings.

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
- [ ] AWS production must avoid Docker socket control from the app.
- [ ] Calibre/Ollama auto-hosting remains local/dev until explicitly redesigned as
  separate production workers/services.
- [x] Provide a supported macOS/VSCodium development-container path. ✅ The
      `scripts/devcontainer-vscodium.sh` launcher uses DevPod's Docker provider
      with the repository's full `.devcontainer` definition, and the README
      documents provider setup, workspace naming, and rebuild usage. The
      recommendations are limited to extensions available through VSCodium's
      Open VSX registry.

### Product Design

- `.llm/design-system.md` is the canonical production design-system guide for web and
  mobile work.
- `design-system/` remains a reference artifact unless a future change promotes
  it into a tracked generator/input workflow with freshness checks.
- Web and mobile must share semantic tokens for color, typography intent,
  density, status tones, and component behavior.
- New UI must use shared primitives for buttons, cards, forms, pills/badges,
  tables, dialogs, empty/error states, progress, and secure book covers.
- Critical flows need responsive, keyboard, accessibility, and visual-regression
  coverage before the design overhaul is considered complete.
- Operational screens should be dense and scannable; user/reader screens should
  be warmer and more editorial without sacrificing task efficiency.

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

### Design System / UX

- Web/mobile theme token parity.
- Semantic color contrast checks.
- Playwright visual screenshots for critical desktop and mobile-width web
  routes.
- Mobile visual smoke screenshots for critical Expo screens.
- Axe checks for auth, dashboard, library, book detail, membership, upload, and
  settings flows.
- Keyboard/focus-order checks for shell navigation, dialogs, menus, tabs, and
  forms.
- Reduced-motion and forced-colors smoke checks.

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
- Low-cost host deploy smoke test.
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
