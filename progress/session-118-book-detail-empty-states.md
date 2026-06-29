# Session 118: Book Detail empty states

## Scope

- Continue the Phase 6.5/6.6 production design-system migration for the Book
  Detail body.
- Focus on raw empty body states that remained after the row-list and fallback
  shell migrations.
- Preserve the existing Editions & Copies and Loan History empty-state copy.

## Changes

- Added focused page coverage for the empty Editions & Copies and Loan History
  card bodies.
- Migrated both raw empty paragraphs to the shared `EmptyState` primitive.
- Used compact card-body presentation so these empty states fit their existing
  cards without changing surrounding list, loading, error, or navigation
  behavior.

## Red-Green Notes

- Red: the new row-list coverage failed because the empty Editions & Copies card
  rendered a plain paragraph with no shared empty-state marker or status role.
- Green: after switching the empty Editions & Copies and Loan History branches
  to `EmptyState`, the empty bodies expose the shared `data-empty-state` and
  `role="status"` contract while keeping the same copy.

## Verification

- `cd web && npx vitest run src/pages/__tests__/BookDetail.row-lists.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/pages/__tests__/BookDetail.fallbacks.test.tsx src/pages/__tests__/BookDetail.delete-dialog.test.tsx src/pages/__tests__/BookDetail.row-lists.test.tsx src/pages/__tests__/BookDetail.relationships.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.shell.test.tsx src/pages/__tests__/BookDetail.test.tsx src/components/ui/__tests__/banner.test.tsx src/components/__tests__/DataErrorState.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/BookDetail.tsx src/pages/__tests__/BookDetail.row-lists.test.tsx src/pages/__tests__/BookDetail.fallbacks.test.tsx src/pages/__tests__/BookDetail.delete-dialog.test.tsx src/pages/__tests__/BookDetail.relationships.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.shell.test.tsx src/pages/__tests__/BookDetail.test.tsx src/components/EmptyState.tsx src/components/__tests__/DataErrorState.test.tsx src/components/ui/banner.tsx src/components/ui/__tests__/banner.test.tsx --max-warnings=0`

## Review

- Adversarial review found one low-severity test issue: the first empty-state
  assertion required an empty accessible name and did not prove compact mode.
- Addressed it by querying the card-scoped status without a name constraint and
  asserting `data-empty-state="true"`, `data-compact="true"`, and preserved
  copy for both empty states.
- Final adversarial re-review reported no findings.
