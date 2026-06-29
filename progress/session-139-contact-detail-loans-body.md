# Session 139: Contact Detail loans body

## Scope

- Continue the contacts, loans, and membership-management design-system queue
  with the Contact Detail loans card body.
- Preserve the existing Loans card header, View all loans link, per-loan status
  badges, return actions, and mutation-error behavior.

## Changes

- Added focused coverage requiring the Contact Detail loans loading skeleton to
  render as a named busy status with stable `contact-loans-loading` and
  `contact-loans-card` hooks.
- Added focused coverage requiring the empty loans state to use the shared
  compact `EmptyState` primitive.
- Added focused coverage requiring populated contact loans to render as a named
  `Contact loans` table with a stable `contact-loans-table` hook.
- Updated `ContactDetail.tsx` with the new hooks, `aria-busy` loading status,
  shared compact empty state, and table name while preserving row content and
  actions.
- Updated `PLAN.md` and `CHANGELOG.md` for the user-visible Contact Detail
  loans-body refinement.

## Red-Green Notes

- Red: `ContactDetail.loans-body.test.tsx` failed because the loans card had no
  stable hook, loading skeletons had no named busy status, the empty state was a
  raw paragraph, and the populated table had no accessible name.
- Green: after adding the hooks, named loading status, shared compact empty
  state, and table labelling, the new suite passed and all Contact Detail suites
  continued to pass together.

## Verification

- `cd web && npx vitest run src/pages/__tests__/ContactDetail.loans-body.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/ContactDetail.tsx src/pages/__tests__/ContactDetail.loans-body.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/ContactDetail.loans-body.test.tsx src/pages/__tests__/ContactDetail.fallbacks.test.tsx src/pages/__tests__/ContactDetail.shell.test.tsx src/pages/__tests__/ContactDetail.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Adversarial review found one low test race: the empty-state test waited only
  for the loans card, so it could observe the loading status before the empty
  branch rendered. The test now waits for the empty copy and scopes assertions
  to its enclosing loans card.
