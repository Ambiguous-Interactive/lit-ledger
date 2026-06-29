# Session 173: Calibre Detail Schedule Badges

## Scope

- Continued the accessibility-hardening checklist under the
  imports/exports, ebook sync, source configuration, and Calibre screens parent.
- Focused this slice on Calibre library detail schedule status badges.

## Changes

- Added focused Calibre detail coverage for schedule-kind-specific accessible
  names on sync/backup schedule status badges.
- Added shared schedule badge text/label helpers in
  `web/src/pages/CalibreLibraryDetail.tsx`.
- Applied the labels to Enabled, Paused, and Not configured schedule badge
  branches.
- Preserved visible badge text, variants, schedule cards, mode controls,
  create/update/delete labels, validation behavior, and tabs.
- Updated `PLAN.md` and `CHANGELOG.md`.

## Red-Green

- Red: `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because `Sync schedule status Enabled (library 8)` was not exposed;
  the rendered schedule badge only had generic visible text.
- Green: `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed after adding schedule-kind-specific badge labels: 1 file, 4 tests.
- Focused lint: `cd web && npx eslint src/pages/CalibreLibraryDetail.tsx src/pages/__tests__/CalibreLibraryDetail.test.tsx --max-warnings=0`
  passed.

## Verification

- `npx prettier --write -- web/src/pages/CalibreLibraryDetail.tsx web/src/pages/__tests__/CalibreLibraryDetail.test.tsx PLAN.md CHANGELOG.md progress/session-173-calibre-detail-schedule-badges.md`
  passed.
- `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx src/pages/__tests__/realtime-topics.contract.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed: 2 files, 13 tests.
- `cd web && npx eslint src/pages/CalibreLibraryDetail.tsx src/pages/__tests__/CalibreLibraryDetail.test.tsx --max-warnings=0`
  passed.
- `npm run typecheck:test --workspace web` passed.
- `npm run check:plan-checkboxes` passed.
- `npm run preflight:changelog` passed.
- `git diff --check` passed.
- `npx prettier --check -- web/src/pages/CalibreLibraryDetail.tsx web/src/pages/__tests__/CalibreLibraryDetail.test.tsx PLAN.md CHANGELOG.md progress/session-173-calibre-detail-schedule-badges.md`
  passed.

## Review

- External consensus subagents remain unavailable due the current subagent quota
  limit. I performed local review against the rendered accessible names, visible
  badge text, variants, schedule control labels, and existing validation
  coverage.
