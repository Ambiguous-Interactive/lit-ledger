# Session 105: BookCard Primitive

## Scope

Completed one focused Phase 6.6 primitive-promotion slice:

- Promoted the reworked export's catalog-card concept into a typed, accessible
  production `BookCard` primitive under `web/src/components/ui/`.
- Migrated the Library grid to import the promoted primitive while keeping the
  legacy `web/src/components/BookCard.tsx` path as a compatibility export.

Deferred by design:

- The multi-style `BookCover` remains open under the Phase 6.6
  primitive-promotion item.
- The broader Library grid/list/filtering body migration remains open; this
  slice only promoted the catalog card shell.

## Changes

- Added `web/src/components/ui/book-card.tsx`.
- Supported a uniform clickable card shell with a stable 2:3 cover lane,
  minimum-height title/subtitle/footer lanes, optional non-interactive footer
  replacement, and typed class hooks for the link/card/cover/content surfaces.
- Preserved the existing BookCover security contract: real covers still route
  through `/api/books/{id}/cover` with cache busting, lazy loading, async
  decoding, and placeholder fallback behavior.
- Converted `web/src/components/BookCard.tsx` into a compatibility re-export.
- Migrated the Library grid import to `@/components/ui/book-card`.
- Added focused primitive tests and retained the existing legacy BookCard cover
  hardening tests.
- Updated `PLAN.md` by checking only the completed `BookCard` primitive slice.
- Updated `CHANGELOG.md` for the user-visible catalog-card layout primitive.

## Red-Green Notes

- Added `ui BookCard` tests before the primitive existed, covering the promoted
  import path, link target/name, stable card lanes, cover endpoint hardening,
  absent-subtitle stability, and custom footer replacement.
- The first focused test run failed as expected because
  `@/components/ui/book-card` was missing.
- Implemented the primitive, compatibility export, and Library import migration
  until the focused tests passed.
- TypeScript caught that the new test fixture omitted required `Book.source`;
  the fixture now uses an empty source string to keep the primitive test focused
  on card layout rather than source-registry behavior.
- Adversarial review caught that a title-only default `aria-label` hid visible
  subtitle/badge/date context from the link's accessible name. The primitive now
  relies on visible content by default and only applies `aria-label` when a
  caller explicitly provides one.
- Follow-up review caught that cover alt text still polluted the whole-card
  link's accessible name and that custom footers could accidentally nest
  controls inside a link. The card now uses `aria-labelledby` for title/subtitle
  by default and throws on native interactive footer elements or interactive
  roles.
- Final review caught that composite footer components such as `Button` or
  router `Link` could still render nested controls after the guard ran. Custom
  footers now reject composite React elements, use a narrow allow-list of static
  native markup, and reject focusable or event-handling footer content.
- A final role-token review caught that `role` can contain a whitespace-separated
  token list. The footer guard now rejects any interactive role token, not only
  exact full-string role matches.

## Verification

Passed:

- `cd web && npx vitest run src/components/ui/__tests__/book-card.test.tsx src/components/__tests__/BookCard.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/components/ui/__tests__/book-card.test.tsx src/components/__tests__/BookCard.test.tsx src/__tests__/source-coverage.test.tsx src/__tests__/media-type-coverage.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/components/ui/book-card.tsx src/components/ui/__tests__/book-card.test.tsx src/components/BookCard.tsx src/components/__tests__/BookCard.test.tsx src/pages/Library.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx src/__tests__/source-coverage.test.tsx src/__tests__/media-type-coverage.test.tsx --max-warnings=0`

Notes:

- The existing source coverage and legacy BookCard tests still emit known
  stderr warnings for test source IDs before async registry labels settle, but
  all assertions passed.
