# Session 182: Membership API Wrappers

## Scope

- Started the still-open Membership management UI item with a foundation slice.
- Focused this slice on the web API layer needed by a future routed membership
  management surface.

## Changes

- Added `getLibraries`, `getLibraryMemberships`, and
  `upsertLibraryMembership` wrappers to `web/src/lib/api.ts`.
- Reused domain payload/request types while preserving the web `fetchApi`
  auth-refresh behavior.
- Added focused wrapper tests for URL/query serialization and membership upsert
  request bodies.
- Added neutral MSW defaults for `/api/libraries` and
  `/api/library-memberships`.
- Updated `PLAN.md`.

## Red-Green

- Red: `cd web && npx vitest run src/lib/__tests__/api.memberships.test.ts --pool=forks --maxWorkers=1 --reporter=verbose`
  failed because `getLibraries`, `getLibraryMemberships`, and
  `upsertLibraryMembership` were not exported by `@/lib/api`.
- Green: `cd web && npx vitest run src/lib/__tests__/api.memberships.test.ts --pool=forks --maxWorkers=1 --reporter=verbose`
  passed after adding the wrappers: 1 file, 3 tests.
- Focused lint:
  - `cd web && npx eslint src/lib/api.ts --max-warnings=0` passed.
  - `cd web && npx eslint src/lib/__tests__/api.memberships.test.ts --max-warnings=0`
    passed.
  - `cd web && npx eslint src/test/msw-handlers.ts --max-warnings=0` passed.

## Verification

- `npx prettier --write -- web/src/lib/api.ts web/src/lib/__tests__/api.memberships.test.ts web/src/test/msw-handlers.ts PLAN.md progress/session-182-membership-api-wrappers.md`
  passed.
- `cd web && npx vitest run src/lib/__tests__/api.memberships.test.ts src/lib/__tests__/api.interceptor.test.ts --pool=forks --maxWorkers=1 --reporter=verbose`
  passed: 2 files, 11 tests.
- `cd web && npx eslint src/lib/api.ts --max-warnings=0` passed.
- `cd web && npx eslint src/lib/__tests__/api.memberships.test.ts --max-warnings=0`
  passed.
- `cd web && npx eslint src/test/msw-handlers.ts --max-warnings=0` passed.
- `npm run typecheck:test --workspace web` passed.
- `npm run check:plan-checkboxes` passed.
- `npm run preflight:changelog` passed.
- `git diff --check` passed.
- `npx prettier --check -- web/src/lib/api.ts web/src/lib/__tests__/api.memberships.test.ts web/src/test/msw-handlers.ts PLAN.md progress/session-182-membership-api-wrappers.md`
  passed.

## Review

- External consensus subagents remain unavailable due the current subagent quota
  limit. I performed local review against the generated API client, domain
  membership payload types, web auth-refresh wrapper, and MSW default handlers.
