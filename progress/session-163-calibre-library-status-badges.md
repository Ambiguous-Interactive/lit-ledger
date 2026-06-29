# Session 163 - Calibre Library Status Badges

## Scope

- Continued the open PLAN item for imports/exports, ebook sync, source
  configuration, and Calibre screen design-system migration.
- Chose Calibre library card/list status badges as a narrow accessibility
  naming slice.

## Changes

- Added library-specific accessible names to the shared Calibre library
  `statusBadge` helper with stable library id disambiguators, for example
  `Home Library status synced (library 1)`.
- Covered duplicate library names and both grid-card and list-row render paths.
- Preserved visible Synced/Never synced/Inactive text, badge variants, icons,
  grid/list toggles, sync actions, detail navigation, schedule summaries, and
  existing empty/loading/error states.

## Red/Green

- Red:
  `cd web && npx vitest run src/pages/__tests__/CalibreLibraries.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because Calibre library status badges had no library-specific
  accessible names.
- Green:
  `cd web && npx vitest run src/pages/__tests__/CalibreLibraries.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.

## Verification

- Focused CalibreLibraries Vitest suite passed:
  `cd web && npx vitest run src/pages/__tests__/CalibreLibraries.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.
- ESLint on touched CalibreLibraries files passed:
  `cd web && npx eslint src/pages/CalibreLibraries.tsx src/pages/__tests__/CalibreLibraries.test.tsx --max-warnings=0`.
- Broader related page gates passed:
  `cd web && npx vitest run src/pages/__tests__/CalibreLibraries.test.tsx src/pages/__tests__/realtime-topics.contract.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`.
- `npm run typecheck:test --workspace web`: passed.
- `npm run check:plan-checkboxes`: passed.
- `npm run preflight:changelog`: passed.
- `git diff --check`: passed.
- Prettier check on touched files and progress note: passed.

## Review

- Subagent review unavailable because subagent usage limits are exhausted.
- Local follow-up review found the shared helper covers inactive, synced, and
  never-synced states with stable ids, and the duplicate-name test exercises
  both card and list-row render paths without changing visible badges, icons,
  actions, navigation, schedule summaries, or state branches.
