# Session 077 - Native OIDC And Fuzzy Dedupe

Date: 2026-05-29

## PLAN Items Advanced

- Phase 3: `Add trigram/fuzzy matching only where needed for dedupe/search quality`
- Phase 4: `Native/mobile authorization code with PKCE app handoff`

## Completed

- Added a narrow high-confidence fuzzy title+author dedupe fallback after exact
  work-key, ISBN, and title+author matches miss.
- Added optional Postgres `pg_trgm` support for dedupe candidate prefiltering and
  indexes, with portable SQLite/repository-side scoring retained where trigram
  support is unavailable.
- Kept fuzzy matches from stamping typo-derived work keys while preserving exact
  title+author work-key folding.
- Added native/mobile OIDC start support through `POST /api/auth/oidc/start`
  using exact-match `OIDC_NATIVE_REDIRECT_URLS` allowlisting.
- Added a one-use native handoff verifier: the raw verifier is returned only to
  the initiating native client, the server stores only its hash, and native
  callbacks must present it before state consumption.
- Extended auth-state persistence and migrations for the native handoff verifier
  in SQLite and Postgres.
- Wired generated OpenAPI/domain/API-client types for native OIDC start and the
  optional callback verifier.
- Built the Expo mobile sign-in shell on the generated client with
  `expo-web-browser`, `expo-secure-store`, persisted bearer sessions, pending
  OIDC handoff storage, refresh/logout flows, and callback handling.
- Added focused mobile Vitest coverage for server URL normalization and
  SecureStore-backed session/native handoff persistence.
- Updated route classification, changelog, and `PLAN.md` to remove completed or
  stale item status.

## Sub-Agent Review Loop

- Explorer pass identified the stale Phase 3 framing and narrowed the remaining
  work to fuzzy/trigram dedupe quality rather than broad repository SQL work.
- Worker/reviewer loop for fuzzy dedupe found and fixed scorer issues around
  token reordering, bounded scores, and ambiguous short/numeric identity
  tokens.
- Native OIDC adversarial review found that custom-scheme callbacks need more
  than redirect allowlisting; the implementation added the server-stored native
  handoff verifier so intercepted `code`/`state` values are insufficient.
- Final adversarial review found gaps around progress logging, native-start
  rate-limit coverage, Postgres trigram prefilter behavior, and mobile
  runtime-focused coverage. This session addressed them with this progress
  note, direct backend rate-limit coverage, indexable trigram filtering, and
  focused mobile URL/storage tests; fuller React-provider flow tests remain a
  reasonable future hardening target.

## Verification

- `go test -tags fts5 ./internal/config ./internal/api ./internal/db ./internal/services -count=1`
- `go test -tags fts5 ./internal/api -run 'TestAuth(OIDCStartRateLimited|NativeOIDCStartRateLimited|NativeOIDCStartCallbackFlow)$' -count=1`
- `go test -tags fts5 ./internal/db ./internal/services -run 'TestTokenJaccardSimilarity_BoundedAndOrderAware|TestFuzzyTextSimilarityRejectsAmbiguousIdentityMatches|TestBookRepositoryContract|TestDedupe' -count=1`
- `npm run typecheck:packages`
- `npm run check:api-client`
- `npm test --workspace @lit-ledger/mobile`
- `npm run typecheck:mobile`
- `npm run check:permissions`
- `scripts/check-db-portability-policy.sh`
- `make lint-plan-checkboxes`
- `make changelog-check`
- `git diff --check`

## Notes

- `pg_trgm` remains optional for managed Postgres deployments. If the extension
  or operator class is unavailable, migrations do not fail closed and the
  repository uses the portable scorer instead.
- No live external OIDC provider or live Postgres service was required for this
  focused session; backend coverage uses the existing mocked provider and
  repository contract harness.
