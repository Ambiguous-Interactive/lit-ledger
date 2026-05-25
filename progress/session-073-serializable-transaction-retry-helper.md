# Session 073: Serializable-Transaction Retry Helper & PR-Feedback Sweep

## Summary

Addressed a round of Copilot / Cursor Bugbot PR feedback on the per-user
identity work, with the **class-wide** fix the codebase asks for rather than a
spot patch. The headline issue: `SessionRepository.Rotate` was switched to
`sql.LevelSerializable` but — unlike the account-deactivation path — had **no
Postgres serialization-failure (SQLSTATE 40001) retry**, so a routine bearer
session refresh could surface a transient `40001` (raised at COMMIT under a
read-write dependency cycle) as an unexpected **500**.

Instead of copying the deactivation path's hand-rolled retry loop into `Rotate`,
we extracted a single shared generic helper and routed **every** SERIALIZABLE
transaction through it, then added an AST contract test that bars any new raw
`BeginTx(..., LevelSerializable)` from reappearing. This converts a recurring
"remember to add the retry" footgun into a structurally-enforced invariant.

## Feedback triage (5 items)

1. **`Rotate` lacks 40001 retry (Medium)** — RELEVANT, primary. Fixed class-wide
   (see below). The sweep found a second un-retried SERIALIZABLE site
   (`IdentityBootstrapRepository.BootstrapFirstAdmin`); it is now covered too.
2. **Duplicated `requirePositiveUserID` in `upsertUserPreferences`** — RELEVANT
   (partial). The guard is redundant on the `Upsert` path but was the **sole**
   guard on the `UpdateProfileAndPreferences` path (which lacked one). Resolved
   by the boundary principle: guard at public methods, trust internal helpers.
3. **"principal-free" comment in `recommendations.go`** — RELEVANT. The route is
   `library-scoped` (authenticated); the comment misleadingly implied the engine
   path was unauthenticated. Reworded to "authenticated, just no userID needed."
4. **Stale contract fixture `repo.List(ctx, userID, 1, 0)`** — RELEVANT. Arity
   fixed to the current 5-arg `List(ctx, userID, limit, offset, unreadOnly)`.
5. **Stale "deferred to Phase 10" doc** — RELEVANT, and broader than reported:
   the same stale claim lived in BOTH `progress/session-072` AND the
   `DeactivateGuardingLastActiveAdmin` code comment. Both corrected to reflect
   that the SERIALIZABLE+retry hardening has shipped.

## Design decisions (locked)

- **One shared helper, not three copies.** `internal/db/serializable_tx.go`:
  `withSerializableTx[T](ctx, db, label, fn)` wraps `begin → fn → commit` in a
  `maxSerializableAttempts`-bounded loop, retrying only `isSerializationFailureErr`
  (Postgres SQLSTATE 40001). `runSerializableTxAttempt[T]` performs one attempt
  and is the **single** sanctioned opener of a SERIALIZABLE transaction.
- **The retry wraps the whole begin/commit cycle**, because Postgres usually
  raises 40001 at COMMIT, not mid-statement. The commit error is wrapped with
  `%w`, so `errors.As` in `isSerializationFailureErr` still classifies it.
- **The closure must be idempotent.** Each attempt is a fresh transaction whose
  effects are discarded before the next; out-params (`successor.ID`,
  `user.ID`/`session.ID`) are stamped only **after** a successful commit, and
  non-40001 sentinels (`ErrNotFound`, `ErrDuplicate`, `LastActiveAdminBlocked`)
  propagate unchanged so they stay non-retryable.
