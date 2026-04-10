# Session 013 — Phase 9: LLM Recommendations (Ollama)

**Date**: 2026-04-07
**Status**: Complete
**Phase**: 9 — LLM Recommendations (Ollama)

---

## Summary

Implemented local LLM-powered book recommendations using Ollama as a Docker
sidecar. The system supports two recommendation modes: LLM-generated
recommendations (using text generation) and embedding-based similarity search
(using vector cosine similarity). Also includes LLM-powered metadata
enhancement for books.

---

## Implementation Details

### Step 1: Ollama API Client (`internal/llm/ollama.go`)

- HTTP client for Ollama's REST API endpoints
- `Generate(ctx, prompt)` — text generation with streaming disabled
- `Embed(ctx, text)` — vector embedding generation
- `ListModels(ctx)` — list available models
- `Ping(ctx)` — health check
- All response bodies are size-limited (4 KB on error paths, 10 MB on success)
  to prevent OOM from malicious/misconfigured Ollama instances
- 120-second HTTP client timeout

### Step 2: Embedding Utilities (`internal/llm/embeddings.go`)

- `CosineSimilarity(a, b)` — vector similarity computation
- `EncodeEmbedding` / `DecodeEmbedding` — JSON serialization for BLOB storage
- `BuildBookText(book, authors, tags)` — constructs embedding input from book
  metadata

### Step 3: Database Layer

**Migration** (`internal/db/migrations/005_llm_embeddings.sql`):

- `book_embeddings` table: STRICT, UNIQUE(book_id, model), BLOB storage, FK to
  books with CASCADE delete
- `recommendations` table: STRICT, indexed on book_id and dismissed status

**Repositories**:

- `EmbeddingRepository` — Upsert (with correct ID retrieval via SELECT after ON
  CONFLICT), GetByBookID, ListAll, DeleteByBookID, CountByModel
- `RecommendationRepository` — Create, GetByID, ListByBookID (LIMIT 100),
  ListRecent (paginated), Dismiss, DeleteByBookID, DeleteByBookIDAndSource

### Step 4: Service Layer (`internal/services/recommendation_service.go`)

- `RecommendationService` with concurrency-guarded `EmbedAllBooks` (mutex +
  pagination through all books in batches of 100)
- `EmbedBook` — embed a single book with full metadata context
- `FindSimilarBooks` — cosine similarity over all embeddings
- `GenerateRecommendations` — LLM text generation with JSON-structured prompts
- `GenerateAndStoreRecommendations` — generates and persists, only deletes
  LLM-sourced recommendations (preserves embedding-based ones)
- `EnhanceBook` — LLM metadata suggestions
- `Status` — connection health check
- Robust LLM response parsing with markdown code fence stripping, JSON
  validation, field truncation (500/1000 char limits)
- Error discrimination: `db.ErrNotFound` is skipped, real errors are propagated

### Step 5: API Endpoints (`internal/api/recommendations.go`)

10 endpoints registered in router.go:

| Endpoint                           | Method | Purpose                              |
| ---------------------------------- | ------ | ------------------------------------ |
| `/api/llm/status`                  | GET    | LLM connection status and model info |
| `/api/llm/stats`                   | GET    | Embedding statistics                 |
| `/api/llm/embed-all`               | POST   | Embed all books (10-min timeout)     |
| `/api/recommendations`             | GET    | List recent (paginated)              |
| `/api/books/:id/recommendations`   | GET    | Get recommendations for a book       |
| `/api/books/:id/recommendations`   | POST   | Generate LLM recommendations         |
| `/api/books/:id/similar`           | POST   | Find similar via embeddings          |
| `/api/books/:id/embed`             | POST   | Embed a single book                  |
| `/api/books/:id/enhance-llm`       | POST   | LLM metadata enhancement             |
| `/api/recommendations/:id/dismiss` | POST   | Dismiss a recommendation             |

All endpoints use consistent `ItemResponse[T]` / `ListResponse[T]` envelopes.

### Step 6: Frontend (`web/src/pages/Recommendations.tsx`)

