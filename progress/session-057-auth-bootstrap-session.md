# Session 057: Auth Bootstrap Session

Implemented the next narrow Phase 4 auth slice on top of the identity
foundation.

- Added persistent `instance_admins` and `identity_bootstrap` tables to the
  SQLite and Postgres identity migrations.
- Added atomic first-admin bootstrap repository behavior that creates the user,
  instance-admin grant, singleton bootstrap marker, and initial session in one
  transaction. Failed duplicate bootstrap attempts roll back without leaking
  user/session/admin rows.
- Added `IdentityService` and auth HTTP handlers for:
  - `POST /api/auth/bootstrap`
  - `GET /api/auth/me`
  - `POST /api/auth/logout`
- Added bearer-session validation for active sessions only: missing, expired,
  revoked, and disabled-user sessions are unauthorized.
- Hardened invitation token handling while touching the auth boundary:
  invitation token hashes now use the same canonical
  `sha256:<64 lowercase hex>` verifier format as sessions, are enforced at
  repository and DB CHECK-constraint boundaries, and are omitted from JSON.
- Documented the new auth routes in `docs/openapi.yaml`, generated the
  TypeScript API client, and added shared domain response/request types.
- Extended the OpenAPI client generator to handle JSON request bodies and
  201-response operations without requiring a global `Headers` constructor.
- Classified the new routes in `docs/permissions/route-classification.yaml`.
- Updated `PLAN.md` to mark the completed identity schema, bootstrap, and
  initial session routes.

Validation:

```bash
go test ./internal/models ./internal/db ./internal/services ./internal/api
npm run check:api-client
npm run typecheck:packages
```

Sub-agent review loop:

- First adversarial review found invitation token-hash exposure risk, logout
  accepting inactive sessions, bootstrap completion precedence drift, and a
  generated-client `Headers` runtime dependency.
- A worker implemented fixes for all four findings.
- Focused tests passed after the fixes.
