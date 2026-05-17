# Session 056: Identity Foundation

Implemented the narrow Phase 4 identity foundation slice without wiring
HTTP/OIDC.

- Added additive SQLite and Postgres migrations for `users`,
  `external_identities`, `sessions`, and `invitations`.
- Added identity models and repositories that follow the existing DB patterns:
  dialect placeholder rewriting, UnixTime millisecond storage, nullable pointer
  round-trips, and portable `INSERT ... RETURNING id`.
- Tightened the adversarial review items: session persistence now uses
  `session_token_hash` / `Session.TokenHash`, contract coverage asserts a raw
  issued token is neither persisted nor returned in JSON, invitation roles are
  locked to `instance_admin`, `library_admin`, `contributor`, `reader`, and
  `revoked`, expired invitations cannot be redeemed, and redeemed invitations
  cannot be revoked.
- Tightened the second adversarial review items: session token hashes must use
  canonical `sha256:<64 lowercase hex>` format at both the repository and DB
  CHECK-constraint boundaries, and invitation redemption now stamps and checks
  expiry against the repository's trusted clock instead of caller-supplied
  `redeemed_at`.
- Tightened the final adversarial review item: session token hashes are now
  storage-only verifier material and are omitted from `Session` JSON output.
- Added `TestIdentityRepositoryContract` on the reusable dual-DB harness. The
  contract covers user profile updates, provider/issuer/subject identity
  lookup, token-hash session revocation, raw/canonical session-hash DB
  boundaries, invitation redemption/revocation, invalid roles,
  expired/redeemed invite guards including caller-backdated redemption
  attempts, unique constraints, and decoy-isolated list assertions.
- Wired `TestIdentityRepositoryContract` into the protected Postgres
  migration/repository CI selector and the workflow contract mirror so live
  Postgres coverage runs with the rest of the dual-DB contract suite.
- Added the required SQLite migration portability marker; the SQLite and
  Postgres identity migrations intentionally remain separate dialect streams
  because the SQLite migration uses `STRICT` and the Postgres migration uses
  identity columns.

Validation:

```bash
go test ./internal/models -count=1
go test -tags fts5 ./internal/db -run 'TestIdentityRepositoryContract|TestRunMigrationsWithDialectPostgresUsesDedicatedStream|TestNoNewSQLiteOnlyRepositorySQL' -count=1
go test ./internal/models ./internal/db -run 'TestIdentityRepositoryContract|TestRunMigrationsWithDialectPostgresUsesDedicatedStream|TestRunMigrationsAppliesAllFiles'
npm run preflight:changelog
```

Postgres live subtests require `LIT_LEDGER_TEST_POSTGRES_DSN`; they are wired
for CI through the `postgres-migrations` job.
