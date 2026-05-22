# Session 069: Per-User Web Push Subscriptions & SNS Device Registrations

## Summary

Continued **Phase 5 (Per-User Profiles And Data Migration)** by making the two
remaining "user-owned device" tables — `push_subscriptions` (Web Push) and
`device_registrations` (AWS SNS mobile push) — **per-user**, scoped by `user_id`.
This delivers the Phase 5 acceptance criterion _"Device registrations and push
notifications are user-owned"_ and advances _"One user cannot see another user's
private … state"_ for push/device management.

Unlike session 068 (which swapped a uniqueness key and was therefore a deliberate
breaking, restart-required migration), this slice is **purely additive and
rolling-deploy safe**: `push_subscriptions.endpoint` and
`device_registrations.device_token` stay **globally UNIQUE**, and the migrations
only ADD a nullable `user_id` column plus a supporting index. No `DROP TABLE` /
`RENAME TABLE` / `DROP CONSTRAINT`, so an old binary that inserts without
`user_id` keeps working (the column defaults to `NULL`, later backfilled).

The work was driven through the required **implement → adversarial review → fix**
loop to explicit consensus:

1. **Implement** — additive migrations (SQLite `031`, Postgres `033`),
   dual-path backfill, repo/service/handler threading, contract + handler +
   migration + rolling-deploy tests, changelog.
2. **Adversarial review (round 1, 16 attack vectors)** — verdict **SHIP**,
   zero findings at every severity; reviewer independently re-ran all gates plus
   `golangci-lint` (0 issues).
3. **Independent review (round 2, zero-knowledge + manual Postgres execution
   simulation)** — verdict **SHIP**, zero findings; simulated migration `033`
   statement-by-statement against the real `027` baseline + `029` identity
   schema and confirmed every statement is valid Postgres.
4. **Orchestrator** independently ran every gate before and after review.

Two independent adversarial passes plus orchestrator gate verification reached
consensus at the 110/100 bar with no revisions required.

## Scope decision

Only the two clean, mechanically-additive tables were taken this session
(matching the guidance to do one cohesive large item with a full review loop).
The other Phase 5 user-content tables remain follow-ups precisely because they
each carry a genuine design decision rather than a column addition:

- `personal_recommendations` is keyed by `contact_id`; ownership semantics depend
  on the Phase 6 "contacts become authenticated users" work.
- `recommendations.dismissed` and notification `is_read` are **global flags**
  that need a per-user join table (read/dismiss state), not a column.
- `preferences` does not exist yet (net-new feature + APIs).
- Profile APIs (`GET/PUT /api/profile`, export, delete) are a separate large item.

## What changed

### Schema migrations (new, additive / rolling-deploy safe)

- **SQLite `031_user_content_push_user_scope.sql`** — plain
  `ALTER TABLE … ADD COLUMN user_id INTEGER REFERENCES users(id) ON DELETE
CASCADE` on both tables (a nullable FK column with no default is permitted by
  SQLite even under `PRAGMA foreign_keys ON`; **no table rebuild** needed,
  unlike migration `030`), the dual-path backfill `UPDATE`, and
  `idx_<t>_user_id`. Carries the `db-portability sqlite-only-approved ADR-0003`
  marker + `-- Postgres:` rationale.
- **Postgres `033_user_content_push_user_scope.sql`** — idempotent
  `ALTER TABLE … ADD COLUMN IF NOT EXISTS user_id BIGINT …`, backfill `UPDATE`,
  `CREATE INDEX IF NOT EXISTS`. Mirrors the SQLite outcome exactly. Carries the
  `db-portability postgres-only-approved ADR-0003` marker + `-- SQLite:`
  rationale.

### Dual-path backfill of pre-existing single-user rows

Identical reasoning to session 068:

1. **Already-bootstrapped, then migrate** — the migration stamps every row with
   `(SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)`
   (`identity_bootstrap` created by SQLite `027` / Postgres `029`, before these).
2. **Migrate, then bootstrap** (fresh install) — subquery yields `NULL`;
   `IdentityBootstrapRepository.BootstrapFirstAdmin` (`internal/db/identity.go`)
   `UPDATE`s every `user_id IS NULL` row atomically with admin creation. The
   backfill loop's table list was extended to include `push_subscriptions` and
   `device_registrations`.

Neither path can violate a unique constraint: `endpoint`/`device_token`
uniqueness is unchanged and `user_id` carries no unique constraint.

### Repository / service / handler

- `internal/db/push_subscriptions.go` — `Create(ctx, sub, userID)` (with
  `userID <= 0` guard + `user_id` insert); new `ListByUser`,
  `DeleteByEndpointAndUser`. Global `List`, `GetByEndpoint`, `DeleteByEndpoint`,
  `Delete` retained for the **system broadcast / stale-cleanup / re-subscribe**
  paths.
- `internal/db/device_registrations.go` — `Create(ctx, reg, userID)` (guarded);
  new `ListByUser`, `GetByIDForUser`, `DeleteByIDForUser`. Global accessors
  retained for system paths.
- `internal/notifications/webpush.go` — `Subscribe(ctx, sub, userID)`,
  `ListSubscriptionsForUser`, `UnsubscribeForUser`. `SendNotification` and its
  stale-subscription cleanup deliberately stay **global** (system broadcast
  reaches every user). `Subscribe` keeps the global `DeleteByEndpoint`-then-
  `Create` replace because a push endpoint is globally unique and may be re-owned
  when a different user subscribes the same browser.
