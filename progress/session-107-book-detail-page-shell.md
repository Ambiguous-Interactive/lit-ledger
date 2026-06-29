# Session 107: Book Detail Page Shell

## Scope

Completed a focused Phase 6.5/6.6 admin-surface migration slice:

- Migrated the Book Detail success-state header onto the shared production
  `PageShell` contract.
- Preserved the existing Book Detail body, cover rendering, metadata cards,
  relationships, enrichment panel, editions, loan history, Calibre history
  dialog, edit route, and delete confirmation behavior.

Deferred by design:

- Remaining Book Detail body modernization and the Book Edit form migration stay
  open in `PLAN.md`.
- Broader library body, contacts/loans/membership, imports/exports, activity,
  settings, and patron/mobile migrations remain open.

## Changes

- Added focused Book Detail shell coverage in
  `web/src/pages/__tests__/BookDetail.shell.test.tsx`.
- Imported `PageShell` in `web/src/pages/BookDetail.tsx` and moved the loaded
  book success state onto `kind="book-detail"` with
  `data-testid="book-detail-root"`.
- Rendered `Book detail` as the shell eyebrow and the book title through the
  shared `ll-serif` page heading.
- Moved subtitle, source badge, and media-type badge into the shell description
  row.
- Converted the loaded-state back and edit links to `Button asChild` actions
  while preserving accessible link semantics and the existing Calibre history
  and delete buttons.
- Updated `PLAN.md` without closing the broader Book Detail/Edit body and form
  migration.
- Updated `CHANGELOG.md` for the user-visible header-shell migration.

## Red-Green Notes

- Added the shell test before the implementation to pin the shared PageShell
  markers, eyebrow/title styling, summary badges, and header actions.
- After implementation, the first focused run exposed a test bug: the subtitle
  appears in the header, generated cover caption, and metadata list. The test now
  scopes subtitle and badge assertions to `[data-page-header="book-detail"]`.

## Verification

Passed:

- `cd web && npx vitest run src/pages/__tests__/BookDetail.shell.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/BookDetail.tsx src/pages/__tests__/BookDetail.shell.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.test.tsx --max-warnings=0`

Notes:

- The existing BookDetail suite still emits known stderr warnings for unknown
  source IDs and one cover-image `act(...)` warning, but all assertions passed.
