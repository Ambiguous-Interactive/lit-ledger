# Session 147: Contacts pagination controls

## Scope

- Continue the contacts design-system queue with Contacts list pagination.
- Preserve existing pagination visibility, limit/offset request behavior,
  Previous/Next actions, disabled states, and range summary copy.

## Changes

- Added focused coverage requiring Contacts pagination to render as a named
  navigation landmark with a stable `contacts-pagination` hook.
- Added focused coverage requiring the range summary to render as a live status
  with a stable `contacts-pagination-status` hook.
- Added focused coverage requiring Previous/Next controls to live in a labelled
  pagination action group while preserving disabled states and the
  `limit=20&offset=20` next-page request.
- Updated `Contacts.tsx` so pagination uses `nav`, `role="status"`, and a
  labelled action group while keeping existing copy and page state behavior.
- Updated `PLAN.md` and `CHANGELOG.md` for the user-visible Contacts
  pagination refinement.

## Red-Green Notes

- Red: `Contacts.pagination.test.tsx` failed because pagination was an
  unlabelled `div` with no navigation landmark, live range status, or labelled
  action group.
- Green: after migrating the controls to the named pagination contract, the new
  suite passed and the full Contacts page suite continued to pass together.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Contacts.pagination.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/Contacts.tsx src/pages/__tests__/Contacts.pagination.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/Contacts.body.test.tsx src/pages/__tests__/Contacts.dialog.test.tsx src/pages/__tests__/Contacts.pagination.test.tsx src/pages/__tests__/Contacts.shell.test.tsx src/pages/__tests__/Contacts.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Adversarial review found three issues: the pagination status could unmount
  during an uncached page transition, whitespace filtering used a different
  value than the pagination visibility check, and the pagination test masked
  missing query params with loose range assertions.
- Fixed by keeping previous query data during page fetches, disabling
  pagination controls while fetching, deriving filtering from one trimmed
  lowercase value, and tightening pagination coverage for exact query params,
  exact range text, slow page fetches, and filtering-hidden behavior.
- Second-pass adversarial review found that unrestricted placeholder data could
  still show stale contacts across page/filter state and that range assertions
  still used substring matching. Fixed by scoping placeholder data to unfiltered
  page-to-page transitions only, rendering the contacts body busy while
  placeholder data is active, asserting old rows are not displayed during a
  delayed next-page fetch, asserting filter-mode requests use `limit=100` and
  `offset=0`, and comparing normalized `textContent` for exact range copy.
- Third-pass adversarial review reported consensus/no findings after verifying
  the scoped placeholder-data behavior, busy body fallback, disabled fetching
  controls, normalized filtering, exact query/range coverage, and matching docs.
