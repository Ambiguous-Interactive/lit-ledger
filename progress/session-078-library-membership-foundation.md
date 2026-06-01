# Session 078 - Library Membership Foundation

Date: 2026-05-31

## PLAN Items Advanced

- Phase 3: `Add Postgres migrations for new platform resources as they land`
- Phase 4: `Bind user to library role/scope memberships`
- Phase 6: `Add library and membership foundation schema/repositories`

## Completed

- Added additive SQLite and Postgres migrations for `libraries` and
  `library_memberships`, including a seeded default library for upgrade and
  fresh-install compatibility.
- Rehomed legacy pending library-role invitations from non-canonical scopes to
  `library:1` during migration while preserving non-library invitation scopes.
- Added library and membership model helpers, canonical `library:<id>` scope
  parsing/formatting, positive-ID validation, and dual-database repositories.
- Bound library-role invitation redemption to membership creation in the same
  transaction as user/session bootstrap, with rollback coverage for malformed,
  missing, or stale library scopes.
- Wired invitation creation through canonical library-scope validation so new
  library-role invites must reference an existing library.
- Added hard account-erasure cleanup for `library_memberships`.
- Added repository contract coverage, migration replay coverage, identity
  redemption coverage, service validation coverage, and API helper updates.
- Regenerated the Postgres contract CI mirror, updated OpenAPI docs,
  refreshed changelog wording, and moved completed PLAN details out of the
  remaining backlog.

## Sub-Agent Review Loop

- Explorer pass identified Phase 6 library/membership groundwork, plus the
  dependent Phase 4 invitation binding, as the highest-value remaining work.
- Worker pass attempted the first implementation slice. The main session
  integrated the usable pieces, completed missing compatibility behavior, and
  tightened tests around transaction boundaries.
- First adversarial review found duplicate OpenAPI YAML keys, missing default
  library upgrade behavior, stale legacy invitation scopes, a revoked-membership
  state footgun, and outdated PLAN/changelog wording. Those findings were fixed.
- Second adversarial review found no remaining issues in the uncommitted diff.
  The only noted residual risk is that no live Postgres migration run was
  available locally; the generated CI mirror and repository contract path cover
  the intended Postgres execution in CI.

## Verification

- `go test -tags fts5 ./internal/models ./internal/db ./internal/services ./internal/api -count=1`
- `npm run check:api-client`
- `npm run check:permissions`
- `scripts/check-db-portability-policy.sh`
- `go run ./cmd/generate-postgres-contract-step -check`
- `make lint-plan-checkboxes changelog-check lint-postgres-contract-step-mirror`
- `git diff --check`

## Notes

- Full Phase 6 authorization enforcement for library-scoped list, search,
  download, enrichment, import, export, and backup workflows remains open in
  `PLAN.md`.
- A public library-management API is still future work; this session creates the
  durable data model, repository contract, and invitation redemption binding
  needed before those authorization cuts.