- `internal/notifications/sns.go` — `RegisterDevice(ctx, reg, userID)`,
  `ListDevicesForUser`, `DeleteDeviceForUser` (looks up the ARN scoped to the
  owner before the best-effort SNS `DeleteEndpoint`). `SendNotification` stays
  global.
- `internal/api/push.go`, `internal/api/sns.go` — handlers fetch
  `requireAuthenticatedPrincipal(c)` and pass `principal.User.ID`. The redacted
  `subscriptionSummary` / `deviceSummary` DTOs and `ListResponse`/`ItemResponse`
  envelopes are **byte-identical** (no `user_id` leaked), so no generated API
  client or web change is needed; these endpoints are not in
  `docs/openapi.yaml`. Routes were already bearer-session gated by
  `routeAuthenticationMiddleware`; the in-handler principal fetch is
  defense-in-depth (returns 401 if somehow missing).

### Honest documentation

Both migration headers and the `CHANGELOG.md` `### Changed` entry state plainly
that this change is **ADDITIVE / rolling-deploy safe — NOT breaking**, in
explicit contrast to session 068's breaking uniqueness swap.

## Tests

- **Repo contract tests** (`push_subscriptions_contract_test.go`,
  `device_registrations_contract_test.go`, dual-DB) — `Create` stamps `user_id`;
  `ListByUser` isolation with a **decoy row owned by a second user**; cross-user
  `GetByIDForUser` / delete return `ErrNotFound` and **leave the victim row
  intact**; `userID <= 0` guards; global `List` still returns all (broadcast).
- **Migration-time backfill** (`migration_031_push_user_scope_backfill_test.go`,
  new) — replays the real migrations strictly before `031`, seeds a completed
  bootstrap + legacy push/device rows, runs the **real** migration `031`, and
  asserts every row is stamped with the admin id (plus a no-bootstrap case
  asserting rows stay `NULL`, deferring to `BootstrapFirstAdmin`).
- **Bootstrap-time backfill** — `identity_bootstrap_backfill_contract_test.go`
  extended (dual-DB) to seed orphan push/device rows and assert NULL-before /
  admin-id-after.
- **Rolling-deploy additive guard**
  (`TestRollingDeployLegacyPushDeviceInsertLeavesUserIDNull`) — proves an old
  binary's INSERT without `user_id` still succeeds and yields `NULL` after the
  migration; the positive counterpart to session 068's breaking-change allowlist
  entries.
- **End-to-end handler tests** (`internal/api/push_device_user_scope_test.go`,
  new) — per-user list isolation, cross-user unsubscribe/delete → 404,
  unauthenticated → 401, owner success.
- Each isolation/scoping assertion was confirmed **non-vacuous** (revert the
  production scoping → observe failure → restore).

## Validation (run independently by the orchestrator)

- `gofmt -l internal/` — clean
- `goimports -l` over tracked Go files — clean
- `go build ./...` — OK
- `go vet ./...` — OK
- `go test ./... -count=1` — PASS (Postgres subtests SKIP without
  `LIT_LEDGER_TEST_POSTGRES_DSN`, as expected; Postgres path validated by manual
  statement-by-statement simulation against the `027`/`029` schema in review)
- `make check-db-portability-policy` — PASS (both new markers in policy)
- `make changelog-check` — PASS (entry under `[Unreleased] ### Changed`)
- `make lint-plan-checkboxes` — PLAN.md ok (0 warnings)
- Reviewer also ran `golangci-lint run` on the changed packages — 0 issues

## Files

### New

- `internal/db/migrations/031_user_content_push_user_scope.sql`
- `internal/db/migrations/postgres/033_user_content_push_user_scope.sql`
- `internal/db/migration_031_push_user_scope_backfill_test.go`
- `internal/api/push_device_user_scope_test.go`

### Modified

- `internal/db/push_subscriptions.go`, `internal/db/device_registrations.go` —
  `user_id` threading + scoped methods.
- `internal/db/identity.go` — `BootstrapFirstAdmin` backfill extended to
  push/device.
- `internal/notifications/webpush.go`, `internal/notifications/sns.go` —
  per-user service methods; global broadcast paths unchanged.
- `internal/api/push.go`, `internal/api/sns.go` — principal threading.
- `internal/db/push_subscriptions_contract_test.go`,
  `internal/db/device_registrations_contract_test.go`,
  `internal/db/push_subscriptions_test.go`,
  `internal/db/device_registrations_test.go`,
  `internal/db/identity_bootstrap_backfill_contract_test.go`,
  `internal/db/rolling_deploy_compat_contract_test.go`,
  `internal/notifications/sns_test.go` — coverage.
- `CHANGELOG.md` — additive per-user push/device entry.
- `PLAN.md` — Phase 5 progress.

## Follow-ups (out of scope this session)

- Per-user migration of the remaining user-content tables: personal
  recommendations, recommendation dismissals, notification read state,
  preferences.
- Profile APIs (`GET/PUT /api/profile`, notification/reading preferences,
  `GET /api/profile/export`, account delete/deactivate).
- Admin-visible audit trails for membership/uploads/downloads/security events.
