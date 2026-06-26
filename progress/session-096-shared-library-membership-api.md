# Session 096: Shared Library Membership API

## Scope

Completed one Phase 6 PLAN item:

- Add the first shared-library API slice for visible library discovery and
  direct existing-user membership management.

Deferred by design:

- Shared-library create/update/delete endpoints and library collection APIs
  remain open for a later Phase 6 slice.
- Phase 7 upload, asset scan, and lifecycle audit producers remain open until
  those mutation surfaces exist.

## Changes

- Added `GET /api/libraries` so instance admins can list all libraries and
  other authenticated principals can list only libraries where they hold an
  active membership.
- Added `GET /api/library-memberships?libraryId=...` for instance admins and
  library admins to list memberships with target-user summaries for a library
  they administer.
- Added `PUT /api/library-memberships` for instance admins and library admins
  to grant, change, or revoke direct existing-user memberships for administered
  libraries.
- Added repository support for visible library listing and membership listing
  with user details.
- Added transaction-coupled direct membership audit rows for grants, role
  changes, and revocations, including previous and new role metadata where
  applicable.
- Hardened revocation semantics so missing or already-revoked memberships do
  not replay terminal state or emit duplicate revoke audit rows.
- Updated route classification, middleware scope metadata, OpenAPI, generated
  API client bindings, and shared domain types.
- Extended the API client generator so required query parameters are reflected
  in generated TypeScript function signatures.
- Updated `PLAN.md` and `CHANGELOG.md` to mark the completed direct membership
  API slice and keep future collection/library CRUD work separate.

## Red-Green Notes

- Started with focused API and DB contract tests that failed against the
  missing endpoints and repository methods.
- Implemented the narrow shared-library discovery and membership-management
  surface, then made the targeted tests green.
- A review pass found idempotent revocation/audit replay gaps, missing previous
  role audit metadata, target-user validation race risk, a required-query
  generator gap, and a missing changelog entry.
- After fixes, a second review found the audit and membership `libraryId`
  OpenAPI `required` flags were inverted. Corrected the source contract,
  regenerated the client, and reran the focused and broad checks.

## Review Loop

- Turing mapped the existing library, membership, principal, and route
  structure and confirmed there was no public shared-library membership API
  surface yet.
- Averroes found the first correctness gaps around revocation replay, audit
  metadata, transaction-time user validation, API client query contracts, and
  changelog coverage.
- Poincare found the inverted `libraryId` requiredness between audit listing
  and library-membership listing after the first generator fix.
- Hypatia re-reviewed the corrected result and found no blocking or meaningful
  issues. The final pass specifically verified the audit `libraryId` filter
  remains optional, membership listing requires `libraryId`, route
  classification aligns with handler authorization, and revocation replay does
  not emit duplicate audit events.

## Verification

Passed:

- `go test ./internal/db -run TestLibraryMembershipRepositoryContract -count=1`
- `go test ./internal/api -run 'TestLibrariesListScopesToPrincipalMemberships|TestLibraryMembershipManagementPerLibraryAuthorizationAndAudit|TestLibraryAdminScopedRoutesAreLibraryClassified|TestLibraryClassifiedRoutesArePartitioned|TestRouteClassificationCoversEveryRegisteredRoute' -count=1`
- `go test ./internal/api -count=1`
- `go test ./internal/db -count=1`
- `npm run generate:api-client`
- `npm run check:api-client`
- `npm run test:api-client-generator`
- `npm run typecheck:packages`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `npm run preflight:all-early`
- `npx prettier --check PLAN.md CHANGELOG.md docs/openapi.yaml packages/domain/src/index.ts packages/api-client/src/index.ts scripts/generate-api-client.mjs scripts/generate-api-client.test.mjs`
- `git diff --check`
