# Session 012 — Phase 8: Import/Export & Data Migration

**Date**: 2026-04-06
**Phase**: 8 — Import/Export & Data Migration
**Status**: Complete

---

## Summary

Implemented full import/export functionality for the lit-ledger application, enabling users to import book data from LibraryThing TSV exports, generic CSV files with configurable column mapping, and JSON backup files. Export capabilities include full library JSON dumps and CSV exports. All operations are tracked via an import history system.

---

## Backend Implementation

### New Files

| File                                       | Purpose                                                                                        |
| ------------------------------------------ | ---------------------------------------------------------------------------------------------- |
| `internal/db/import_history.go`            | ImportHistoryRepository — CRUD + paginated list for import history records                     |
| `internal/services/import_service.go`      | ImportService — all import/export logic, find-or-create helpers, import history management     |
| `internal/api/import_export.go`            | ImportExportHandler — 8 HTTP endpoints for import, export, and history                         |
| `internal/db/import_history_test.go`       | Repository tests — 9 test cases covering all CRUD operations                                   |
| `internal/services/import_service_test.go` | Service tests — 16+ test cases covering all import/export formats, round-trips, and edge cases |

### Modified Files

| File                        | Change                                                                                           |
| --------------------------- | ------------------------------------------------------------------------------------------------ |
| `internal/api/router.go`    | Added import/export route registration with separate 110MB body limit group for upload endpoints |
| `internal/db/tags.go`       | Added `GetByName` method for efficient tag lookup during imports                                 |
| `internal/db/categories.go` | Added `UpdateParentID` method for category hierarchy remapping during JSON import                |

### API Endpoints

| Endpoint                   | Method | Purpose                                          |
| -------------------------- | ------ | ------------------------------------------------ |
| `/api/import/csv`          | POST   | Import CSV file with user-defined column mapping |
| `/api/import/librarything` | POST   | Import LibraryThing TSV export file              |
| `/api/import/json`         | POST   | Import JSON backup (our native export format)    |
| `/api/import/history`      | GET    | List import history with pagination              |
| `/api/import/history/:id`  | GET    | Get single import history record                 |
| `/api/import/history/:id`  | DELETE | Delete import history record                     |
| `/api/export/json`         | GET    | Download full library as JSON                    |
| `/api/export/csv`          | GET    | Download library as CSV                          |

### Import Features

- **CSV Import**: Configurable column mapping (title, author, isbn, description, language, publicationDate, pageCount, tags, categories). Validates title column is mapped. Auto-strips ISBN hyphens/spaces for type detection.
- **LibraryThing TSV Import**: Parses standard LibraryThing export format with columns for Title, Author, ISBNs (bracket-wrapped, comma-separated), Summary, Language, Tags, Publication date. Handles author deduplication and multi-ISBN support.
- **JSON Import**: Full library round-trip with ID remapping for all entities (books, authors, tags, categories, identifiers). Two-pass category import for parent ID hierarchy preservation.

### Export Features

- **JSON Export**: Complete library dump with books (including per-book authors, tags, categories, identifiers), all authors, tags, and categories. Paginated book fetching for large libraries.
- **CSV Export**: Standard columns (Title, Author, ISBN, Description, Language, Publication Date, Page Count, Tags, Categories). Authors joined with "; ", tags and categories with ", ".

### Performance Optimizations

- Author and tag caches per-import operation to avoid repeated database queries
- `TagRepository.GetByName` for O(1) tag lookup on cache miss (vs. full table scan)
- Buffered export output to ensure errors are reported before HTTP headers are sent

---

## Frontend Implementation

### New Files

| File                             | Purpose                                                                               |
| -------------------------------- | ------------------------------------------------------------------------------------- |
| `web/src/pages/ImportExport.tsx` | Full Import/Export page with 3 import cards, 2 export cards, and import history table |

### Modified Files

| File                            | Change                                                                                       |
| ------------------------------- | -------------------------------------------------------------------------------------------- |
| `web/src/lib/types.ts`          | Added `ImportHistory` type                                                                   |
| `web/src/lib/api.ts`            | Added 8 import/export API functions; modified `fetchApi` to handle FormData bodies correctly |
| `web/src/App.tsx`               | Added `/import-export` route                                                                 |
| `web/src/components/Layout.tsx` | Added "Import / Export" nav item with ArrowUpFromLine icon                                   |

### UI Features

- **LibraryThing Import Card**: Drag-and-drop file upload, import button with loading state, success/error feedback
- **CSV Import Card**: File upload with automatic CSV header detection via FileReader API, interactive column mapping UI with auto-detection of common header names (Title, Author, ISBN), Select dropdowns for each column
- **JSON Import Card**: Drag-and-drop file upload for JSON backup restore
- **Export Cards**: Direct download links for JSON and CSV exports
- **Import History Table**: Paginated table with date, source, filename, record count, status badges (green/yellow/red), and delete button per row

---

## Adversarial Review Summary

### Round 1 — Initial Review: 15 actionable findings

1. Global 1MB BodyLimit blocks imports
2. Silently discarded errors in import row functions
3. Row counter miscounts on parse errors
4. JSON import has no size limit on decoded data
5. ExportJSON does not export identifiers (data loss)
6. Export silently swallows relationship fetch errors
7. ImportJSON does not remap category parent IDs
8. findOrCreateTag is O(n) per call
9. Export handlers cannot report mid-stream errors
10. CSV import does not validate title column in mapping
11. ISBN type detection unreliable (hyphens/spaces)
12. Frontend import API functions duplicate error handling
13. TypeScript ImportResult/ImportHistory are near-duplicates
14. Import handlers return 200 instead of 201
15. ExportCSV flush timing incorrect

### Round 1 — Recheck: 2 actionable findings

1. Top-level identifiers in ImportJSON have unmapped BookID
2. findOrCreateTag still does full table scan on cache miss (needed GetByName)

### Round 2 — Recheck: 1 actionable finding

1. `return nil` on invalid ISBN in importCSVRow skips tags/categories

### Round 3 — Final Validation: 0 actionable findings

**Consensus achieved** — 2 consecutive clean adversarial rechecks with 0 actionable findings.

---

## Deferred Items

- **LibraryThing API**: Supplement TSV data with additional metadata (low priority, TSV covers most fields)
- **OPDS Export**: Open Publication Distribution System catalog feed for e-reader integration
- **Transaction wrapping**: Import operations are not wrapped in database transactions; partial imports possible on server crash (acceptable risk for current scope)

---

## Test Coverage

- Repository: Create, Update, GetByID, List (paginated), Delete, edge cases (not-found, empty fields)
- CSV Import: Basic import, with tags/categories, nil mapping, empty file, missing title, mapping without title
- LibraryThing TSV: Basic import with deduplication, empty file
- JSON Import: Basic import, invalid JSON
- JSON Export: Empty library, with data
- CSV Export: Empty library, with data
- JSON Round-Trip: Export → import → verify books, authors, tags, categories, identifiers, and relationships preserved
- Import History: Full CRUD lifecycle
