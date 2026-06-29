# Session 146: Contacts filter control

## Scope

- Continue the contacts design-system queue with the Contacts name filter.
- Preserve existing placeholder text, local filter state, filtered contacts
  rendering, and filtered-empty behavior.

## Changes

- Added focused coverage requiring the Contacts filter to render as a named
  search form with a stable `contacts-filter-form` hook.
- Added focused coverage requiring the filter input to use the shared
  `FormField` contract with a stable `contacts-filter` hook, labelled
  searchbox semantics, and the existing placeholder.
- Updated `Contacts.tsx` so the filter uses a `FormField` label and
  `type="search"` input while preserving local filtering behavior.
- Updated `PLAN.md` and `CHANGELOG.md` for the user-visible Contacts filter
  refinement.

## Red-Green Notes

- Red: `Contacts.body.test.tsx` failed because the filter had no named search
  landmark, no `data-form-field` hook, and no labelled searchbox semantics.
- Green: after migrating the control to a named search form and `FormField`, the
  Contacts body suite passed and the full Contacts page suite continued to pass
  together.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Contacts.body.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/Contacts.tsx src/pages/__tests__/Contacts.body.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/Contacts.body.test.tsx src/pages/__tests__/Contacts.dialog.test.tsx src/pages/__tests__/Contacts.shell.test.tsx src/pages/__tests__/Contacts.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Adversarial review reported consensus/no findings after inspecting
  `Contacts.tsx`, the focused Contacts body coverage, the surrounding Contacts
  suites, and the PLAN/CHANGELOG/progress updates. No revisions were requested.
