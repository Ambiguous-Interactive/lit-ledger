# Session 103: Segmented Primitive

## Scope

Completed one focused Phase 6.6 primitive-promotion slice:

- Promoted the reworked export's standalone segmented-control concept into a
  typed, accessible production `Segmented` primitive.

Deferred by design:

- `KV`, `BookCard`, and multi-style `BookCover` remain open under the Phase 6.6
  primitive-promotion item.

## Changes

- Added `web/src/components/ui/segmented.tsx`.
- Supported accessible `radiogroup` / `radio` semantics, roving focus, click
  activation, Arrow/Home/End keyboard changes, disabled options, small/default
  sizing, and theme-token segmented styling.
- Migrated `DependencyModeToggle` to use `Segmented` for auto/external mode
  selection while preserving the existing `dep-mode-auto` /
  `dep-mode-external` test IDs and supervisor-unreachable disabled Auto path.
- Added focused primitive tests plus dependency-mode regression tests.
- Updated `PLAN.md` by checking off only the completed `Segmented` primitive
  slice and keeping the remaining primitive work unchecked.
- Updated `CHANGELOG.md` for the user-visible dependency-mode control change.

## Red-Green Notes

- Added tests for `Segmented` before the primitive existed, covering accessible
  radio-group rendering, click changes, keyboard changes, and disabled options.
- Added `DependencyModeToggle` tests before migration to require the segmented
  radio-group contract and preserve blocked-Auto remediation.
- Implemented the primitive and migrated `DependencyModeToggle` until the
  focused tests passed.
- TypeScript caught that the generic primitive callback is string-shaped while
  `DependencyModeToggle` needs `DependencyMode`; the call site now narrows the
  value after constraining the option set to known dependency modes.

## Review Loop

- Main-thread review checked that the PLAN checkbox split did not claim the
  remaining primitives.
- A sub-agent adversarial review was requested for the focused diff after the
  implementation and documentation updates.

## Verification

Passed:

- `npx prettier --write -- web/src/components/ui/segmented.tsx web/src/components/ui/__tests__/segmented.test.tsx web/src/components/DependencyModeToggle.tsx web/src/components/__tests__/DependencyModeToggle.test.tsx`
- `cd web && npx vitest run src/components/ui/__tests__/segmented.test.tsx src/components/__tests__/DependencyModeToggle.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/components/ui/segmented.tsx src/components/ui/__tests__/segmented.test.tsx src/components/DependencyModeToggle.tsx src/components/__tests__/DependencyModeToggle.test.tsx src/components/ui/switch.tsx src/components/ui/__tests__/switch.test.tsx src/components/SettingField.tsx src/components/__tests__/SettingField.bool.test.tsx src/components/__tests__/SettingField.ratio.test.tsx src/components/ui/stars.tsx src/components/RatingWidget.tsx src/components/__tests__/Stars.test.tsx src/components/__tests__/RatingWidget.test.tsx src/pages/Library.tsx src/pages/__tests__/Library.test.tsx src/pages/__tests__/Library.shell.test.tsx --max-warnings=0`
