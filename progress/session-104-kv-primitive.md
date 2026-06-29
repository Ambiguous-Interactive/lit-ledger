# Session 104: KV Primitive

## Scope

Completed one focused Phase 6.6 primitive-promotion slice:

- Promoted the reworked export's key/value row concept into typed, accessible
  production `KV` and `KVList` primitives.
- Migrated the Book Detail metadata grid to the new semantic description-list
  primitive.

Deferred by design:

- `BookCard` and the multi-style `BookCover` remain open under the Phase 6.6
  primitive-promotion item.
- The broader Book Detail/Edit design-system migration remains open; this slice
  only changed the metadata key/value grid.

## Changes

- Added `web/src/components/ui/kv.tsx`.
- Supported semantic `dl` / `dt` / `dd` markup, row/value class overrides,
  AA-guarded token-driven value tones, and monospace/tabular numeric values.
- Replaced repeated Book Detail metadata label/value blocks with `KVList` and
  `KV`.
- Added focused primitive tests and a Book Detail metadata integration test.
- Updated `PLAN.md` by checking only the completed `KV` primitive slice.
- Updated `CHANGELOG.md` for the user-visible Book Detail metadata markup
  change.

## Red-Green Notes

- Added `KV` primitive tests and a Book Detail metadata test before the
  primitive/migration existed.
- The first focused test run failed as expected because `@/components/ui/kv`
  was missing and `book-detail-kv-list` did not exist.
- Implemented the primitive and migrated Book Detail until the focused tests
  passed.
- Sub-agent review identified that bare `text-success` does not clear AA for
  normal body text in the Warm theme. Added dedicated plain tone-text tokens and
  contrast coverage for success/warning/destructive key/value text on neutral
  surfaces.

## Verification

Passed:

- `cd web && npx vitest run src/components/ui/__tests__/kv.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/components/ui/__tests__/kv.test.tsx src/components/ui/__tests__/status-tone-contrast.test.ts src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/components/ui/kv.tsx src/components/ui/__tests__/kv.test.tsx src/components/ui/__tests__/status-tone-contrast.test.ts src/pages/BookDetail.tsx src/pages/__tests__/BookDetail.kv.test.tsx --max-warnings=0`

Notes:

- The existing BookDetail suite still emits known stderr warnings for unknown
  source IDs and one cover-image `act(...)` warning, but all assertions passed.
