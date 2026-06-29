# Session 172: Calibre Detail Schedule Controls

## Scope

- Continued the accessibility-hardening checklist under the
  imports/exports, ebook sync, source configuration, and Calibre screens parent.
- Focused this slice on Calibre library detail schedule editor controls.

## Changes

- Added focused Calibre detail coverage for schedule-kind-specific accessible
  names on:
  - sync and backup Interval/Cron mode controls
  - sync and backup Update actions
  - sync and backup Delete actions
- Added shared schedule-control label helpers in
  `web/src/pages/CalibreLibraryDetail.tsx`.
- Also labelled the delete-dialog Cancel and confirm Delete controls by schedule
  kind.
- Preserved visible button text, selected-mode variants, interval/cron editing,
  enabled toggles, mutation states, validation behavior, and schedule tabs.
- Updated `PLAN.md` and `CHANGELOG.md`.

## Red-Green

- Red: `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because `Use interval mode for sync schedule` was not exposed; the
  rendered schedule controls still used repeated generic visible names.
- Green: `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed after adding schedule-kind-specific labels: 1 file, 3 tests.
- Focused lint: `cd web && npx eslint src/pages/CalibreLibraryDetail.tsx src/pages/__tests__/CalibreLibraryDetail.test.tsx --max-warnings=0`
  passed.

## Verification

- `npx prettier --write -- web/src/pages/CalibreLibraryDetail.tsx web/src/pages/__tests__/CalibreLibraryDetail.test.tsx PLAN.md CHANGELOG.md progress/session-172-calibre-detail-schedule-controls.md`
  passed.
- `cd web && npx vitest run src/pages/__tests__/CalibreLibraryDetail.test.tsx src/pages/__tests__/realtime-topics.contract.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed: 2 files, 12 tests.
- `cd web && npx eslint src/pages/CalibreLibraryDetail.tsx src/pages/__tests__/CalibreLibraryDetail.test.tsx --max-warnings=0`
  passed.
- `npm run typecheck:test --workspace web` passed.
- `npm run check:plan-checkboxes` passed.
- `npm run preflight:changelog` passed.
- `git diff --check` passed.
- `npx prettier --check -- web/src/pages/CalibreLibraryDetail.tsx web/src/pages/__tests__/CalibreLibraryDetail.test.tsx PLAN.md CHANGELOG.md progress/session-172-calibre-detail-schedule-controls.md`
  passed.

## Review

- External consensus subagents remain unavailable due the current subagent quota
  limit. I performed local review against the rendered accessible names, visible
  button text, selected-mode variants, mutation wiring, delete-dialog flow, and
  existing validation test.
