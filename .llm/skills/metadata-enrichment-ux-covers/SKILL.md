---
name: "metadata-enrichment-ux-covers"
description: "Cover handling invariants for the metadata enrichment panel: routeCoverValue splits URL-shaped covers to coverImageUrl and path-shaped covers to coverImagePath (frontend helper plus backend routeCoverFieldsForUpdate defense-in-depth), and coverUrlFor(book) cache-busts /api/books/:id/cover with the updatedAt.coverGeneration query param. Use when touching cover rendering, cover URLs, or enrichment apply payloads."
metadata:
  trigger: "routeCoverValue, coverImageUrl, coverImagePath, coverUrlFor, cover cache bust, coverGeneration, Fix 3, Fix 2, cover routing, /api/books/:id/cover"
  category: "feature"
---

# Skill: Metadata Enrichment UX — Cover Routing & Cache Bust

Child of [metadata-enrichment-ux](../metadata-enrichment-ux/SKILL.md); the per-field invariant
lives in the parent.

## Cover routing (Fix 3)

`coverUrl` is the only metadata field that splits across TWO Book columns
depending on the value's shape:

- URL-shaped (`http://` / `https://` with a non-empty host) → `coverImageUrl`.
  The backend cover handler 302-redirects to it.
- Anything else (Calibre-relative path, filename, opaque, scheme-relative,
  malformed) → `coverImagePath`. The cover handler resolves it against the
  active Calibre library root.

The split is performed by `routeCoverValue` in `web/src/lib/cover-routing.ts`,
which is the canonical helper. `buildApplyPayload` in `EnrichmentPanel.tsx`
calls it on every apply and writes BOTH `coverImagePath` and `coverImageUrl`
into the update payload (the non-chosen field is `null`, not `undefined`,
so the backend interprets the PUT as "drop this column" rather than "leave
alone"). Without this routing, a URL picked from Open Library / Google Books
landed in `coverImagePath`, the cover handler tried to resolve it as a local
path, and `/api/books/:id/cover` 404'd forever.

Defense in depth: the backend `routeCoverFieldsForUpdate` helper (in
`internal/api/books.go`) mirrors the same rule — any caller that forgets
the frontend helper (CLI, scripts, alternate UI) gets the same protection.
The reroute only fires when the caller did NOT also set `coverImageUrl`
in the same request — an explicit URL set wins.

URL validity criteria are pinned to the Cover handler's URL gate in
`internal/api/books.go`: scheme is `http`/`https`, host non-empty, no
`Opaque`. Keep these criteria identical between the helper, the cover
handler, and the backend reroute — drift would let a URL pass into
`coverImageUrl` that the cover endpoint subsequently refuses, producing
the same 404 the original bug caused.

Enforcement layers:

- Vitest `web/src/lib/__tests__/cover-routing.test.ts` — the helper
  contract.
- Vitest cases in `EnrichmentPanel.test.tsx` ("Fix 3" describe block) —
  the EnrichmentPanel writes BOTH fields on apply.
- Go contract test `internal/api/cover_url_routing_contract_test.go` —
  the backend reroute fires on PUT and an explicit URL wins.

## Cover image cache bust (Fix 2)

The cover endpoint at `/api/books/:id/cover` sets
`Cache-Control: private, max-age=3600`. Without further intervention,
the browser would serve the previous bytes for up to an hour after a
metadata-apply changes the cover — even though the React Query cache
holds the post-apply DTO. The fix is a version-busting query param on
every cover URL:

- The canonical builder is `coverUrlFor(book)` in
  `web/src/lib/cover-url.ts`. Every `<img src>` that points at the
  cover endpoint MUST go through this helper.
- The bust value comes from `book.updatedAt` (an ISO 8601 string).
  The backend repository layer advances `updatedAt` on every successful
  Update (`BookRepository.Update` calls `models.Now()`). The `updatedAt`
  field already lives on both `bookListDTO` (Library grid) and
  `bookDetailDTO` (BookDetail page) so both surfaces produce a fresh
  bust value after apply.
- When `updatedAt` is missing (pre-upgrade clients, fresh fixtures),
  the helper falls back to `book.id` so the URL never carries a
  literal `undefined`/`null` segment.
- The cover endpoint's `Cache-Control` is intentionally NOT weakened —
  the bust solves the freshness problem without slowing down hot pages.
- The EnrichmentPanel `applyMutation.onSuccess` invalidates `["books"]`,
  `["books", bookId]`, and `["books", bookId, "metadata-sources"]` so
  the React Query cache surfaces the post-apply DTO across every
  consumer (Library list, BookDetail, metadata-sources side panel).
- The bust value is `${updatedAt}.${coverGeneration}` (see
  `web/src/lib/cover-url.ts`). `coverGeneration` is an additive
  `INTEGER NOT NULL DEFAULT 0` column on `books`, advanced
  unconditionally by
  `internal/services/enrichment_apply.go::ApplyMergedToBook` on every
  invocation — even no-op merges where no field changed. This guarantees
  a fresh cover URL after every enrichment attempt. Backed by
  `internal/services/enrichment_apply_test.go::TestApplyMergedToBook_NoOpStillBumpsCoverGen`.

Enforcement:

- Vitest `web/src/components/__tests__/BookCover.test.tsx`
  ("cache bust" describe block) — asserts the `?v=` segment, the
  `updatedAt`-then-`id` fallback, and that the URL changes when
  `updatedAt` advances.
- Vitest `web/src/__tests__/cover-cache-bust.test.tsx` — contract
  test that scans every TSX/JSX/TS/JS file under `web/src` and fails
  CI if any non-test, non-helper file references `/api/books/{id}/cover`
  WITHOUT a `?v=` segment in the same expression.
- Vitest `EnrichmentPanel.test.tsx` ("Fix 2 invalidation" describe
  block) — asserts the three keys above are invalidated on apply
  success.

## Related Skills

- [metadata-enrichment-ux](../metadata-enrichment-ux/SKILL.md) — parent skill: the per-field
  selector invariant and common mistakes.
- [metadata-enrichment-ux-fields](../metadata-enrichment-ux-fields/SKILL.md) —
  where `coverUrl` sits among the applicable fields.
- [library-data-model](../library-data-model/SKILL.md) — canonical shapes of
  the `coverImageUrl` / `coverImagePath` Book columns.
