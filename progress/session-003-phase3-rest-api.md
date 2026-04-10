# Session 003 — Phase 3: REST API & Core CRUD

**Date**: 2026-04-06
**Status**: Complete
**Phase**: 3 of 14

---

## Summary

Implemented the REST API layer for lit-ledger, including Echo route handlers, a service layer with input validation, structured error handling middleware, and comprehensive integration tests. Passed 3 adversarial review rounds (2 consecutive clean rechecks with 0 actionable findings).

---

## What Was Implemented

### 1. API Infrastructure (`internal/api/`)

**`errors.go`** — Structured error responses:

- `ErrorResponse` / `ErrorDetail` JSON envelope for all API errors
- `handleError()` maps errors to HTTP status codes:
  - `db.ErrAlreadyReturned` -> 409 Conflict
  - `db.ErrNotFound` -> 404 Not Found
  - `services.ValidationError` -> 400 Bad Request
  - All others -> 500 Internal Server Error (with server-side logging)

**`middleware.go`** — Custom middleware:

- `RequestID()` — wraps Echo's built-in request ID middleware
- `ErrorHandler` — custom `echo.HTTPErrorHandler` returning structured JSON for all HTTP errors (404, 405, etc.)

**`response.go`** — Generic response envelopes:

- `ListResponse[T]` with `Data` and `Meta` (pagination: total, limit, offset)
- `ItemResponse[T]` for single-item responses
- `parseID()` — path parameter parsing with validation
- `parsePagination()` — query parameter parsing with defaults (20/0) and clamping (max 1000)

### 2. Service Layer (`internal/services/`)

7 files implementing business logic validation:

- **`validation.go`** — `ValidationError` type (field + message)
- **`book_service.go`** — Validates non-empty title on create/update, non-empty query on search
- **`author_service.go`** — Validates non-empty name on create/update
- **`contact_service.go`** — Validates non-empty name on create/update
- **`loan_service.go`** — Validates BookInstanceID > 0, ContactID > 0, Type in (lend/give/borrow); verifies contact exists for ListByContact; Return uses current time
- **`category_service.go`** — Validates non-empty name and slug on create
- **`tag_service.go`** — Validates non-empty name on create/update

### 3. API Handlers (`internal/api/`)

6 handler files, one per resource group:

- **`books.go`** — BookHandler: List (paginated), Create (201), GetByID, Update, Delete (204), Search (FTS5)
- **`authors.go`** — AuthorHandler: List (paginated), Create, GetByID, Update, Delete
- **`contacts.go`** — ContactHandler: List (paginated), Create, GetByID, Update, Delete
- **`loans.go`** — LoanHandler: ListActive, Create, GetByID, Return (re-fetches updated loan), ListByContact
- **`categories.go`** — CategoryHandler: List, Create, GetByID, Delete
- **`tags.go`** — TagHandler: List, Create, GetByID, Update, Delete

Key patterns:

- Separate request DTOs (createXRequest/updateXRequest) prevent clients from setting server-managed fields (ID, timestamps)
- Create handlers return 201 with the complete refetched object
- Delete handlers return 204 No Content
- All list endpoints use consistent `ListResponse[T]` envelope
- All error responses use consistent `ErrorResponse` envelope
- Nil slices are guarded to ensure `[]` (not `null`) in JSON

### 4. Router (`internal/api/router.go`)

- `RegisterRoutes()` wires repositories -> services -> handlers -> Echo routes
- 22 routes registered across 6 resource groups + search + health

### 5. Server Updates (`cmd/server/main.go`)

- Added `api.ErrorHandler` as custom HTTP error handler
- Added `api.RequestID()` middleware
- Added `middleware.BodyLimit("1M")` to prevent oversized requests
- Restricted CORS to localhost/127.0.0.1 origins (any port)
- Replaced manual routes with `api.RegisterRoutes()`
- Removed API catch-all (ErrorHandler handles 404s)

### 6. Database Layer Updates

- **`internal/db/errors.go`** — Added `ErrAlreadyReturned` sentinel error
- **`internal/db/loans.go`** — `Return()` now disambiguates between non-existent and already-returned loans

### 7. Integration Tests (`internal/api/api_test.go`)

17 tests covering all endpoints:

