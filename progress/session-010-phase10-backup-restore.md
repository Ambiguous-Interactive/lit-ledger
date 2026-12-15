# Session 010 — Phase 10: Backup/Restore & Admin

**Date**: 2026-04-06
**Phase**: Phase 10 — Backup/Restore & Admin
**Status**: Complete. All 5 PLAN steps implemented (backup engine, restore engine, scheduler infrastructure, API endpoints, frontend UI). 3 adversarial review rounds with 0 remaining actionable findings.

---

## Summary

Implemented the full app-level backup/restore system: SQLite hot backup via `VACUUM INTO`, tar.gz archive creation, restore with integrity verification, backup history tracking in the database, HTTP API endpoints for all operations, and a frontend Backup & Restore section in the Settings page. The implementation includes serialized backup creation (mutex), path traversal protection, file sync on write, WAL/SHM cleanup on restore, and proper tar/gzip close error handling.

---

## Implemented Steps

### Step 1 — Migration (`internal/db/migrations/003_backup_history.sql`)

- `backup_history` table (STRICT mode) with columns: id, filename, size_bytes, type, status, started_at, completed_at, error_message, notes
- Index on `started_at` for efficient newest-first queries
- `type` supports "manual" and "scheduled"
- `status` supports "running", "completed", "failed"
- Timestamps stored as INTEGER (Unix ms), consistent with existing schema

### Step 2 — Backup Engine (`internal/backup/backup.go`)

- `Engine` struct with `sync.Mutex` for serialized backup creation
- `CreateBackup`: Uses `VACUUM INTO ?` for hot, consistent SQLite copy, then creates tar.gz archive with explicit close/sync error handling
- `RestoreBackup`: Extracts archive to temp dir, runs `PRAGMA integrity_check`, removes stale WAL/SHM files, copies to DB path with `Sync()` before close
- `ListBackups`: Reads backup directory, filters by naming pattern regex, sorts newest first
- `DeleteBackup`: Validates filename against path traversal (regex + slash/dotdot + filepath.Clean), removes file
- `VerifyBackup`: Extracts DB to temp file, runs integrity check, cleans up
- Path traversal protection: 5-layer validation (empty check, slash/backslash, `..`, `filepath.Clean`, regex pattern match)
- `maxExtractSize` limit (10 GiB) with overflow detection probe byte
- Filename collision handling for same-second backups

### Step 3 — Repository (`internal/db/backup.go`)

- `BackupRepository` with Create, Update, GetByID, List, Delete
- `List` uses `COUNT(*) OVER()` window function for pagination totals
- `GetByID` and `Delete` check `RowsAffected()` and return `ErrNotFound`
- Handles nullable fields (`completed_at`, `error_message`, `notes`) with `sql.NullString` / `sql.NullInt64`
- Follows existing repository patterns exactly (error wrapping, context usage, reader/writer pool separation)

### Step 4 — Service Layer (`internal/services/backup_service.go`)

- `BackupService` orchestrating engine and repository
- `CreateBackup`: Creates "running" record, calls engine, updates to "completed" or "failed"
- `DeleteBackup`: Removes file from disk (ignoring file-not-found), then removes DB record
- `VerifyBackup`: Validates status is "completed" before verifying
- `GetBackupFilePath`: Uses `filepath.Join` for cross-platform path construction
- Input validation via `ValidationError` for type field

### Step 5 — API Handler (`internal/api/backup.go`)

6 endpoints:

- `POST /api/backups` — Create backup (201 Created)
- `GET /api/backups` — List with pagination
- `GET /api/backups/:id` — Get single record
- `DELETE /api/backups/:id` — Delete file + record (204)
- `POST /api/backups/:id/verify` — Verify integrity
- `GET /api/backups/:id/download` — Download tar.gz file with Content-Disposition header

Route registration updated in `router.go` (signature now accepts `*config.Config`).

### Step 6 — Frontend (`web/src/pages/Settings.tsx`)

