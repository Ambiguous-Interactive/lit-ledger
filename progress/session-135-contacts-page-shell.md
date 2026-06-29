# Session 135: Contacts page shell

## Scope

- Start the remaining contacts, loans, and membership-management design-system
  queue with the Contacts list header.
- Move only the page shell/header affordance to the shared production shell.
- Preserve the Add Contact dialog, search, loading/error/empty states, contact
  cards, detail links, and pagination behavior.

## Changes

- Added focused coverage requiring Contacts to render inside the shared
  `PageShell` with stable `contacts-root` and `data-page-header="contacts"`
  hooks.
- Added coverage for the design-system eyebrow and serif page title while
  ensuring the legacy raw `text-3xl` heading class is gone.
- Migrated `web/src/pages/Contacts.tsx` to `PageShell`, passing the existing Add
  Contact dialog as the header action without changing its form or mutation
  behavior.
- Updated `PLAN.md` to close the Contacts shell/header slice while keeping the
  remaining contacts/loans/membership queue open.
- Updated `CHANGELOG.md` for the user-visible Contacts header migration.

## Red-Green Notes

- Red: `Contacts.shell.test.tsx` failed because the page did not expose
  `contacts-root` or the shared page-shell/header attributes.
- Green: after migrating the outer Contacts layout to `PageShell`, the focused
  shell test passed and the existing Contacts suite continued to pass.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Contacts.shell.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/Contacts.tsx src/pages/__tests__/Contacts.shell.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/Contacts.shell.test.tsx src/pages/__tests__/Contacts.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Adversarial review found two low issues: replace a brittle raw class-string
  assertion with `not.toHaveClass("text-3xl")`, and record the broader
  validation gates in this session note. Both were addressed.
