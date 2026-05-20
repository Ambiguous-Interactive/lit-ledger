# Session 065: OIDC URL Quality Sweep

## Summary

Six review-flagged OIDC and migration-test maintenance issues addressed in a
single sweep. The shared URL validation logic now lives in a new
`internal/oidcurl` package, the loopback-host helper is no longer duplicated
across `internal/config` and `internal/services`, the operator-facing
`services.ValidationError.Message` for OIDC issuer construction is now a
literal (operator diagnostics moved to `Detail`), the discovery-document
issuer comparison tolerates a single trailing slash on either side, the
`validateOIDCProviderIdentity` helper returns its normalized identity (the
previous shape silently dropped the email normalization), and the SQLite +
Postgres migration name fixtures in `internal/db/migrate_test.go` are now
derived from `migrationFS` so adding a migration no longer needs a parallel
test edit.

## Fixes

1. **`internal/oidcurl` package.** New shared package with `IsLoopbackHost`,
   `Endpoint`, `Setting`, `NormalizeIssuer`, `Error`, and `Reason`. Stable
   byte-identical error phrases so existing substring assertions hold.
2. **`internal/config/config.go`.** `parseOIDCURL` and `isLoopbackOIDCHost`
   deleted; `validateOIDCSettingURL` delegates to `oidcurl.Setting`. The
   `net/netip` import in `config.go` is retained for `TrustedProxyCIDRs`.
3. **`internal/services/oidc_provider.go`.**
   `validateOIDCProviderEndpointURL` and `isLoopbackOIDCHost` deleted;
   `validateOIDCDiscoveryURL` wraps `oidcurl.Endpoint` for discovery URLs.
   `ValidationError.Message` is now a literal selected via a switch on
   `oidcurl.Error.Reason` (rule 15 preservation); raw `oidcurl.Error.Error()`
   text goes to `Detail`. The issuer comparison in `discovery()` now uses
   `oidcurl.NormalizeIssuer` on both sides.
4. **`internal/services/auth_service.go`.**
   `validateOIDCProviderIdentity` now returns
   `(OIDCProviderIdentity, error)`; the
   `CompleteOIDCCallback` caller consumes the normalized struct and no longer
   re-normalizes the email.
5. **`internal/db/migrate_test.go`.** `expectedMigrationCount` constant
   replaced with an `expectedSQLiteMigrationCount(t)` helper that derives
   from the FS. The Postgres `want` slice in
   `TestRunMigrationsWithDialectPostgresUsesDedicatedStream` and the
   `expectedMigrations` slice in `TestRunMigrationsRecordsMigrations` are
   now derived from `migrationNames(migrationFS, …)`.
6. **Documentation.** New rule 39 in `.llm/context.md`; CHANGELOG
   `[Unreleased] ### Changed` bullet covering the consolidation.

## Contract Tests

- `internal/oidcurl/loopback_helper_uniqueness_contract_test.go` — walks
  `internal/` via `testutil.WalkGoSourceFiles` (rule 23) and parses each
  non-test Go file with `go/parser` (rule 17). Fails on any top-level
  `isLoopbackOIDCHost` FuncDecl outside this package.
- `internal/services/by_value_writer_contract_test.go` — walks
  `internal/services` and flags any `validate*`/`normalize*` function that
  takes a non-pointer, non-interface, non-builtin identifier-typed
  parameter, writes to a field on it, and does not return its type. The
  bug class this guards is the
  `validateOIDCProviderIdentity` shape that was just fixed.
- `internal/db/migration_names_test_in_sync_contract_test.go` — parses
  `internal/db/migrate_test.go` and asserts that any anchor-prefixed
  `[]string{"…sql", …}` slice equals the live `migrationFS` listing for
  the corresponding directory. After phase 8 there are no anchor slices
  in `migrate_test.go`, so this guard is dormant by design; it exists to
  catch a future re-introduction.

Each contract test ships with an adjacent `_contract_unit_test.go`
companion that feeds a synthetic source string through the walker to
prove the matcher still detects the targeted shape.

## OIDC Discovery 1.0 §4.3 Deviation

