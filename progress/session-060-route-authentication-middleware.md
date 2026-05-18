# Session 060: Route Authentication Middleware

## PLAN Items Advanced

- Phase 4: Add auth middleware.
- Phase 4: Route authentication contract test.

## Summary

Added a route-classification-backed bearer-session middleware to
`internal/api.RegisterRoutes`. Current public API surfaces remain public:
first-admin bootstrap, local recovery, the ebook-ready webhook, health checks,
and non-API SPA/static routes. Current session-protected API routes now require
a valid bearer session before reaching handlers.

`unsafe-admin` break-glass routes remain delegated to the existing
token/loopback guard so disabled deployments keep returning 404/405 and
operator-only test endpoints keep their established access semantics.

## Implementation Notes

- Added `internal/api/auth_middleware.go` with coarse request authentication
  and authenticated-principal context storage for future handlers.
- Wired the middleware during router construction after identity repositories
  and services are available.
- Added a contract test that keeps runtime bearer-session requirements aligned
  with `docs/permissions/route-classification.yaml`.
- Updated API test harnesses with a default test bearer injector so existing
  handler tests continue to exercise protected route handler behavior, while
  raw live-router auth tests bypass that injector and verify protected routes
  reject missing bearer sessions.
- Updated `PLAN.md` to mark the middleware and contract-test slice complete,
  with the remaining Phase 6 membership-filtering boundary left explicit.

## Validation

- `go test ./internal/api`
- `go test ./internal/services ./internal/db -run 'TestIdentity|TestInvitation|TestAuth|TestIsUniqueConstraintErrPostgresTyped'`
- `node scripts/api-client-required-headers.test.mjs`

## Follow-Up

- Implement OIDC login and invite redemption.
- Add Phase 6 library membership filters so library-scoped routes are not only
  authenticated but also resource-authorized.
