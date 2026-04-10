# Session 015 — Phase 7: Ebook Builder Sync Protocol

**Date**: 2026-04-07
**Status**: Complete
**Phase**: 7 — Ebook Builder Sync Protocol

---

## Summary

Implemented the full ebook builder sync protocol with three ingestion mechanisms (folder watch, webhook, Atom feed), a common ingest service, database schema, and a complete frontend configuration page.

---

## What Was Implemented

### 1. Database Migration (`internal/db/migrations/006_ebook_sync.sql`)

- `ebook_sync_configs` table: stores sync configuration (name, method, folder path, file patterns, webhook secret, active status)
- `ebook_sync_events` table: tracks individual ingestion events (source, file info, status, linked book, timestamps)
- STRICT mode tables with INTEGER Unix-millisecond timestamps
- Proper indexes on config_id, status, and created_at columns
- Nullable foreign keys with ON DELETE SET NULL for both config_id and book_id

### 2. Models (`internal/models/sync.go`)

- `EbookSyncConfig` — sync configuration with method (folder_watch/webhook), file patterns, webhook secret
- `EbookSyncEvent` — ingestion event with status tracking, nullable `*int64` for ConfigID/BookID, `*UnixTime` for CompletedAt

### 3. Repository (`internal/db/sync.go`)

- `SyncRepository` with full CRUD for configs (Create/Get/List/Update/Delete) and events (Create/Update/Get/List)
- Pagination support with `COUNT(*) OVER()` window function
- Config_id filter for event listing
- Proper nullable field handling with `nullInt64Ptr`/`toInt64Ptr` helpers

### 4. Services

#### Sync Service (`internal/services/sync_service.go`)

- Wraps SyncRepository with validation logic
- Validates name non-empty, method is folder_watch or webhook
- Full CRUD delegation with validation on Create and Update

#### Ingest Service (`internal/services/ingest_service.go`)

- `IngestFile()` — ingestion from folder watcher (file path based)
- `ProcessWebhook()` — ingestion from webhook payload
- Shared `ingestBook()` private method to eliminate code duplication
- Path traversal protection (`filepath.Clean` + reject `..`)
- Creates book record, links author, creates sync event, updates status

### 5. Folder Watcher (`internal/sync/folder_watcher.go`)

- Uses `fsnotify` for file system monitoring
- 2-second debounce timer to batch rapid file events
- Create-only event filtering (ignores modifications/deletions)
- Glob pattern matching against configured file extensions (_.epub, _.pdf, _.mobi, _.cbz, _.azw3, _.fb2, \*.djvu)
- Single-goroutine state ownership (all mutable state in select loop)
- Graceful shutdown with `sync.WaitGroup` and `sync.Once`
- Follows exact pattern from `calibre/watcher.go`

### 6. API Handlers

#### Webhook Handler (`internal/api/webhooks.go`)

- `POST /api/webhooks/ebook-ready` — accepts JSON payload with HMAC-SHA256 verification
- Validates: configId required, config method must be "webhook", config must be active, webhook secret must be set
- Constant-time HMAC comparison via `hmac.Equal()`
- Supports `sha256=` prefix on signature header

#### Feed Handler (`internal/api/feeds.go`)

- `GET /api/feeds/recent.xml` — generates Atom XML feed of 50 most recently added books
- Uses `encoding/xml` (no external dependency)
- Proper XML header and Atom namespace

#### Sync Handler (`internal/api/sync.go`)

- Full CRUD for sync configs with `isRunning` field in responses
- Start/Stop watcher endpoints for folder_watch configs
- Event listing with optional config_id filter and pagination
- In-memory watcher management with mutex protection
- `AutoStartWatchers()` for server restart recovery
- Validates config is active before starting watcher

### 7. Route Registration (`internal/api/router.go`)

11 new routes registered:

- `GET/POST /api/sync/configs`, `GET/PUT/DELETE /api/sync/configs/:id`
- `POST /api/sync/configs/:id/start`, `POST /api/sync/configs/:id/stop`
- `GET /api/sync/events`, `GET /api/sync/events/:id`
- `POST /api/webhooks/ebook-ready`
- `GET /api/feeds/recent.xml`

AutoStartWatchers called on startup.

### 8. Frontend (`web/src/pages/EbookSync.tsx`)

- Sync configuration list with status badges (Active/Inactive, Running)
- Create config dialog with method selector (folder watch or webhook)
- Webhook URL display with copy-to-clipboard button
- Webhook secret display (truncated) with copy button
- Atom feed URL display with copy button
- Start/Stop buttons conditionally shown based on watcher state
- Paginated sync events table with status badges
- Delete confirmation dialog
- TanStack Query for data fetching with proper cache invalidation

### 9. Frontend Integration

- Types added to `web/src/lib/types.ts`
- API functions added to `web/src/lib/api.ts`
- Route added to `web/src/App.tsx`
- Navigation item added to `web/src/components/Layout.tsx` (RefreshCw icon)

---

## Files Created (10)

| File                                        | Purpose                     |
| ------------------------------------------- | --------------------------- |
| `internal/db/migrations/006_ebook_sync.sql` | Database migration          |
| `internal/models/sync.go`                   | Domain models               |
| `internal/db/sync.go`                       | Repository layer            |
| `internal/services/ingest_service.go`       | Ingestion business logic    |
| `internal/services/sync_service.go`         | Config CRUD with validation |
| `internal/sync/folder_watcher.go`           | File system watcher         |
| `internal/api/webhooks.go`                  | Webhook endpoint            |
| `internal/api/feeds.go`                     | Atom feed endpoint          |
| `internal/api/sync.go`                      | Sync config/event CRUD      |
| `web/src/pages/EbookSync.tsx`               | Frontend page               |

## Files Modified (6)

| File                            | Change                                 |
| ------------------------------- | -------------------------------------- |
| `internal/api/router.go`        | Route registration + auto-start        |
| `web/src/lib/types.ts`          | Sync type definitions                  |
| `web/src/lib/api.ts`            | Sync API functions                     |
| `web/src/App.tsx`               | Sync route                             |
| `web/src/components/Layout.tsx` | Nav item                               |
| `go.mod`                        | fsnotify promoted to direct dependency |

---

## Review Process

1. **Initial implementation** — All 10 files created, 6 files modified
2. **Adversarial review** — 21 actionable findings identified
3. **Remediation** — All 21 findings fixed:
   - Added service layer (sync_service.go) to fix handler-repo bypass
   - Fixed webhook authentication (require configId, reject empty secrets, validate method/active status)
   - Fixed folder watcher race conditions (single-goroutine state, WaitGroup shutdown)
   - Changed nullable FKs from `int64` to `*int64`
   - Extracted shared ingestBook() method
   - Added path traversal protection
   - Added auto-start on server restart
   - Added isRunning field to API responses
   - Added delete confirmation in frontend
4. **Adversarial recheck #1** — 0 actionable findings, 4 informational
5. **Adversarial recheck #2** — 0 actionable findings (CONSENSUS)

---

## Verification

- `go build ./...` — clean compilation
- `go vet ./...` — no issues
- `gofmt` and `goimports` — properly formatted
- `npx prettier` — frontend files formatted
