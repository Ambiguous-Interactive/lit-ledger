# Session 143: Contacts add-contact dialog

## Scope

- Continue the contacts, loans, and membership-management design-system queue
  with the Contacts Add Contact dialog.
- Preserve existing dialog open/close, submit, reset, create mutation, and
  add-contact button behavior.

## Changes

- Added focused coverage requiring the add-contact dialog fields to render
  through shared `FormField` wrappers with stable `contact-*` field hooks.
- Added focused coverage proving the name field keeps required-state
  announcement while email, phone, address, and notes keep labelled controls.
- Added focused coverage requiring create failures to render through the shared
  error `Banner` with alert semantics.
- Added focused coverage proving the dialog submits the current field values,
  closes after a successful create, and reopens with the form reset.
- Updated `Contacts.tsx` so name, email, phone, address, and notes use
  `FormField`, and the create-failure message uses `Banner`.
- Updated `PLAN.md` and `CHANGELOG.md` for the user-visible Contacts dialog
  refinement.

## Red-Green Notes

- Red: `Contacts.dialog.test.tsx` failed because the dialog had no
  `data-form-field` hooks and create failures were a raw destructive paragraph
  without alert semantics.
- Green: after migrating the controls to `FormField` and the failure message to
  `Banner`, the new suite passed and the existing Contacts body/shell/baseline
  suites continued to pass together.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Contacts.dialog.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/Contacts.tsx src/pages/__tests__/Contacts.dialog.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/Contacts.dialog.test.tsx src/pages/__tests__/Contacts.body.test.tsx src/pages/__tests__/Contacts.shell.test.tsx src/pages/__tests__/Contacts.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Adversarial review found the new success/reset test was red because it used
  the resilient typing helper against a long email value, and later because the
  empty-state Add Contact CTA made a global reopen query ambiguous. The test now
  uses direct change events for optional payload fields and scopes reopen clicks
  to the page-header Add Contact action; focused and broad Contacts suites pass.
- Second-pass adversarial review reported consensus/no findings after the test
  fix.
