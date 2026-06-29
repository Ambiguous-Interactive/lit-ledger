# Session 155 - Activity Detail Signal Tables

## Scope

- Continued the open PLAN item for activity and observability design-system
  migration.
- Chose the populated Logs/Spans/Events tables in ActivityDetail as a narrow
  accessibility/design-system consistency slice.

## Changes

- Added explicit accessible names to the ActivityDetail signal record tables:
  `Activity logs`, `Activity spans`, and `Activity events`.
- Expanded ActivityDetail coverage to render records in all three tabs and
  assert each populated table by role/name.
- Preserved tab activation, OTel activity filter params, row rendering, table
  columns, and existing empty/loading/error states.

## Red/Green

- Red:
  `cd web && npx vitest run src/pages/__tests__/ActivityDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because the populated Logs table had no accessible name.
- Green:
  `cd web && npx vitest run src/pages/__tests__/ActivityDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.

## Verification

- Focused ActivityDetail Vitest suite: passed.
- ESLint on touched ActivityDetail files: passed.
- Broader ActivityDetail/Activity route suites: passed.
- `npm run typecheck:test --workspace web`: passed.
- `npm run check:plan-checkboxes`: passed.
- `npm run preflight:changelog`: passed.
- `git diff --check`: passed.
- Prettier on touched ActivityDetail files and progress note: passed.

## Review

- Adversarial review completed with two read-only agents.
- React/tab/table-accessibility reviewer: one low-severity stale progress-line
  finding, resolved here; no code findings.
- Docs/test-scope reviewer: one low-severity stale progress-line finding,
  resolved here; PLAN parent remains correctly open and the checked sub-slice
  does not overclaim.
