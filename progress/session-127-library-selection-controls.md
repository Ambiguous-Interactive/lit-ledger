# Session 127: Library selection controls

## Scope

- Continue the Library grid/list body design-system migration.
- Focus on the bulk-selection controls rendered inside grid cards and list rows.
- Preserve existing selection, Clear, Enrich selected, disabled active-job,
  selected-ID dialog handoff, row navigation, and realtime invalidation behavior.

## Changes

- Added focused grid/list coverage that Library bulk-selection controls render
  through the shared Radix-backed `Checkbox` primitive instead of raw native
  checkbox inputs.
- Added stable `data-selected` hooks to grid-card wrappers and list rows.
- Added `data-state="selected"` to selected list rows so the shared table
  selected-state styling applies consistently.
- Added a local `LibrarySelectCheckbox` helper to keep grid and list selection
  wiring identical.
- Added route-probe coverage proving checkbox clicks do not bubble into the
  list row navigation handler.

## Red-Green Notes

- Red: the strengthened bulk-enrich test failed in both grid and list modes
  because the selection controls were still native `INPUT` elements without
  shared checkbox `data-state` semantics or selected row/card hooks.
- Green: after migrating to `Checkbox` and adding selected-state hooks, the
  focused bulk-enrich suite passes for grid/list selection, Clear, disabled
  active-job state, dialog handoff, and realtime invalidation.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Library.bulk-enrich.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/pages/Library.tsx src/pages/__tests__/Library.bulk-enrich.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/Library.bulk-enrich.test.tsx src/pages/__tests__/Library.bulk-refresh.test.tsx src/pages/__tests__/Library.error-states.test.tsx src/pages/__tests__/Library.loading-states.test.tsx src/pages/__tests__/Library.empty-states.test.tsx src/pages/__tests__/Library.shell.test.tsx src/pages/__tests__/Library.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`

## Review

- Initial adversarial review found one low test gap: the list-view checkbox path
  did not prove row navigation was prevented if the checkbox click bubbled.
- Resolved by adding a `LocationProbe` and asserting the route remains
  `/library` after selection clicks.
- Follow-up adversarial review reported no findings and confirmed the prior gap
  is closed.
