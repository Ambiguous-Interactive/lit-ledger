# Session 177: Source Config Actions

## Scope

- Continued the accessibility-hardening checklist under the
  imports/exports, ebook sync, source configuration, and Calibre screens parent.
- Focused this slice on Sources settings row action controls.

## Changes

- Added focused Sources coverage for config-specific accessible names on:
  - Test connection actions
  - Sync actions
  - Import file upload controls
  - Delete actions
- Added shared action label helpers in `web/src/pages/settings/Sources.tsx`.
- Extended the import upload button's SR-only context with the source config id.
- Preserved visible button text, upload-button semantics, connector capability
  gating, mutation disabled states, toast messages, status badges, delete
  confirmation, add-source dialog behavior, and empty/loading states.
- Updated `PLAN.md` and `CHANGELOG.md`.

## Red-Green

- Red: `cd web && npx vitest run src/pages/__tests__/Sources.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because `Test LibraryThing Primary connection (config 41)` was not
  exposed; the rendered controls still used repeated generic names.
- Green: `cd web && npx vitest run src/pages/__tests__/Sources.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed after adding config-specific action names: 1 file, 2 tests.
- Focused lint: `cd web && npx eslint src/pages/settings/Sources.tsx src/pages/__tests__/Sources.test.tsx --max-warnings=0`
  passed.

## Verification

- `npx prettier --write -- web/src/pages/settings/Sources.tsx web/src/pages/__tests__/Sources.test.tsx PLAN.md CHANGELOG.md progress/session-177-source-config-actions.md`
  passed.
- `cd web && npx vitest run src/pages/__tests__/Sources.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
  passed: 1 file, 2 tests.
- `cd web && npx eslint src/pages/settings/Sources.tsx src/pages/__tests__/Sources.test.tsx --max-warnings=0`
  passed.
- `npm run typecheck:test --workspace web` passed.
- `npm run check:plan-checkboxes` passed.
- `npm run preflight:changelog` passed.
- `git diff --check` passed.
- `npx prettier --check -- web/src/pages/settings/Sources.tsx web/src/pages/__tests__/Sources.test.tsx PLAN.md CHANGELOG.md progress/session-177-source-config-actions.md`
  passed.

## Review

- External consensus subagents remain unavailable due the current subagent quota
  limit. I performed local review against the rendered accessible names, visible
  button text, upload-button label composition, capability gates, and mutation
  wiring.
