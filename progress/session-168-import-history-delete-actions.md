# Session 168 - Import History Delete Actions

## Scope

- Continued the open PLAN item for imports/exports, ebook sync, source
  configuration, and Calibre screen design-system migration.
- Chose Import History row delete buttons as a narrow accessibility naming
  slice after the status badges were named.

## Changes

- Added row-specific accessible names to Import History delete controls, for
  example `Delete import record books.csv (import 101)`.
- Shared the same row-name fallback between status and delete labels so blank
  filenames still get a stable source/import label.
- Preserved icon-only rendering, disabled mutation state, row filenames,
  status-badge names, pagination, and existing empty/loading/error states.

## Red/Green

- Red:
  `cd web && npx vitest run src/pages/__tests__/ImportExport.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because Import History delete controls only exposed the generic
  `Delete import record` name.
- Green:
  `cd web && npx vitest run src/pages/__tests__/ImportExport.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.

## Verification

- Focused ImportExport Vitest suite passed:
  `cd web && npx vitest run src/pages/__tests__/ImportExport.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.
- ESLint on touched ImportExport files passed:
  `cd web && npx eslint src/pages/ImportExport.tsx src/pages/__tests__/ImportExport.test.tsx --max-warnings=0`.
- Broader related ImportExport gates passed:
  `cd web && npx vitest run src/pages/__tests__/ImportExport.test.tsx src/pages/__tests__/realtime-topics.contract.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.
- `npm run typecheck:test --workspace web`: passed.
- `npm run check:plan-checkboxes`: passed.
- `npm run preflight:changelog`: passed.
- `git diff --check`: passed.
- Prettier check on touched files and progress note: passed.

## Review

- Subagent review unavailable because subagent usage limits are exhausted.
- Local follow-up review found delete controls now share the same stable row
  naming as status badges while preserving icon-only rendering, disabled
  mutation state, row filenames/fallback labels, pagination, and existing
  empty/loading/error states.
