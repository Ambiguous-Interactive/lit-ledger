# Session 175: Calibre Overlap Row Labels

## Scope

- Continued the accessibility-hardening checklist under the
  imports/exports, ebook sync, source configuration, and Calibre screens parent.
- Focused this slice on Calibre overlap row badges and history links.

## Changes

- Added focused Calibre overlap coverage for book/library-specific accessible
  names on:
  - library-count badges
  - per-library presence badges
  - View history links
- Added overlap row label helpers in `web/src/pages/CalibreOverlap.tsx` that use
  the resolved book title with book/library id disambiguators.
- Preserved visible badge/link text, title resolution, sorting, history URLs,
  table columns, and empty/loading/error branches.
- Updated `PLAN.md` and `CHANGELOG.md`.

## Red-Green

- Red: `cd web && npx vitest run src/pages/__tests__/CalibreOverlap.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because the library-count badge did not expose
  `Shared Book appears in 2 Calibre libraries (book 42)`.
- Green: `cd web && npx vitest run src/pages/__tests__/CalibreOverlap.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed after adding row-specific labels: 1 file, 2 tests.
- Focused lint: `cd web && npx eslint src/pages/CalibreOverlap.tsx src/pages/__tests__/CalibreOverlap.test.tsx --max-warnings=0`
  passed.

## Verification

- `npx prettier --write -- web/src/pages/CalibreOverlap.tsx web/src/pages/__tests__/CalibreOverlap.test.tsx PLAN.md CHANGELOG.md progress/session-175-calibre-overlap-row-labels.md`
  passed.
- `cd web && npx vitest run src/pages/__tests__/CalibreOverlap.test.tsx src/pages/__tests__/realtime-topics.contract.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed: 2 files, 11 tests.
- `cd web && npx eslint src/pages/CalibreOverlap.tsx src/pages/__tests__/CalibreOverlap.test.tsx --max-warnings=0`
  passed.
- `npm run typecheck:test --workspace web` passed.
- `npm run check:plan-checkboxes` passed.
- `npm run preflight:changelog` passed.
- `git diff --check` passed.
- `npx prettier --check -- web/src/pages/CalibreOverlap.tsx web/src/pages/__tests__/CalibreOverlap.test.tsx PLAN.md CHANGELOG.md progress/session-175-calibre-overlap-row-labels.md`
  passed.

## Review

- External consensus subagents remain unavailable due the current subagent quota
  limit. I performed local review against the rendered accessible names, visible
  badge/link text, title fallback behavior, sorting, and history URL.