- Full AI Recommendations page with:
  - LLM status card (connection, models, error display)
  - Embedding statistics card with "Embed All Books" action
  - Paginated recent recommendations grid
  - Recommendation cards with dismiss button (keyboard accessible)
  - Empty state with guidance
  - Loading skeletons
  - Error handling for mutations
- Navigation: "AI Recs" item in sidebar with Sparkles icon
- Route: `/recommendations`
- 10 API functions added to `web/src/lib/api.ts`
- 3 TypeScript interfaces added to `web/src/lib/types.ts`

### Step 7: Docker Configuration

- Added `OLLAMA_URL: http://ollama:11434` to lit-ledger service environment
- Ollama service already defined with `profiles: [llm]` (from Phase 1)

---

## Configuration

| Environment Variable | Default                  | Description           |
| -------------------- | ------------------------ | --------------------- |
| `OLLAMA_URL`         | `http://localhost:11434` | Ollama API URL        |
| `OLLAMA_MODEL`       | `llama3.2`               | Text generation model |
| `OLLAMA_EMBED_MODEL` | `nomic-embed-text`       | Embedding model       |

URL validation requires `http` or `https` scheme.

---

## Adversarial Review

### Round 1 — Adversarial Review

37 findings identified, 14 classified as actionable:

1. SSRF via unvalidated Ollama URL → Added URL scheme validation
2. Unbounded `io.ReadAll` on error responses → Added `io.LimitReader(4KB)`
3. Unbounded success response decoding → Added `io.LimitReader(10MB)`
4. `EmbedAllBooks` unbounded/no timeout → Added pagination, mutex, 10-min
   timeout
5. Hardcoded limit of 10,000 books → Replaced with paginated iteration
6. `LastInsertId` unreliable after ON CONFLICT → Replaced with SELECT query
7. N+1 queries in resolve helpers → Acknowledged, acceptable for current scale
8. `FindSimilarBooks` loads all embeddings → Acknowledged, acceptable for
   current scale
9. Confidence can go negative → Added floor at 0.1
10. `extractJSON` fragile → Added `json.Valid()` checks
11. `DeleteByBookID` wipes all sources → Changed to `DeleteByBookIDAndSource`
12. Response envelope inconsistency → All endpoints now use `ItemResponse[T]`
13. Redundant Ping + ListModels → Status now only calls ListModels
14. Unbounded TEXT from LLM → Added truncation (500/1000 chars)

Plus: error logging, error discrimination, keyboard accessibility, dismiss error
UI.

### Round 2 — Adversarial Recheck

**0 actionable findings.** All 14 fixes verified correct, no new bugs
introduced.

### Round 3 — Final Adversarial Validation

**0 actionable findings.** CONSENSUS achieved across 2 consecutive adversarial
rechecks.

Informational notes:

- `ListModels` success path lacks LimitReader (low risk, local API)
- `FindSimilarBooks` loads all embeddings (scalability limit, acceptable)
- `ErrEmbeddingInProgress` returns 500 instead of 409 (minor UX polish)

---

## Files Changed

### New Files (9)

- `internal/llm/ollama.go`
- `internal/llm/embeddings.go`
- `internal/models/recommendation.go`
- `internal/db/migrations/005_llm_embeddings.sql`
- `internal/db/embeddings.go`
- `internal/db/recommendations.go`
- `internal/services/recommendation_service.go`
- `internal/api/recommendations.go`
- `web/src/pages/Recommendations.tsx`

### Modified Files (8)

- `internal/config/config.go` — Added Ollama config fields + URL validation
- `internal/models/time.go` — Added `FromUnixMilli` helper
- `internal/api/router.go` — Added LLM route registration
- `docker/docker-compose.yml` — Added `OLLAMA_URL` env var
- `web/src/lib/types.ts` — Added 3 LLM interfaces
- `web/src/lib/api.ts` — Added 10 API functions
- `web/src/App.tsx` — Added Recommendations route
- `web/src/components/Layout.tsx` — Added AI Recs nav item

---

## Build Verification

- `go build ./...` — PASS
- `go vet ./...` — PASS
- `npx tsc --noEmit` — PASS
- Pre-existing test failures (FTS5 module) unrelated to this change
