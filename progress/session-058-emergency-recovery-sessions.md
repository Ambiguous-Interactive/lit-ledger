# Session 058: Emergency Recovery Sessions

Implemented the next Phase 4 item: emergency self-hosted recovery.

- Added `RECOVERY_TOKEN` config loading and `POST /api/auth/recovery-session`.
- Recovery requests must:
  - come from a direct loopback peer,
  - omit proxy/client forwarding headers,
  - include `X-Recovery-Token`,
  - pass a local cooldown rate limit,
  - and have at least one active instance admin to recover.
- Recovery creates a short-lived bearer session for the deterministic first
  active instance admin and never serializes session token hashes.
- Added `InstanceAdminRepository.GetFirstActiveUserID` with deterministic
  ordering and DB contract-compatible tie-breaking.
- Documented the route in OpenAPI, generated the TypeScript client, and added
  required string header parameter support to the local client generator.
- Hardened generated required-header merging so operation-owned headers replace
  existing caller headers case-insensitively instead of producing duplicate
  casing variants.
- Added CORS allowance for `X-Recovery-Token` and CI coverage for generated
  client required-header handling.
- Added `docs/runbooks/emergency-recovery.md` with explicit public reverse
  proxy deny rules for nginx, Caddy, and Traefik.
- Updated `PLAN.md` to mark emergency recovery complete and updated
  `CHANGELOG.md`.

Validation:

```bash
go test ./internal/api ./internal/services ./internal/db ./internal/config ./cmd/server
npm run check:api-client
npm run test:api-client-headers
npm run preflight:changelog
npm run preflight:workflow-lint
make lint-workflows
```

Sub-agent review loop:

- Explorer identified emergency recovery as the next highest-priority Phase 4
  item.
- First implementation worker was redirected from invitations to recovery; the
  local patch was completed after worker timeout.
- First adversarial review found proxy-loopback bypass risk, missing recovery
  rate limiting, and OpenAPI/client header drift. All were addressed.
- Second adversarial review found same-host proxy documentation needs, CORS
  drift, and duplicate case-variant generated headers. All were addressed.
- Third adversarial review found broader proxy-client headers and missing CI
  wiring for the generated-header regression. Both were addressed.
- Final adversarial review reported no actionable issues remaining; residual
  same-host proxy risk is documented and operator-controlled.
