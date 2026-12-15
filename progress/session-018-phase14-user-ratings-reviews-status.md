# Session 018 — Phase 14: User Ratings, Reviews, Reading Status & Personal Recommendations

**Date**: 2026-04-07
**Phase**: Phase 14 — Extended Recommendations & User Reviews (partial)
**Status**: Complete (user-driven features)

## Summary

Implemented the user-driven features portion of Phase 14: user ratings (1-5 stars), user reviews (free-text with spoiler flag), reading status tracking (want_to_read/reading/read/abandoned), personal recommendations (book-to-contact), and recommendation cache for future external API integration.

## What Was Implemented

### Database (Migration 009)

- **5 new STRICT tables**: `user_ratings`, `user_reviews`, `reading_status`, `personal_recommendations`, `recommendation_cache`
- All tables use `ON DELETE CASCADE` foreign keys to `books` (and `contacts` for personal recommendations)
- `UNIQUE` constraints on: `user_ratings(book_id)`, `user_reviews(book_id)`, `reading_status(book_id)`, `personal_recommendations(book_id, contact_id)`, `recommendation_cache(book_id, recommended_title, source)`
- Appropriate indexes on all foreign keys and filter columns
- `CHECK` constraints on `rating` (1-5) and `status` enum values

### Go Models (`internal/models/user_content.go`)

- `UserRating`, `UserReview`, `ReadingStatus`, `PersonalRecommendation`, `RecommendationCacheEntry`
- Consistent JSON tags (camelCase), `*UnixTime` for nullable timestamps

### Repository Layer (`internal/db/user_content.go`)

- **UserRatingRepository**: Create, GetByBookID, Update, Upsert (ON CONFLICT), Delete, List (paginated)
- **UserReviewRepository**: Create, GetByBookID, Update, Delete, List (paginated)
- **ReadingStatusRepository**: Upsert (ON CONFLICT with COALESCE for preserving started_at/finished_at), GetByBookID, Delete, ListByStatus, List, CountByStatus
- **PersonalRecommendationRepository**: Create, GetByID, ListByBookID, ListByContactID, Delete
- **RecommendationCacheRepository**: Upsert (ON CONFLICT), ListByBookID, ListBySource, DeleteByBookID, DeleteBySource, DeleteOlderThan

### Service Layer (`internal/services/user_content_service.go`)

- `UserContentService` with validation for all inputs
- Rating validation (1-5), review text non-empty, reading status enum validation
- Auto-sets `started_at` when status is "reading", `finished_at` when "read" or "abandoned"

### API Handlers (`internal/api/user_content.go`)

18 new endpoints registered in router:

| Method | Endpoint                                     | Description                                    |
| ------ | -------------------------------------------- | ---------------------------------------------- |
| GET    | `/api/books/:id/rating`                      | Get rating for book                            |
| PUT    | `/api/books/:id/rating`                      | Set/update rating                              |
| DELETE | `/api/books/:id/rating`                      | Remove rating                                  |
| GET    | `/api/ratings`                               | List all ratings (paginated)                   |
| GET    | `/api/books/:id/review`                      | Get review for book                            |
| PUT    | `/api/books/:id/review`                      | Set/update review                              |
| DELETE | `/api/books/:id/review`                      | Remove review                                  |
| GET    | `/api/reviews`                               | List all reviews (paginated)                   |
| GET    | `/api/books/:id/reading-status`              | Get reading status                             |
| PUT    | `/api/books/:id/reading-status`              | Set reading status                             |
| DELETE | `/api/books/:id/reading-status`              | Remove reading status                          |
| GET    | `/api/reading-status`                        | List all (paginated, optional ?status= filter) |
| GET    | `/api/reading-status/counts`                 | Count by status                                |
| POST   | `/api/books/:id/recommend`                   | Recommend book to contact                      |
| GET    | `/api/personal-recommendations/:id`          | Get recommendation by ID                       |
| GET    | `/api/books/:id/personal-recommendations`    | List recommendations for book                  |
| GET    | `/api/contacts/:id/personal-recommendations` | List recommendations for contact               |
| DELETE | `/api/personal-recommendations/:id`          | Remove recommendation                          |

