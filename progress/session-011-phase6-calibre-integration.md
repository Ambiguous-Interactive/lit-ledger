# Session 011 — Phase 6: Calibre Integration

**Date**: 2026-04-06
**Phase**: 6 — Calibre Integration
**Status**: Complete

## Summary

Implemented two-way Calibre integration enabling lit-ledger to read from Calibre's metadata.db, write via the calibredb CLI, watch for changes with fsnotify, and sync books from Calibre into the app's database.

## What Was Implemented

### Backend Core — `internal/calibre/` (4 files)

| File         | Purpose                                                                                                                                                                                                                   |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `reader.go`  | Read-only access to Calibre's metadata.db via SQLite. Supports listing books, authors, tags, series, formats, identifiers, publishers. Opens in read-only mode with appropriate pragmas.                                  |
| `writer.go`  | Safe write operations to Calibre libraries via `calibredb` CLI. Supports add, set_metadata, add_format, remove. All arguments passed as separate exec args (no shell injection). Field names validated against allowlist. |
| `mapper.go`  | Maps Calibre data structures to lit-ledger domain models (Book, Author, Identifier). ISBN classification (10 vs 13), pub date normalization, format normalization. Path traversal protection on cover paths.            |
| `watcher.go` | fsnotify-based file watcher with configurable debouncing. Watches library root for metadata.db changes (write, create, rename). Debounces rapid events. Thread-safe stop via sync.Once.                                   |

### Data Layer

| File                                          | Purpose                                                                                                      |
| --------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `internal/models/calibre.go`                  | Domain models: CalibreLibrary, CalibreSyncLog, CalibreBookMapping                                            |
| `internal/db/migrations/004_calibre_sync.sql` | STRICT-mode tables: calibre_libraries, calibre_sync_log, calibre_book_mappings with foreign keys and indexes |
| `internal/db/calibre.go`                      | CalibreRepository with 16 CRUD methods for libraries, sync logs, and book mappings                           |
| `internal/db/authors.go`                      | Added `GetByName` method (needed by sync service find-or-create author logic)                                |

### Service & API Layer

| File                                        | Purpose                                                                                                                                                          |
| ------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `internal/services/calibre_sync_service.go` | CalibreSyncService with library management, async sync with concurrency guard (sync.Mutex per library), find-or-create author pattern, partial failure tolerance |
| `internal/api/calibre.go`                   | CalibreHandler with 7 endpoints (CRUD libraries, trigger sync, sync history)                                                                                     |
| `internal/api/router.go`                    | Wired all 7 Calibre routes                                                                                                                                       |
| `internal/api/errors.go`                    | Added handling for ErrSyncAlreadyRunning (409) and UNIQUE constraint violations (409)                                                                            |

### Frontend

| File                         | Purpose                                                                                                      |
| ---------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `web/src/lib/types.ts`       | Added CalibreLibrary, CalibreSyncLog, and request types                                                      |
| `web/src/lib/api.ts`         | Added 7 API functions for Calibre endpoints                                                                  |
| `web/src/pages/Settings.tsx` | Added Calibre Integration section with library management, sync trigger, sync history, polling while running |

### API Endpoints

| Endpoint                                  | Method | Purpose                               |
| ----------------------------------------- | ------ | ------------------------------------- |
| `/api/calibre/libraries`                  | GET    | List all configured Calibre libraries |
| `/api/calibre/libraries`                  | POST   | Add a new Calibre library             |
| `/api/calibre/libraries/:id`              | GET    | Get a specific library                |
| `/api/calibre/libraries/:id`              | PUT    | Update a library                      |
| `/api/calibre/libraries/:id`              | DELETE | Delete a library                      |
| `/api/calibre/libraries/:id/sync`         | POST   | Trigger async sync (returns 202)      |
| `/api/calibre/libraries/:id/sync/history` | GET    | Get paginated sync history            |

## Tests

| Test File                                        | Coverage                                                                                                               |
| ------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------- |
| `internal/calibre/reader_test.go`                | 11 tests: all Reader methods against a temp Calibre DB                                                                 |
| `internal/calibre/mapper_test.go`                | 6 test groups: MapBook, MapAuthor, MapIdentifiers, MapCalibreFormat, NormalizePubDate, IsValidISBN                     |
| `internal/calibre/watcher_test.go`               | 5 tests: creation, change detection, file filtering, debouncing, idempotent stop                                       |
| `internal/calibre/writer_test.go`                | 8 test groups: validation for Add, SetMetadata, AddFormat, Remove, IsAvailable, SetBinaryPath, file/library validation |
| `internal/db/calibre_test.go`                    | 8 tests: library CRUD, sync log operations, book mapping operations                                                    |
| `internal/services/calibre_sync_service_test.go` | 7 tests: AddLibrary validation, Sync, SyncIdempotent, DeleteLibrary, GetSyncHistory, GetSyncStatus, ListLibraries      |

All tests pass with `go test -tags fts5 ./... -count=1`.

## Security Measures

- Calibre DB opened read-only (`?mode=ro&_query_only=true`)
- CLI writer passes arguments as separate exec args (no shell injection)
- Metadata field names validated against allowlist
- Path traversal protection: `filepath.Clean` + `..` check on cover paths
- Error messages sanitized (no raw filesystem info leaked)
- UNIQUE constraint violations return 409 instead of 500
- Sync operations guarded by per-library mutex (no concurrent duplicates)
- File/directory existence validated before operations

## Adversarial Review

- **Round 1**: 17 actionable, 10 informational findings
- **Remediation**: All 17 actionable issues fixed
- **Round 2 (Recheck)**: 0 actionable, 3 informational findings
- **Round 3 (Final validation)**: 0 actionable, 5 informational findings
- **Consensus**: Achieved after 2 consecutive clean rechecks

## Key Design Decisions

| Decision       | Choice                              | Rationale                                                                         |
| -------------- | ----------------------------------- | --------------------------------------------------------------------------------- |
| Sync strategy  | Add-only (V1)                       | Existing books are skipped on re-sync. Safe and idempotent. Update path deferred. |
| Sync execution | Asynchronous (background goroutine) | HTTP returns 202 immediately; frontend polls for status                           |
| Concurrency    | Per-library mutex                   | Prevents duplicate imports from concurrent sync requests                          |
| Error handling | Partial failure tolerance           | Individual book import failures don't abort entire sync                           |
| Calibre reads  | Direct DB access (read-only)        | Fast, no CLI dependency for reads                                                 |
| Calibre writes | calibredb CLI wrapper               | Safe — Calibre handles its own locking                                            |
| File watching  | fsnotify + debounce                 | Detects Calibre changes in near-real-time                                         |

## Deferred to Phase 6b

| Item                        | Reason                                                    |
| --------------------------- | --------------------------------------------------------- |
| Book update on re-sync      | Requires metadata diff logic; V1 is add-only              |
| Tag/identifier import       | Requires tagRepo/identifierRepo wiring in sync service    |
| Cover image download        | Requires file storage infrastructure                      |
| Watcher-triggered auto-sync | Watcher is implemented but not wired to auto-trigger sync |
| Export to Calibre           | Writer is implemented but not exposed via UI              |
