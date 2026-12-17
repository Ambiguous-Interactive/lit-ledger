# 0002 — Resource, permission, and authorization model

- Status: Accepted (design-only; implementation tracked in Phase 4-7)
- Date: 2026-05-11
- Deciders: lit-ledger maintainers
- Related plan: [PLAN.md Phase 2](../../PLAN.md) "Resource, Permission, And Authorization Design"
- Related fixtures: [docs/permissions/permission-matrix.yaml](../permissions/permission-matrix.yaml),
  [docs/permissions/route-classification.yaml](../permissions/route-classification.yaml)
- Related contract test:
  `internal/api/route_classification_contract_test.go`

## Context and Problem Statement

Lit Ledger ships a substantial Echo backend, React web app, and SQLite
data model, but the system today is single-tenant and assumes a
trusting local environment:

- There is no general user / account / auth system; every request is
  effectively trusted.
- No service-wide authorization boundary exists for an internet-facing
  deployment. List/search/download endpoints fetch and return rows
  without any per-user scoping.
- "Contacts" today are lending / address-book records, not
  authenticatable users; the lending model has nowhere to express
  "this contact is also a person who can sign in".
- Calibre integration, filesystem browsing, source-config CRUD,
  observability exports, and dependency lifecycle controls are
  operator-grade surfaces that must not be exposed to arbitrary
  signed-in users.
- Existing `unsafeAdmin` middleware gates a handful of admin endpoints
  via a shared `X-Admin-Token` (or loopback) check, but that token is
  process-wide and is not a substitute for per-user role assignment.

Phase 4 wires identity (OIDC), Phase 5 migrates per-user content,
Phase 6 enforces authz at the request and repository layers, and Phase
7 introduces pluggable asset storage. Before any of that work begins
we need a locked decision on:

1. The shape of the resource hierarchy.
2. The role and permission vocabulary.
3. The identity primitives (issuer + subject vs. email; users vs.
   contacts).
4. Where authorization is enforced (handler vs. service vs.
   repository).
5. A classification of every currently-registered HTTP route so the
   later phases know which surface needs which control.

This ADR records those decisions so the implementation phases cannot
silently re-litigate them, and so future contributors / agents inherit
a single source of truth for the authz model.

## Decision Drivers

- Family/friend access is invite-based, scoped, and operator-controlled
  (per PLAN.md "Product Positioning"). No marketplace, no public
  sharing.
- Hosted / public deployments must be able to disable filesystem
  browsing, source-config writes, Calibre management, and
  observability exports without code edits.
- Authorization decisions must compose with the existing route
  registry, the OpenAPI contract, and the generated TS client without
  forcing a rewrite of the handler layer.
- The resource model must accommodate Phase 7's pluggable asset
  storage (S3 vs. local) and Phase 8's variants / editions / physical
  holdings on top of the same authz layer.
- Identity must survive a user changing their email address.

## Decisions

### D1 — Libraries are the root shareable object

A `library` is the unit of sharing. Every shareable resource (books,
authors, tags, categories, collections, assets, holdings, source
configurations) is owned by exactly one library. The instance owns the
top-level `libraries` table; individual users gain access via
membership rows.

Rationale: per-book ACLs were considered (see Alternatives) but rejected
as too granular for a personal-library product. Library-scoped sharing
matches user mental models ("share my fantasy shelf with my partner")
and keeps query filters tractable.

### D2 — Collections are optional groupings inside libraries

A `collection` is an opt-in admin/contributor-curated subset of a
library (think "Summer reading 2026"). Collections never cross library
boundaries; their access derives entirely from the parent library
membership. Collections do NOT introduce a second authorization
dimension — they are presentational only.

### D3 — Roles enumerate library-relative capability

Five roles, in descending privilege:

| Role             | Scope    | Summary                                           |
| ---------------- | -------- | ------------------------------------------------- |
| `instance_admin` | Instance | Manages the whole server, dependencies, settings. |
| `library_admin`  | Library  | Manages one library, its members, source configs. |
| `contributor`    | Library  | Uploads files, edits allowed metadata, comments.  |
| `reader`         | Library  | Browses and downloads authorized clean files.     |
| `revoked`        | Library  | Membership row retained for audit; no access.     |

A user MAY hold `instance_admin` independently of any library
membership. `library_admin` / `contributor` / `reader` / `revoked` are
per-library; a user can be a `contributor` in one library and a
`reader` in another. Roles do NOT inherit transitively (a
`library_admin` of library A holds no permissions in library B).