### Frontend

- **TypeScript types**: `UserRating`, `UserReview`, `ReadingStatus`, `PersonalRecommendation`, `SetRatingRequest`, `SetReviewRequest`, `SetReadingStatusRequest`, `RecommendToContactRequest`, `ReadingStatusCounts`
- **API client**: 17 new functions in `api.ts` covering all endpoints
- **RatingWidget**: Star rating component with hover state, readonly mode, 3 size variants, clear button
- **ReviewEditor**: Textarea with spoiler toggle, save/cancel/delete actions, async-aware saving state
- **ReadingStatusBadge**: Colored badge selector for 4 statuses, compact mode, fallback for unknown statuses

### Infrastructure Changes

- Updated `fetchApi` error format to `"STATUS: message"` for reliable status code detection
- Updated migration test expected count from 8 to 9

## Adversarial Review

3 rounds of adversarial review were conducted:

### Round 1 Findings (12 actionable)

- INSERT OR REPLACE destroying created_at on upserts (fixed: ON CONFLICT DO UPDATE)
- recommendation_cache missing UNIQUE constraint (fixed: added UNIQUE)
- ReadingStatus.Upsert losing started_at on transitions (fixed: COALESCE)
- Inconsistent response envelopes (fixed: ListResponse wrappers)
- HTTP method inconsistency (fixed: all upserts use PUT)
- Frontend setReadingStatus type mismatch (fixed: union type parameter)
- Frontend error swallowing (fixed: only catch 404s)
- Frontend response shape mismatches (fixed: ListResponse)
- ReviewEditor not awaiting async onSave (fixed: await + Promise type)
- ReadingStatusBadge crash on unknown status (fixed: fallback)

### Round 2 Findings (1 actionable)

- 404 detection broken because fetchApi replaced status code prefix (fixed: `${response.status}: ${body.error.message}`)

### Round 3 (Final Validation)

- **0 actionable findings — CONSENSUS achieved**

## What Remains for Phase 14

The following Phase 14 items are NOT yet implemented (deferred to future sessions):

1. External recommendation API clients (TasteDive, LibraryThing, Open Library, Google Books)
2. Multi-source recommendation engine orchestrator
3. Award list data (Hugo, Nebula, Pulitzer, Eisner)
4. Frontend Recommendations page with source filters
5. Integration of reading status into Library Browse and Dashboard views

## Key Files Changed

| File                                                  | Change                                             |
| ----------------------------------------------------- | -------------------------------------------------- |
| `internal/db/migrations/009_user_reviews_ratings.sql` | NEW                                                |
| `internal/models/user_content.go`                     | NEW                                                |
| `internal/db/user_content.go`                         | NEW                                                |
| `internal/services/user_content_service.go`           | NEW                                                |
| `internal/api/user_content.go`                        | NEW                                                |
| `internal/api/router.go`                              | MODIFIED (18 new routes)                           |
| `internal/db/migrate_test.go`                         | MODIFIED (count 8→9)                               |
| `web/src/lib/types.ts`                                | MODIFIED (10 new types)                            |
| `web/src/lib/api.ts`                                  | MODIFIED (17 new functions, fetchApi error format) |
| `web/src/components/RatingWidget.tsx`                 | NEW                                                |
| `web/src/components/ReviewEditor.tsx`                 | NEW                                                |
| `web/src/components/ReadingStatusBadge.tsx`           | NEW                                                |

## Verification

- `go build ./...` — passes
- `go test -tags fts5 github.com/Ambiguous-Interactive/lit-ledger/internal/db/...` — all tests pass
- `npx tsc --noEmit` (from web/) — passes
- `go vet ./...` — passes
- `gofmt -l internal/` — clean