- **SQLite is unaffected.** Its single-writer model never reports 40001, so the
  loop runs the closure exactly once there. Behavior is byte-for-byte preserved;
  the only semantic change at each site is the addition of retry. Error-message
  wording is preserved via the `label` argument ("begin session rotation
  transaction", etc.).
- **Guards live at public boundaries.** Removed the redundant guard from the
  unexported `upsertUserPreferences`; added one to `UpdateProfileAndPreferences`
  (a public boundary that previously leaned on the helper's guard); kept
  `Upsert`'s. Net: each public entry guards exactly once, no path is unguarded.
- **Enforcement over vigilance.** A new contract test bars `LevelSerializable`
  and `sql.TxOptions{Isolation: ...}` outside the helper, hardened against the
  `Isolation: 6` numeric / const-alias / var-built-options bypasses, with a
  dedicated detector unit test.

## What changed (by file)

### New

- `internal/db/serializable_tx.go` — `withSerializableTx` /
  `runSerializableTxAttempt` / `maxSerializableAttempts`.
- `internal/db/serializable_tx_test.go` — helper unit tests (success/commit,
  retry-then-succeed, exhaust, no-retry-on-non-40001, wrapped-commit-40001),
  SQLite-backed with a fabricated `*pgconn.PgError{Code:"40001"}`.
- `internal/db/serializable_tx_contract_test.go` — the repo-wide invariant
  (`TestSerializableTransactionsRouteThroughSharedHelper`) plus the shared
  `serializableTxViolations` detector seam and its logic test
  (`TestSerializableTxViolationDetector`, 6 positive bypass cases + 4 negatives).

### Modified

- `internal/db/identity.go` — refactored all three SERIALIZABLE sites
  (`Rotate`, `BootstrapFirstAdmin`, `DeactivateAndRevokeSessionsGuardingLastActiveAdmin`)
  onto the helper; deleted the hand-rolled `...Once` method + its retry loop;
  added the `UpdateProfileAndPreferences` boundary guard; corrected the stale
  `DeactivateGuardingLastActiveAdmin` doc comment.
- `internal/db/user_preferences.go` — removed the now-redundant inner guard.
- `internal/db/repository_signature_contract_test.go` — enforce the new
  `UpdateProfileAndPreferences` boundary guard via
  `TestRepositoryModelUserIDFieldsRequirePositiveGuard`.
- `internal/db/repository_contract_list_isolation_contract_test.go` — fixture
  arity fix.
- `internal/api/recommendations.go` — reworded the misleading comment.
- `.llm/context.md` — Go Code Rule 52 (SERIALIZABLE-via-helper invariant).
- `CHANGELOG.md` — one `### Fixed` entry (refresh + deactivation no longer 500
  on transient 40001).
- `progress/session-072-*.md` — corrected the two stale Phase-10 passages.

## Tests

- `TestWithSerializableTx` — 5 subtests proving the retry contract on SQLite,
  including that a `%w`-wrapped commit-time 40001 stays classified retryable.
- `TestSerializableTransactionsRouteThroughSharedHelper` — repo-wide AST guard;
  `TestSerializableTxViolationDetector` — 10 fixtures asserting the detector
  catches the numeric/alias/var bypasses and leaves `BeginTx(ctx, nil)`,
  `TxOptions{ReadOnly:true}`, the sanctioned helper, and unrelated `Isolation`
  fields alone.
- `TestRepositoryModelUserIDFieldsRequirePositiveGuard` now binds the new
  `UpdateProfileAndPreferences` guard.

## Process

Driven through the user-requested **implement → adversarial review → fix →
re-review** loop to consensus at the 110/100 bar. Two independent adversarial
reviews ran; the first returned three nits (contract-test bypasses, a doc
attribution, a changelog scope note), all resolved — the contract test was
hardened well beyond the reviewer's "document it" suggestion. The final review
returned **SHIP IT (zero findings)** after standalone AST probes of the
detector's boundary/dedup/import-alias/panic edges. The orchestrator
independently re-ran every gate after each phase (per the orchestrator
verify-gates practice; destructive git barred in sub-agent loops).

## Validation (run independently by the orchestrator)

- `go build ./...` / `go vet ./...` — clean.
- `go test ./...` — pass (36 packages ok, 0 failures; Postgres subtests SKIP
  without a DSN).
- `make lint-backend` — 0 issues (staticcheck across 39 packages +
  golangci-lint, caches redirected to `.cache/`).
- `make lint-skill-sizes` — Errors: 0 (`context.md` 275/300).
- `make lint-llm-instructions` — pass.
- `CHANGELOG_DIFF_RANGE="main...HEAD" make changelog-check` — pass.

## Follow-ups

None outstanding for this slice. The dead-code observation that
`DeactivateGuardingLastActiveAdmin` (the standalone READ COMMITTED single-
statement writer-path method) now has no non-test production caller was left
**unactioned by design** — removing a tested public method is a "Human Decides"
change; its comment was corrected to point at the live hardened path instead.
