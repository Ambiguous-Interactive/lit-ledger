# Session 167 - Calibre Library Sync Actions

## Scope

- Continued the open PLAN item for imports/exports, ebook sync, source
  configuration, and Calibre screen design-system migration.
- Chose Calibre library grid/list sync controls as a narrow accessibility
  naming slice after the status badges were named.

## Changes

- Added library-specific accessible names to Calibre grid-card sync buttons, for
  example `Sync Home Library now (library 1)`.
- Added the same library-specific names to list-row icon-only sync buttons.
- Preserved visible grid labels, icon-only list rendering, disabled/spinner
  states, sync mutation routing, detail actions, grid/list toggles, and existing
  status-badge names.

## Red/Green

- Red:
  `cd web && npx vitest run src/pages/__tests__/CalibreLibraries.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because Calibre sync controls did not expose library-specific names.
- Green:
  `cd web && npx vitest run src/pages/__tests__/CalibreLibraries.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.

## Verification

- Focused CalibreLibraries Vitest suite passed:
  `cd web && npx vitest run src/pages/__tests__/CalibreLibraries.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.
- ESLint on touched CalibreLibraries files passed:
  `cd web && npx eslint src/pages/CalibreLibraries.tsx src/pages/__tests__/CalibreLibraries.test.tsx --max-warnings=0`.
- Broader related Calibre gates passed:
  `cd web && npx vitest run src/pages/__tests__/CalibreLibraries.test.tsx src/pages/__tests__/realtime-topics.contract.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.
- `npm run typecheck:test --workspace web`: passed.
- `npm run check:plan-checkboxes`: passed.
- `npm run preflight:changelog`: passed.
- `git diff --check`: passed.
- Prettier check on touched files and progress note: passed.

## Review

- Subagent review unavailable because subagent usage limits are exhausted.
- Local follow-up review found both grid-card and list-row sync actions use the
  same stable library-specific naming while preserving visible grid labels,
  icon-only list rendering, disabled/spinner states, sync mutation routing,
  detail actions, grid/list toggles, and status-badge names.
