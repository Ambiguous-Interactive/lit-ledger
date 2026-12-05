# LLM Agent Instructions

Procedural skills are in the [skills/](./skills/) directory.

## Repository Overview

**Project**: `lit-ledger`
**Repository**: <https://github.com/wallstop/lit-ledger>
**Languages**: Go, Python, Shell, SQL, Markdown
**License**: MIT-0

**Description**: Library management software — manages books, digital media, and physical collections.

**Design Principles**: Clean architecture, comprehensive testing, minimal dependencies, self-documenting code (descriptive names over comments), DRY patterns.

## Project Structure

```text
.devcontainer/             # Dev container configuration
.github/                   # GitHub workflows, issue templates
  workflows/               # CI/CD pipelines
.githooks/                 # Git hooks (pre-commit, pre-push)
.llm/                      # LLM agent instructions and skills
  skills/                  # Procedural skill files
scripts/                   # Build, lint, and automation scripts
```

**Frontend**: Tailwind CSS-based web UI (skills: ui-ux-patterns, ui-empty-error-states, web-design-systems, web-accessibility)

## Skills Reference

Invoke skills for specific tasks. See [skills-index.md](./skills-index.md) (regenerate via `make generate-skills-index`).

## File Size Limits

All `.llm/skills/*.md` and `.llm/context.md` files have a **300-line hard limit** enforced by pre-commit hooks. Target ≤200 lines; split at 280. Run `make lint-skill-sizes` to check. See [manage-skills](./skills/manage-skills.md) for splitting guidance.

## Principles

### Complete the Work

When the marginal cost of completeness is low, do the complete thing. Fix a bug? Fix all similar occurrences. Add a function? Add its test. Update a pattern? Update all instances. Do not leave `TODO` comments for trivial remaining work. See [apply-completeness](./skills/apply-completeness.md).

### Research Before Building

Check existing solutions before writing new code. Search the codebase, the Go standard library, and well-known libraries before implementing from scratch. Duplication is a maintenance burden; reuse is a feature. See [scope-before-building](./skills/scope-before-building.md).

### Human Decides