- **TestBooksCRUD** — Full create/get/list/update/delete lifecycle
- **TestBooksValidation** — 4 subtests: empty title, invalid JSON, non-numeric ID, non-existent ID
- **TestAuthorsCRUD** — Full CRUD lifecycle
- **TestContactsCRUD** — Full CRUD lifecycle
- **TestTagsCRUD** — Full CRUD lifecycle
- **TestCategoriesCRUD** — Full CRUD lifecycle (with seed data handling)
- **TestLoansLifecycle** — Full chain: prerequisite setup, create, get, list active, return, verify
- **TestSearch** — FTS5 search with keyword match and empty query validation
- **TestPagination** — Limit/offset with total count verification
- **TestEmptyLists** — All 6 list endpoints return `[]` not `null`
- **TestLoanValidation** — 3 subtests: zero IDs, invalid type
- **TestLoanDoubleReturn** — Return -> 200, double return -> 409
- **TestAuthorValidation** — Empty name -> 400
- **TestContactValidation** — Empty name -> 400
- **TestCategoryValidation** — Empty name, empty slug -> 400
- **TestTagValidation** — Empty name -> 400
- **TestListByContactNotFound** — Non-existent contact -> 404

---

## Adversarial Review Results

### Round 1 — Initial Review

26 findings total (1 CRITICAL, 5 HIGH, 9 MEDIUM, 8 LOW, 3 INFORMATIONAL):

- S-1 CRITICAL: CORS wildcard allowing any origin
- S-2 HIGH: No body size limit
- C-1 HIGH: Nil slices serializing as `null`
- C-2 HIGH: Inconsistent response envelopes
- Plus 7 more actionable findings

### Round 1 — Remediation

All 11 actionable findings fixed:

- CORS restricted to localhost origins
- Body size limit (1MB) added
- Nil slices guarded in all list handlers
- All list endpoints standardized to `ListResponse[T]`
- `ErrAlreadyReturned` sentinel error + 409 Conflict mapping
- Contact existence verification in ListByContact
- Double logging fixed in ErrorHandler
- Duplicate request structs consolidated
- 8 new test functions added

### Round 1 — Recheck

0 actionable findings. All 11 fixes verified correct.

### Round 2 — Fresh Independent Review

1 actionable finding: Search endpoint echoed fabricated pagination metadata.

### Round 2 — Remediation

Fixed Search to echo actual requested limit/offset. Added 500 error logging in handleError.

### Round 3 — Final Recheck

0 actionable findings. Consensus achieved (2 consecutive clean rechecks).

---

## Files Changed

| File                                    | Action                                                             |
| --------------------------------------- | ------------------------------------------------------------------ |
| `internal/api/errors.go`                | Created                                                            |
| `internal/api/middleware.go`            | Created                                                            |
| `internal/api/response.go`              | Created                                                            |
| `internal/api/books.go`                 | Created                                                            |
| `internal/api/authors.go`               | Created                                                            |
| `internal/api/contacts.go`              | Created                                                            |
| `internal/api/loans.go`                 | Created                                                            |
| `internal/api/categories.go`            | Created                                                            |
| `internal/api/tags.go`                  | Created                                                            |
| `internal/api/router.go`                | Created                                                            |
| `internal/api/api_test.go`              | Created                                                            |
| `internal/services/validation.go`       | Created                                                            |
| `internal/services/book_service.go`     | Created                                                            |
| `internal/services/author_service.go`   | Created                                                            |
| `internal/services/contact_service.go`  | Created                                                            |
| `internal/services/loan_service.go`     | Created                                                            |
| `internal/services/category_service.go` | Created                                                            |
| `internal/services/tag_service.go`      | Created                                                            |
| `internal/db/errors.go`                 | Updated (added ErrAlreadyReturned)                                 |
| `internal/db/loans.go`                  | Updated (Return disambiguation)                                    |
| `internal/db/loans_test.go`             | Updated (expect ErrAlreadyReturned)                                |
| `cmd/server/main.go`                    | Updated (ErrorHandler, RequestID, CORS, BodyLimit, RegisterRoutes) |
| `PLAN.md`                               | Updated (Phase 3 marked complete)                                  |

---

## Deferred Items

These were identified during review and deliberately deferred:

- **OpenAPI 3.1 spec** (`docs/openapi.yaml`) — deferred to Phase 3b
- **TypeScript API client generation** — blocked by OpenAPI spec, deferred to Phase 3b
- **Structured JSON logging** (`slog`/`zerolog`) — deferred to Phase 3b
- **Rate limiting middleware** — deferred to Phase 3b
- **Edition/Instance endpoints** — deferred to Phase 3b (repos needed)
- **Author books endpoint** (`GET /api/authors/:id/books`) — deferred to Phase 3b
- **Loan update endpoint** (`PUT /api/loans/:id`) — deferred to Phase 3b
- **Search filters** (type, category, tag, format, lent) — deferred to Phase 3b
- **Import/Export endpoints** — Phase 8
- **Backup endpoints** — Phase 10
- **Config/Wizard endpoints** — Phase 11
- **Metadata search endpoint** — Phase 5
