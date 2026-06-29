# Session 136: Loans page shell

## Scope

- Continue the contacts, loans, and membership-management design-system queue
  with the Active Loans header.
- Move only the page shell/header affordance to the shared production shell.
- Preserve loading/error/empty states, loan table rows, contact links, return
  actions, and mutation-error behavior.

## Changes

- Added focused coverage requiring Active Loans to render inside the shared
  `PageShell` with stable `loans-root` and `data-page-header="loans"` hooks.
- Added coverage for the design-system eyebrow, serif page title, removal of
  the legacy raw `text-3xl` heading class, and preservation of the successful
  active-loans summary in the header.
- Migrated `web/src/pages/Loans.tsx` to `PageShell`, preserving the prior
  successful-load-only summary behavior.
- Updated `PLAN.md` to close the Loans shell/header slice while keeping the
  remaining contacts/loans/membership queue open.
- Updated `CHANGELOG.md` for the user-visible Active Loans header migration.

## Red-Green Notes

- Red: `Loans.shell.test.tsx` failed because the page did not expose
  `loans-root` or the shared page-shell/header attributes.
- Green: after migrating the outer Active Loans layout to `PageShell`, the
  focused shell test passed and the existing Loans suite continued to pass.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Loans.shell.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/Loans.tsx src/pages/__tests__/Loans.shell.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/Loans.shell.test.tsx src/pages/__tests__/Loans.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Pending adversarial review after the broader session validation gates.