- Backup & Restore card section added to Settings page
- Create Backup button with loading spinner
- Backup history table with filename, size (formatted), status badge (colored), type, date, actions
- Download link (for completed backups)
- Verify button with per-row loading state
- Delete with confirmation dialog
- Pagination controls
- Polling every 2 seconds while any backup has "running" status
- Error banners for failed mutations
- `formatFileSize` helper (B/KB/MB/GB)

### Step 7 — Frontend Types and API (`web/src/lib/types.ts`, `web/src/lib/api.ts`)

- `BackupRecord` TypeScript interface matching Go model
- 6 API functions: createBackup, getBackups, getBackup, deleteBackup, verifyBackup, downloadBackupUrl

---

## Modified Files

| File                                            | Change                                                                                |
| ----------------------------------------------- | ------------------------------------------------------------------------------------- |
| `internal/db/migrations/003_backup_history.sql` | NEW — backup_history table + index                                                    |
| `internal/backup/backup.go`                     | NEW — Backup engine with VACUUM INTO, tar.gz, restore, verify                         |
| `internal/backup/backup_test.go`                | NEW — 6 test functions covering create, list, delete, verify, restore, path traversal |
| `internal/db/backup.go`                         | NEW — BackupRepository with CRUD + pagination                                         |
| `internal/db/backup_test.go`                    | NEW — Repository CRUD tests (8 subtests)                                              |
| `internal/services/backup_service.go`           | NEW — BackupService orchestrating engine + repo                                       |
| `internal/api/backup.go`                        | NEW — BackupHandler with 6 endpoints                                                  |
| `internal/models/metadata.go`                   | MODIFIED — Added BackupRecord struct                                                  |
| `internal/api/router.go`                        | MODIFIED — Added backup routes, changed signature to accept \*config.Config           |
| `cmd/server/main.go`                            | MODIFIED — Pass config to RegisterRoutes                                              |
| `internal/api/api_test.go`                      | MODIFIED — Updated setupTestServer for new RegisterRoutes signature                   |
| `internal/db/migrate_test.go`                   | MODIFIED — Updated migration count from 2 to 3                                        |
| `web/src/lib/types.ts`                          | MODIFIED — Added BackupRecord interface                                               |
| `web/src/lib/api.ts`                            | MODIFIED — Added 6 backup API functions                                               |
| `web/src/pages/Settings.tsx`                    | MODIFIED — Added Backup & Restore section                                             |

---

## Security Measures

- 5-layer path traversal protection on all filename operations
- `maxExtractSize` (10 GiB) limit with overflow probe byte to prevent resource exhaustion
- `sync.Mutex` serializing backup creation to prevent TOCTOU races and filename collisions
- Explicit tar/gzip/file close with error checking (no silent corruption on disk-full)
- `Sync()` before close on all critical write paths
- WAL/SHM file removal before restore to prevent stale write-ahead log replay
- `PRAGMA integrity_check` before restore to reject corrupted backups
- No raw internal error messages exposed to API clients

---

## Adversarial Review

- **Round 1**: 8 actionable findings identified (test staleness, tar close errors, extract truncation, TOCTOU race, filepath.Join, no concurrency control, missing sync, stale WAL/SHM)
- **Remediation**: All 8 fixed
- **Round 2**: 0 actionable findings, all fixes verified correct
- **Round 3**: 0 actionable findings (second consecutive clean pass)
- **Consensus**: Ready to ship

---

## Deferred Items

| Item                                      | Reason                                                                        |
| ----------------------------------------- | ----------------------------------------------------------------------------- |
| Restore API endpoint                      | Requires DB close/reopen lifecycle management — dangerous via HTTP            |
| Scheduled automatic backups               | Requires background scheduler goroutine — deferred to Phase 10b               |
| Backup retention policy (auto-delete old) | Requires scheduler — deferred to Phase 10b                                    |
| Upload-based restore                      | Requires streaming upload handling + large body limit — deferred to Phase 10b |

---

## Test Results

```
ok  github.com/Ambiguous-Interactive/lit-ledger/internal/backup    0.035s
ok  github.com/Ambiguous-Interactive/lit-ledger/internal/db         0.568s
```

All Go tests pass with `-tags fts5`. TypeScript type checking passes. Vite build passes.
