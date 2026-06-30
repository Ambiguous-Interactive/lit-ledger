# Session 185: Library Admin Invitation Creation

## Scope

- Continued the Membership management UI item by closing the library-admin
  invitation authorization gap.
- Kept user discovery/search out of scope because there is no user-discovery API
  contract yet.

## Changes

- Reclassified `POST /api/auth/invitations` as a library-scoped admin route.
- Allowed target `library_admin` principals to create library-role invitations
  only for libraries they administer.
- Kept instance-admin invitations, invitation listing, and invitation revocation
  instance-admin-only.
- Showed the Membership invite panel to library admins for their managed
  libraries.
- Updated PLAN and changelog wording for the narrowed remaining membership UI
  gap.

## Red-Green

- Red: add API/UI tests proving a library admin can create an invite for an
  administered library and cannot create an instance-admin or cross-library
  invite.
- Green: implement handler, middleware, docs, and UI changes.

## Verification

- `gofmt -w internal/api/auth.go internal/api/auth_middleware.go internal/api/auth_test.go internal/services/auth_service.go`
  passed.
- `npx prettier --write -- web/src/pages/Memberships.tsx web/src/pages/__tests__/Memberships.test.tsx docs/permissions/route-classification.yaml PLAN.md CHANGELOG.md progress/session-185-library-admin-invites.md`
  passed.
- `go test ./internal/api -run 'Test(AuthInvitation|RouteAuthenticationMiddlewareLibraryAdminGate|LibraryAdminScopedRoutesAreLibraryClassified|LibraryClassifiedRoutesArePartitioned)'`
  passed.
- `cd web && npx vitest run src/pages/__tests__/Memberships.test.tsx src/lib/__tests__/auth-api.test.ts --pool=forks --maxWorkers=1 --reporter=verbose`
  passed: 2 files, 25 tests.
- `cd web && npx eslint src/pages/Memberships.tsx src/pages/__tests__/Memberships.test.tsx --max-warnings=0`
  passed.
- `go test ./internal/api` passed.
- `npm run typecheck:test --workspace web` passed.
- `npm run check:plan-checkboxes` passed.
- `npm run preflight:changelog` passed.
- `npm run preflight:all-early` passed.
- `npm run check:permissions` passed.
- `npm run check:api-client` passed.
- `go test ./internal/services -run 'TestIdentityService(CreateInvitation|RedeemInvitation)' -count=1`
  passed.
- `go test ./internal/db -run 'Test(InvitationRepositoryDeleteTerminalBefore|IdentityBootstrapRepository_RedeemInvitationIsAtomicUnderConcurrency|LibraryMembershipRepositoryContract)' -count=1`
  passed.
- `git diff --check` passed.

## Review

- Adversarial sub-agent found stale OpenAPI `403` wording for
  `POST /api/auth/invitations`; updated the description to include
  target-library admin permission.
- Final adversarial sub-agent found a stale middleware comment that named only
  `requireLibraryAdmin`; updated it to include equivalent target-library checks.
- Final staged-diff review found stale PLAN invitation endpoint text and a
  nearby middleware route-group comment; updated both to include library-scoped
  invitation creation.
- Copilot review found that the Membership invite flag was named like an
  authorization decision while it only checked selected-library presence;
  changed it to derive from the selected library plus the caller's instance-admin
  or target-library-admin role.
- Follow-up Copilot review found the `libraryRoles` lookup needed its own
  optional chain; updated it so missing role maps safely deny invite creation.
- No overbroad runtime authorization issue was found.
