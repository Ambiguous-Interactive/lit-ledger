# Session 125: Library selected-action bar

## Scope

- Continue the Phase 6.5/6.6 production design-system migration for the Library
  body.
- Focus on the contextual bulk selected-action bar that appears after selecting
  one or more books in grid or list view.
- Preserve existing selection, Clear, Enrich selected, active-job disabled state,
  realtime invalidation, empty/loading/error states, search/filter behavior, and
  pagination behavior.

## Changes

- Added focused Library coverage for the selected-action bar in grid and list
  views.
- Added a persistent polite selection status plus a `LibraryBulkActionBar`
  wrapper with a named `Bulk library actions` action group, stable
  `data-selected-count`, and mobile-first `flex-col` to `sm:flex-row` layout.
- Preserved Clear behavior, including unchecking the selected book and removing
  the action bar.
- Added focused coverage that active enrichment jobs disable the selected
  Enrich action and preserve the progress tooltip.
- Added integration coverage that Enrich selected opens the bulk enrichment
  dialog with the selected book IDs.

## Red-Green Notes

- Red: the strengthened bulk-enrich test failed in both grid and list selection
  paths because the existing `bulk-action-bar` lacked `data-selected-count`,
  persistent status semantics, named action-group semantics, and responsive
  layout hooks.
- Green: after routing the selected state through `LibraryBulkActionBar`, the
  focused bulk-enrich tests pass for grid/list selection, Clear, disabled
  active-job state, selected-ID dialog handoff, and realtime invalidation.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Library.bulk-enrich.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/pages/__tests__/Library.bulk-enrich.test.tsx src/pages/__tests__/Library.bulk-refresh.test.tsx src/pages/__tests__/Library.error-states.test.tsx src/pages/__tests__/Library.loading-states.test.tsx src/pages/__tests__/Library.empty-states.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx src/components/__tests__/DataErrorState.test.tsx src/components/__tests__/EmptyState.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/Library.tsx src/pages/__tests__/Library.bulk-enrich.test.tsx src/pages/__tests__/Library.bulk-refresh.test.tsx src/pages/__tests__/Library.error-states.test.tsx src/pages/__tests__/Library.loading-states.test.tsx src/pages/__tests__/Library.empty-states.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx src/components/DataErrorState.tsx src/components/__tests__/DataErrorState.test.tsx src/components/EmptyState.tsx src/components/NoSearchResults.tsx src/components/__tests__/EmptyState.test.tsx --max-warnings=0`

## Review

- Initial adversarial review found three issues: `role="toolbar"` overclaimed
  keyboard semantics, the list-view test could race against the skeleton table,
  and the live status region was mounted only after the first selection. It also
  noted a selected-ID dialog handoff integration gap.
- Resolved by switching the named action container to `role="group"`, keeping a
  persistent screen-reader-only `role="status"` live region in the Library page,
  waiting for the real selected checkbox before asserting list-view table
  details, and adding a dialog handoff test that verifies the preview request
  receives `{ filter: { bookIds: [2] } }`.
- Final adversarial re-review reported no findings and confirmed the action
  group/status semantics, Clear and Enrich selected behavior, disabled active-job
  coverage, and PLAN/CHANGELOG/progress wording are aligned.
