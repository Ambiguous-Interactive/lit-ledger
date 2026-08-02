# Session 196: Settings theme controls

## Scope

- Migrated built-in theme choices and the custom-color disclosure control to
  the shared `Button` primitive.
- Added pressed-state and expanded-state semantics for keyboard and assistive
  technology users while preserving live theme preview behavior.

## Verification

- `npm run test --workspace web -- src/pages/__tests__/Settings.shell.test.tsx --run`
- `npm run lint --workspace web`
