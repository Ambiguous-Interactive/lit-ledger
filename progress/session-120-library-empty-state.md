# Session 120: Library empty catalog state

## Scope

- Continue the Phase 6.5/6.6 production design-system migration for the Library
  body.
- Focus only on the unfiltered empty-catalog branch.
- Preserve search empty results, filtered empty results, grid/list rendering,
  selection, and pagination behavior.

## Changes

- Added focused page coverage for the unfiltered empty Library state.
- Replaced the bespoke dashed empty-library panel with the shared `EmptyState`
  primitive.
- Preserved the existing "Your library is empty" title, description copy, and
  add-book destination while rendering the CTA as an internal link to
  `/books/new`.

## Red-Green Notes

- Red: the new Library empty-state test failed because the existing branch did
  not expose the shared `data-empty-state` contract.
- Green: after routing the unfiltered branch through `EmptyState`, the test
  finds the shared status root, preserved copy, non-compact marker, and
  `/books/new` CTA link.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Library.empty-states.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/pages/__tests__/Library.empty-states.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx src/components/__tests__/EmptyState.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/Library.tsx src/pages/__tests__/Library.empty-states.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx src/components/EmptyState.tsx src/components/__tests__/EmptyState.test.tsx --max-warnings=0`

## Review

- Adversarial review reported no findings. It confirmed the unfiltered branch
  is the only branch migrated to `EmptyState`, search/filtered empty states stay
  on their existing paths, the internal `/books/new` CTA link is appropriate for
  navigation, and the PLAN/CHANGELOG/progress claims are scoped correctly.
