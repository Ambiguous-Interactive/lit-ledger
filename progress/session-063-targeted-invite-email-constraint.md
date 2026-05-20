# Session 063: Targeted Invite Email Constraint

## PLAN Items Advanced

- **Phase 4 — Invite redemption tests: targeted-invite email mismatch.**

## Summary

Tightened invitation redemption so targeted invitations cannot be redeemed with
a different caller-supplied email address. Open/label-only invitations can still
set an email during redemption, but when an invitation has `targetEmail`, any
submitted `email` must normalize to that stored target.

The rejection happens before user/session creation and before the invitation is
consumed, returning a client-safe `email: must match invitation target email`
validation error.

## Implementation Notes

- Added `redeemInvitationEmail` in the identity service to centralize
  redemption email resolution.
- Preserved existing fallback behavior:
  - open/label-only invites use the supplied optional email.
  - targeted invites with no supplied email fall back to `targetEmail`.
  - targeted invites with a matching email normalize to the stored target.
- Updated the OpenAPI `RedeemInvitationRequest` description to document the
  targeted-invite constraint.
- Added a changelog entry because this tightens public API behavior.

## Tests

- Service coverage now verifies targeted invites accept case/space-normalized
  matching emails and reject mismatched emails without consuming the invite.
- API coverage now verifies a targeted invite mismatch returns HTTP 400 with the
  expected client-safe validation message.
- The existing happy-path API test now redeems a targeted invite with a
  normalized matching email instead of a mismatched override.

## Validation

- `go test ./internal/services -run TestIdentityServiceRedeemInvitation`
- `go test ./internal/api -run 'TestAuthRedeemInvitation'`
- `npm run check:plan-checkboxes`
- `npx prettier --check -- docs/openapi.yaml CHANGELOG.md PLAN.md progress/session-063-targeted-invite-email-constraint.md`

## Adversarial Review Loop

1. Scoping agent recommended this Phase 4 test gap as the highest-priority
   focused item that did not depend on OIDC or Phase 6 membership work.
2. Implementation added the targeted-email constraint plus service/API tests.
3. Adversarial review found one low-severity PLAN wording issue: the checked
   item could be read as completing OIDC subject/audience binding.
4. Follow-up agent split PLAN.md into checked targeted-email mismatch coverage
   and unchecked OIDC subject/audience binding.

## Files Touched

- `internal/services/auth_service.go`
- `internal/services/auth_service_test.go`
- `internal/api/auth_test.go`
- `docs/openapi.yaml`
- `CHANGELOG.md`
- `PLAN.md`
- `progress/session-063-targeted-invite-email-constraint.md`

## Follow-Up

- Real OIDC subject/audience binding remains unchecked in PLAN.md as part of
  the deferred OIDC login slice.
