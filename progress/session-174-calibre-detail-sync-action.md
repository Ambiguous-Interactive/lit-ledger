# Session 174: Calibre Detail Sync Action

## Scope

- Continued the accessibility-hardening checklist under the
  imports/exports, ebook sync, source configuration, and Calibre screens parent.
- Focused this slice on the Calibre library detail page-level Sync now action.

## Changes

- Added focused Calibre detail coverage for a library-specific accessible name
  on the detail Sync now button.
- Added a shared detail sync-action label helper in
  `web/src/pages/CalibreLibraryDetail.tsx` with a loading-safe fallback.
- Preserved visible button text, loading/disabled state, mutation routing, cache
  invalidation targets, tabs, and schedule controls.
- Updated `PLAN.md` and `CHANGELOG.md`.

## Red-Green

- Red: `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because `Sync Primary now (library 10)` was not exposed; the rendered
  detail action was still named `Sync now`.
- Green: `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed after adding the library-specific action label: 1 file, 5 tests.
- Focused lint: `cd web && npx eslint src/pages/CalibreLibraryDetail.tsx src/pages/__tests__/CalibreLibraryDetail.test.tsx --max-warnings=0`
  passed.

## Verification

- `npx prettier --write -- web/src/pages/CalibreLibraryDetail.tsx web/src/pages/__tests__/CalibreLibraryDetail.test.tsx PLAN.md CHANGELOG.md progress/session-174-calibre-detail-sync-action.md`
  passed.
- `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx src/pages/__tests__/realtime-topics.contract.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed: 2 files, 14 tests.
- `cd web && npx eslint src/pages/CalibreLibraryDetail.tsx src/pages/__tests__/CalibreLibraryDetail.test.tsx --max-warnings=0`
  passed.
- `npm run typecheck:test --workspace web` passed.
- `npm run check:plan-checkboxes` passed.
- `npm run preflight:changelog` passed.
- `git diff --check` passed.
- `npx prettier --check -- web/src/pages/CalibreLibraryDetail.tsx web/src/pages/__tests__/CalibreLibraryDetail.test.tsx PLAN.md CHANGELOG.md progress/session-174-calibre-detail-sync-action.md`
  passed.

## Review

- External consensus subagents remain unavailable due the current subagent quota
  limit. I performed local review against the rendered accessible name, visible
  button text, loading/disabled branch, mutation routing, and cache invalidation
  targets.
