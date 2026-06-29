# Session 115: Book Detail row lists

## Scope

- Continue the Phase 6.5/6.6 production design-system migration for the Book
  Detail body.
- Focus on the Available as, Editions & Copies, and populated Loan History row
  groups.
- Preserve existing edition/download, format download, loan contact, status, and
  empty-state behavior.

## Changes

- Added focused page coverage for named markerless row lists in the Book Detail
  body.
- Added explicit `role="list"` and accessible names to Available editions,
  Edition copies, and Loan history populated lists.
- Routed Available as / Editions & Copies download links and the Loan History
  "View all loans" link through shared `Button` styling with `asChild`.
- Preserved existing `href`, `download`, list item, format-size, contact link,
  and active/returned loan status behavior.

## Red-Green Notes

- Red: the new row-list test initially failed because Available as and Loan
  History rendered markerless unnamed lists.
- Green: after adding explicit list roles/names and shared `Button`-styled link
  actions, the row groups are discoverable by role/name and the existing links
  keep their targets and download attributes.

## Verification

- `cd web && npx vitest run src/pages/__tests__/BookDetail.row-lists.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/pages/__tests__/BookDetail.row-lists.test.tsx src/pages/__tests__/BookDetail.relationships.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.shell.test.tsx src/pages/__tests__/BookDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/BookDetail.tsx src/pages/__tests__/BookDetail.row-lists.test.tsx src/pages/__tests__/BookDetail.relationships.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.shell.test.tsx src/pages/__tests__/BookDetail.test.tsx --max-warnings=0`

## Review

- Adversarial review reported no findings and independently reran the focused
  row-list test successfully.
