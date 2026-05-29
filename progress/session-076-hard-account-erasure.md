# Session 076 — Hard data-erasure account delete

## Problem

Phase 5 shipped self-service account _deactivation_ (`status='disabled'` +
session revocation) but no GDPR right-to-erasure path. PLAN.md left two
unchecked items: "hard data-erasure account delete" (line ~2089) and
"hard-delete tests" (line ~2192). A user who wants their personal data
permanently removed had no API to do so.

## Decision

The product owner explicitly chose the **anonymize-tombstone** model over a full
row `DELETE` (full `DELETE` is blocked for the bootstrap admin by
`identity_bootstrap.completed_by_user_id ON DELETE RESTRICT`, and would free the
`users.id` for reuse). New endpoint: **`POST /api/profile/delete`**.

On erasure, inside ONE serializable transaction
(`UserRepository.PurgeAndTombstoneAccountGuardingLastActiveAdmin`, rule 52):

1. **Last-active-instance-admin guard** — refuse (HTTP 409, reusing
   `services.ErrLastInstanceAdmin`) if the caller is the sole _active_ instance
   admin. A `disabled` caller is never blocked (they are already not an active
   admin), consistent with deactivate semantics.
2. **Tombstone the `users` row (kept, not deleted)** — `status='deleted'`,
   `display_name='Deleted user'` (the column is `NOT NULL`, so a placeholder),
   `email`/`avatar_url`/`avatar_asset_ref` → `NULL`, `updated_at=now`.
3. **Explicitly erase all 13 per-user tables** (the `users` row survives, so
   `ON DELETE CASCADE` does _not_ fire — each child must be deleted by hand):
   `user_ratings`, `user_reviews`, `reading_status`, `push_subscriptions`,
   `device_registrations`, `notification_read_state`,
   `recommendation_dismissals`, `user_preferences`, `notification_hidden_state`,
   `personal_recommendations`, `external_identities`, `sessions`,
   `instance_admins`.
4. **Null the email PII left in `invitations`** — see below.

**No DB migration is needed**: `users.status`'s CHECK already permits
`'deleted'`, and every target column already exists. The feature is code + tests
only.

Idempotent: a second delete returns `AlreadyDeleted` (no error). The
`LastActiveAdminBlocked` and `AlreadyDeleted` paths perform zero writes; any
child-delete error rolls the whole transaction back (no partial erasure).

### Why erasing `external_identities` matters

Deleting the OIDC identity binding means the tombstoned account can never be
re-authenticated. Belt-and-suspenders: `AuthenticateBearerToken` →
`activeAuthUserByID` already rejects any user whose `status != 'active'`, and all
sessions are deleted, so a previously-issued token returns 401 immediately.

## The two review-loop catches

This feature went implementer → adversarial review → fix → adversarial review,
and the loop earned its keep twice:

1. **Residual PII leak (HIGH, caught in round 1).** `invitations.target_email`
   is a literal copy of the user's own email (set when they redeemed a _targeted_
   invite) and is admin-readable via `GET /api/auth/invitations` and indexed.
   The tombstone left it intact. Fix: null it for **redeemed** invitations only.
2. **CHECK-constraint regression (caught in round 2).** The naive
   `UPDATE invitations SET target_email = NULL WHERE redeemed_by_user_id = ?`
   violates `CHECK(target_email IS NOT NULL OR label IS NOT NULL)` for a redeemed
   targeted invite that has no label → the UPDATE errors → the _entire erasure
   rolls back and the account cannot be deleted_. The original test only passed
   because its seeds all carried a label. Final, CHECK-safe statement:

   ```sql
   UPDATE invitations
   SET target_email = NULL,
       label        = COALESCE(label, 'Invitation (recipient account erased)'),
       updated_at   = ?
   WHERE redeemed_by_user_id = ?
   ```

   Scoped to `redeemed_by_user_id = userID` only. **Pending** targeted invites are
   deliberately left untouched — nulling a pending invite's `target_email` would
   widen it into an open, anyone-can-redeem invite. The contract test now seeds
   the exact `target_email`-set / `label`-NULL shape, and reverting to the naive
   UPDATE makes it fail with the CHECK error (verified).

   Constraint sweep confirmed: `target_email` and `label` are both nullable in
   both dialects; the only `target_email` index is the **non-unique** partial
   `idx_invitations_target_email ... WHERE target_email IS NOT NULL`, so nulling
   on a redeemed row cannot collide; no format/non-empty CHECK exists.

A third (false-alarm) finding — that `//#nosec G701` is a "bogus rule" — was
disproven during the fix: golangci-lint's _embedded_ gosec defines `G701` as SQL
-injection taint analysis, and removing the annotations made the gate fail. The
annotations were restored (with `G201` added on the two table-name-concatenated
sites, matching `rolling_deploy_compat_contract_test.go`).

## Code changes

