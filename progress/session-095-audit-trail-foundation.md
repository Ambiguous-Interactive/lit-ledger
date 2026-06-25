# Session 095: Audit Trail Foundation

## Scope

Completed one Phase 5 PLAN item:

- Add an admin-visible audit-trail foundation for security/session events,
  invitation lifecycle, membership grants produced by invite redemption, and
  authorized book-format downloads.

Deferred by design:

- Phase 7 upload/asset scan lifecycle audit producers and future direct
  membership-management audit producers remain open until those public mutation
  surfaces exist.

## Changes

- Added append-only `audit_events` migrations for SQLite and Postgres, including
  no-update/no-delete triggers and portability-policy rationale comments.
- Added the `AuditEvent` model and `AuditEventRepository` with record, get, and
  paginated list/filter support.
- Added the instance-admin-only `GET /api/audit/events` route, route
  classification, OpenAPI schema/path, generated API client support, and domain
  types.
- Added transactional success audit writes for first-admin bootstrap,
  invitation create/redeem/revoke, invite-redemption membership grant, recovery
  session creation, OIDC session creation, logout, and session refresh.
- Added pre-stream book-format download auditing so the audit row is written
  before response headers or body bytes are sent.
- Added coarse best-effort failure audit rows for high-value invalid/replayed
  invitation, OIDC, recovery, bootstrap, and session-refresh attempts, including
  rate-limit denials.
- Routed audit IP attribution through the trusted-proxy-aware resolver and capped
  user-agent values before storage/exposure.
- Updated `PLAN.md` and `CHANGELOG.md` to mark the completed audit foundation
  and document the intentionally deferred producers.

## Red-Green Notes

- Added audit repository and API tests first around the missing table/API
  behavior, then implemented the schema, repository, and route.
- Follow-up review found gaps in transaction coupling, pre-stream downloads,
  failure outcomes, trusted-proxy attribution, user-agent limits, append-only
  trigger coverage, and rate-limit visibility.
- Hardened the implementation until the targeted audit/API/DB tests and the
  broader package/preflight checks were green.

## Review Loop

- Aquinas mapped the relevant DB, auth, membership, media, and security seams.
- Meitner found the first correctness gaps: best-effort success rows, post-stream
  download auditing, missing failure events, proxy IP attribution, library filter
  gaps, uncapped user-agent storage, and untested append-only triggers.
- Volta implemented the first hardening pass.
- Erdos found that success rows still needed to be transaction-coupled and that
  important 429 paths were not audit-visible.
- Rawls found the remaining OIDC partial-commit issue, bootstrap proxy-IP issue,
  and residual rate-limit gaps.
- Tesla re-reviewed the final result and found no blocking issues. Accepted
  residual risks: failure audit rows are best-effort telemetry, and external
  OIDC provider calls cannot be DB-transaction-coupled.

## Verification

Passed:

- `go test ./internal/api -run 'TestAuditEvents|TestAuditRepositoryRecordsBookDownloadEvent' -count=1`
- `go test ./internal/services -run 'TestIdentityServiceOIDC|TestIdentityServiceStartOIDC|TestIdentityServiceOIDCCallback' -count=1`
- `go test ./internal/db -run 'TestAuditEventRepositoryContract|TestAuditEventTransactionalRollbackContract|TestRepositoryModelUserIDFieldsRequirePositiveGuard|TestNoDuplicateMultiLineSQLLiterals' -count=1`
- `go test ./internal/models -count=1`
- `go test ./internal/services -count=1`
- `go test ./internal/api -count=1`
- `go test ./internal/db -count=1`
- `go test ./internal/api -run 'TestDocumentedOpenAPIRoutesAreRegistered|TestOpenAPI|TestRouteClassification' -count=1`
- `npm run check:api-client`
- `npm run test:api-client-generator`
- `npm run typecheck:packages`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `npx prettier --check PLAN.md CHANGELOG.md docs/openapi.yaml packages/domain/src/index.ts packages/api-client/src/index.ts scripts/generate-api-client.mjs scripts/generate-api-client.test.mjs`
- `make lint-postgres-contract-step-mirror`
- `make test-workflow-contracts`
- `make check-db-portability-policy`
- `npm run preflight:all-early`
- `git diff --check`
