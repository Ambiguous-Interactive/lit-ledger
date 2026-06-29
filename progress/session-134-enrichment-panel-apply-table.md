# Session 134: Enrichment Panel apply table

## Scope

- Complete the remaining explicit Book Detail enrichment-panel body refinement.
- Focus on the `Apply to Book` selector table and its action controls.
- Preserve field-selection behavior, dynamic apply counts, payload generation,
  preferred-source handling, validation errors, and dismiss behavior.

## Changes

- Added focused coverage requiring the Apply to Book field selector to expose a
  named table with its existing helper copy as an accessible description.
- Added focused coverage requiring the apply/dismiss controls to sit in a named
  action group.
- Tightened source-select accessibility so each select announces both the field
  and purpose, for example `Title source`.
- Added stable `enrichment-apply-table` coverage while preserving existing row
  and select hooks.
- Updated `PLAN.md` to close the explicit Book Detail enrichment-panel body
  queue.
- Updated `CHANGELOG.md` for the user-visible accessibility refinement.

## Red-Green Notes

- Red: the new apply-table test failed because the table had no accessible name
  or description, the controls were not grouped, and source selects announced
  only the field name.
- Green: after wiring heading/description IDs, table labelling, a named action
  group, and a hidden `source` purpose label into each select's
  `aria-labelledby`, the focused `EnrichmentPanel` suite passed.

## Verification

- `cd web && npx vitest run src/components/__tests__/EnrichmentPanel.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
