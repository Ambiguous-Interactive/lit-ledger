# Skill: Media-Type Coverage Invariant

<!-- trigger: media type, mediaType, digital physical both, MediaTypeBadge, filter-media, stat-card-media-type, derive media type, new media type | Keep every canonical MediaType value wired through UI filters, dashboards, badges, ingestion derivation, and the books.media_type CHECK list | Feature -->

**Trigger**: When adding, removing, or reshaping a value in the
canonical MediaType enumeration, touching ingestion code that stamps
`book.MediaType`, or modifying any UI that filters, badges, or
dashboard-strips by media type.

**Audience**: Any contributor — human or LLM — touching the
`digital / physical / both / unknown` axis across backend and frontend.

---

## The Invariant

Every entry in the canonical MediaType enumeration MUST simultaneously
satisfy ALL of the following:

1. A backend constant `models.MediaType<Titled>` exists in
   `internal/models/book.go`.
2. The id literal appears in the CHECK list on
   `internal/db/migrations/020_book_media_type.sql`.
3. The id literal appears in the `MediaType` TypeScript union and in
   `CANONICAL_MEDIA_TYPES` in `web/src/lib/types.ts`.
4. Every Book row persisted by the ingest path has `MediaType` stamped
   to one of these values. The helper
   `internal/services/mediatype.go::DeriveMediaType` is the canonical
   derivation; callers (`calibre_sync_service.go`,
   `import_service.go`) MUST invoke it rather than inlining a string.
5. Connectors that are unambiguously one media type SHOULD implement
   the optional `MediaTyped` interface (see
   `source-connector-contract.md`). Connectors that mix media types
   return `unknown` and let the per-book derivation fire.
6. `<MediaTypeBadge mediaType={book.mediaType} />` renders alongside
   `<SourceBadge>` on `BookCard` and `BookDetail` when `mediaType` is
   set.
7. A checkbox with `data-testid="filter-media-<id>"` exists in
   `web/src/components/FilterPanel.tsx` inside the "Media type" group
   (auto-driven from `CANONICAL_MEDIA_TYPES`).
8. A `StatCard` with `data-testid="stat-card-media-type-<id>"` exists
   in `web/src/pages/Dashboard.tsx` inside the "By media type" strip
   (auto-driven from `CANONICAL_MEDIA_TYPES`).
9. `GET /api/books/media-type-counts` returns a zero-baselined entry
   for the id (the handler explicitly hardcodes all four keys so a
   fresh DB renders a stable strip).

## Cross-source dedupe: editions make media_type multidimensional

PR-4 (Workstream 4c) introduced a lightweight edition hierarchy + work-key
dedupe so the same work arriving from Calibre (digital) and LibraryThing
(physical) folds onto one Book row with two Editions. Once the book has
at least one edition row, `BookRepository.RecomputeMediaTypeFromEditions`
classifies it in the same transaction as the book update. The transaction
can retry when a concurrent publication changes the book.

- any physical AND any digital edition → `both`
- physical only → `physical`
- digital only → `digital`
- no editions → `unknown` (defensive — the ingest path stamps
  `DeriveMediaType(formats, source)` BEFORE the first edition row lands)

Work key precedence (see `internal/services/workkey.go`):

1. Normalized ISBN-13 (digits-only; ISBN-10 lifted via 978 prefix).
2. NFKD-decomposed + punctuation-stripped + whitespace-collapsed
   `title|author` pair.
3. Empty key ⇒ do NOT dedupe. Create a new Book row rather than collapse
   every unkeyable row into one.

Existing non-empty scalar fields on a matched Book WIN when a new source
ingests the same work (`MergeBlankFields` in
`internal/services/dedupe.go`). Only blanks fill in — a user's enriched
description is never clobbered.

## Why

- Users cannot slice their library along an axis the UI has not
  wired — a book silently tagged "unknown" disappears from "show my
  paperbacks" and never shows up in the digital-vs-physical split.
- Ingest-time derivation is the single forcing function that keeps
  the column honest. A new connector that forgets to stamp
  `MediaType` falls through to "unknown" rather than a plausible lie,
  which is the correct failure mode — but only if every surface knows
  "unknown" is a legitimate terminal value.
- The five-layer enforcement (Go tests, Vitest, shell lint, ESLint,
  coverage tests) fans every invariant out across CI so a new
  contributor cannot ship a half-wired value.

---

## Enforcement Layers

