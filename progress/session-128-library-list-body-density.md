# Session 128: Library list body density

## Scope

- Continue the remaining Library grid/list body design-system migration.
- Focus on list-view table semantics, density hooks, row sizing, and responsive
  table width.
- Preserve existing list view selection, row navigation, loading/error/empty
  states, filters, search, pagination, and bulk enrichment behavior.

## Changes

- Added focused list-body coverage for a named `Library books` table.
- Added a stable `data-testid="library-list-table"` and `data-density` marker to
  the list table.
- Added an `sr-only` table caption so the table has an accessible name.
- Added a responsive `min-w-[52rem]` table width so columns retain usable
  structure within the existing overflow wrapper.
- Added row-level density hooks and `h-14` row height to align list rows with the
  comfortable density target.
- Added `data-column` markers and compact `py-2` cell padding on list row cells.

## Red-Green Notes

- Red: the new list-body test failed because the list table had no accessible
  name, no stable table/density hooks, no compact row-cell contract, and no
  minimum responsive width.
- Green: after adding the table caption, density markers, row height, column
  hooks, and minimum width, the focused list-body test passes.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Library.list-body.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/Library.tsx src/pages/__tests__/Library.list-body.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/Library.list-body.test.tsx src/pages/__tests__/Library.bulk-enrich.test.tsx src/pages/__tests__/Library.bulk-refresh.test.tsx src/pages/__tests__/Library.error-states.test.tsx src/pages/__tests__/Library.loading-states.test.tsx src/pages/__tests__/Library.empty-states.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`

## Review

- A focused adversarial review inspected the list table/body changes, ran
  relevant tests plus typecheck, ESLint, and diff checks, and reported no
  findings.
