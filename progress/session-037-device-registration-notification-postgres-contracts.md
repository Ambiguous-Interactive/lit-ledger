# Session 037 - Device Registration and Notification Postgres Contracts

## Scope

Continued Phase 3 Postgres/database portability work by expanding the
dual-database repository contract harness to the ninth and tenth slices:
`DeviceRegistrationRepository` and `NotificationRepository`. Both repositories
previously relied on `result.LastInsertId()`, which is unsupported by the
Postgres driver path; converting them required swapping to portable
`INSERT ... RETURNING id` and routing every `?`-bound query through the
selected dialect's placeholder rewriter.

## Completed

- Updated `PLAN.md` to mention the ninth and tenth dual-DB repository contract
  slices, extended the converted-repository list to include
  `DeviceRegistrationRepository` and `NotificationRepository`, extended the
  reusable harness coverage note, and extended both the implementation and
  Tests subsections to call out the new contract tests with their distinctive
  exercises (past-`updated_at` injector, `MarkAllAsRead` field-preservation,
  deterministic `DeleteOlderThan` with full-field survivor re-assertion).
- Converted `DeviceRegistrationRepository` SQL to route through the dialect
  placeholder rewriter for every statement (Create, GetByToken, GetByID, List,
  ListByPlatform, Update, Delete, DeleteByToken) and swapped Create from
  `ExecContext + LastInsertId` to `QueryRowContext` against
  `INSERT ... RETURNING id`. Added `//#nosec G701` comments matching the
  established pattern.
- Converted `NotificationRepository` SQL to route through the dialect
  placeholder rewriter for every statement (Create, GetByID, List, UnreadCount,
  MarkAsRead, MarkAllAsRead, Delete, DeleteOlderThan). The dynamic List
  method calls `RewritePlaceholders` after the `unreadOnly` branch finishes
  concatenating the WHERE clause and the `LIMIT ? OFFSET ?` suffix, so both
  the count query and the page query bind through `$N` on Postgres exactly
  once. Create now uses portable `INSERT ... RETURNING id`.
- Added `TestDeviceRegistrationRepositoryContract` on the shared
  SQLite/Postgres repository harness covering:
  - missing token / missing ID lookup returns `ErrNotFound`;
  - create with all nullable fields populated, create with only required
    fields;
  - list set-membership isolation against a non-contract decoy;
  - platform-scoped `ListByPlatform` filtering returns only the platform's
    contract rows and excludes other platforms / the decoy;
  - `Update` of `SNSEndpointARN` with a deterministic past-`updated_at`
    injector (`setDeviceRegistrationUpdatedAt`) — the injector stamps a known
    past value through `RewritePlaceholders` before `repo.Update` runs, then
    after the update both `assertDeviceRegistrationFields` and an explicit
    `gotAlpha.UpdatedAt.Time.UnixMilli() > knownPastMs` assertion fire. A
    regression that fails to advance `updated_at` in the DB is caught even
    though `Update` mutates the in-memory model in lock-step with what it
    intends to write;
  - missing-row update returns `ErrNotFound`;
  - delete by ID and delete-by-token both succeed, both return `ErrNotFound`
    on repeated calls.
- Added `TestNotificationRepositoryContract` on the shared harness covering:
  - missing get returns `ErrNotFound`;
  - create with mixed nullable body/metadata and explicit `IsRead: true` for
    `beta` to drive the `MarkAllAsRead` "leaves already-read rows alone"
    contract;
  - exact total-count assertions for both `List(..., unreadOnly=false)` (3
    contract rows + 1 decoy = 4) and `List(..., unreadOnly=true)` (alpha +
    gamma contract unread + decoy unread = 3; beta excluded);
  - list set-membership isolation against the decoy (rather than ORDER BY
    order, because `Create` stamps `CreatedAt` via `models.Now()` and
    back-to-back inserts can collide);
  - `UnreadCount` baseline + delta after `MarkAsRead`;
  - `MarkAsRead` flips `IsRead`; missing-row `MarkAsRead` returns
    `ErrNotFound`;
  - `MarkAllAsRead` flips all unread rows; the test re-fetches `beta` and
    asserts `IsRead == true` to catch a regression that swapped
    `WHERE is_read = 0` to `WHERE is_read = 1`;
  - repeated `MarkAllAsRead` with zero unread rows succeeds without error and
    leaves `UnreadCount` at 0;
  - deterministic `DeleteOlderThan` via a test-only `setNotificationCreatedAt`
    injector. The injector stamps known past/future `created_at` values
    through `RewritePlaceholders`; the test then asserts exactly one row was
    deleted, re-fetches every survivor (beta, gamma, decoy) and re-asserts
    full field content via `assertNotificationFields`, and verifies a cutoff
    of epoch returns affected = 0 without `ErrNotFound`.
