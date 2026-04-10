# Session 002 — Phase 2: Data Model & Database Schema

**Date**: 2026-04-06
**Status**: Complete
**Phase**: 2 of 14

---

## Summary

Implemented the complete data model and database schema for lit-ledger, including SQL migrations, Go model structs, and a repository layer with full CRUD operations. Passed 2 consecutive adversarial reviews with 0 actionable findings.

---

## What Was Implemented

### 1. SQL Migrations

**`internal/db/migrations/001_initial_schema.sql`**

- 21 STRICT tables covering all domain entities: books, authors, publishers, series, categories, tags, contacts, editions, book instances, digital files, loans, custom metadata, metadata sources, app config, and import history
- 6 join tables with composite primary keys: book_authors, book_publishers, book_categories, book_tags, book_series
- Foreign keys with appropriate ON DELETE behavior (CASCADE for owned relationships, RESTRICT for contacts with active loans)
- CHECK constraints on all enum-like columns (roles, identifier types, formats, loan types, value types, metadata sources)
- 7 indexes for common query patterns (identifier lookups, author-based queries, loan status, Calibre sync, custom metadata, category hierarchy)
- FTS5 virtual table (`books_fts`) with content-sync approach and 3 triggers (INSERT, UPDATE, DELETE) to keep the full-text index in sync with the books table

**`internal/db/migrations/002_seed_categories.sql`**

- 8 default top-level categories: Book, Comic, Graphic Novel, Zine, Manga, Art Book, Magazine, Audiobook

### 2. Go Model Structs (`internal/models/`)

- **`time.go`** — `UnixTime` type wrapping `time.Time` with `Scan`/`Value` (int64 Unix ms for SQLite), `MarshalJSON`/`UnmarshalJSON` (ISO 8601 for API), and `Now()` constructor (pinned to UTC)
- **`book.go`** — `Book`, `Author`, `BookAuthor`, `Publisher`, `Identifier`, `BookSeries` structs
- **`category.go`** — `Category` (nullable `*int64` ParentID), `Tag`, `Series`
- **`edition.go`** — `Edition`, `BookInstance`, `DigitalFile` (nullable `*int64` CalibreID, `*UnixTime` LastSyncedAt)
- **`contact.go`** — `Contact`, `Loan` (nullable `*UnixTime` for optional dates)
- **`metadata.go`** — `CustomMetadata`, `MetadataSource`, `AppConfig`, `ImportHistory`

### 3. Repository Layer (`internal/db/`)

- **`errors.go`** — `ErrNotFound` sentinel error for not-found cases
- **`books.go`** — `BookRepository` with Create, GetByID, List (paginated with window function), Update, Delete, Search (FTS5 with input sanitization)
- **`authors.go`** — `AuthorRepository` with full CRUD + paginated List
- **`contacts.go`** — `ContactRepository` with full CRUD + paginated List
- **`loans.go`** — `LoanRepository` with Create, GetByID, ListByContact, ListActive, Return (with idempotency guard)
- **`categories.go`** — `CategoryRepository` with Create, GetByID, List, GetBySlug, Delete
- **`tags.go`** — `TagRepository` with full CRUD + List all

Key patterns:
- All reads use `Reader()` pool, all writes use `Writer()` pool
- All queries use parameterized `?` placeholders (no string concatenation)
- Nullable columns use `sql.NullString`/`sql.NullInt64` intermediaries
- `ErrNotFound` returned for all not-found cases (detectable via `errors.Is()`)
- Paginated List methods use `COUNT(*) OVER()` window function for atomic total count
- FTS5 search sanitizes user input to prevent syntax errors
- Limit/offset clamping (default 20, max 1000) in all paginated methods

### 4. Build Configuration Updates

- Added `-tags fts5` to Makefile targets: `build-backend`, `dev`, `test-backend`, `lint-backend`
- Added `-tags fts5` to CI workflow: `go vet`, `staticcheck`, `go test`, `go build`

### 5. Tests

- **`internal/models/time_test.go`** — 16 tests (31 subtests) covering Scan, Value, MarshalJSON, UnmarshalJSON, Now, round-trips, UTC enforcement, struct embedding
- **`internal/db/` test files** — 55+ tests covering all repository methods including edge cases (not found, empty results, pagination boundaries, already-returned loans, seeded categories, nullable fields)
- All tests use `t.Parallel()`, table-driven patterns, race detector

---

## Adversarial Review Results

### Round 1 — Initial Review
- 14 actionable findings identified (3 HIGH, 4 MEDIUM, 7 LOW)
- Key issues: missing sentinel error, timezone inconsistency, FTS5 injection risk, pagination race condition, loan double-return

### Round 1 — Remediation
- All HIGH and MEDIUM issues fixed, plus 3 LOW issues
- Added `ErrNotFound` sentinel, pinned `Now()` to UTC, sanitized FTS5 queries, switched to window function pagination, added loan return idempotency guard

### Round 1 — Recheck
- 16/16 checklist items PASS, 0 actionable findings

### Round 2 — Fresh Independent Review
- 0 actionable findings, 0 informational findings
- Consensus achieved (2 consecutive clean rechecks)

---

## Files Changed

| File | Action |
|------|--------|
| `internal/db/migrations/001_initial_schema.sql` | Created |
| `internal/db/migrations/002_seed_categories.sql` | Created |
| `internal/db/migrations/.gitkeep` | Deleted |
| `internal/models/time.go` | Created |
| `internal/models/book.go` | Created |
| `internal/models/category.go` | Created |
| `internal/models/edition.go` | Created |
| `internal/models/contact.go` | Created |
| `internal/models/metadata.go` | Created |
| `internal/db/errors.go` | Created |
| `internal/db/books.go` | Created |
| `internal/db/authors.go` | Created |
| `internal/db/contacts.go` | Created |
| `internal/db/loans.go` | Created |
| `internal/db/categories.go` | Created |
| `internal/db/tags.go` | Created |
| `internal/models/time_test.go` | Created |
| `internal/db/testhelper_test.go` | Created |
| `internal/db/books_test.go` | Created |
| `internal/db/authors_test.go` | Created |
| `internal/db/contacts_test.go` | Created |
| `internal/db/loans_test.go` | Created |
| `internal/db/categories_test.go` | Created |
| `internal/db/tags_test.go` | Created |
| `internal/db/migrate_test.go` | Updated |
| `Makefile` | Updated (added `-tags fts5`) |
| `.github/workflows/ci.yml` | Updated (added `-tags fts5`) |
| `PLAN.md` | Updated (Phase 2 marked complete) |

---

## Known Deferred Items

These were identified during review and deliberately deferred:

- **Join-table repositories** (book_authors, book_tags, etc.) — deferred to Phase 3 (REST API) where they'll be needed
- **Edition/BookInstance/DigitalFile repositories** — deferred to Phase 3
- **AppConfig/ImportHistory repositories** — deferred to Phase 10/Phase 8 respectively
- **`Search` method limit/offset clamping** — minor inconsistency with List methods
- **`Loan.Return()` returns `ErrNotFound` for already-returned loans** — semantically ambiguous but safe; a distinct `ErrAlreadyReturned` could be added in Phase 3
- **`tc := tc` loop variable capture** — redundant in Go 1.24 but harmless
