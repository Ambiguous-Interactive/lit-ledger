# Session 117: Book Detail fallback shell

## Scope

- Continue the Phase 6.5/6.6 production design-system migration for the Book
  Detail page.
- Focus on fallback states outside the loaded success path: loading,
  load-error, invalid book ID, and missing book payload.
- Preserve the existing loading skeleton affordance, retry behavior,
  not-found copy, and Library return route.

## Changes

- Added focused page coverage for Book Detail fallback states.
- Introduced a shared Book Detail back action so success and fallback states use
  the same `Button`/`Link` contract.
- Routed loading, load-error, invalid-ID, and missing-book states through the
  shared `PageShell` with the production page marker and header action area.
- Marked the loading skeleton region with `aria-busy="true"` and a stable test
  marker while preserving the skeleton body layout.
- Updated the existing Book Detail shell test to wait for loaded content now
  that loading also uses the production page shell marker.

## Red-Green Notes

- Red: the new fallback-state test initially failed because loading, error,
  invalid-ID, and missing-book branches rendered raw fallback containers with no
  `book-detail-root` page shell.
- Green: after migrating the fallback branches to the shared shell/back-action
  helpers, all four fallback states expose the same page-shell contract as the
  loaded Book Detail state.
- Regression fix: the existing shell test now waits for the loaded book heading
  before asserting success-state header details, because the loading state now
  legitimately owns the same shell test marker.

## Verification

- `cd web && npx vitest run src/pages/__tests__/BookDetail.fallbacks.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/pages/__tests__/BookDetail.fallbacks.test.tsx src/pages/__tests__/BookDetail.delete-dialog.test.tsx src/pages/__tests__/BookDetail.row-lists.test.tsx src/pages/__tests__/BookDetail.relationships.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.shell.test.tsx src/pages/__tests__/BookDetail.test.tsx src/components/ui/__tests__/banner.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/BookDetail.tsx src/pages/__tests__/BookDetail.fallbacks.test.tsx src/pages/__tests__/BookDetail.shell.test.tsx src/pages/__tests__/BookDetail.delete-dialog.test.tsx src/pages/__tests__/BookDetail.row-lists.test.tsx src/pages/__tests__/BookDetail.relationships.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.test.tsx src/components/ui/banner.tsx src/components/ui/__tests__/banner.test.tsx --max-warnings=0`

## Review

- Adversarial review reported no findings. It specifically checked the icon-only
  back link accessibility, async shell-marker waits, fallback-state coverage,
  PLAN/changelog/progress wording, and unhandled fallback behavior changes.
