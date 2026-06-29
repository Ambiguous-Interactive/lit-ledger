# Session 153 - Activity Jobs Progress

## Scope

- Continued the open PLAN item for activity and observability design-system
  migration.
- Chose the shared `JobsPanel` row progress meter as the next narrow
  primitive-migration slice because it powers the Activity route and activity
  drill-down row navigation.

## Changes

- Migrated `JobsPanel` row progress meters from local progressbar markup to the
  shared `Progress` primitive.
- Preserved row links, status badges, cancel controls, diagnostics, finite
  percent labels, and compact row hooks.
- Added coverage for non-finite progress values using shared indeterminate
  progress ARIA semantics and a visible `—` fallback instead of reporting a
  misleading `0%`.

## Red/Green

- Red:
  `cd web && npx vitest run src/components/__tests__/JobsPanel.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because non-finite progress still reported `aria-valuenow="0"`.
- Green:
  `cd web && npx vitest run src/components/__tests__/JobsPanel.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.

## Verification

- Focused JobsPanel Vitest suite: passed.
- ESLint on touched JobsPanel files: passed.
- Broader JobsPanel/Progress/Activity/Observability/QueueDepth suites: passed.
- `npm run typecheck:test --workspace web`: passed.
- `npm run check:plan-checkboxes`: passed.
- `npm run preflight:changelog`: passed.
- `git diff --check`: passed.
- Prettier on touched JobsPanel files and progress note: passed.

## Review

- Adversarial review completed with two read-only agents.
- React/activity/progress-accessibility reviewer: one low-severity stale
  progress-line finding, resolved here; no code findings.
- Docs/test-scope reviewer: one low-severity stale progress-line finding,
  resolved here; PLAN parent remains correctly open and the checked sub-slice
  does not overclaim.
