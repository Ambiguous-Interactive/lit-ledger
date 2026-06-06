# Session 085 — Ebook-Sync Library Scope + Library-Admin Route Gating

## Summary

Completed the **sync configs half** of the Phase 6 follow-up that gives the
remaining `admin_scope: library` route groups a real `library_id` dimension so
they can move from instance-admin-only into per-library library-admin
enforcement. The ebook-sync feature (`ebook_sync_configs` **and**
`ebook_sync_events`) now carries a `library_id`, and all 9 `/api/sync/*` routes
enforce the ADR-0002 §D7 dual-layer gate, exactly mirroring the shipped
`source_configs` pattern (session 083).

The PLAN item (formerly "sync configs **and** enrichment jobs") was split: sync
shipped this session; enrichment jobs are a tracked deferred follow-up because
they MUTATE book metadata and require constraining the job filter to the
authorized library first — a distinct security extension that warrants its own
focused session.

## PLAN items advanced

- **Phase 6 → "Give sync configs/enrichment jobs a `library_id` dimension"**
  (was one `[ ]` bullet) — **split**:
  - `[x]` **Sync configs** library scope + per-library route gating — **shipped**.
  - `[ ]` **Enrichment jobs** library scope — **deferred** with an honest
    rationale (filter-mutation constraint, global single-active-job decision,
    Enqueue/GetActiveJob existence-hiding) so the next session has a precise
    brief. The 6 `/api/enrichment/jobs/*` routes remain in the partition test's
    `pendingInstanceEnforcement` bucket.
- Updated the already-shipped "Wire LibraryAdmin principals" item's deferred
  note so it reflects that only enrichment jobs remain.

## What changed

### Data layer

- **`internal/db/migrations/042_sync_library_scope.sql`** (new, `sqlite-only-approved`)
  — nullable `library_id INTEGER REFERENCES libraries(id) ON DELETE RESTRICT`
  on both STRICT tables + backfill/indexes + `AFTER INSERT` repair triggers:
  configless rows claim `NULL → DefaultLibraryID`, while config-backed events
  inherit the referenced config library and repair linked `ebook_sync` books so
  old binaries that do not bind the column keep working mid-rollout. Mirrors
  migration 040.
- **`internal/db/migrations/postgres/046_sync_library_scope.sql`** (new,
  `postgres-only-approved`) — `BIGINT ... DEFAULT 1` columns + backfill +
  indexes + a config-backed event repair trigger. Mirrors migration 044.
- **`internal/models/sync.go`** — `LibraryID int64` on `EbookSyncConfig` and
  `EbookSyncEvent`.
