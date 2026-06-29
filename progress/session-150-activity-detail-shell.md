# Session 150 - Activity Detail Page Shell

## Scope

- Continued the open PLAN item for activity and observability design-system
  migration.
- Chose the `/activity/:kind/:id` drill-down shell as the next narrow slice after
  the top-level Activity/Observability page shells.

## Changes

- Added an optional `titleTestId` prop to `PageShell` so routes that previously
  exposed stable heading hooks can preserve them while using the shared shell.
- Migrated `web/src/pages/ActivityDetail.tsx` from its local header wrapper to
  `PageShell` with `data-testid="activity-detail-page"`,
  `data-page-shell="activity-detail"`, the `Activity drill-down` eyebrow, a
  shell-level Back action, and the existing status badge.
- Kept the existing progress bar hook/ARIA contract and left the Logs/Spans/Events
  queries, tab activation, OTel activity filter params, empty/record states, and
  terminal polling-stop behavior unchanged.

## Red/Green

- Red:
  `cd web && npx vitest run src/pages/__tests__/ActivityDetail.test.tsx src/components/__tests__/PageShell.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed on missing `activity-detail` shell markers and the missing
  `PageShell.titleTestId` heading hook.
- Green:
  `cd web && npx vitest run src/pages/__tests__/ActivityDetail.test.tsx src/components/__tests__/PageShell.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.

## Verification

- Focused Vitest suite: passed.
- ESLint on touched ActivityDetail/PageShell files and tests: passed.
- Broader Activity/Observability/PageShell suites: passed.
- `npm run typecheck:test --workspace web`: passed.
- `npm run check:plan-checkboxes`: passed.
- `npm run preflight:changelog`: passed.
- `git diff --check`: passed.

## Review

- Adversarial review completed with two read-only agents.
- React/query/route/accessibility reviewer: no findings; safe to land.
- Docs/test-scope reviewer: one low-severity stale progress-line finding,
  resolved here; PLAN parent remains correctly open and the checked sub-slice
  does not overclaim.