| Layer                                                                                                             | What it catches                                                                                            | Runner                                     |
| ----------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- | ------------------------------------------ |
| Go test `internal/services/mediatype_test.go::TestDeriveMediaType`                                                | Table-driven coverage of every format/source combination                                                   | `go test ./internal/services/...`          |
| Go test `internal/db/migrate_test.go::TestMigration020AddsMediaTypeColumn` + `TestMigration020BackfillsMediaType` | Column shape, CHECK constraint, index, backfill per rule                                                   | `go test ./internal/db/...`                |
| Go test `internal/sources/connector/contract_test.go::TestConnectorContract_MediaTypeOrDerived`                   | Each production connector either implements `MediaTyped` or ingests through `DeriveMediaType`              | `go test ./internal/sources/connector/...` |
| Vitest `web/src/__tests__/media-type-coverage.test.tsx`                                                           | FilterPanel checkbox, Dashboard StatCard, MediaTypeBadge per canonical value; backend/frontend list parity | `cd web && npx vitest run`                 |
| Vitest `web/src/components/__tests__/MediaTypeBadge.test.tsx`                                                     | Per-value label + testid + aria-label                                                                      | `cd web && npx vitest run`                 |
| Shell `scripts/lint-media-type-coverage.sh`                                                                       | Grep-level presence of every value in the seven critical files                                             | `make lint-media-type-coverage`            |

Skill size ceiling enforced by `make lint-skill-sizes` (<=300 lines).

---

## When Adding a New Media Type (Playbook)

1. **Add the backend constant** in `internal/models/book.go` (pattern
   `MediaType<Title>`).
2. **Widen the migration CHECK list**. Either extend migration 020 in
   place if not yet shipped, or land a new migration that
   `ALTER TABLE books RENAME` + recreate with the wider CHECK.
3. **Add the value to the TypeScript union + `CANONICAL_MEDIA_TYPES`**
   in `web/src/lib/types.ts`. Ordering matters: Dashboard and
   FilterPanel iterate this list.
4. **Extend `MediaTypeBadge`** with an icon, label, and variant. Pick
   a lucide icon that reads cleanly at 12px.
5. **Extend `MEDIA_TYPE_STRIP`** in `web/src/pages/Dashboard.tsx`.
6. **Extend the `mediaTypeCountsResponse` struct** in
   `internal/api/books.go` so `GET /api/books/media-type-counts`
   zero-baselines the new key.
7. **Extend `DeriveMediaType`**. Decide whether the new value is
   format-driven, source-driven, or edition-driven, and add the
   corresponding branch + regression rows to
   `mediatype_test.go::TestDeriveMediaType`.
8. **Run the full gate**:
   ```sh
   go test -race -tags fts5 ./...
   cd web && npx vitest run && npm run lint
   make lint-media-type-coverage lint-source-coverage
   make lint-llm-instructions lint-skill-sizes
   ```
9. **Update the CHANGELOG** under `## [Unreleased]`.

---

## Common Mistakes

| Mistake                                                                          | Consequence                                                                                                                                                                                         |
| -------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Adding a TypeScript value without the backend constant                           | List filter rejects it at the API with `ValidationError`; deep links break.                                                                                                                         |
| Forgetting the Dashboard `MEDIA_TYPE_STRIP` entry                                | Lint passes but the strip renders `undefined` for the new value.                                                                                                                                    |
| Inlining a string literal in an ingest path instead of calling `DeriveMediaType` | Future classification tweaks do not propagate; a new connector's book rows silently fall back to "unknown".                                                                                         |
| Shipping `both` via backfill alone                                               | The migration's backfill deliberately refuses to stamp `both` — that value requires edition-level evidence introduced in PR-4 (Workstream 4c). Setting it from a SQL UPDATE misrepresents the data. |
| Renaming `MediaType*` constants without updating the lint script                 | `scripts/lint-media-type-coverage.sh` fails on the missing `MediaType<Title>` grep. Update the script in the same commit.                                                                           |

---

## Related Skills

- [media-source-coverage](./media-source-coverage.md) — parallel
  invariant for the source registry; the two axes share a surface
  pattern but describe orthogonal metadata.
- [source-connector-contract](./source-connector-contract.md) — the
  `MediaTyped` optional interface lives here; connectors that know
  their default declare it so ingest short-circuits.
- [source-metadata-coverage](./source-metadata-coverage.md) — ensures
  every `models.Book` field is populated per source; this skill
  ensures one specific field (`MediaType`) is always classified.
- [library-data-model](./library-data-model.md) — broader context on
  the `books` table, including the new `media_type` column.
