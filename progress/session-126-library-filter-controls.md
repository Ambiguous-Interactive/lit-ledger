# Session 126: Library filter controls

## Scope

- Continue the Phase 6.5/6.6 production design-system migration for the Library
  body.
- Focus on the Library filter panel controls and grouping semantics.
- Preserve existing URL-backed category, tag, language, reading-status, sort,
  source, media-type, and clear-filter behavior.

## Changes

- Added a focused `FilterPanel` design-system contract suite for the named
  filter region, active-filter marker, visible field labels, grouped checkbox
  controls, and clear-filter command.
- Migrated scalar filter controls to the shared `FormField` primitive so labels
  and field markers are visible and consistent with other forms.
- Replaced ad-hoc source and media-type `div role="group"` wrappers with native
  `fieldset`/`legend` groups while preserving the existing checkbox test IDs.
- Wrapped the filter surface in a mobile-first design-system panel with stable
  `data-testid="library-filter-panel"` and `data-active-filters` hooks.
- Renamed the panel clear action to `Clear filters` while preserving the same
  `onFiltersChange({})` behavior.

## Red-Green Notes

- Red: the new `FilterPanel` design-system tests failed because the existing
  control strip had no named region, relied on `aria-label` instead of visible
  labels, used non-native checkbox group wrappers, and exposed only a generic
  `Clear` button name.
- Green: after migrating the panel to `FormField` controls and native
  fieldsets, the focused `FilterPanel` tests and Library URL/filter coverage
  pass.

## Verification

- `cd web && npx vitest run src/components/__tests__/FilterPanel.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/components/__tests__/FilterPanel.test.tsx src/pages/__tests__/Library.test.tsx src/pages/__tests__/Library.empty-states.test.tsx src/__tests__/media-type-coverage.test.tsx src/__tests__/source-coverage.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/components/__tests__/FilterPanel.test.tsx src/pages/__tests__/Library.bulk-enrich.test.tsx src/pages/__tests__/Library.bulk-refresh.test.tsx src/pages/__tests__/Library.error-states.test.tsx src/pages/__tests__/Library.loading-states.test.tsx src/pages/__tests__/Library.empty-states.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx src/__tests__/media-type-coverage.test.tsx src/__tests__/source-coverage.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/components/FilterPanel.tsx src/components/__tests__/FilterPanel.test.tsx src/pages/__tests__/Library.test.tsx src/pages/__tests__/Library.empty-states.test.tsx src/__tests__/media-type-coverage.test.tsx src/__tests__/source-coverage.test.tsx --max-warnings=0`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- A focused adversarial review inspected `FilterPanel.tsx` and
  `FilterPanel.test.tsx`, ran relevant component/page/coverage tests plus
  ESLint and test typecheck, and reported no findings.