The OIDC Discovery 1.0 specification requires _byte-for-byte_ equality
between the operator-supplied issuer URL and the discovery document's
`iss` claim. We deviate by normalizing both sides through
`oidcurl.NormalizeIssuer`, which strips surrounding whitespace and at
most one trailing slash. This tolerates common provider/operator
mis-configuration (an extra `/` on either side) without weakening the
fundamental binding — a different host, scheme, or path still fails.
The deviation is documented inline on `NormalizeIssuer` and on rule 39
in `.llm/context.md`.

## Validation

- `go test ./internal/oidcurl/...`
- `go test ./internal/services/...`
- `go test ./internal/config/...`
- `go test ./internal/db/...`
- `go test ./...`
- `make lint-skill-sizes`
- `make lint-llm-instructions`

## Files Touched

- `internal/oidcurl/oidcurl.go` (new)
- `internal/oidcurl/oidcurl_test.go` (new)
- `internal/oidcurl/loopback_helper_uniqueness_contract_test.go` (new)
- `internal/oidcurl/loopback_helper_uniqueness_contract_unit_test.go` (new)
- `internal/config/config.go`
- `internal/services/oidc_provider.go`
- `internal/services/oidc_provider_test.go`
- `internal/services/auth_service.go`
- `internal/services/auth_service_oidc_identity_test.go` (new)
- `internal/services/by_value_writer_contract_test.go` (new)
- `internal/services/by_value_writer_contract_unit_test.go` (new)
- `internal/db/migrate_test.go`
- `internal/db/migration_names_test_in_sync_contract_test.go` (new)
- `.llm/context.md`
- `CHANGELOG.md`
- `progress/session-065-oidc-quality-sweep.md` (new)

## Second Pass — Adversarial Review Fixes

The first pass shipped a BLOCKING defect plus four IMPORTANT and seven NIT
findings. All twelve are fixed in this pass; no specs were silently relaxed.

### F1 (BLOCKING) — issuer-normalization skew between discovery and verifier

The discovery comparison normalized both sides via `oidcurl.NormalizeIssuer`,
but `verifyIDToken` then passed the normalized operator URL to
`jwt.WithIssuer(p.issuerURL)`, which performs byte-exact `iss` equality. A
provider whose discovery doc round-tripped because of a trailing slash on
one side could still mint id_tokens whose `iss` claim the verifier
unconditionally rejected with `"token has invalid issuer"`, leaving the
operator with no remediation. Fixed by dropping `jwt.WithIssuer` from the
parser options and instead performing an explicit
`oidcurl.NormalizeIssuer(claims["iss"]) != p.issuerURL` check after parse —
same policy as `discovery()`. On mismatch the verifier now returns
`fmt.Errorf("oidc id_token issuer mismatch")`. The existing "wrong issuer"
test row in `TestHTTPClientOIDCProviderRejectsInvalidIDTokens` was updated
from the prior `"verifying oidc id_token"` substring to the new
`"oidc id_token issuer mismatch"` substring.

### F2 (IMPORTANT) — Exchange/verifyIDToken not exercised end-to-end

The prior `TestHTTPClientOIDCProviderIssuerTrailingSlashRoundTrip` only
called `AuthCodeURL` and so never reached the verifier. Replaced with
`TestHTTPClientOIDCProviderIssuerSlashTolerantOnVerify`, an 8-row matrix
across `{config slash, discovery slash, token slash}` cartesian, each row
minting a real RS256 id_token through `signOIDCTestToken` and calling
`provider.Exchange(...)` to drive the full discovery → token → JWKS →
verify path. All eight cases must succeed; without F1 the four rows that
differ between config and token slash presence would fail.

### F3 (IMPORTANT) — tautological postgres-migrations test

`TestRunMigrationsWithDialectPostgresUsesDedicatedStream` previously
derived both `names` and `want` from the same
`migrationNames(migrationFS, "migrations/postgres")` call — equality was
true by construction. Replaced with: (a) non-empty assertion, (b)
"required anchors" check that pins
`030_oidc_auth_states.sql` and `027_postgres_schema_baseline.sql` as
must-be-present names with an `"add %q to migrations/postgres/"`
remediation message on miss, (c) sortedness assertion that pins the
`migrationNames` lexical-order contract. The anchor list is intentionally
ordered with the non-baseline entry first so it does not collide with the
migration-names-in-sync contract matcher (which keys off the baseline
anchor appearing FIRST in a `[]string` literal as the signal that the
slice intends to enumerate the full directory).

