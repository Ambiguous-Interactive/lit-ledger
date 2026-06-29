# Session 124: Library error states

## Scope

- Continue the Phase 6.5/6.6 production design-system migration for the Library
  body.
- Focus on catalog, list-view, and search fetch failures.
- Preserve the existing user-facing copy, subtle degraded-state semantics,
  retry behavior, search-mode exit link, view toggling, empty states, loading
  states, selection, and pagination behavior.

## Changes

- Added focused Library coverage for catalog fetch failures, retry recovery,
  filtered catalog retry recovery, list-view failures after a pending request,
  search fetch failures, and search retry recovery.
- Added a `LibraryErrorState` wrapper around the shared `DataErrorState`.
- Exposed stable `data-query-mode` and `data-view-mode` hooks while preserving
  `DataErrorState`'s `role="status"` message, non-alert severity, non-
  destructive styling, and Retry button.

## Red-Green Notes

- Red: `Library.error-states.test.tsx` found the existing "Couldn't load
  books." message but failed because no `library-error-state` wrapper existed
  for catalog, list-view, or search-mode failures.
- Green: after routing the error branch through `LibraryErrorState`, the new
  tests pass and the catalog Retry button recovers to the empty Library state.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Library.error-states.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/pages/__tests__/Library.error-states.test.tsx src/pages/__tests__/Library.loading-states.test.tsx src/pages/__tests__/Library.empty-states.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx src/components/__tests__/DataErrorState.test.tsx src/components/__tests__/EmptyState.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/Library.tsx src/pages/__tests__/Library.error-states.test.tsx src/pages/__tests__/Library.loading-states.test.tsx src/pages/__tests__/Library.empty-states.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx src/components/DataErrorState.tsx src/components/__tests__/DataErrorState.test.tsx src/components/EmptyState.tsx src/components/NoSearchResults.tsx src/components/__tests__/EmptyState.test.tsx --max-warnings=0`

## Review

- Adversarial review reported no findings. It confirmed the wrapper delegates
  severity/accessibility to `DataErrorState`, the render branch uses
  `effectiveViewMode`, `searchMode`, and `refetch` correctly, the pending
  list-view test releases its deferred request, and the PLAN, CHANGELOG, and
  progress claims match the implementation.
- The review noted residual coverage risk around filtered catalog failures and
  search retry recovery. Added focused tests for both, bringing the broader
  Library/DataErrorState/EmptyState verification to 45 passing tests.
- Final adversarial re-review reported no findings and confirmed the added
  filtered-catalog and search retry tests close the prior residual coverage
  risks. Remaining risk is outside this slice: these tests verify DOM and React
  Query behavior, not browser-rendered visual/live-region behavior.
