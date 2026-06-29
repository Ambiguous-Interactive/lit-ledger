# Session 171: Calibre Detail Status Badges

## Scope

- Continued the accessibility-hardening checklist under the
  imports/exports, ebook sync, source configuration, and Calibre screens parent.
- Focused this slice on Calibre library detail status badges.

## Changes

- Added focused Calibre detail coverage for library/run-specific accessible names
  on:
  - the overview Active/Inactive library status badge
  - recent sync-history row status badges
- Added shared detail-page label helpers in
  `web/src/pages/CalibreLibraryDetail.tsx`.
- Preserved visible badge text, variants, overview metadata, sync-history table
  rendering, tabs, and schedule validation behavior.
- Updated `PLAN.md` and `CHANGELOG.md`.

## Red-Green

- Red: `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because `Calibre library Archive Vault status Inactive (library 9)`
  was not exposed; the rendered badge only had generic visible text.
- Green: `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed after adding the badge labels: 1 file, 2 tests.
- Focused lint: `cd web && npx eslint src/pages/CalibreLibraryDetail.tsx src/pages/__tests__/CalibreLibraryDetail.test.tsx --max-warnings=0`
  passed.

## Verification

- `npx prettier --write -- web/src/pages/CalibreLibraryDetail.tsx web/src/pages/__tests__/CalibreLibraryDetail.test.tsx PLAN.md CHANGELOG.md progress/session-171-calibre-detail-status-badges.md`
  passed.
- `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx src/pages/__tests__/realtime-topics.contract.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed: 2 files, 11 tests.
- `cd web && npx eslint src/pages/CalibreLibraryDetail.tsx src/pages/__tests__/CalibreLibraryDetail.test.tsx --max-warnings=0`
  passed.
- `npm run typecheck:test --workspace web` passed.
- `npm run check:plan-checkboxes` passed.
- `npm run preflight:changelog` passed.
- `git diff --check` passed.
- `npx prettier --check -- web/src/pages/CalibreLibraryDetail.tsx web/src/pages/__tests__/CalibreLibraryDetail.test.tsx PLAN.md CHANGELOG.md progress/session-171-calibre-detail-status-badges.md`
  passed.

## Review

- External consensus subagents remain unavailable due the current subagent quota
  limit. I performed local review against the rendered accessible names, visible
  badge text, variants, overview table/card behavior, and schedule test coverage.
