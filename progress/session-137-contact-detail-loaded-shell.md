# Session 137: Contact Detail loaded shell

## Scope

- Continue the contacts, loans, and membership-management design-system queue
  with the loaded Contact Detail header.
- Move only the successful loaded-state shell/header affordance to the shared
  production shell.
- Preserve contact information, loan history, the edit dialog, return actions,
  and mutation-error behavior.

## Changes

- Added focused coverage requiring the loaded Contact Detail view to render
  inside the shared `PageShell` with stable `contact-detail-root` and
  `data-page-header="contact-detail"` hooks.
- Added coverage for the design-system eyebrow, serif contact title, removal of
  the legacy raw `text-3xl` heading class, and preservation of Back/Edit header
  actions.
- Added mocked contact coverage proving email and phone remain in the
  `PageShell` header description when present.
- Migrated the loaded `web/src/pages/ContactDetail.tsx` header to `PageShell`,
  carrying the existing email/phone summary into the shell description only when
  those fields are present.
- Moved the controlled edit dialog under the shell body while preserving its
  open state, form fields, mutation behavior, and error copy.
- Updated `PLAN.md` to close the loaded Contact Detail shell/header slice while
  keeping the remaining contacts/loans/membership queue open.
- Updated `CHANGELOG.md` for the user-visible Contact Detail header migration.

## Red-Green Notes

- Red: `ContactDetail.shell.test.tsx` failed because the loaded detail view did
  not expose `contact-detail-root` or the shared page-shell/header attributes.
- Green: after migrating the loaded Contact Detail layout to `PageShell`, the
  focused shell test passed and the existing Contact Detail suite continued to
  pass.
- Review fix: strengthened the shell test with an email/phone contact payload
  so the documented header-description preservation is covered directly.

## Verification

- `cd web && npx vitest run src/pages/__tests__/ContactDetail.shell.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/ContactDetail.tsx src/pages/__tests__/ContactDetail.shell.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/ContactDetail.shell.test.tsx src/pages/__tests__/ContactDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Adversarial review found one low coverage gap: the original shell test used
  the default contact fixture, which did not include email or phone. Added a
  mocked contact case that asserts both fields remain in the page-shell header
  description.
