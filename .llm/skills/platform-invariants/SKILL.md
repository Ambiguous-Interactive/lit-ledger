---
name: "platform-invariants"
description: "Cross-cutting security, privacy, operations, design, and positioning rules for the platform"
metadata:
  trigger: "invariant, authorization, privacy, operations, positioning, cross-cutting, must-not"
  category: "core"
---

# Skill: Platform Invariants

**Trigger**: When adding an endpoint, storage behavior, schema change, admin
surface, user-facing copy, or deployment change.

---

## When to Use

- Adding or changing any resource-scoped API surface
- Touching uploads, downloads, media, or backups
- Writing user-facing or store-facing copy
- Changing deployment, migrations, or operator workflows

## When NOT to Use

- Pure refactors with no surface, data, or copy change

---

These are standing constraints, not backlog items. They hold for every phase.
Remaining phase work lives in `PLAN.md`.

## Security

- Enforce authorization in service/repository queries for all resource-scoped
  data.
- List/search endpoints must not fetch unauthorized rows and filter in memory.
- Download endpoints must check membership, asset cleanliness, and capability.
- Filesystem browsing is admin-only, and disabled or highly constrained in
  hosted/public deployments.
- Observability exports are admin-only.
- Invite tokens, integration tokens, and sessions must be revocable and audited.
- Resolve principal fields before committing session issuance, or return the
  needed fields from the committing transaction. A failed response read after
  commit can strand an invitee or leave a reader without a usable bearer.
- Logs must not expose secrets, raw tokens, filesystem paths to unauthorized
  clients, or private user content.

## Privacy

- Reading progress, reviews, ratings, recommendations, notifications, device
  tokens, upload history, and preferences are user-owned private data.
- Account export and deletion must exist before public mobile release.
- User data is scoped by library membership and profile privacy settings.

## Operations

Every production deploy must have health checks, rollback, migration
compatibility, a backup/restore path, a secret rotation path, and an audit
trail for admin/security events.

## Database Portability

The database portability strategy is
[ADR 0003](../../../docs/adr/0003-database-portability-strategy.md): every
migration added after the SQLite baseline declares its portability status with
a `lit-ledger:db-portability` marker, and dialect-specific behavior is
explicitly approved rather than implicit. Enforced by
`scripts/check-db-portability-policy.sh`.

## Product Design

- `.llm/design-system.md` is the canonical production design-system guide for
  web and mobile work.
- `design-system/` remains a reference artifact unless a future change promotes
  it into a tracked generator/input workflow with freshness checks.
- Web and mobile share semantic tokens for color, typography intent, density,
  status tones, and component behavior.
- New UI uses shared primitives for buttons, cards, forms, pills/badges, tables,
  dialogs, empty/error states, progress, and secure book covers.
- Critical flows need responsive, keyboard, accessibility, and visual-regression
  coverage before a design overhaul counts as complete.
- Operational screens are dense and scannable; user/reader screens are warmer
  and more editorial without sacrificing task efficiency.

## Product Positioning

- Family/friend access is invite-based, scoped, and operator-controlled.
- Public mobile positioning is a self-hosted/open-protocol client.
- Upload wording is "upload personal library files to your own server."
- Avoid marketplace, public sharing, or redistribution framing.

## Must Not

- Do not implement mobile-only APIs outside OpenAPI.
- Do not expose an endpoint publicly before it has authz matrix tests.
- Do not add storage behavior without local and S3 conformance coverage.
- Do not add schema changes without Postgres and SQLite migration consideration.
- Do not use raw email as a durable identity key.
- Do not expose unscanned uploads through any user-facing surface.
- Do not make Docker socket access part of the AWS production architecture.
- Do not frame the mobile app as a way to redistribute someone else's private
  media collection.

## Related Skills

- [security-review](../security-review/SKILL.md)
- [route-guards](../route-guards/SKILL.md)
- [platform-test-matrix](../platform-test-matrix/SKILL.md)
- [web-design-systems](../web-design-systems/SKILL.md)
