# Session 016 — Phase 12: Mega Library Backup & Verified Restore

**Date**: 2026-04-07
**Status**: Complete
**Phase**: 12 — Mega Library Backup & Verified Restore

## Summary

Implemented config-driven backup of an external Calibre "Mega Library" (metadata.db + all book files/folders) to a configurable destination, with verified restore. The system supports incremental backups, post-backup verification, full/selective restore with dry-run mode, timestamped snapshot directories, and automatic retention policy.

## Implementation

### New Files (10)

| File                                                 | Purpose                                                                                                                                              |
| ---------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `internal/db/migrations/007_mega_library_backup.sql` | Migration creating `mega_backup_history` and `mega_backup_manifest` tables                                                                           |
| `internal/models/mega_backup.go`                     | Domain types: MegaBackupRecord, MegaBackupManifestEntry, MegaBackupConfig, MegaBackupVerifyResult, MegaBackupRestoreRequest, MegaBackupRestoreResult |
| `internal/db/mega_backup.go`                         | MegaBackupRepository with full CRUD for history and manifest entries                                                                                 |
| `internal/backup/mega_library.go`                    | MegaLibraryEngine: backup, verify, restore operations                                                                                                |
| `internal/services/mega_backup_service.go`           | MegaBackupService: orchestration, config management, retention                                                                                       |
| `internal/api/mega_backup.go`                        | MegaBackupHandler: 9 HTTP endpoints                                                                                                                  |
| `internal/backup/mega_library_test.go`               | 9 engine tests                                                                                                                                       |
| `internal/db/mega_backup_test.go`                    | 13 repository tests                                                                                                                                  |
| `web/src/pages/MegaLibraryBackup.tsx`                | Full frontend page with status, config, history, verify, restore                                                                                     |

### Modified Files (5)

| File                            | Change                                           |
| ------------------------------- | ------------------------------------------------ |
| `internal/api/router.go`        | Added 9 mega backup route registrations          |
| `web/src/lib/types.ts`          | Added 6 TypeScript interfaces for mega backup    |
| `web/src/lib/api.ts`            | Added 9 API client functions                     |
| `web/src/App.tsx`               | Added `/mega-backup` route                       |
| `web/src/components/Layout.tsx` | Added "Mega Backup" nav item with HardDrive icon |
| `internal/db/migrate_test.go`   | Updated migration count assertions (4 → 7)       |

### API Endpoints

| Method | Path                           | Description                                |
| ------ | ------------------------------ | ------------------------------------------ |
| POST   | `/api/mega-backup/run`         | Trigger manual backup (async, returns 202) |
| GET    | `/api/mega-backup/status`      | Config + latest backup status              |
| GET    | `/api/mega-backup/history`     | Paginated backup history                   |
| GET    | `/api/mega-backup/history/:id` | Single history record                      |
| DELETE | `/api/mega-backup/history/:id` | Delete history record + files              |
| POST   | `/api/mega-backup/verify/:id`  | Verify backup integrity                    |
| POST   | `/api/mega-backup/restore`     | Restore from backup                        |
| GET    | `/api/mega-backup/config`      | Get backup configuration                   |
| PUT    | `/api/mega-backup/config`      | Save backup configuration                  |

### Database Tables

| Table                  | Purpose                                                                       |
| ---------------------- | ----------------------------------------------------------------------------- |
| `mega_backup_history`  | Backup run tracking: status, paths, file counts, size, duration, verification |
| `mega_backup_manifest` | Per-file manifest: path, size, mtime, SHA-256 hash                            |

### Key Features

- **Incremental backup**: Compares file mtime/size against previous manifest; verifies destination file exists before skipping
- **Metadata.db backup**: Uses SQLite VACUUM INTO for crash-consistent copy; excludes WAL sidecar files
- **Symlink safety**: Uses `filepath.WalkDir` with symlink detection to prevent data exfiltration and infinite loops
- **Path validation**: All user-supplied paths validated as absolute, clean, with no traversal components
- **Async execution**: HTTP handler returns 202 immediately; backup runs in background goroutine with panic recovery
- **Timestamped snapshots**: Each backup creates a unique subdirectory (timestamp + record ID) for proper retention
- **Verification**: PRAGMA integrity_check on metadata.db, file count/size validation, SHA-256 spot-check sampling
- **Restore**: Full or selective (path pattern filter), dry-run mode, optional metadata.db restore
- **Retention policy**: Deletes oldest completed backups (both DB records and disk files) when count exceeds threshold
- **Config-driven**: All settings stored as JSON in app_config table (frequency, verification, retention, etc.)

## Adversarial Review

### Round 1 — 9 actionable findings

1. HashChecksPassed decrement bug (negative counter)
2. Incremental backup skips files missing at destination
3. metadata.db-shm/-wal files not excluded
4. filepath.Walk follows symlinks (security)
5. No path validation (arbitrary file read/write)
6. Synchronous HTTP handler blocks indefinitely
7. React Fragment missing key prop
8. Retention doesn't delete disk files
9. All backups overwrite same directory (no snapshots)

### Round 2 — 3 actionable findings

1. No panic recovery in background goroutine
2. Snapshot directory collision on same-second starts
3. GetLatestManifest error silently swallowed

### Round 3 — 0 actionable findings

Consensus achieved with 2 consecutive clean adversarial passes.

## Test Results

- 22 new Go tests (9 engine + 13 repository), all passing with race detector
- TypeScript compiles cleanly
- `go build`, `go vet` clean
- All existing tests continue to pass