### D4 — Permissions are the enforcement vocabulary

Roles are user-facing; permissions are how code asks "may this caller
do X?". The full permission set lives in
[docs/permissions/permission-matrix.yaml](../permissions/permission-matrix.yaml)
and is the single source of truth. The role-to-permission mapping is
declared there once and consumed by:

- Future Phase 6 middleware that translates "user U on library L" into a
  permission set.
- Future Phase 6 service / repository filters that consult that set
  before returning rows or accepting writes.
- Web and mobile UIs (via `packages/domain`) for affordance gating
  (hide / disable buttons the caller cannot use). UI gating is a
  hint — it MUST NOT be the only check.

Permissions span the categories enumerated in PLAN.md Phase 2:
metadata viewing, searching, cover viewing, downloading clean files,
uploading files, editing metadata, creating collections, inviting
members, managing source configs and imports, managing backups,
viewing observability and activity, and managing instance settings.

### D5 — Contacts are separate from users

A `contact` is a lending-and-address-book record. It exists
independently of any user account, with states:

| State      | Meaning                                         |
| ---------- | ----------------------------------------------- |
| `unlinked` | Lending/contact-only record; no user reference. |
| `invited`  | Invite sent (e.g. email); awaiting acceptance.  |
| `claimed`  | Linked to a user account.                       |
| `merged`   | Duplicate contact merged into another.          |
| `revoked`  | No longer active; retained for audit.           |

Why: the existing data model already uses contacts for loans, and
many users will track family members or friends who never sign in.
Promoting every contact to a user would create dead accounts and
muddle audit logs. The `invited` and `claimed` states give us a clean
path from "address book entry" to "real signed-in user" without
losing loan history.

### D6 — Identity is OIDC issuer + subject; email is mutable metadata

User identity is the pair `(oidc_issuer, oidc_subject)`. Email,
display name, and avatar are mutable user metadata. Authorization
decisions MUST NOT key on email.

Why: email is mutable (people change addresses, providers reassign
addresses), and email-only identity is an account-takeover vector. The
issuer-plus-subject pair is the OIDC-standard stable identifier.

### D7 — Authorization is enforced at TWO layers

1. **Request-level middleware** authenticates the caller (validates
   session/token, materializes the user record) and authorizes
   coarse-grained route classes (e.g. "admin-only", "authenticated").
   This is where the route classification fixture comes in.
2. **Service / repository-level filtering** scopes every query and
   write to the libraries the caller is a member of, with the role
   they hold. List and search endpoints MUST push the membership
   filter into SQL — they MUST NOT fetch the full row set and filter
   in the handler.

Both layers are required. Middleware alone leaks rows whenever a
handler forgets the per-request scope. Service-layer filtering alone
makes admin auditing and observability painful and lets the handler
layer drift. Belt and suspenders.

## Route Classification

Every route registered today in `internal/api/router.go::RegisterRoutes`
plus `cmd/server/main.go::run` is tagged in
[docs/permissions/route-classification.yaml](../permissions/route-classification.yaml)
as one of:

| Classification   | Meaning                                                              |
| ---------------- | -------------------------------------------------------------------- |
| `public`         | Pre-auth (health probes, future OIDC start/callback, static assets). |
| `authenticated`  | Any signed-in user; no resource scoping required.                    |
| `library-scoped` | Viewer's library memberships gate result; repo filter required.      |
| `admin-scoped`   | `instance_admin` or `library_admin` (declared inline).               |
| `unsafe-admin`   | Already gated by `unsafeAdmin` middleware; often disabled in prod.   |

Classifications reflect the TARGET access boundary under Phase 6
enforcement. Several routes (e.g., `/api/feeds/recent.xml`,
`/api/books/:id/cover`) currently respond to unauthenticated callers;
the classification names the boundary Phase 6 wiring must put in place,
not the current behavior.

The Go contract test `TestRouteClassification` (in
`internal/api/route_classification_contract_test.go`) AST-walks
`RegisterRoutes` plus `cmd/server/main.go::run` and asserts the YAML
and the registered route set match exactly. Drift in either direction
fails the test.

## Consequences

### Required follow-up work (Phase 4, 5, 6)

