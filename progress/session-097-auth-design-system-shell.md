# Session 097: Auth Design-System Shell

## Scope

Completed one focused Phase 6.5 sub-item:

- Migrate auth/login/invite/bootstrap/callback states to the production design
  system.

Deferred by design:

- Setup/library-seed onboarding, dashboard, catalog, detail/edit, membership,
  activity, observability, and import/source/Calibre surface migrations remain
  open under the same Phase 6.5 high-value web-surface item.

## Changes

- Updated the shared public `AuthShell` used by login, first-admin bootstrap,
  invite redemption, and OIDC callback states.
- Added a design-system auth panel marker, semantic card/background tokens,
  the `ll-eyebrow` brand treatment, and `ll-serif` accessible heading semantics.
- Replaced one-off auth/invite/callback error alert paragraphs with the shared
  `Banner` status surface through a reusable `ErrorRegion` helper.
- Added runtime validation for the generated `GET /api/auth/status` adapter so
  malformed 200 OK responses fall into the public sign-in error state instead
  of crashing or routing to the wrong auth surface.
- Preserved public auth route behavior, redirect state handling, OIDC one-use
  callback exchange safety, and existing route/test IDs.
- Updated `PLAN.md` and `CHANGELOG.md` for the completed auth UI slice.

## Red-Green Notes

- Added focused tests that first failed against the legacy auth shell and
  one-off error markup.
- Implemented the shared shell and Banner-backed error migration.
- Fixed the OIDC loading-state test so the callback request is intentionally
  held pending while loading UI assertions run, then released to prove the
  original navigation behavior still works.
- Review found the auth-status server-error branch and malformed 200 OK
  responses were not covered. Added the missing design-system error state and
  adapter validation tests, plus page-level coverage proving malformed
  successful auth-status responses render the same sign-in error state.

## Review Loop

- Maxwell mapped the auth/onboarding UI surfaces, confirmed the smallest safe
  slice was the public auth shell plus error surfaces, and called out the
  constraints to preserve: public routes stay outside the app shell, no
  `design-system/` imports, no raw palette classes, and no OIDC redirect or
  one-use exchange regressions.
- Rawls found the status-load failure branch still used one-off markup. Fixed
  it with the shared `ErrorRegion`/`Banner` path and an explicit regression
  test.
- Sagan found malformed `GET /api/auth/status` 200 OK payloads could bypass the
  error branch. Fixed it with runtime adapter validation and malformed-shape
  tests.

## Verification

Passed:

- `npm test --workspace web -- --pool=threads --maxWorkers=1 --no-file-parallelism src/pages/auth/__tests__/LoginPage.test.tsx src/pages/auth/__tests__/InviteRedeemPage.test.tsx src/pages/auth/__tests__/OidcCallbackPage.test.tsx`
- `npm test --workspace web -- --pool=threads --maxWorkers=1 --no-file-parallelism src/lib/__tests__/auth-api.test.ts`
- `npm test --workspace web -- --pool=threads --maxWorkers=1 --no-file-parallelism src/__tests__/no-raw-palette-color-classes.test.ts src/components/ui/__tests__/banner.test.tsx src/components/ui/__tests__/status-tone-contrast.test.ts`
- `npm run typecheck:test --workspace web`
- `npx eslint src/lib/auth-api.ts src/lib/__tests__/auth-api.test.ts src/pages/auth/LoginPage.tsx src/pages/auth/InviteRedeemPage.tsx src/pages/auth/OidcCallbackPage.tsx src/pages/auth/__tests__/LoginPage.test.tsx src/pages/auth/__tests__/InviteRedeemPage.test.tsx src/pages/auth/__tests__/OidcCallbackPage.test.tsx --max-warnings=0`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `npm run preflight:all-early`
- `git diff --check`

Note: default Vitest fork-pool runs intermittently timed out while starting a
worker in this container. The same suites passed with the thread pool and one
worker.
