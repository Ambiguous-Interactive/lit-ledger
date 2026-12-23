---
name: "platform-test-matrix"
description: "Standing test coverage expectations per platform surface"
metadata:
  trigger: "test-matrix, coverage, dual-db, conformance, visual-regression, authz-tests"
  category: "core"
---

# Skill: Platform Test Matrix

**Trigger**: When adding a backend surface, storage provider, API contract, UI
flow, mobile screen, or deployment step, to know what coverage is expected.

---

## When to Use

- Deciding what tests a change needs before opening a PR
- Reviewing whether a phase's coverage is complete

## When NOT to Use

- Choosing test style/structure — see
  [comprehensive-testing](../comprehensive-testing/SKILL.md) and
  [go-testing-patterns](../go-testing-patterns/SKILL.md)

---

This is the standing coverage expectation per surface. It is not a backlog;
remaining work lives in `PLAN.md`.

## Backend

- Dual SQLite/Postgres repository tests.
- Dual SQLite/Postgres migration tests.
- Authn/authz middleware tests.
- Service-level authorization tests.
- Route classification contract tests.
- Leakage tests for list/search/detail/download/progress/notifications.
- Invite/session/token revocation tests.
- Audit-log tests.

## Storage

- Local provider conformance.
- S3 provider conformance.
- Multipart lifecycle tests.
- Failed upload cleanup.
- Hash verification.
- Range reads.
- MIME/type validation.
- Quarantine enforcement.
- Download authorization.

## API Contracts

- Documented OpenAPI route registration.
- Generated client freshness.
- Generated client compile tests.
- Backward compatibility checks for public/mobile/plugin APIs.

## Design System / UX

- Web/mobile theme token parity.
- Semantic color contrast checks.
- Playwright visual screenshots for critical desktop and mobile-width web
  routes.
- Mobile visual smoke screenshots for critical Expo screens.
- Axe checks for auth, dashboard, library, book detail, membership, upload, and
  settings flows.
- Keyboard/focus-order checks for shell navigation, dialogs, menus, tabs, and
  forms.
- Reduced-motion and forced-colors smoke checks.

## Web

- Invite redemption.
- Login/logout.
- Library membership UX.
- Upload lifecycle.
- Variant display.
- Progress/reviews/ratings per user.
- Admin membership/source/storage screens.

## Mobile

- Expo config validation.
- Typecheck/lint/unit tests.
- Auth with PKCE.
- Secure storage.
- Invite redemption.
- Library browse/search.
- Book detail.
- Progress sync.
- Push registration.
- Download/open-in-reader.
- Offline queue once implemented.

## Deployment

- IaC validation.
- Low-cost host deploy smoke test.
- Health check and rollback test.
- Migration compatibility test.
- Restore drill.
- Trusted proxy/TLS/header tests.

## Related Skills

- [comprehensive-testing](../comprehensive-testing/SKILL.md)
- [go-testing-patterns](../go-testing-patterns/SKILL.md)
- [platform-invariants](../platform-invariants/SKILL.md)
- [mandatory-gates](../mandatory-gates/SKILL.md)
