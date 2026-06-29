# Session 106: BookCover Primitive

## Scope

Completed the remaining focused Phase 6.6 primitive-promotion slice:

- Promoted the reworked export's multi-style generated-cover concept into a
  typed, accessible production `BookCover` primitive under
  `web/src/components/ui/`.
- Migrated BookCard and Book Detail to the promoted UI import path while keeping
  the legacy `web/src/components/BookCover.tsx` path as a compatibility export.

Deferred by design:

- The broader Library grid/list/filtering and Book Detail/Edit design-system
  migrations remain open; this slice only promoted the secure cover primitive.

## Changes

- Added `web/src/components/ui/book-cover.tsx`.
- Supported selectable generated fallback styles: `classic`, `bold-type`,
  `starfield`, `epic`, `watercolor`, `nature`, `minimal`, `classic-tech`,
  `vintage-tech`, and `portrait`.
- Kept real cover images exclusively routed through `coverUrlFor(book)`, which
  builds `/api/books/{id}/cover?v=...`; `coverStyle` applies only to generated
  fallback art and never to real image routing.
- Preserved sticky image-error fallback, lazy loading, async decoding,
  accessible image/placeholder labeling, card/detail sizing, and the existing
  cache-bust contract.
- Converted `web/src/components/BookCover.tsx` into a compatibility re-export.
- Migrated `BookCard` and `BookDetail` to `@/components/ui/book-cover`.
- Added focused primitive tests and retained the legacy BookCover security and
  cache-bust coverage.
- Updated `PLAN.md` by checking only the completed multi-style `BookCover`
  primitive slice.
- Updated `CHANGELOG.md` for the user-visible generated-cover fallback
  primitive.

## Red-Green Notes

- Added `ui BookCover` tests before the primitive existed, covering the promoted
  import path, hardened real-cover routing, selectable generated fallback
  styles, and image-error fallback style retention.
- The first focused test run failed as expected because
  `@/components/ui/book-cover` was missing.
- Implemented the primitive, compatibility export, and direct UI imports until
  the focused tests passed.
- Legacy BookCover tests caught that using `source` as fallback subtitle
  suppressed the placeholder icon for books without subtitles. Generated cover
  subtitle text now uses only `book.subtitle`; no-subtitle covers retain the
  icon behavior.
- Adversarial review caught that sticky image-error fallback never retried after
  a cache-bust URL change. The fallback now tracks the failed cover URL and
  retries when `updatedAt` / `coverGeneration` changes the URL.

## Verification

Passed:

- `cd web && npx vitest run src/components/ui/__tests__/book-cover.test.tsx src/components/__tests__/BookCover.test.tsx src/components/ui/__tests__/book-card.test.tsx src/components/__tests__/BookCard.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/components/ui/book-cover.tsx src/components/ui/__tests__/book-cover.test.tsx src/components/BookCover.tsx src/components/__tests__/BookCover.test.tsx src/components/ui/book-card.tsx src/components/ui/__tests__/book-card.test.tsx src/components/BookCard.tsx src/components/__tests__/BookCard.test.tsx src/pages/BookDetail.tsx src/pages/__tests__/BookDetail.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx --max-warnings=0`

Notes:

- The existing BookDetail suite still emits known stderr warnings for unknown
  source IDs and one cover-image `act(...)` warning, but all assertions passed.
