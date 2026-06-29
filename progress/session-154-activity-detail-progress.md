# Session 154 - Activity Detail Progress

## Scope

- Continued the open PLAN item for activity and observability design-system
  migration.
- Chose the Activity drill-down header progress meter as the next narrow
  primitive-migration slice after migrating the Activity and queue job meters.

## Changes

- Migrated the `/activity/:kind/:id` header progress meter from local
  progressbar markup to the shared `Progress` primitive.
- Preserved the stable `activity-detail-progress` hook, accessible progress
  label, page shell, status badge, tabs, and OTel query behavior.
- Added coverage for a malformed `progress: null` activity payload so the
  header meter uses shared indeterminate progress semantics instead of reporting
  a misleading determinate zero.

## Red/Green

- Red:
  `cd web && npx vitest run src/pages/__tests__/ActivityDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because malformed progress still reported `aria-valuenow="0"`.
- Green:
  `cd web && npx vitest run src/pages/__tests__/ActivityDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.

## Verification

- Focused ActivityDetail Vitest suite: passed.
- ESLint on touched ActivityDetail files: passed.
- Broader ActivityDetail/Progress/Activity/JobsPanel suites: passed.
- `npm run typecheck:test --workspace web`: passed.
- `npm run check:plan-checkboxes`: passed.
- `npm run preflight:changelog`: passed.
- `git diff --check`: passed.
- Prettier on touched ActivityDetail files and progress note: passed.

## Review

- Adversarial review completed with two read-only agents.
- React/route/progress-accessibility reviewer: one low-severity stale
  progress-line finding, resolved here; no code findings.
- Docs/test-scope reviewer: one low-severity stale progress-line finding,
  resolved here; PLAN parent remains correctly open and the checked sub-slice
  does not overclaim.