- `internal/db/identity.go` — `PurgeAndTombstoneAccountGuardingLastActiveAdmin`,
  `PurgeAccountResult` (`Erased` / `LastActiveAdminBlocked` / `AlreadyDeleted`),
  `purgeAccountChildTables` (the 13-table erase list), `deletedUserDisplayName`,
  `erasedRecipientInvitationLabel`. Routes through `withSerializableTx`.
- `internal/services/profile_service.go` — `DeleteAccount` (returns
  `ErrLastInstanceAdmin` on block); reuses the existing `userRepo` (no
  `sessionRepo`, rule 49).
- `internal/api/profile.go` + `router.go` — `Delete` handler, `POST
/api/profile/delete`, 204 on success.
- `internal/api/errors.go` + `profile_service.go` — generalized the shared 409
  sentinel message to "cannot remove the last active instance admin" (accurate
  for both deactivate and delete; all assertions updated).
- `docs/openapi.yaml` — documents `POST /api/profile/delete` (204/401/409).
- `docs/permissions/route-classification.yaml` — classifies the route
  (authenticated, self-scoped).
- `.llm/context.md` — added the new call site to rule 52's documented list.

## Tests

- `internal/db/account_erasure_contract_test.go` (new, dual-DB
  `runRepositoryContract`): seeds a row in every one of the 13 erase tables for a
  victim **and** a bystander, plus redeemed invitations (with and without a
  label), a victim-created pending invite, and an admin grant. Asserts the
  tombstone shape, zero victim rows in every erase table, every bystander row
  surviving, redeemed `target_email` nulled (incl. the label-NULL CHECK case →
  placeholder injected), bystander/pending invites untouched, last-active-admin
  block with atomic rollback, non-last-admin + disabled-user success,
  idempotency, and the `userID <= 0` guard. A `runErasureChildTableSetMatchesProduction`
  cross-check binds the test's expected list to the production
  `purgeAccountChildTables` so any future divergence fails fast.
- `internal/api/profile_test.go` (extended): 204 success with the user
  tombstoned and a previously-valid token returning 401 afterward; 409 sole
  active admin (nothing erased); cross-user isolation; 401 unauthenticated on the
  new route.

## Verification

Independently re-run by the orchestrator (caches redirected):

| Gate                                                          | Result       |
| ------------------------------------------------------------- | ------------ |
| `go build ./...`                                              | clean        |
| `go test ./internal/db/ ./internal/services/ ./internal/api/` | `ok`         |
| `staticcheck` + `golangci-lint` (touched, gosec incl.)        | `0 issues`   |
| `make lint-plan-checkboxes`                                   | `0 warnings` |
| `scripts/check-db-portability-policy.sh`                      | `PASS`       |
| `TestPurgeAndTombstoneAccountContract` (sqlite)               | PASS         |
| `TestProfileDelete*` (api)                                    | PASS         |
| `TestRouteClassificationCoversEveryRegisteredRoute`           | PASS         |
| `TestDocumentedOpenAPIRoutesAreRegistered`                    | PASS         |
| `TestSerializableTransactions… / DuplicateMultiLineSQL`       | PASS         |

**Postgres caveat (honest):** no Postgres / Docker / psql in this environment, so
the `/postgres` contract subtest **skips** locally; only SQLite executed. The
erasure SQL is standard cross-dialect (`COALESCE`, parameterized DELETE/UPDATE,
no RETURNING). To give the security-critical Postgres path real coverage,
`TestPurgeAndTombstoneAccountContract` was added to the CI `postgres-migrations`
job regex (`.github/workflows/ci.yml:534`), so it now runs against
`postgres:17-alpine` in CI alongside the other repository contracts (verified:
`scripts/check-ci-workflow-guards.mjs` and `make lint-workflows` both pass after
the edit).

## Dependency hygiene

A sub-agent's `gosec` install polluted `go.mod`/`go.sum` with ~24 unused module
entries (`securego/gosec/v2`, anthropic/openai/cloud.google, etc.). Since neither
feature adds an external dependency, both files were restored to `HEAD` and the
build re-verified — the final diff contains no `go.mod`/`go.sum` change.

## Review loop

Implementer → adversarial reviewer (HIGH: target_email) → fixer (introduced the
CHECK bug, flagged it honestly) → focused fixer (CHECK-safe COALESCE + regression
test) → final fresh-eyes reviewer over the **combined** 075+076 diff. The final
reviewer rated every focus item clean and raised only the go.mod/go.sum hygiene
MUST-FIX, now resolved. **Consensus reached.**

## PLAN.md

Checked "hard data-erasure account delete" (line ~2089), "hard-delete tests"
(line ~2192), and the "Add profile APIs" parent; updated the Public-Interfaces
note that previously said deletion "remains a follow-up". The audit-trails item
(line ~2115) stays unchecked — it depends on Phase 6/7 membership/upload/download
surfaces that do not exist yet.