- Updated the protected Postgres migration-up / repository-contract CI regex
  in `scripts/workflow-contracts.test.sh` (across all 42 fixtures) and in
  `.github/workflows/ci.yml` (single occurrence) so live Postgres CI runs
  `TestDeviceRegistrationRepositoryContract` and
  `TestNotificationRepositoryContract` alongside the existing eight contracts.
- Updated `CHANGELOG.md` to call out the new dual-DB contract slices, the
  reason for swapping `LastInsertId` to `RETURNING id` (lib/pq does not
  support `LastInsertId`), and the distinctive rigor checks the new tests
  add.

## Adversarial review loop

Two independent reviewer passes ran against the new code. The first surfaced:

- two documentation-drift Majors (CHANGELOG / PLAN missing the new slice
  entries) — addressed in this session;
- one Minor doc gap (no session-037 progress note) — this file;
- four Minor test-rigor items (loose `List` totals, missing `gotBeta` re-fetch
  after `MarkAllAsRead`, stale in-memory `CreatedAt` after the
  `setNotificationCreatedAt` injector, loose `DeleteOlderThan` lower bound,
  tautological `UpdatedAt` advance check) — applied by tightening
  `unreadBefore != 3`, capturing `gotBetaAfterMarkAll` and asserting
  `IsRead == true`, syncing in-memory `alpha.CreatedAt`/`gamma.CreatedAt` via
  `models.FromUnixMilli`, switching `DeleteOlderThan` to `deleted != 1` with
  survivor `GetByID` checks, and adding the `setDeviceRegistrationUpdatedAt`
  helper.

A second reviewer pass confirmed every recommendation was applied correctly
and surfaced three nits: a survivor-content tightening for
`DeleteOlderThan` (now `assertNotificationFields` on every survivor rather
than a presence-only `GetByID`), an inexact `UnreadCount` baseline (now
`unreadBefore != 3`), and a stylistic comment on the device-registration
`UpdatedAt` redundant assertion (intentionally kept as belt-and-suspenders
documentation). The two correctness-oriented nits were applied; the
stylistic one was kept as-is.

## Verification

- `go build ./...` — clean.
- `go test ./internal/db/ -run TestDeviceRegistrationRepositoryContract -count=1`
  — `ok`, SQLite path passes; Postgres path skipped locally (CI runs it).
- `go test ./internal/db/ -run TestNotificationRepositoryContract -count=1`
  — `ok`, SQLite path passes; Postgres path skipped locally.
- `go test ./internal/db/ -count=1` — full `internal/db` suite passes
  (~7.0s).
- `bash scripts/workflow-contracts.test.sh` — workflow contracts pass: all 42
  fixture occurrences of the contract-test regex match `.github/workflows/ci.yml`.
- `go vet ./internal/db/...` — clean.
- `gofmt -l internal/db/` — clean.

## Out of scope / deferred

- Remaining unconverted repositories (`books`, `editions`, `loans`,
  `recommendations`, `source_configs`, `book_formats`, `calibre`,
  `enrichment_jobs`, `user_content`, `mega_backup`, `sync`, `metadata`,
  `backup`, `books_enrichment_filter`) — Phase 3 work continues to track
  these against the per-slice plan; `internal/db/sqlite_only_query_contract_test.go`
  freezes their known SQLite-only debt.
- Postgres FTS5 → tsvector / trgm parity for catalog search — a larger
  search-strategy migration is still open.
- Service-layer contract harness (repositories now have dual-DB coverage; the
  service layer that composes them does not yet).
