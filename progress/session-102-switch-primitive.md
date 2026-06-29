# Session 102: Switch Primitive

## Scope

Completed one focused Phase 6.6 primitive-promotion slice:

- Promoted the reworked export's toggle concept into a typed, accessible
  production `Switch` primitive.

Deferred by design:

- Standalone `Segmented`, `KV`, `BookCard`, and multi-style `BookCover` remain
  open under the Phase 6.6 primitive-promotion item.

## Changes

- Added `web/src/components/ui/switch.tsx`.
- Supported `role="switch"`, `aria-checked`, disabled state, click activation,
  and Enter/Space keyboard activation.
- Migrated `SettingField` boolean rows to use `Switch` instead of checkbox
  semantics while preserving canonical `"true"` / `"false"` writes and the
  visible Enabled/Disabled state text.
- Marked the SettingField "Modified" badge as decorative (`aria-hidden`) so it
  no longer becomes part of the labeled control's accessible name.
- Added focused switch primitive tests and SettingField bool regression tests.
- Updated `PLAN.md` by checking off only the completed `Switch` primitive slice
  and keeping the remaining primitive work unchecked.
- Updated `CHANGELOG.md` for the user-visible boolean-setting control change.

## Red-Green Notes

- Added tests for `Switch` before the primitive existed, covering switch
  semantics, checked state, activation, and disabled behavior.
- Added `SettingField` bool tests before migration to require `role="switch"`
  and canonical bool string writes.
- Implemented the primitive and migrated `SettingField` until the focused tests
  passed.
- The first SettingField bool test run exposed that the "Modified" badge inside
  the label polluted the switch accessible name; marking that badge decorative
  fixed the a11y contract and kept existing ratio-setting tests green.

## Review Loop

- Main-thread review checked that the PLAN checkbox split did not claim the
  remaining primitives.
- A sub-agent adversarial review was requested for the focused diff after the
  implementation and documentation updates.

## Verification

Passed:

- `npx prettier --write -- web/src/components/ui/switch.tsx web/src/components/ui/__tests__/switch.test.tsx web/src/components/SettingField.tsx web/src/components/__tests__/SettingField.bool.test.tsx`
- `cd web && npx vitest run src/components/ui/__tests__/switch.test.tsx src/components/__tests__/SettingField.bool.test.tsx src/components/__tests__/SettingField.ratio.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/components/ui/switch.tsx src/components/ui/__tests__/switch.test.tsx src/components/SettingField.tsx src/components/__tests__/SettingField.bool.test.tsx src/components/__tests__/SettingField.ratio.test.tsx src/components/ui/stars.tsx src/components/RatingWidget.tsx src/components/__tests__/Stars.test.tsx src/components/__tests__/RatingWidget.test.tsx src/pages/Library.tsx src/pages/__tests__/Library.test.tsx src/pages/__tests__/Library.shell.test.tsx --max-warnings=0`