### F4 (IMPORTANT) — missing positive-case unit test for migration-names matcher

Extracted the matcher into `migrationNameSliceViolations(fset, file,
wantSQLite, wantPostgres)` and added
`internal/db/migration_names_test_in_sync_contract_unit_test.go` with two
cases:

- `TestMigrationNamesInSyncContract_DetectsSyntheticViolation` — feeds a
  synthetic source with a `[]string{"001_initial_schema.sql",
"002_seed_categories.sql"}` literal against a fake "live" list that
  also includes `003_backup_history.sql`; asserts exactly one violation
  is reported and the message mentions both the divergence and the
  `migrations` directory.
- `TestMigrationNamesInSyncContract_DoesNotFlagUnanchoredSlice` —
  asserts that a `[]string{"foo.sql", "bar.sql"}` literal whose first
  element is NOT one of the anchor names is ignored, so future
  unrelated `[]string` literals in `migrate_test.go` do not flood the
  test with false positives.

### F5 + F12 — by_value_writer widening to \*T returns; scope-naive doc

The walker now accepts return types of both `T` (`*ast.Ident`) and `*T`
(`*ast.StarExpr` whose `.X` is an `*ast.Ident` matching the param type
ident). Diagnostic message updated to read "must return T or *T". The
companion unit test gained a `validateStarWidget(w widget) (*widget,
error)` row to lock the new shape. The contract test's top doc comment
gained an explicit "known limitation: this matcher is scope-naive"
paragraph documenting the local-shadow false-positive case and its
trivial workaround (rename local or param).

### F6 — constructor's issuerURL now goes through `Setting(..., false)`

`NewHTTPClientOIDCProvider` previously called `oidcurl.Endpoint(issuerURL)`,
which permits query strings. The operator-facing config-layer path uses
`oidcurl.Setting(value, false)` which rejects them. The asymmetry meant
the provider constructor would accept an issuer URL with a query string
even though the config validator would reject the same value. Switched
the constructor to `oidcurl.Setting(issuerURL, false)` and added a
`oidcurl.ReasonHasQuery` arm to the literal-Message switch
(`"must not include a query string"`). Discovery-document endpoint URLs
still use `Endpoint` because providers legitimately attach tenant params
there — confirmed by reading the three call sites in
`oidc_provider.go`.

### F7 + F9 — dead Scheme/Host nil-check + over-stated rule-15 comment

Removed the redundant `authURL.Scheme == "" || authURL.Host == ""`
post-parse guard at `oidc_provider.go:101-104` — `oidcurl.Endpoint`
(called via `validateOIDCDiscoveryURL` immediately prior) has already
enforced both. Replaced the over-explained "tripping the AST literal
walker" comment with a one-liner.

### F8 — ReasonMissingScheme / ReasonMissingHost test rows

Added "missing scheme" (`"issuer.test"`) and "missing host"
(`"https://"`) rows to
`TestNewHTTPClientOIDCProvider_ValidationError_MessageIsLiteral`. Both
fall through the default arm to `"must be a valid URL"` per the
oidcurl.Error mapping. Verified empirically with a one-off
`net/url.Parse` probe to confirm the scheme/host split.

### F10 — bracket-stripping invariant note

Added the documented caller invariant to `IsLoopbackHost`: "Callers
must pass the unbracketed host form (e.g. `url.URL.Hostname()`);
bracketed IPv6 literals such as `[::1]` are rejected."

### F11 — DRY helper for expectedSQLiteMigrationNames

Introduced `expectedSQLiteMigrationNames(t *testing.T) []string`.
`expectedSQLiteMigrationCount` now returns `len(...)` of the new helper,
and `TestRunMigrationsRecordsMigrations` consumes the helper directly
instead of re-deriving from `migrationFS`. One source of truth, two
callers.

## Validation (second pass)

- `go test ./internal/oidcurl/... -count=1` — PASS
- `go test ./internal/services/... -count=1 -run 'OIDC|ValidationError|ValidateOIDCProviderIdentity|ByValueWriter'` — PASS
- `go test ./internal/config/... -count=1` — PASS
- `go test ./internal/db/... -count=1 -run 'Migration|RunMigrations'` — PASS
- `go test ./...` — PASS
- `go vet ./...` — clean
- `make lint-skill-sizes` — PASS
- `make lint-llm-instructions` — PASS
