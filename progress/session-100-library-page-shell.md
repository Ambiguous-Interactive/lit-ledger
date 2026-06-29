# Session 100: Library Page Shell

## Scope

Completed one focused Phase 6.5 design-system slice:

- Migrated the Library page header/root onto the production `PageShell`
  contract.

Deferred by design:

- Book card/list-row redesign, filter controls, selected-action bar styling,
  empty/error/loading body states, mobile layout work, typed `ui/BookCard` /
  `ui/BookCover` promotion, and visual-regression coverage remain open under
  the broader library grid/list/filtering item.

## Changes

- Added a focused `Library.shell.test.tsx` page-shell test requiring the page
  root to expose the `data-page-shell="library"` and
  `data-page-header="library"` markers, the catalog/search `ll-eyebrow`
  labels, token-scale `ll-serif` headings, and no ad hoc arbitrary text-size
  class.
- Wrapped `Library` in the shared `PageShell` primitive.
- Moved the existing search exit, Enrich Library, and Add Book controls into
  the shell actions slot.
- Converted the search exit link to the shared `Button asChild` pattern while
  preserving anchor navigation semantics and the existing `backToLibraryHref`
  behavior.
- Updated `PLAN.md` to record the completed shell/header slice while leaving
  the remaining library body migration unchecked.

## Red-Green Notes

- The new Library shell test was first authored against the legacy local
  wrapper, which lacked the page-shell marker, page-header marker, catalog
  eyebrow, and shared heading scale.
- The implementation then replaced the local header/root wrapper with
  `PageShell` while leaving the query, filtering, search, realtime, selection,
  pagination, and dialog body logic in place.
- Adversarial review found that placing the shell assertion in the existing
  heavy `Library.test.tsx` file did not produce usable verification in this
  environment. The shell contract was moved into a focused test file and
  extended to cover the search-mode shell branch.

## Review Loop

- Main-thread adversarial review checked that the completed checkbox was scoped
  to the shell/header only and that the broader library body migration remained
  open.
- Sub-agent adversarial review found the original page-level assertion was not
  runnable as evidence, that the search-heading comment was stale, and that the
  search-mode shell branch lacked direct coverage.
- The recommendations were implemented: the shell test moved to
  `Library.shell.test.tsx`, search-mode shell coverage was added, and the stale
  quote comment was updated.

## Verification

Passed:

- `npx prettier --write -- web/src/pages/Library.tsx web/src/pages/__tests__/Library.test.tsx web/src/pages/__tests__/Library.shell.test.tsx`
- `cd web && npx vitest run src/pages/__tests__/Library.shell.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npx vitest run src/components/__tests__/PageShell.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/Library.tsx src/pages/__tests__/Library.test.tsx src/pages/__tests__/Library.shell.test.tsx --max-warnings=0`

Attempted but did not complete in this environment:

- `npm run test --workspace web -- --run src/pages/__tests__/Library.test.tsx`
- `cd web && npx vitest run src/pages/__tests__/Library.test.tsx -t "production page shell" --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/pages/__tests__/Library.test.tsx -t "production page shell" --pool=forks --maxWorkers=1 --reporter=verbose --testTimeout=5000 --hookTimeout=5000 --teardownTimeout=5000`

The Library page-level Vitest runs stalled before producing test results after
the normal Vitest startup banner. The shell contract is now covered by the
focused `Library.shell.test.tsx` file, which completed successfully.
