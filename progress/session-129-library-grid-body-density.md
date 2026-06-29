# Session 129: Library grid body density

## Scope

- Continue the remaining Library grid/list body design-system migration.
- Focus on grid-view card layout hooks, mobile-safe grid tracks, skeleton
  alignment, and stable card wrapper state markers.
- Preserve existing Library search, filtering, selection, pagination,
  loading/error/empty states, and bulk enrichment behavior.

## Changes

- Added focused grid-body coverage for a stable `library-grid` hook and
  comfortable-density grid/card markers.
- Promoted the Library grid recipe to `BOOK_GRID_CLASSNAME` so the live grid and
  loading skeleton cannot drift.
- Switched the grid recipe to mobile-safe `auto-fill` tracks with
  `min(100%,16rem)` so sparse desktop results do not stretch a single card
  across the full content width.
- Aligned the grid skeleton with the live grid classes and added a
  `library-grid-skeleton` hook.
- Added `data-density`, `data-selected`, and `min-w-0` markers to Library grid
  card wrappers while preserving the shared `BookCard` primitive.
- Added component coverage for `BookGrid` prop forwarding, accessible naming,
  children rendering, and custom `className` merging.

## Red-Green Notes

- Red: the new grid-body test failed because the grid had no stable
  `library-grid` hook and still used the previous `auto-fill,minmax(240px,1fr)`
  recipe.
- Green: after adding the grid hook, density marker, responsive classes, and
  card-wrapper markers, the focused grid-body test passed.
- Review red: an adversarial review found that `auto-fit` could over-stretch
  sparse grid results, the skeleton still used the old grid recipe, and
  `BookGrid` prop forwarding had no component coverage.
- Review green: after switching to `auto-fill`, sharing `BOOK_GRID_CLASSNAME`
  with the skeleton, and adding `BookGrid` component coverage, the focused
  regression suite passed and a second adversarial review reported no findings.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Library.grid-body.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/components/__tests__/BookGrid.test.tsx src/pages/__tests__/Library.grid-body.test.tsx src/pages/__tests__/Library.loading-states.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/components/BookGrid.tsx src/components/__tests__/BookGrid.test.tsx src/pages/Library.tsx src/pages/__tests__/Library.grid-body.test.tsx src/pages/__tests__/Library.loading-states.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/components/__tests__/BookGrid.test.tsx src/components/__tests__/FilterPanel.test.tsx src/pages/__tests__/Library.grid-body.test.tsx src/pages/__tests__/Library.list-body.test.tsx src/pages/__tests__/Library.bulk-enrich.test.tsx src/pages/__tests__/Library.bulk-refresh.test.tsx src/pages/__tests__/Library.error-states.test.tsx src/pages/__tests__/Library.loading-states.test.tsx src/pages/__tests__/Library.empty-states.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx src/__tests__/media-type-coverage.test.ts src/__tests__/source-coverage.test.ts --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- First adversarial review found sparse-grid stretching, skeleton grid drift,
  and missing `BookGrid` prop-forwarding coverage.
- Follow-up adversarial review inspected the fixes and reported no findings.
- Residual risk is limited to real-browser visual validation of sparse grids
  across viewport widths, which remains part of the separate responsive mobile
  layout audit.
