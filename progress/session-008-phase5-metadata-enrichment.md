# Session 008 — Phase 5: Metadata Enrichment (Backend)

**Date**: 2026-04-06
**Phase**: Phase 5 — Metadata Enrichment
**Status**: Backend complete (steps 1-5 of 7). Frontend enrichment UI deferred.

---

## Summary

Implemented the backend metadata enrichment system: three external API clients (OpenLibrary, Google Books, Library of Congress), a parallel enrichment orchestrator with priority-based merge, an in-memory TTL cache with periodic cleanup, a database repository for metadata sources and identifiers, an enrichment service, and HTTP API endpoints. All code passes `go build`, `go vet`, and `go test -race`.

---

## Implemented Steps

### Step 1 — OpenLibrary Client (`internal/metadata/openlibrary.go`)

- ISBN lookup via `/isbn/{isbn}.json` with automatic work-following for descriptions/subjects
- Title+author search via `/search.json`
- Rate limiting at 1 request/second via `time.Ticker` with context-aware `select`
- Custom User-Agent header (`lit-ledger/1.0`)
- Cover URL construction from ISBN
- SSRF protection: validates `workKey` starts with `/works/` before following
- `Close()` method for ticker cleanup

### Step 2 — Google Books Client (`internal/metadata/googlebooks.go`)

- ISBN and title+author search via `/books/v1/volumes`
- Optional API key from app config (`google_books_api_key`)
- ISBN input sanitization (strips non-digit/non-X characters)
- Title/author quoting to prevent search DSL injection
- Extracts: title, subtitle, description, authors, publisher, publishedDate, language, pageCount, categories, cover thumbnail, industry identifiers, Google volume ID

### Step 3 — Library of Congress Client (`internal/metadata/loc.go`)

- Search via `https://www.loc.gov/books/?q=...&fo=json`
- 15-second timeout (LoC can be slow)
- Extracts: title, contributors (as authors), date, description, LCCN

### Step 4 — Enricher Orchestrator (`internal/metadata/enricher.go`)

- Queries all providers in parallel using goroutines + `sync.WaitGroup`
- Buffered channel collects results; closer goroutine handles channel lifecycle
- Priority-based merge: first non-empty scalar wins, longest slice wins
- Provider order determines priority (OpenLibrary > Google > LoC)
- Early validation: returns error if both ISBN and title are empty
- Duplicate provider name detection in constructor (panics)

### Step 5 — In-Memory Cache (`internal/metadata/cache.go`)

- TTL-based cache with `sync.RWMutex`
- Double-check locking pattern to prevent TOCTOU race on expired entries
- `CachedProvider` wrapper implements `Provider` interface with cache-through semantics
- Null-byte separated cache keys to prevent collisions
- `StartCleanup(interval)` for periodic eviction of expired entries (prevents memory leak)
- 24-hour TTL, 1-hour cleanup interval (configured in router.go)

### Database Layer (`internal/db/metadata.go`)

- `MetadataRepository` with CRUD for `metadata_sources` and `identifiers` tables
- `ReplaceSourcesByBookID`: atomic delete+insert within a transaction
- `GetIdentifierByTypeAndValue`: lookup for ISBN-based enrichment
- 8 tests covering all operations including duplicate constraint enforcement

### Service Layer (`internal/services/enrichment_service.go`)

- `EnrichBook(bookID)`: fetches book, resolves first author name, finds ISBN from identifiers, calls enricher, atomically stores results
- `GetEnrichmentSources(bookID)`: retrieves stored metadata sources
- `SearchMetadata(isbn, title, author)`: preview search without DB storage
- Validation: book must exist, must have ISBN or title to search by

### API Layer (`internal/api/metadata.go`)

- `POST /api/books/:id/enrich` — Trigger enrichment for a book
- `GET /api/books/:id/metadata-sources` — List stored metadata sources
- `GET /api/metadata/search?isbn=&title=&author=` — Preview search without storage

### Wiring (`internal/api/router.go`)

- All providers created and wrapped with cache
- Enricher instantiated with priority order (OL > Google > LoC)
- Google API key read from config DB at startup
- Three new routes registered

---

## Security Measures

- **Response size limits**: All HTTP responses capped at 10 MB via `io.LimitReader`
- **SSRF protection**: OpenLibrary work key validated against `/works/` prefix
- **Input sanitization**: ISBN stripped to digits/X; title/author quoted for Google Books DSL
- **No URL leak**: Error messages exclude request URLs to prevent information disclosure
- **Parameterized SQL**: All database queries use parameterized placeholders

---

## Adversarial Review History

- **Round 1**: 13 actionable + 7 informational findings
- **Remediation**: All 15 findings addressed (13 actionable + 2 informational)
- **Round 2 (recheck)**: All 15 fixes verified. 0 new actionable findings
- **Round 3 (final validation)**: 0 actionable findings. Consensus achieved

---

## Deferred Items

| Item | Reason |
| --- | --- |
| Frontend enrichment UI on Book Detail page | Phase 5 step 7 — requires frontend work |
| Conflict resolution modal in UI | Phase 5 step 7 — requires frontend work |
| ISBNdb client (`internal/metadata/isbndb.go`) | Phase 5 step 4 — paid API, optional |
| Cover image download and local storage | Requires file storage infrastructure |
| Google API key runtime refresh | Key is read at startup only; documented |

---

## New Files

| File | Purpose |
| --- | --- |
| `internal/metadata/metadata.go` | Common types: `BookMetadata`, `SourceResult`, `EnrichmentResult`, `Provider` interface |
| `internal/metadata/openlibrary.go` | OpenLibrary API client with rate limiting |
| `internal/metadata/googlebooks.go` | Google Books API client with optional API key |
| `internal/metadata/loc.go` | Library of Congress API client |
| `internal/metadata/enricher.go` | Parallel fetch orchestrator + priority merge |
| `internal/metadata/cache.go` | In-memory TTL cache + `CachedProvider` wrapper |
| `internal/db/metadata.go` | `MetadataRepository` for `metadata_sources` and `identifiers` |
| `internal/db/metadata_test.go` | 8 tests for `MetadataRepository` |
| `internal/services/enrichment_service.go` | `EnrichmentService` with enrich, list, and search |
| `internal/api/metadata.go` | `MetadataHandler` with 3 endpoints |

## Modified Files

| File | Change |
| --- | --- |
| `internal/api/router.go` | Wired metadata providers, cache, enricher, service, handler, and 3 routes |

---

## Verification

- `go build -tags fts5 ./...` — Compiles successfully
- `go vet -tags fts5 ./...` — No issues
- `go test -tags fts5 -race ./internal/db/...` — All tests pass
- `gofmt -w .` — Clean
- `goimports -w .` — Clean
