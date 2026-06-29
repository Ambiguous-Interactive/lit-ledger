# Session 131: Book Detail loan loading state

## Scope

- Continue the Phase 6.5/6.6 production design-system migration for the Book
  Detail body.
- Focus only on the Loan History card's loading state.
- Preserve the existing loan-history skeleton layout, empty state, populated
  list, retry behavior, and View all loans action.

## Changes

- Added focused coverage for the Loan History loading branch.
- Wrapped the Loan History skeleton rows in a named `role="status"` busy region.
- Added a stable `book-loan-history-loading` test hook for the loading body.
- Updated `PLAN.md` to record this completed slice while keeping the remaining
  Book Detail enrichment-panel body work open.
- Updated `CHANGELOG.md` for the user-visible accessibility refinement.

## Red-Green Notes

- Red: the new row-list test failed because the Loan History loading skeleton
  was an unnamed plain `div`.
- Green: after adding `role="status"`, `aria-label="Loading loan history"`,
  `aria-busy="true"`, and the stable test hook, the focused Book Detail row-list
  suite passed.

## Verification

- `cd web && npx vitest run src/pages/__tests__/BookDetail.row-lists.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