Get direction before making unapproved changes to architecture, functionality, security boundaries, or user-facing behavior. Once the agreed work passes the [pre-merge gates](./skills/mandatory-gates.md#tier-3-full-verify--pre-merge), merge its PR under the standing authorization below.

## Quality Gates

All code must pass mandatory quality gates before landing. Gates are tiered (pre-commit, pre-push, pre-merge, post-deploy) and non-negotiable. See [mandatory-gates](./skills/mandatory-gates.md) for the full gate definitions and commands.

The single `CI Success` gate (`ci-success` in `.github/workflows/ci.yml`) is the only required status check; every CI job must be wired into its `needs`, the gate uses `if: ${{ always() }}`, and no job (gate included) may carry an `if` that depends on PR metadata or trigger on `pull_request: edited` (a skipped required check counts as passing, so that would launder a red gate into a false green) — all enforced by `scripts/check-ci-workflow-guards.mjs`. See [ci-single-gate](./skills/ci-single-gate.md).

Before commit/push workflows for user-visible or reliability-sensitive changes, run `npm run preflight:all-early`. Required first staging action for agents: `npm run stage:safe -- <paths>` (runs `preflight:all-early`; auto-repairs staged shebang git executable modes after `git add`; agent workflow preflight includes agent contracts and shell lint for staged/unstaged/untracked shell/hook files before invoking `git add`). `preflight:all-early` also runs `lint-skill-sizes` so oversize `.llm/**/*.md` files are caught before staging.

Before full reliability checks, run `make check-dev-reliability-deps`.

Reliability-sensitive paths: any `scripts/*.sh`, `.devcontainer/*`, `scripts/dev.ps1`, `scripts/dev.ps1.test.ps1`, `web/vite.config.ts`, `.githooks/pre-commit`, `.githooks/pre-push`, `Makefile`, `package.json`, `.github/workflows/ci.yml`. If the preflight fails, stop and fix the environment before continuing.

For dev launcher / dependency-stack changes, also apply [dev-launcher-contracts](./skills/dev-launcher-contracts.md): run `npm run preflight:all-early` before staging so the focused `scripts/dev-deps-otel-required.test.sh` path runs before hook time.

Devcontainer reliability invariant: keep `.devcontainer/Dockerfile` on an MCR Go tag whose Go segment is major.minor (example: `2-1.26-bookworm`, not `2-1.26.2-bookworm`) and keep both Claude + Codex npm CLI installs in `.devcontainer/on-create.sh`. Devcontainer JSONC parsing must use `scripts/lib/jsonc.mjs`, not ad-hoc comment strippers. Enforced by `scripts/devcontainer-contracts.test.sh` and preflight dispatch in `scripts/preflight-agent-contracts.sh`.

For agent-authored guardrail changes (`.llm/`, `.githooks/`, `Makefile`, and reliability/lint scripts), run this before completion:

```bash
make check-agent-workflow-preflights
make agent-workflow-checks
```

`check-agent-workflow-preflights` = shift-left preflight (deps + `preflight-shell-lint` for staged/unstaged/untracked shell files + diff-scoped contract tests); `agent-workflow-checks` = full pre-handoff gate (guardrails + backend lint/test). Default Git hooks are `hook-fast`: strict <1s warm target, staged shebang exec-bit repair plus fast shell syntax/skill-size checks, and guidance for heavier gates. Formatting, source/text scans, compiler/type-program gates (`go vet`, Go tests, type-aware ESLint, workflow lint/contracts, full LLM lint) live in explicit Make/npm/CI gates. Quick reference:

- **Pre-commit**: staged shebang exec-bit auto-repair, fast staged shell syntax check, fast staged skill/context size check, and explicit full-gate guidance (formatters, source guards, changelog, workflow lint, and ShellCheck are shift-left via `preflight:*` / `stage:safe`, not in-hook)
- **Pre-push**: stdin-ref diff parsing, lightweight source guards, and `check:agent-workflow` reminders; unknown scope stays lightweight and prints full-gate guidance instead of running exhaustive gates
- **Preflight-fast**: changed-path scoped preflights; no relevant changed files should finish in <5s warm
- **Temp fixtures**: shell-lint contract sandboxes that can contain intentionally broken shell must stay under ignored `.tmp-shell-lint-*` / `scripts/.tmp-shell-lint-untracked-*` paths so interrupted tests cannot poison changed-file preflight
- **Full-verify**: `npm run check:agent-workflow`, frontend lint, backend lint/test, workflow contracts, LLM lint, coverage, and CI
- **Pre-merge**: full review, coverage threshold, clean diff
- **Dev-script reliability**: `make dev-reliability` (shellcheck, dev.test.sh, PowerShell parse checks); fast preflight: `npm run preflight:dev-reliability`; full checks run through explicit gates, not default hooks
- **LLM lint**: `make check-llm-lint-deps` (or `npm run preflight:llm-lint`)
- **Workflow lint**: `npm run preflight:all-early` runs workflow lint automatically when workflow lint-sensitive files change; direct dependency preflight is `make check-workflow-lint-deps` (or `npm run preflight:workflow-lint`); direct execution is `make lint-workflows`
- **Cross-platform tool resolution**: `yamllint` and `actionlint` are resolved hermetically via `scripts/tools/tool-dispatch.sh` (Bash by default on POSIX; PowerShell only on Windows shell hosts; SHA256-verified pinned-binary download to `.cache/tools/`). Run `make doctor` (or `npm run doctor`) to warm the cache end-to-end. See [cross-platform-tools](./skills/cross-platform-tools.md).
- CI workflows force JS actions onto Node 24 via `FORCE_JAVASCRIPT_ACTIONS_TO_NODE24=true`

## Testing Philosophy

Tests are not optional. Every behavior change needs a corresponding test. The testing strategy covers 7 tiers: positive, negative, error paths, edge cases, concurrency, fuzz, and property-based testing.
See [comprehensive-testing](./skills/comprehensive-testing.md) and
[go-testing-patterns](./skills/go-testing-patterns.md). Frontend Vitest setup must load `web/src/test/web-stream-polyfill.ts` before `setup.ts`; MSW interceptors require Web Streams in worker contexts.

---

## Review Workflow

For every PR with visual changes, show the [before and after captures](../GOAL.md#visual-evidence) inline in the PR description.

Significant changes go through multi-stage review:

1. **Multi-specialist** ([review-code-changes](./skills/review-code-changes.md)): correctness, security, testing, performance, maintainability, API contracts
2. **Adversarial** ([red-team-review](./skills/red-team-review.md)): red team attacks happy paths, exploits trust assumptions
3. **Zero-knowledge handoff** ([zero-knowledge-handoff](./skills/zero-knowledge-handoff.md)): fresh-eyes review for clarity and correctness

---

## Critical Rules Summary

### Go Code Rules

1. Use `gofmt` / `goimports` for all formatting — no exceptions
2. Error handling: check errors by default; for APIs that guarantee nil
   error by contract (for example `hash.Hash.Write`/`hmac.Write`), discard
   explicitly and keep failure reasons tied to real failure branches
3. Use `fmt.Errorf("context: %w", err)` for error wrapping
4. Exported names get doc comments (`// FuncName does X.`)
5. Prefer early returns over deep nesting
6. Use table-driven tests with `t.Run` subtests
7. No `init()` functions unless absolutely necessary
8. Use `context.Context` for cancellation and timeouts
9. Minimal comments — only explain **why**, never **what**
10. One package per directory, package name matches directory
11. Goroutines that invoke external callbacks/providers must recover panics and log diagnostics so one panic cannot crash the process
12. List endpoints must return `ListResponse[T]` (with `meta`) instead of ad-hoc `map{"data": ...}` envelopes
13. Temp-file writability probes must always attempt cleanup even when
    `Close()` fails, and should surface joined close/remove diagnostics
14. Endpoints that use bounded in-memory over-fetch pagination must enforce
    `offset + limit <= windowSize` with a structured validation error instead
    of silently clamping or returning misleading pagination metadata
15. Validation error messages must not leak server internals. Operator diagnostics go in `services.ValidationError.Detail` (logged, not serialized); HTTP handlers needing caller-echo wrap via `api.clientSafeMessage(...)`; service-layer `ValidationError.Message` must be string literals. `ValidationError.Field` must match a client-facing request field (lower-camel/dotted lower-camel); provider claims and server config failures must use auth/config sentinels instead of request-field validation. Cover aliases such as `targetEmail` with focused API/service tests. Message/field safety is enforced by API and services validation-error contract tests.
16. Runtime logs must use wired `*slog.Logger` instances, not package-level `slog` emitters/defaults; formatted logs must avoid raw `%s` or non-constant format strings for dynamic values and prefer `%q` for string fields. Enforced by `internal/contracts/log_default_contract_test.go` and `internal/api/log_format_contract_test.go`.
17. Source-level contract tests that inspect Go code must use `go/parser` + AST/token positions, not lexical brace scanning.
18. Any helper that calls `sql.Open` with a DSN from `dbpkg.BuildFileURI` MUST first validate via `dbpkg.StatLocalDBPath` (or `statLocalDBPath` inside `internal/db`) to avoid modernc.org/sqlite silently creating a 0-byte file. Enforced by `internal/db/stat_before_open_contract_test.go`.
19. Contract tests matching calls to package-scoped APIs (e.g. `fmt.Sprintf`, `http.StatusForbidden`) must resolve import local names via `testutil.ImportLocalNames` (honoring the dotImported flag) rather than string-matching `ident.Name == "pkg"`. Aliased/dot-imported shapes (`f "fmt"`, `. "fmt"`) otherwise bypass the contract. A local function shadowing a dot-imported symbol is still flagged — accepted false-positive. Covered by per-contract unit tests.
20. List endpoints that don't paginate (full result set, `Meta.Offset=0`) MUST reject caller-supplied `offset`/`limit` via `rejectOffsetParam` / `rejectLimitParam` / `rejectPaginationParams` and construct metadata via `unpagedListMetadata`. Author the guard at function entry. The contract test is lexical; runtime coverage is `pagination_reject_integration_test.go`. Enforced by `internal/api/pagination_contract_test.go`.
21. Lexical path containment MUST use `internal/pathutil.HasPathPrefix`, not `filepath.Rel` + `"."`/`".."` inspection (Abs-normalizes and case-folds on NTFS/APFS).
22. PATH-style values MUST use `filepath.SplitList`, not `strings.Split` (Windows quoted-path escapes).
23. Source-level contract tests MUST walk via `testutil.WalkGoSourceFiles` (canonical skip list + dotfile dirs; non-Go scans pass `Extensions`). Rules 22+23 enforced by `internal/testutil/walker_and_splitlist_contract_test.go`.
24. The bulk metadata enrichment merger MUST use `internal/metadata/merge_best.go::mergeBestCandidate`. Its identity key MUST match `web/src/lib/candidates.ts::dedupKeyForCandidate` on the shared `testdata/metadata-candidate-identity.json` fixture. Preserve Unicode letters, digits, and meaningful combining marks. An empty key keeps a result separate. A title and author match can support work-level enrichment. Filling edition fields requires compatible ISBN evidence. The fuzzy scoring normalizer has a separate contract.
25. Supervisor bind-mount sources passed to host Docker MUST be host-filesystem paths, sourced from `SUPERVISOR_*_HOST_PATH` env vars and validated by `validateHostBindPath`; the supervisor's in-container `/var/lib/lit-ledger/...` paths are forbidden as bind sources. Enforced by `internal/supervisor/host_bind_source_contract_test.go` and `docker/dev_deps_compose_contract_test.go`.
26. Every `eventbus.MustNewEvent(eventbus.TopicJobs, eventbus.ActionStatus, ...)` call where the status is a terminal value (`completed`/`failed`/`cancelled`) MUST include `[]string{"books"}` in its `WithInvalidate` arg list, so the Library list refetches even when per-book events are dropped under bus backpressure. Enforced by `internal/services/enrichment_job_terminal_invalidate_contract_test.go`.
27. Long-running services that surface in `ActivityService` MUST wrap their entrypoint context with `services.WithActivity(ctx, kind, id)` (re-export of `observability.WithActivity`) so OTel logs/spans carry `lit_ledger.activity.kind` + `lit_ledger.activity.id` for drill-down. Enforced by `internal/services/enrichment_apply_activity_attrs_test.go`, `internal/services/calibre_sync_activity_attrs_test.go`, `internal/services/backup_activity_attrs_test.go`, and `internal/deps/dep_activity_attrs_test.go`.
28. Auto-host dep image tags (Calibre, Ollama) MUST be byte-identical across every pinned location: `internal/supervisor/dockerspecs.go::defaultCalibreImage`/`defaultOllamaImage`, the docstring tags in `dockerdriver.go` + `cmd/supervisor/main.go`, the env-defaults + standalone `ollama` block in `docker/docker-compose.yml`, the env-defaults in `docker/docker-compose.dev-deps.yml`, the `image:` keys in `docker/docker-compose.dependencies.yml`, and the baked `ENV SUPERVISOR_IMAGE_CALIBRE`/`SUPERVISOR_IMAGE_OLLAMA` defaults in `docker/Dockerfile.supervisor` (otherwise a bare `docker run` of the supervisor image without compose env-overrides regresses to whatever was current at image-build time). The supervisor `prePullImage` preflight runs before `ContainerCreate` so a missing tag surfaces as a wrapped `not pullable` error instead of `No such image`. Enforced by `internal/supervisor/image_tag_consistency_contract_test.go` (drift), `scripts/check-dep-images.sh` + `make check-dep-images` (Docker Hub reachability), and `.github/workflows/dep-image-pull.yml` (nightly + on-PR). The deps file is named with the `docker-compose.` prefix so Dependabot's `docker` ecosystem watcher actually scans it. Bump checklist lives in [.llm/skills/dep-image-pinning.md](./skills/dep-image-pinning.md).
29. Auto-host dep runtime storage semantics MUST stay aligned across `internal/supervisor/dockerspecs.go`, `docker/docker-compose.yml`, `docker/docker-compose.dev-deps.yml`, `docker/docker-compose.dependencies.yml`, and `scripts/dep-state-init.sh`. Calibre now binds only `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH` to `/config` with repo-backed data under `data/calibre-config`; `SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH` is removed and MUST be rejected, not aliased. Ollama storage mode is explicit `bind|volume`, defaulting to `.dev/state/ollama` for managed dev and named volume `ollama-data` for production/standalone. Native-dev dep-state ownership auto-heal, when present, is bounded to the repo-path allowlist (`data/calibre-config`, `data/calibre-config/Calibre Library`, `.dev/state/ollama`) and is never a blanket chown of arbitrary host binds or named volumes. Containerized-dev launchers must stay non-mutating. Covered by compose/spec contract tests, `scripts/dep-state-init.test.sh`, and launcher regressions in `scripts/dev.test.sh` / `scripts/dev-deps.test.sh`.
30. Auto-host dep runtime-path or hardening changes are multi-surface work: ship migration/import logic, ambiguity refusal when both old and new state locations are populated, operator runbook updates, and contract/integration coverage in the same change. Managed-dev launchers must remove stale supervisor-managed dep containers before compose bring-up/cleanup, run the host-side `scripts/dep-state-init.sh` preflight before compose, and fail closed if `docker compose config` cannot prove the expected host-path env alignment. Native-dev ownership repair is single-attempt and may use a short-lived Docker helper only as a fallback for those allowlisted dep-state paths; production/standalone flows must remain non-mutating and surface explicit failure reasons/remediations instead. No repo-tracked third-party runtime cache should be introduced by default; any per-dep hardening exception must carry inline justification and pinned-image tests.
31. The release Dockerfile's first `RUN npm ci` MUST be preceded by `COPY` entries for the root npm manifests and every workspace package manifest derived from root `package.json` workspaces plus `package-lock.json` package entries. Adding a workspace under `web`, `packages/*`, or `apps/*` requires updating `docker/Dockerfile` in the same change. Enforced by `scripts/docker-workspace-manifests.test.sh` and preflight dispatch in `scripts/preflight-agent-contracts.sh`.
32. DB repository contract tests in `internal/db` that assert against a `List()` result MUST isolate contract-created rows from seed data and other rows — filter by a contract-specific prefix for unpaginated lists, or capture a pre-insert baseline total and offset positional page assertions by that baseline for paginated lists/counts. Each contract test inserts a non-contract decoy row before its `List()` assertions so the isolation logic stays exercised even when no migration seeds that table. Hardcoded positive repository-wide total/count assertions and positional hardcoded page offsets are enforced by `internal/db/repository_contract_list_isolation_contract_test.go`.
33. Postgres connection-string parameter keys MUST be matched case-insensitively (libpq keyword/value and URL query forms) — GUC names like `search_path` are case-insensitive and pgx forwards unrecognised keys as startup RuntimeParams, so an exact-case guard is bypassable via `Options=` / `SEARCH_PATH=`. Use `strings.EqualFold`. The one parser is `dialect.PostgresDSNOverridesSearchPath`: `DATABASE_URL` validation and the test-only `testutil.PostgresDSNWithSearchPath` both call it. Enforced by `TestPostgresDSNOverridesSearchPath`, `TestLoadDatabaseDialectRejectsInvalidSettings`, and `TestRepositoryContractPostgresDSNWithSearchPathGuard`.
34. DB repository list/search pagination MUST use `internal/db` shared helpers (`normalizePagination` or `normalizeUnboundedPagination`) instead of inline default/cap/offset clamps. Any SQL `LIMIT` with `ORDER BY` MUST include a unique tie-breaker (`id`/qualified `id`, or `book_id` where parent filtering makes it unique); FTS examples MUST preserve deterministic tie-breakers. Caller-sized integer `IN` reads MUST chunk through `forEachInt64Batch` + `int64InClauseArgs`; merge/sort slice results to preserve the method's documented order. Enforced by `TestDBRepositoriesUseSharedPaginationNormalization`, `TestDBLimitOffsetSQLRequiresSharedPaginationNormalization`, `TestSQLLimitOrderByIncludesUniqueTieBreaker`, `TestLibraryDataModelFTSExampleIncludesSQLiteTieBreaker`, and `TestBatchRepositoryMethodsUseSharedBatchHelper`.
35. Identity verifier hashes (`Session.TokenHash`, `Invitation.TokenHash`) are repository-only secrets. Service/API outputs must use explicit DTO/view types or equivalent sanitization so token hashes never cross caller-facing boundaries.
36. Rate-limit bucket identifiers MUST come from `requestRateLimitIdentifier` (which routes through `rateLimitBucketKey`: loopback families collapse to `"loopback"`, IPv6 is bucketed by `/64`). Passing `requestRemoteIdentifier(...)` or a raw `.RemoteAddr` value to a limiter `.allow(...)` lets attackers alternate equivalent address representations to multiply the cooldown budget. Enforced by `internal/api/rate_limit_identifier_contract_test.go`. Audit-log IP fields keep using `requestRemoteIdentifier` so admin observers see the real address.
37. API `IsLoopback()` checks MUST be written through the canonical loopback helper, which calls `addr.Unmap().IsLoopback()` so IPv4-mapped IPv6 loopback (`::ffff:127.0.0.1`) is handled consistently. API routes classified `admin-scoped` in `docs/permissions/route-classification.yaml` MUST be present in `adminScopedRoutes` and require an admin-scoped session; until library-admin principals are implemented, that gate fails closed to `InstanceAdmin`. Enforced by `internal/api/route_classification_contract_test.go` and API loopback canonicalization contract tests.
38. Bearer-token authentication MUST stay centralized in API route middleware. Auth handlers and downstream `IdentityService` operations that already have a principal must consume that principal and must not re-authenticate raw bearer tokens or keep raw-token wrapper methods. Enforced by `internal/api/auth_principal_contract_test.go` and the identity-service auth-boundary contract test.
39. OIDC URL validation MUST go through `internal/oidcurl` (`Endpoint` for discovery-document URLs that may carry query strings, `Setting` for operator-configured URLs with an `allowQuery` flag — issuer URLs use `Setting(..., false)` so query strings are rejected on both the config-layer and the HTTPClientOIDCProvider constructor paths, `IsLoopbackHost` for loopback classification, `NormalizeIssuer` for symmetric trailing-slash trimming on both the operator-supplied issuer and the discovery `iss` claim — a documented deviation from OIDC Discovery 1.0 §4.3 strict equality). Discovery-document endpoint fields (`authorization_endpoint`/`token_endpoint`/`jwks_uri`) MUST be reassigned to the validator's normalized return value before use (validate-then-use the SAME representation; never validate a trimmed copy and use the raw field); operator `redirect_uri` stays TrimSpace-only (no `.String()` canonicalization) for OAuth exact-match. The same `NormalizeIssuer` policy MUST apply to BOTH the discovery-document `issuer` comparison and the id_token `iss` claim verification — passing `jwt.WithIssuer` to the JWT parser performs byte-exact matching and breaks the deviation; instead, omit `WithIssuer` and post-parse compare `oidcurl.NormalizeIssuer(claims["iss"]) != p.issuerURL` so a single trailing-slash difference between the operator URL, discovery doc, or id_token claim never produces a "discovery passes / verifier rejects" footgun. Validators that surface to clients via `services.ValidationError.Message` MUST select the literal Message via a switch on `oidcurl.Error.Reason` (rule 15 preservation); the underlying error text belongs in `ValidationError.Detail`. Service-layer `validate*`/`normalize*` functions that take a struct by value AND need to write to its fields MUST return the modified struct (`T` or `*T`), not write-and-discard. Migration name lists in `internal/db/migrate_test.go` MUST derive from `migrationFS` rather than hardcode filenames. Enforced by `internal/oidcurl/loopback_helper_uniqueness_contract_test.go`, `internal/services/by_value_writer_contract_test.go`, and `internal/db/migration_names_test_in_sync_contract_test.go`.
40. Ephemeral / secret-bearing identity tables (`oidc_auth_states`, `sessions`, `invitations`) MUST have bounded retention. One-use secret rows use DELETE-on-consume so the secret never lingers — `OIDCAuthStateRepository.Consume` is `DELETE ... RETURNING`, NOT `UPDATE ... SET consumed_at`, and `oidc_auth_states` MUST NOT carry a consumed marker column/index (a replay then finds no row, preserving one-use semantics atomically). Expired/terminal rows are purged by `services.IdentityCleanupService`, a background sweeper wired in `internal/api/router.go` (always constructed; `RouterServices.IdentityCleanup`) and started in `cmd/server/main.go` with `defer Stop(ctx)` registered BEFORE `Start` (bounded 30s shutdown ctx, mirroring `EnrichmentJobService`); sessions/invitations are deleted only once terminal AND past a retention window via `COALESCE(...) <= cutoff` (active/pending rows never match — `COALESCE(revoked_at, expires_at)` for sessions, `COALESCE(redeemed_at, revoked_at, expires_at)` for invitations). Any NEW ephemeral identity table MUST add a `DeleteExpired`/`DeleteTerminalBefore` purge method and register with the sweeper; the start-wiring regression guard is `internal/api/router_deps_lifecycle_test.go`. OIDC JWKS parsing MUST be resilient: `fetchJWKS` warn-logs and SKIPS a malformed RSA key, failing only when zero usable RSA keys remain (one bad key in a rotation set must not break every login); `rsaPublicKeyFromJWK` validates BOTH the exponent (`big.Int.IsInt64` to avoid silent truncation, range `[3, MaxInt32]`, odd) and the modulus (`Sign() > 0`, `BitLen() >= minRSAKeyModulusBits` = 2048) so a degenerate/weak key cannot enter the key set. Backend lint is two gates: `staticcheck` AND `golangci-lint` (gosec at medium); gosec on `_test.go` only excludes `G301/302/304/306/404`, so other findings (e.g. `G120` `ParseForm`, `G403` weak-key) need a per-site `//#nosec <RULE> -- <why>` — running only `staticcheck` misses these. A stale repo-local `.cache/golangci-lint` produces PHANTOM staticcheck findings that CI never sees (CI builds that cache fresh each run): a months-old cache reported SA5011 on the canonical `if x == nil { t.Fatal(...) }`-then-deref idiom, which vanishes with a clean cache on the same commit and binary. Before believing any lint finding that looks impossible — especially one on code nobody touched — re-run against an empty `GOLANGCI_LINT_CACHE` and compare with CI before changing config or code.
41. Long-running service `Start(ctx)` methods MUST use their context parameter; worker/scheduler-tick root contexts derive from the lifecycle ctx via `services.detachedWorkerContext` (`context.WithoutCancel`) to propagate observability values while staying immune to SIGTERM cancellation (`Stop()`/`Shutdown()` is the terminator). Enforced by `internal/services/start_context_usage_contract_test.go`.
42. Bearer-session refresh is rotate-on-use with reuse detection. `SessionRepository.Rotate` revokes the current row (guarded `WHERE id = ? AND revoked_at IS NULL`) and inserts the successor in ONE transaction; a lost guarded-revoke race returns `ErrNotFound` and inserts NO successor. The successor inherits the family root via `lineage_id = COALESCE(current.lineage_id, current.id)` and the same `absolute_expires_at`; its `expires_at` is `now + sessionTTL` clamped to never exceed `absolute_expires_at`. `IdentityService.RefreshSession` refuses sessions with nil `absolute_expires_at` (recovery/legacy) via `ErrSessionNotRefreshable` → HTTP 403; revoked/expired/past-absolute-cap sessions return `ErrUnauthenticated` → HTTP 401. Replaying a revoked token in `AuthenticateBearerToken` MUST collapse the whole rotation family via `SessionRepository.RevokeFamily` (idempotent, keyed on the session's family root — `lineage_id`, or `id` for roots — via the indexable `(lineage_id = root OR id = root)` form) before returning `ErrUnauthenticated`. The refresh endpoint is rate-limited per authenticated user (`user:<id>`, NOT per IP). Enforced by `internal/db/session_refresh_contract_test.go`, `internal/services/auth_service_refresh_test.go`, and `internal/api/auth_refresh_test.go`.
43. DB repository methods that accept `userID int64`, or apply a per-user filter via `BookFilter.UserID`, MUST fail fast through `requirePositiveUserID` before DB access. Enforced by `internal/db/repository_signature_contract_test.go`.
44. Nullable `user_id` rollout columns that keep old-binary INSERT compatibility MUST include post-bootstrap orphan repair for late `user_id IS NULL` writes (migration backfill/trigger plus runtime diagnostic repair before scoped repository operations). Push/device coverage is `032_push_device_legacy_owner_claim.sql`, Postgres `034`, and `legacy_user_scope_test.go`.
45. Migration `UPDATE ... SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)` backfills MUST include `WHERE user_id IS NULL` and an `EXISTS` bootstrap guard, so fresh/not-yet-bootstrapped installs do not churn rows by rewriting NULL to NULL. Enforced by `internal/db/rolling_deploy_compat_contract_test.go`.
46. Account deactivation MUST atomically disable the user and revoke sessions via `UserRepository.DeactivateAndRevokeSessionsGuardingLastActiveAdmin`; retries for inactive users must still revoke stranded active sessions. New bearer-session issuance after an active-user read must insert through `SessionRepository.CreateForActiveUser`.
47. Bare `*sql.DB` migration replay helpers that bind args MUST receive a dialect and call `RewritePlaceholders` before Postgres tests use them; SQLite-only replay helpers should assert or name their SQLite-only scope.
48. Public notification delete is per-user hide state: `NotificationHandler.Delete` must authenticate and flow through `NotificationService.Delete(userID, id)` → `NotificationRepository.HideForUser`; global purges must be explicitly named (`DeleteGlobal`, `DeleteOlderThan`) and never wired to caller-facing inbox delete. Enforced by the profile/notification scope source contract.
49. Combined profile display-name + preferences updates MUST be transactional through `UserRepository.UpdateProfileAndPreferences`; `ProfileService` must not keep a `sessionRepo` field because deactivation revokes sessions through the atomic user repository path. Enforced by the profile/notification scope source contract.
50. Byte-identical (whitespace-normalized) MULTI-LINE SQL-STATEMENT backtick literals — those whose statement head STARTS WITH `SELECT`/`INSERT`/`UPDATE`/`DELETE`/`WITH` (multi-condition guards, INSERT column lists, INSERT...SELECT) — in non-test production `.go` files MUST have a single source of truth: a shared const (e.g. `identity.go` `insertSessionReturningIDSQL`) or a private helper that owns the SQL plus its bound-parameter order (e.g. `UserRepository.deactivateGuardingLastActiveAdmin`, mirroring the `update`/`sqlContextExecutor` pattern), with every call site referencing it; never copy the literal verbatim (a fix can land on one copy but not the other). The predicate computes the statement head by skipping leading SQL comments (`-- ...`, `/* ... */`, possibly multi-line) and leading `(` before testing the keyword (so comment-bannered or parenthesized `(SELECT ...) UNION (SELECT ...)` statements are caught); Go/JS `//` comments are NOT skipped, so a `//`-prefixed literal (e.g. the codegen template in `cmd/generate-settings-registry/gen.go`) stays non-SQL. Out of scope (the contract does NOT promise to catch these): (1) SQL assembled via string concatenation / `fmt.Sprintf` (only standalone backtick literals are inspected); (2) near-duplicate column projections differing only by WHERE clause (guarded at runtime by scan column-count mismatches, not here); (3) `_test.go` fixtures (legitimately duplicate SQL — fix same-package drift by referencing the unexported const, as `user_content_contract_helpers_test.go` does). Enforced by `internal/db/duplicate_sql_literal_contract_test.go` (`TestNoDuplicateMultiLineSQLLiterals`), which AST-walks every non-test `.go` file repo-wide and fails on any such literal seen 2+ times.
51. Parent-scoped API routes that expose child resources MUST validate the parent exists and return 404 for missing parents; only documented projection/history endpoints may intentionally return an empty result. Enforced by `internal/api/parent_scoped_routes_test.go`.
52. SERIALIZABLE transactions (`sql.LevelSerializable`) MUST run through the shared `internal/db` `withSerializableTx` retry helper (begin→fn→commit wrapped in a `maxSerializableAttempts` loop retrying Postgres SQLSTATE 40001 via `isSerializationFailureErr`), never a raw `BeginTx(..., LevelSerializable)`. The serialization failure usually surfaces at COMMIT, so the retry wraps the whole begin/commit cycle; the closure must be idempotent (each attempt is a fresh tx). SQLite never returns 40001. Call sites: `SessionRepository.Rotate`, `IdentityBootstrapRepository.BootstrapFirstAdmin`, `UserRepository.DeactivateAndRevokeSessionsGuardingLastActiveAdmin`, `UserRepository.PurgeAndTombstoneAccountGuardingLastActiveAdmin`. Enforced by `internal/db/serializable_tx_contract_test.go` (bars `LevelSerializable` outside `runSerializableTxAttempt`).
53. CI test cadence MUST split race + coverage off the PR/push/merge_group hot path: the required `test-backend` job in `.github/workflows/ci.yml` MUST NOT pass `-race` or `-coverprofile` to `go test`; race detection lives in `.github/workflows/ci-nightly-race.yml` (schedule + workflow_dispatch, ubuntu + macos matrix with `-race`); coverage lives in the sibling `test-backend-coverage` job (ubuntu-latest, no `-race`, `-coverprofile` + `scripts/check-coverage.sh`). Rationale: race detector adds ~10x CPU + per-goroutine memory tax, atomic-mode coverage compounds it; together they drove the Ubuntu `test-backend` leg to ~25m on baseline run 26410873805 (internal/db 908s + internal/api 876s + internal/services 418s). Industry standard separates race to a nightly cadence so PR feedback stays fast (see kubernetes/kubernetes, prometheus/prometheus, grafana/grafana, hashicorp/terraform). The required jobs call the shard and coverage modes of `scripts/run-backend-ci-tests.sh`. The nightly workflow calls its race mode. The guards in `scripts/check-ci-workflow-guards.mjs` enforce the workflow dispatch and nightly race invocation. The contract tests in `scripts/check-ci-workflow-guards.test.mjs` verify the Go arguments emitted by each script mode.
54. Any byte-equal/mirror contract between a generated artifact (a file or a file-region) and a canonical source MUST be backed by a Go generator with `-write`/`-check` modes (never a second hand-copied literal living in another file), registered in `scripts/mirror-contracts.json`, and wired into explicit full gates plus `scripts/preflight-agent-contracts.sh` (shift-left). The CI Postgres migration-up/repository-contracts step is the canonical example: `cmd/generate-postgres-contract-step` derives the `repository_contracts` regex from the `internal/db` test set via go/parser AST (Rule 17), rewrites only that step's `run: |` body in `.github/workflows/ci.yml` (`make generate-postgres-contract-step`), and `scripts/workflow-contracts.test.sh` derives its expected body from `-print`. `make lint-postgres-contract-step-mirror` is the `-check`; default hooks only print full-gate guidance. Registry entries must pin the Makefile gate target plus preflight dispatch metadata so `make test-mirror-contracts` verifies actual target dependencies/invocations, not just incidental text references. The seed registry covers settings-registry, skills-index, and postgres-contract-step; `make test-mirror-contracts` fails if any registered contract lacks generate/check targets or explicit-gate/preflight wiring.
55. Dev launchers MUST run frontend npm commands from the repo root (`npm run dev --workspace web -- ...`), define frontend readiness as `node_modules/vite/package.json` + platform Vite shim + `npm exec --no --workspace web -- vite --version`, auto-heal with `npm install --workspaces --include-workspace-root --include=dev --include=optional` unless `LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL` is truthy (falsey only empty/`0`/`false`, case-insensitive), and keep npm policy in root `.npmrc` only. The PowerShell launcher MUST route Windows `.cmd`/`.bat`/extensionless launches through `Resolve-LaunchInvocation` → `cmd.exe /d /c`; no bare `Start-Process -FilePath npm`. PowerShell `Get-Content -Raw` on empty files yields AutomationNull/no content: guard before method calls or use `[string]@(Get-Content ...)`. Backend compile remains a bounded `build_backend` step (`go build -tags fts5`) before the timed health wait in both launchers. CI MUST keep `dev-script-reliability-windows` in `ci-success.needs` and run it on `windows-11-arm` with the real workspace recovery fixture and `./scripts/dev.ps1.test.ps1`. The scheduled and manually dispatched nightly workflow runs full-repo `npm ci`, recovery and the Vite smoke check. After `install_frontend_deps` and before `wait_backend_healthy` / frontend start, launchers MUST verify `@lit-ledger/{api-client,domain}` resolve from `web/` and one-shot auto-heal on probe failure, else fail-fast with a diagnostic. Workspace dep specs in `web/package.json` and `packages/*/package.json` MUST be `"*"`. Mechanics live in `.llm/skills/dev-launcher-contracts.md` + `.llm/skills/quick-launch-dev-troubleshooting.md`. Enforced by `scripts/dev.ps1.test.ps1`, `scripts/dev.test.sh`, `scripts/npmrc-workspace-contracts.test.sh`, `scripts/dev-launcher-workspace-resolution-contracts.test.sh`, `scripts/workspace-dep-spec-contracts.test.sh`, `scripts/clean-node-modules-contracts.test.sh`, and `scripts/check-ci-workflow-guards.mjs`.
56. DB update paths MUST NOT apply create-time defaults to ownership/scope fields. Zero/empty `library_id`/`owner_library_id`/`source`/`media_type` on an update model means preserve the current row unless the caller passes an explicit positive/non-empty value. Guarded by DB repository contracts.
57. API handler private dependency fields must be named/read by handler methods.
    Principal-aware service helpers/mutators that validate/authorize must use
    private prevalidated helpers and must fail closed with `ErrForbidden` before
    repository/parent lookups when optional auth wiring is nil. Pin with
    admin/non-admin/sentinel tests and services principal-mutator contracts. Import/export scoped reads/exports/deletes must call `ForPrincipal` services before record lookup/mutation; JSON/CSV export hydration must stay page-batched through `exportBooks`/`ListByIDs`, not per-book/per-relation `GetByID`; upload handlers must resolve target-library auth before multipart `FormFile`/`FormValue`/`Open`; pinned by API import/export scope contracts.
58. Content-Type comparisons MUST use `internal/httpheader.MediaTypeEqual` (parameter/case/whitespace-tolerant, so `application/json; charset=utf-8` is not rejected), not raw `==`/`!=`. The contract catches direct, hoisted-variable, and named-constant Content-Type equality shapes (`""` presence checks stay allowed). Enforced by `internal/contracts/mediatype_usage_contract_test.go` (`TestNoRawContentTypeMediaTypeComparison`).
59. Source-level contract tests MUST NOT skip an ENTIRE file in a scan loop — `if filepath.Base(path) == "foo.go" { continue }` (the `!=` only-this-file, bare `path == "foo.go"`, stdlib `path.Base`, and path-anchored `strings.HasSuffix(path, "/foo.go")` / `strings.Contains(path, "/foo.go")` spellings included) — which silently exempts every FUTURE violation in that file from the contract. Narrow the exemption instead: a function-level `(relpath,func)` map (`stat_before_open_contract_test.go`, `pagination_normalization_contract_test.go`), a token-position range around the one sanctioned function (`serializable_tx_contract_test.go`), or a value/snippet allowlist with stale-entry detection (`sql_limit_order_contract_test.go`). A reviewed-acceptable broad skip goes in `wholeFileSkipAllowList` keyed by `file:line` + reason, itself stale-detected. Detection is AST-shape (rule 17), `path`/`filepath`/`strings` resolved via `testutil.ImportLocalNames` (rule 19); it requires a single bare-`continue` body and a `.go` literal/const naming a SPECIFIC file (the strings arm requires a leading `/`), so centralization checks (`driver_registration`/`auth_principal`), self-exclusion (`== filepath.Base(thisFile)`), `break`/locate loops, and category filters (`_service.go`/`_test.go`) are not flagged. Directory skips (`strings.Contains(path, "/dir/")`) and unanchored no-slash strings forms stay review-enforced. The same discipline covers scoping a scan to one located function: anchor to a stable call seam (`validateHostBindPath`) scanned across the whole package. Enforced by `internal/testutil/contract_wholefile_skip_contract_test.go` (`TestContractTestsDoNotWholeFileSkip`).
60. Ebook-sync ingestion MUST create linked `books` rows in the same library as `ebook_sync_events`: `SyncRepository.CreateEvent` derives event `library_id` from non-null `config_id` and rejects explicit mismatches; `IngestService.ingestBook` carries `EbookSyncEvent.LibraryID` into `models.Book.LibraryID`; repository default-library fallback applies only with no config library. Rollout migrations must repair linked `ebook_sync` book ownership on event insert and legacy later `book_id` attach.
61. Auth principal API payloads MUST carry `libraryRoles` end-to-end (backend DTO, OpenAPI/domain types, frontend auth context). Library-targeted admin create forms (source configs, ebook-sync configs, imports, uploads) derive finite library-admin targets from that map and include `libraryId` for scoped library-admin users instead of relying on default-library omission.
62. Postgres `RETURNS trigger LANGUAGE plpgsql` migration functions MUST end their outer block with `RETURN NEW`, `RETURN OLD`, or `RETURN NULL`; always-raising rejection triggers still use an explicit tail `RETURN NULL`. Enforced by the DB migration trigger-function return contract in `internal/db`.
63. Direct library-membership mutation paths MUST be idempotent for unchanged active roles: do not bump `updated_at`, overwrite `granted_by_user_id`, or append duplicate `membership_granted` audit rows when the requested active role already matches. `grantedByUserId` represents the admin who granted the current active role; revocation records the revoking admin as the audit actor while preserving the stored grantor. Regrant after revocation creates a fresh active grant and clears `revoked_at`. Pin with API and DB repository contracts.

### Python Code Rules

1. Use type hints for all function signatures
2. Format with `black` and lint with `ruff`
3. Use `pathlib.Path` over `os.path`
4. Scripts must have `if __name__ == "__main__":` guard

### Documentation Rules

- Update README.md for user-facing changes
- OpenAPI object schemas closed with `additionalProperties: false` MUST NOT be extended via `allOf`; flatten the final schema or close only the final object.
- Every registered `/api/*` route needs a `docs/openapi.yaml` operation. `internal/api/testdata/openapi-undocumented-routes.txt` is a shrink-only allowlist of older routes: when you document one, delete its line and lower `# Count:`; never add a line. Enforced by `TestRegisteredAPIRoutesAreDocumented`.
- All exported Go symbols require doc comments
- Markdown code blocks require language specifiers
- PLAN.md is remaining work only — a backlog, not a work log. Completing an item means recording it in `progress/session-NNN-*.md` (+ `CHANGELOG.md` if user-visible) and **deleting** it from PLAN.md, never checking a box. No `- [x]`, no `✅` evidence, no bullet body over 10 lines, 800-line budget. See [lean-planning-docs](./skills/lean-planning-docs.md). Run `make lint-plan-leanness`.
- Docs checkboxes: `- [x]` claims full completion. If a sub-item is deferred, split into shipped `[x]` + deferred `[ ]` halves; never check a parent whose body says "deferred / TODO / still needs / remains Phase N". Linter also flags sibling-style mixing and plain-parents with all-`[x]` descendants. See [apply-completeness](./skills/apply-completeness.md). Run `make lint-plan-checkboxes`.
- Cross-cutting platform rules are not restated in PLAN.md: see [platform-invariants](./skills/platform-invariants.md) and [platform-test-matrix](./skills/platform-test-matrix.md).

### Changelog Rules

- Classify every work item vs. the latest released tag. User-visible changes (API, UI, schema/migration, runtime config semantics, release/deployment behavior) MUST get an entry under `CHANGELOG.md` `## [Unreleased]`. Internal-only (tests-only, doc typos, `.llm` policy without runtime impact) usually do not.
- Mandatory shift-left preflight before staging: `npm run preflight:all-early` before first `git add`.
- Required first staging action: `npm run stage:safe -- <paths>`. `npm run preflight:changelog` must pass before staging user-visible changes.
- Completion gate: `make changelog-check` (override ambiguous ranges via `CHANGELOG_DIFF_RANGE="<base>...HEAD"`).
- Authoritative checklist: `.llm/skills/mandatory-gates.md`. Policy: `.llm/changelog-policy.md`.

### Formatting & Validation (Run After Each Change)

Run formatters/linters **immediately after each file change**:

- **Preflights**: `make check-dev-reliability-deps` (reliability-sensitive paths), `npm run preflight:changelog` (user-visible behavior)
- **Go**: see gofmt/goimports commands in [Build & Development Commands](#build--development-commands)
- **Python**: `black <file>` and `ruff check --fix <file>`
- **Markdown/JSON/YAML**: `npx prettier --write -- <file>`
- **Design-system React**: functional `setState` updaters must be pure. Do not call setters/toasts/timers/storage, generate IDs/timestamps/random values, mutate updater arguments/aliases, or assign to outer-scope variables from inside the updater; derive follow-up effects before/after the updater and keep the callback to next-state calculation only. Store actions that both read and write state must use the `stateRef`/`applyStateTransition` pattern so commit decisions use the latest state, not the render snapshot.
- **Shell**: `make lint-dev-scripts` for `scripts/`, `.devcontainer/`, or `.githooks/` changes; pair `SC2317`+`SC2329` in one disable directive for intentionally indirect-invocation suppressions (trap handlers, test stubs, shim-only helpers); `npm run preflight:shell-lint` before first `git add`; `shellcheck -x <file>` for one-off checks. Contract-test grep invariant: `grep` exit 2+ MUST be a hard `grep-error` failure, never conflated with exit 1 "no match" (enforced by `scripts/contract-assertions-lib.test.sh` via `_contract_run_grep_presence`). Do not use `grep -P` for portable contract byte scans; use a byte-reading tool such as `python3` and fail closed when the scanner is unavailable. Preflight shell lint must fail hard for missing tracked/staged paths, but volatile untracked paths may be skipped only through the helper's explicit `LINT_SHELL_FILES_SKIP_MISSING=1` opt-in so concurrent temp-file cleanup does not fail unrelated checks. Awk regex patterns MUST be passed via `ENVIRON[...]` (`VAR=val awk 'BEGIN{pat=ENVIRON["VAR"]} …'`), never `-v` — gawk strips unrecognised backslash escapes from `-v` assignments (breaking regex literalisation on Ubuntu 24.04 CI / gawk 5.2.x). Numeric scalars and non-regex literals (`index()`, `==`, arithmetic) are safe via `-v`. Enforced by `assert_no_awk_dash_v_regex_pattern` in `scripts/lib/contract-assertions.sh`, invoked from `scripts/shell-lint-contracts.test.sh` (sweep across `scripts/*.sh`, `scripts/tools/*.sh`, `.githooks/pre-{commit,push}`, and `.devcontainer/*.sh`), with self-tests in `scripts/contract-assertions-lib.test.sh`. PIPESTATUS reads must be preceded by a single-statement snapshot `pipestatus=("${PIPESTATUS[@]}")` before per-index reads; chained `var=${PIPESTATUS[N]}` lines reset PIPESTATUS to `(0)` on the first assignment and silently break the second read. Parameter-expansion modifier forms (`${PIPESTATUS[0]:-0}`, `${PIPESTATUS[0]##*}`, `${!PIPESTATUS[0]}`, etc.) are equally broken and equally detected. Heredoc bodies are exempt (single expansion at heredoc-start). The multi-line `if:` form (`if:\n  ${{ false }}` on its own subsequent line) is also caught at both job and step level. Enforced by `assert_no_consecutive_pipestatus_reads` in `scripts/lib/contract-assertions.sh`, invoked from `scripts/workflow-contracts.test.sh` (CI workflow + sweep across every tracked `.github/workflows/*.yml` and `.github/workflows/*.yaml`) and `scripts/shell-lint-contracts.test.sh` (sweep across `scripts/*.sh`, `.githooks/pre-{commit,push}`, and `.devcontainer/*.sh`). Failure kinds in the same enforcement family: `consecutive-pipestatus-reads` for cross-line broken pairs; `multi-read-single-line` for same-statement multi-reads on one logical line; `guard-disabled` for CI lint-frontend job-level or step-level `if:` resolving to false/never (including the multi-line `if:` form). Workflow `env:` blocks (workflow/job/step level) MUST NOT set a `PATH` value that REPLACES rather than EXTENDS the inherited PATH: a value is a `path-clobber` if it references none of `$PATH`/`${PATH}`/`%PATH%` (full replacement; the bare `$PATH` reference requires a trailing non-identifier boundary, so a DISTINCT PATH-prefixed var like `$PATHEXT`/`$PATH_HOME` is NOT a reference and still clobbers; note `${{ env.PATH }}` is NOT a valid reference either — the Actions env context lacks the runner PATH) OR carries an empty path element (leading/trailing `:` or `::`). This fences the historical "Lint Workflows" exit-127 (`bash: command not found`) class, where a STEP `env:` (commonly written `- env:` on the sequence-dash line) set `PATH: :$HOME/go/bin:$HOME/.local/bin` and clobbered `/usr/bin`. Enforced by `assert_no_path_clobbering` in `scripts/lib/contract-assertions.sh` (scoped to `env:` mappings — the scope tracker strips leading `-` sequence indicators so the dash-form step env is examined, and treats any deeper indent of the first env child as the direct-child column so over-indented children are caught while shell `PATH=`/`$GITHUB_PATH`/run-block content and grandchild keys never false-positive), invoked from `scripts/workflow-contracts.test.sh` across the CI workflow + the tracked-workflow sweep, with in-suite scanner self-tests and unit coverage in `scripts/contract-assertions-lib.test.sh`.
- **Skill/context files**: `make lint-skill-sizes` (300-line limit)
- **LLM instructions**: `make lint-llm-instructions`

See [formatting](./skills/formatting.md) and [validate-before-commit](./skills/validate-before-commit.md).

---

## Build & Development Commands

Use `Makefile` and `package.json` scripts as the source of truth.

- Setup/reliability: `npm run hooks:install` (cross-platform: dispatches to `scripts/install-hooks.sh` on Unix and `scripts/install-hooks.ps1` on Windows via `scripts/install-hooks.mjs`), `npm run preflight:dev-reliability`, `make dev-reliability`
- Guardrail preflights: `npm run preflight:all-early` (includes `npm run preflight:agent-workflow`), `npm run stage:safe -- <paths>`, `npm run check:guardrails` (`make agent-workflow-checks`, including backend lint/test)
- Validation: `go test ./...`, `make lint-llm-instructions`, `make lint-skill-sizes`, `make lint-plan-checkboxes`
- Mobile source value exports must be imported by another mobile module; run `npm run check:mobile-unused-exports` after touching `apps/mobile/src`.
- Import fuzzy title+author dedupe must stay title-indexed and row-bounded: SQLite candidates should use dedicated `books_title_fuzzy_fts` and `authors_fuzzy_fts` FTS matches (not raw table scans), Postgres candidates should use indexed normalized `title_search_vector`/`name_search_vector`, and broad author-only fallback scans are not acceptable on the import path.
- Formatting quick refs: `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 gofmt -w`, `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 goimports -w`, `npx prettier --write -- <file>`, `shellcheck -x <file>`

## Naming Conventions

- Go packages: lowercase (`catalog`); Go types/functions: PascalCase (`BookRecord`, `FindByISBN`); Go vars: camelCase (`bookCount`); Python functions: snake_case (`generate_index`); shell scripts: kebab-case (`generate-skills-index`)

---

## Agent-Specific Rules

- Each work session has a hard three-hour (3h) limit. Follow the
  [session loop](../GOAL.md#session-loop) for handoff.
- Keep changes minimal and focused
- NEVER run `rm -rf`, `DROP TABLE`, `git push --force`, or `git reset --hard`
- NEVER delete files, branches, or tags without explicit user confirmation
- NEVER modify `.env`, secrets, or credential files without user approval
- NEVER run commands that bypass safety checks (e.g., `--no-verify`)
- Merge in-scope PRs without a separate owner approval once the latest revision
  is ready for review, meets the pre-merge gates, has an explicit successful
  `CI Success` check, and all reviewer feedback is resolved. Use GitHub's
  protected squash merge and verify GitHub recorded the merge.
- For GitHub work (PRs, issues, CI status, reviewer feedback), try tiers in
  order: the VSCode GitHub extension/connector, then plain `git` against the
  remote, then `gh` as a last resort — each step down adds a credential the
  environment may not have. `git ls-remote origin 'refs/pull/*/head'` enumerates
  every PR without a token, and an open PR's head SHA is also a live remote
  branch tip. Never harvest a token out of editor secret storage or a keyring,
  and never ask the user to paste one into the session. State which tier you
  used and what stays blocked. See [github-access-order](./skills/github-access-order.md).
- NEVER commit editor/AI workspace settings that relax permission prompts;
  `.vscode/` is local-only and `scripts/editor-safety-contracts.test.sh`
  scans tracked/staged blobs plus the worktree and fails closed on unreadable
  config.
- If a destructive action is the only path forward, describe it and ask the user to execute it manually
- After completing a task, summarize: what changed, what was tested, what the user should verify

---

## Mandatory Post-Large-Work Retrospective

For any large change (multi-file/cross-package, security/data-integrity/performance-sensitive, or explicit adversarial-review requests), run [agentic-retrospective-loop](./skills/agentic-retrospective-loop.md) before marking work complete. The skill defines sub-agent sequence, consensus/escalation criteria, and recursion guards.
