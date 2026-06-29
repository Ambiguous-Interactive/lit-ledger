# Session 138: Contact Detail fallback shells

## Scope

- Continue the contacts, loans, and membership-management design-system queue
  with Contact Detail fallback states.
- Move loading, load-error, invalid-ID, and missing-contact states to the shared
  production shell.
- Preserve skeleton affordances, retry behavior, Back to Contacts navigation,
  and not-found copy.

## Changes

- Added focused fallback coverage requiring Contact Detail loading, load-error,
  invalid-ID, and missing-contact states to expose the shared
  `contact-detail-root` shell and `data-page-header="contact-detail"` hooks.
- Added fallback coverage for serif shell titles, shared Back to Contacts action,
  `aria-busy` loading skeleton markup, retry controls, and not-found copy.
- Introduced `ContactDetailBackAction` and `ContactDetailFallbackShell` helpers
  so fallback states share the same shell contract while the loaded state keeps
  its icon-only back action.
- Wrapped the loading skeleton in the fallback shell with a stable
  `contact-detail-loading-skeleton` hook.
- Scoped Contact Detail MSW overrides to exact contact IDs and updated loaded
  shell tests to wait for loaded headings now that loading also legitimately
  renders the shared shell root.
- Updated `PLAN.md` and `CHANGELOG.md` for the user-visible fallback-shell
  migration.

## Red-Green Notes

- Red: `ContactDetail.fallbacks.test.tsx` failed because loading/error/not-found
  states used local wrappers without shared shell roots or fallback headings.
- Green: after adding the fallback shell helper and wrapping each fallback
  branch, the fallback suite passed.
- Integration fix: the full Contact Detail suite initially exposed that loaded
  shell tests waited only for the shell root, which now exists during loading.
  The tests now wait for loaded headings/email content before asserting the
  loaded shell contract.

## Verification

- `cd web && npx vitest run src/pages/__tests__/ContactDetail.fallbacks.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/ContactDetail.tsx src/pages/__tests__/ContactDetail.fallbacks.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/ContactDetail.fallbacks.test.tsx src/pages/__tests__/ContactDetail.shell.test.tsx src/pages/__tests__/ContactDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/ContactDetail.tsx src/pages/__tests__/ContactDetail.fallbacks.test.tsx src/pages/__tests__/ContactDetail.shell.test.tsx --max-warnings=0`
- `npm run typecheck:test --workspace web`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Adversarial review found one low test/documentation mismatch: the progress
  note said fallback coverage required the `data-page-header="contact-detail"`
  hook, but the fallback helper only asserted the shell root and actions. The
  fallback helper now asserts the header hook directly.