- Repository-level scoping for every list/search endpoint marked
  `library-scoped`. List handlers that currently fetch all rows and
  return them MUST add a `library_id IN (?)` filter sourced from the
  authenticated caller's membership set. Identified surfaces:
  `/api/books`, `/api/authors`, `/api/contacts`, `/api/loans`,
  `/api/categories`, `/api/tags`, `/api/search`,
  `/api/import/history`, `/api/export/*`, `/api/calibre/libraries`,
  `/api/calibre/overlap`, `/api/calibre/books/:bookId/presence`,
  `/api/calibre/books/:bookId/versions`, `/api/notifications`,
  `/api/activity`, `/api/ratings`, `/api/reviews`,
  `/api/reading-status`, `/api/personal-recommendations/*`,
  `/api/recommendations`, `/api/source-configs`, `/api/enrichment/jobs`,
  `/api/backups`. Ebook-sync config/event scoping is complete: those rows now
  carry `library_id`, list endpoints filter at the repository layer, and event
  creation derives its library from the referenced sync config.

- Operator-grade surfaces become admin-only by default: filesystem
  browser (`/api/fs/*`), source-config CRUD
  (`/api/source-configs/*`), Calibre library / schedule management
  (`/api/calibre/libraries/*`, `/api/calibre/libraries/:id/schedules/*`),
  observability exports (`/api/otel/*`), dependency lifecycle
  (`/api/deps/*`), backup management, instance config
  (`/api/config/*`, `/api/wizard/*`), wizard, and the deprecated
  `/api/mega-backup/*` alias. These are flagged `admin-scoped` in
  the route fixture so Phase 6 wires the right middleware.

### Migration impact (Phase 5)

- Existing single-tenant data becomes property of the first bootstrap
  `instance_admin` and a default library named after the instance
  (handled in Phase 5). The user's existing contacts, loans, ratings,
  reviews, reading statuses, and personal recommendations are
  attributed to that bootstrap admin.

### Storage layering (Phase 7)

- The pluggable asset storage abstraction (S3 vs. local) is layered
  ATOP authorization, not below. Storage providers receive a
  pre-authorized request to fetch/store an asset for an
  already-authenticated and already-authorized caller; they do not
  re-implement authz on top of object keys.

### Operational consequences

- Filesystem browsing, source-config writes, Calibre management,
  observability exports, and `unsafeAdmin`-gated endpoints will be
  off by default in hosted deployments and require explicit operator
  opt-in plus an `instance_admin` caller.
- The current `X-Admin-Token` mechanism (`unsafeAdmin`) is treated as
  a coarse "dev / break-glass" boundary, NOT a replacement for the
  role system. Phase 6 keeps `unsafeAdmin` as the outermost gate on
  `unsafe-admin`-classified routes; per-user RBAC layers underneath.

### Test surface

- The route-classification contract test (this phase) prevents drift.
- The permission-matrix consistency test (this phase) ensures the
  YAML stays internally coherent — every permission a role grants
  exists in the permissions list, every role is defined exactly once,
  no duplicate IDs.
- Future Phase 6 tests will consume the matrix as a fixture for the
  authz middleware tests (`role → permission set` derivation) and
  the service-layer filter tests.

## Alternatives Considered

- **Per-book ACLs**: rejected. Granular sharing per object is a feature
  of large-scale CMS / SaaS products; for a personal library product it
  produces too many decisions per upload and makes the UI unusable for
  the median user. Libraries-as-the-unit matches the lending /
  collections mental model and stays tractable in SQL.

- **Email-only identity**: rejected. Email is mutable and is an
  account-takeover vector if a third-party IdP reassigns addresses or
  a user changes domains. OIDC `iss + sub` is the standard durable
  identifier and is what we will key off.

- **Flat user table with no roles, only permissions**: rejected.
  Permissions are the right vocabulary for code, but a flat table with
  no roles makes the UI gate the wrong way ("which permissions does
  this person have?" rather than "which role do they play?"). Roles
  give us a small, comprehensible vocabulary for invitation flows,
  audit logs, and the operator dashboard.

- **Promote every contact to a user**: rejected. Many family-and-friends
  contacts will never sign in. Promoting them produces dead accounts
  and breaks loan history attribution.

## References

- PLAN.md §"Phase 2: Resource, Permission, And Authorization Design"
  (lines 154-216)
- PLAN.md §"Current Baseline" (lines 51-82)
- PLAN.md §"Cross-Cutting Requirements" (lines 869-993)
- `internal/api/router.go::RegisterRoutes` — authoritative route list.
- `internal/api/admin_guard.go` — existing `unsafeAdmin` boundary.
- `docs/adr/0001-calibre-identity-model.md` — precedent for ADR style.
