# Session 149 - Activity and Observability Page Shells

## Scope

- Continued the open PLAN item for activity and observability design-system
  migration.
- Chose the narrow top-level page-shell slice, leaving the broader activity and
  observability parent open for drill-down and panel-level refinements.

## Changes

- Migrated `web/src/pages/Activity.tsx` to the shared `PageShell` primitive with
  `data-testid="activity-root"`, `data-page-shell="activity"`, and a
  design-system eyebrow/title while preserving the existing activity query,
  loading state, error boundary, retry, and SSE cache patching behavior.
- Migrated `web/src/pages/Observability.tsx` to `PageShell` with
  `data-testid="observability-root"`, `data-page-shell="observability"`, and a
  design-system eyebrow/title while preserving realtime invalidation and the six
  existing dashboard panels.
- Added focused page-shell coverage in
  `web/src/pages/__tests__/Activity.test.tsx` and the new
  `web/src/pages/__tests__/Observability.test.tsx`.

## Red/Green

- Red:
  `cd web && npx vitest run src/pages/__tests__/Activity.test.tsx src/pages/__tests__/Observability.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed on missing `activity-root` / `observability-root` shell markers before
  implementation.
- Green:
  `cd web && npx vitest run src/pages/__tests__/Activity.test.tsx src/pages/__tests__/Observability.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.

## Verification

- Focused Vitest suite: passed.
- ESLint on touched Activity/Observability files and tests: passed.
- Broader Activity/ActivityDetail/Observability page suites: passed.
- Observability component suites: passed. Recharts emitted existing zero-size
  container warnings under jsdom, but all assertions were green.
- `npm run typecheck:test --workspace web`: passed.
- `npm run check:plan-checkboxes`: passed.
- `npm run preflight:changelog`: passed.
- `git diff --check`: passed.

## Review

- Adversarial review completed with two read-only agents.
- React/query/SSE/accessibility reviewer: no findings; safe to land.
- Docs/test-scope reviewer: no findings; PLAN parent remains correctly open and
  the checked sub-slice does not overclaim.