- **`internal/db/sync.go`** — `CreateConfig`/`CreateEvent` default `0 →
DefaultLibraryID` and bind `library_id`; the column is added to every SELECT
  projection/scan; `UpdateConfig` deliberately does NOT touch `library_id`
  (a config's library is immutable post-create). New
  `ListConfigsByLibraryIDs` (batched IN, empty-set short-circuit, ascending
  re-sort) and `ListEventsByLibraryIDs` (single IN clause + optional
  `config_id`, empty-set → `(empty, 0, nil)`). Shared SELECT projection/ORDER
  hoisted into consts to satisfy the duplicate-SQL contract.
- **`internal/services/ingest_service.go`** — sync ingest now lets
  `SyncRepository.CreateEvent` derive event ownership from the triggering
  config and then creates the linked catalog `Book` in that event library;
  missing configs fail closed instead of falling back to the default library.
- **`internal/services/sync_service.go`** — pass-through
  `ListConfigsByLibraryIDs` / `ListEventsByLibraryIDs`.

### Authorization layer

- **`internal/api/sync.go`** — `libraryId` on request/response DTOs;
  `CreateConfig` resolves+authorizes the target library (`requireLibraryAdmin`, 403) BEFORE any existence-revealing validation; Get/Update/Delete/Start/Stop
  fetch then `authorizeExistingLibraryResource` (404 existence-hiding) before
  any read-back, mutation, or watcher state change; `UpdateConfig` preserves the
  immutable library; List/ListEvents branch on `principal.InstanceAdmin` vs the
  SQL-filtered `*ByLibraryIDs` paths; `GetEvent` authorizes by the event's own
  `library_id`. (`StopWatcher` was also tidied to fetch+authorize up front,
  dropping a redundant trailing `GetConfig`.)
- **`internal/api/auth_middleware.go`** — the 9 sync routes added to
  `libraryAdminScopedRoutes`; comments updated so only enrichment jobs are
  described as deferred.
- **`docs/permissions/route-classification.yaml`** — sync comment block rewritten
  to state per-library enforcement (`admin_scope: library` unchanged).

### Tests + docs

- **`internal/api/library_admin_scope_test.go`** — sync routes removed from
  `pendingInstanceEnforcement` (only the 6 enrichment routes remain); new
  `TestSyncHandler_LibraryAdminPerLibraryEnforcement` (create 403/201,
  cross-library get/put/delete/start/stop → 404, SQL-filtered config+event
  listings, event 404, instance-admin sees all); stale partition-test comment
  fixed.
- **`internal/db/sync_contract_test.go`** — library-scope round-trip / default /
  filter coverage for configs and events, including new raw on-disk
  `library_id` probes (`assertSyncConfigLibraryIDOnDisk` /
  `assertSyncEventLibraryIDOnDisk`) at both the default-library and
  explicit-library creation sites for both tables (the Go read path scans the
  column into a plain `int64`, so only a raw probe catches a `0`/wrong-library
  regression). Runs against SQLite locally + CI Postgres via the shared harness.
- **`internal/db/rolling_deploy_compat_contract_test.go`** — two allowlist
  entries for the new SQLite repair triggers (required by the rolling-deploy
  guard, matching migration 040's precedent).
- **`CHANGELOG.md`** — `[Unreleased] → Added` entry.

## Sub-agent adversarial review loop

Followed the standing implement → adversarial-review → fix loop to the 110/100
bar:

- **Implementer** (general-purpose) landed the full slice; build/vet/gofmt clean,
  SQLite test suite green.
- **Two parallel adversarial reviewers** — one auth/security, one
  data-layer/portability — both returned **zero blocking issues** after a
  genuine effort (the security reviewer traced all 9 routes end-to-end and
  confirmed auth precedes every observable side effect, incl. watcher state
  changes; the portability reviewer empirically proved the `ALTER ... ADD
COLUMN` works on the STRICT tables via a throwaway old-binary insert). They
  raised exactly two non-blocking items: a stale partition-test comment and a
  missing raw on-disk `library_id` probe (below the contract file's own
  NULL-probe bar).
- **Fix pass** applied both (comment + four on-disk probes).
- **Final consensus reviewer** independently re-derived every claim, verified the
  two fixes, traced all non-handler callers of the repo (AutoStartWatchers,
  webhook ingest, system-status health rollup — all correctly unscoped),
  confirmed OpenAPI/api-client are unaffected (sync types are not modeled there;
  `libraryId` is additive/backward-compatible), and returned **"CONSENSUS:
  110/100, zero issues — ship it."**

## Verification (all green, local SQLite; Postgres path is CI-only)

- `go build ./...`, `go vet ./internal/...` — clean.
- `go test ./internal/db/... ./internal/api/... ./internal/services/...` — PASS.
- `TestSyncRepositoryContract`, `TestSyncHandler_LibraryAdminPerLibraryEnforcement`,
  `TestLibraryClassifiedRoutesArePartitioned`,
  `TestRouteAuthenticationMiddlewareLibraryAdminGate`,
  `TestLibraryAdminScopedRoutesAreLibraryClassified` — PASS.
- Migration up-path / STRICT-table apply, `TestNoDuplicateMultiLineSQLLiterals`,
  the sqlite-only query contract, rolling-deploy compat guard — PASS.
- `bash scripts/check-db-portability-policy.sh` — PASS.
- `make lint-plan-checkboxes` — `PLAN.md ok (0 warnings)`.

## Notes / deferred

- **Changes are uncommitted** (per the standing convention — the user commits).
  Note: `CHANGELOG.md` carries an `[Unreleased]` entry, so the `changelog-gate`
  is satisfied for the user-visible `internal/*` changes in this slice.
- **Enrichment jobs library scope** is the remaining Phase 6 follow-up (see the
  new `[ ]` PLAN bullet). It is intentionally NOT a copy of the sync slice: the
  job filter mutates book metadata, so it must be constrained to the authorized
  library; the single-active-job index stays GLOBAL (one active job server-wide,
  decided this session); and `Enqueue`'s 409 conflict + `GetActiveJob` + list
  paths must existence-hide other libraries' jobs without leaking a job id the
  caller cannot fetch.
- Configless / manual ingest events (no `config_id`) default to
  `DefaultLibraryID`, so they are visible to library-1 admins — consistent with
  the "default library owns unscoped rows" model used for catalog ownership and
  SYSTEM notifications.
