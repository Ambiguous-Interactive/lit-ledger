# Session 144: Contact Detail edit dialog

## Scope

- Continue the contacts, loans, and membership-management design-system queue
  with the Contact Detail Edit Contact dialog.
- Preserve existing dialog open, close, prefill, submit, update mutation, and
  refreshed-contact behavior.

## Changes

- Added focused coverage requiring the edit-contact dialog fields to render
  through shared `FormField` wrappers with stable `contact-edit-*` hooks.
- Added focused coverage proving the name field keeps required-state
  announcement while email, phone, address, and notes keep labelled controls and
  contact-value prefill.
- Added focused coverage requiring update failures to render through the shared
  error `Banner` with alert semantics.
- Added focused coverage proving the dialog submits the current field values,
  closes after a successful update, and reopens prefilled from the refreshed
  contact payload.
- Updated `ContactDetail.tsx` so name, email, phone, address, and notes use
  `FormField`, and the update-failure message uses `Banner`.
- Updated `PLAN.md` and `CHANGELOG.md` for the user-visible Contact Detail
  dialog refinement.

## Red-Green Notes

- Red: `ContactDetail.edit-dialog.test.tsx` failed because the dialog had no
  `data-form-field` hooks and update failures were a raw destructive paragraph
  without alert semantics.
- Green: after migrating the controls to `FormField` and the failure message to
  `Banner`, the new suite passed and the existing Contact Detail shell,
  fallback, information-card, loans-body, and baseline suites continued to pass
  together.

## Verification

- `cd web && npx vitest run src/pages/__tests__/ContactDetail.edit-dialog.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/ContactDetail.tsx src/pages/__tests__/ContactDetail.edit-dialog.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/ContactDetail.edit-dialog.test.tsx src/pages/__tests__/ContactDetail.info-card.test.tsx src/pages/__tests__/ContactDetail.loans-body.test.tsx src/pages/__tests__/ContactDetail.fallbacks.test.tsx src/pages/__tests__/ContactDetail.shell.test.tsx src/pages/__tests__/ContactDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Adversarial review reported consensus/no findings after inspecting
  `ContactDetail.tsx`, the new edit-dialog test coverage, the surrounding
  Contact Detail suites, and the PLAN/CHANGELOG/progress updates. No revisions
  were requested.
