# Session 059: Instance Admin Invitations

Implemented the next bounded Phase 4 item: instance-admin invitation
management.

- Added bearer-gated invitation management routes:
  - `POST /api/auth/invitations`
  - `GET /api/auth/invitations`
  - `POST /api/auth/invitations/revoke`
- Invitation creation now returns the raw invite token only once and never
  serializes token hashes.
- Invitation list and revoke responses omit raw token and hash material.
- Invitation creation validation now requires `targetEmail` or `label`, rejects
  `revoked`, requires `libraryScope` for library roles, and rejects
  `libraryScope` for `instance_admin` invites.
- Invitation revoke uses invitation ID, so admins can revoke from the list view
  without retaining a one-time raw token.
- Added `InvitationRepository.RevokeByID` with dual-DB contract coverage.
- Documented invitation management in `docs/openapi.yaml`,
  `docs/permissions/route-classification.yaml`, `packages/domain`, and the
  generated API client.
- Extended the API client generator to support optional integer query
  parameters and de-duplicate exported API paths when multiple methods share a
  route.
- Updated `PLAN.md` to mark invitation creation/list/revoke complete while
  leaving OIDC invite redemption and membership binding open.
- Updated `CHANGELOG.md`.

Validation:

```bash
go test ./internal/api ./internal/services ./internal/db ./internal/config ./cmd/server
npm run check:api-client
npm run typecheck:packages
npm run test:api-client-headers
npm run check:permissions
```

Sub-agent review loop:

- Explorer identified invitation management as the highest-priority bounded
  Phase 4 item after emergency recovery.
- Worker implemented the backend service/handler/router/test slice.
- First adversarial review found OpenAPI/client pagination drift, loose
  invitation request contract, library-scope validation gaps, expired-revoke
  wording drift, and a broader recovery deployment-boundary concern.
- Local follow-up fixed the invitation-management issues and kept recovery
  hardening as separate tracked risk because the current runbook already
  documents the same-host proxy boundary.
- Second adversarial review reported consensus: no blocking issues for this
  session's invitation-management result.
