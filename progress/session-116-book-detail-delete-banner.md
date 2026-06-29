# Session 116: Book Detail delete banner

## Scope

- Continue the Phase 6.5/6.6 production design-system migration for the Book
  Detail body and dialogs.
- Focus on the delete confirmation dialog's mutation failure status.
- Preserve the existing failure copy, dialog title/description, cancel control,
  retryable Delete control, and delete mutation flow.

## Changes

- Added focused page coverage for delete mutation failures in the Book Detail
  confirmation dialog.
- Extended coverage to pin the preserved dialog description and enabled
  cancel/retry controls after a failed delete.
- Replaced the raw destructive paragraph with the shared `Banner` error status.
- Preserved the existing failure message while adding consistent
  design-system styling and `role="alert"` semantics.

## Red-Green Notes

- Red: the new delete-dialog test initially failed because the mutation failure
  rendered as a plain paragraph with no alert role or banner structure.
- Green: after migrating the failure branch to `Banner tone="error"`, the dialog
  exposes the status as an alert and the copy remains unchanged.
- Review fix: the focused test now proves the dialog description remains visible
  and the failed delete can be retried.

## Verification

- `cd web && npx vitest run src/pages/__tests__/BookDetail.delete-dialog.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx vitest run src/pages/__tests__/BookDetail.delete-dialog.test.tsx src/pages/__tests__/BookDetail.row-lists.test.tsx src/pages/__tests__/BookDetail.relationships.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.shell.test.tsx src/pages/__tests__/BookDetail.test.tsx src/components/ui/__tests__/banner.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/BookDetail.tsx src/pages/__tests__/BookDetail.delete-dialog.test.tsx src/pages/__tests__/BookDetail.row-lists.test.tsx src/pages/__tests__/BookDetail.relationships.test.tsx src/pages/__tests__/BookDetail.kv.test.tsx src/pages/__tests__/BookDetail.shell.test.tsx src/pages/__tests__/BookDetail.test.tsx src/components/ui/banner.tsx src/components/ui/__tests__/banner.test.tsx --max-warnings=0`
- `npx prettier --write PLAN.md CHANGELOG.md progress/session-116-book-detail-delete-banner.md web/src/pages/BookDetail.tsx web/src/pages/__tests__/BookDetail.delete-dialog.test.tsx`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Adversarial review found no implementation or accessibility issues. It raised
  low-severity coverage/documentation gaps: the test needed to prove preserved
  dialog copy and retry/cancel controls, and this note needed the final gate and
  review status.
- Addressed the coverage and documentation gaps.
- Final adversarial re-review reported no findings and stress-ran the focused
  delete-dialog test successfully.
