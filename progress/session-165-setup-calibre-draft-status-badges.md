# Session 165 - Setup Calibre Draft Status Badges

## Scope

- Continued the open PLAN item for imports/exports, ebook sync, source
  configuration, and Calibre screen design-system migration.
- Chose the Setup wizard Calibre draft Pending/Success/Failed badges as a
  narrow accessibility naming slice.

## Changes

- Added row-specific accessible names to Calibre setup draft status badges, for
  example `Calibre library 1 status pending`.
- Covered the pending state with a deferred create-library request so the badge
  remains visible for assertion.
- Preserved visible Pending/Success/Failed text, badge variants, multi-library
  draft rendering, save/skip behavior, failure acknowledgement, warning banners,
  schedules, and existing race guards.

## Red/Green

- Red:
  `cd web && npx vitest run src/pages/__tests__/SetupWizard.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because the pending Calibre draft badge had no row-specific accessible
  name.
- Green:
  `cd web && npx vitest run src/pages/__tests__/SetupWizard.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.

## Verification

- Focused SetupWizard Vitest suite passed:
  `cd web && npx vitest run src/pages/__tests__/SetupWizard.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.
- ESLint on touched SetupWizard files passed:
  `cd web && npx eslint src/pages/SetupWizard.tsx src/pages/__tests__/SetupWizard.test.tsx --max-warnings=0`.
- Broader related wizard gates passed:
  `cd web && npx vitest run src/pages/__tests__/SetupWizard.test.tsx src/__tests__/settings-coverage.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.
- `npm run typecheck:test --workspace web`: passed.
- `npm run check:plan-checkboxes`: passed.
- `npm run preflight:changelog`: passed.
- `git diff --check`: passed.
- Prettier check on touched files and progress note: passed.

## Review

- Subagent review unavailable because subagent usage limits are exhausted.
- Local follow-up review found the helper now names pending, success, and failed
  draft statuses with stable visible row labels while preserving the wizard's
  visible badges, variants, multi-library rows, save/skip behavior, failure
  acknowledgement, warning banners, schedules, and race guards.
