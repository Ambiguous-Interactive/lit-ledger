# Session 025 - Database Portability Foundation

**Date**: 2026-05-12
**Scope**: Phase 3 foundation: database portability strategy

## Summary

Completed the highest-priority Phase 3 item without attempting full Postgres
migrations. This session establishes the policy boundary for database
portability and adds a lightweight executable guardrail so future migration
work cannot silently keep adding SQLite-only assumptions.
The guardrail applies to migration files only; repository query policy is
documented in ADR 0003 but is not executable yet.

## Added

- `docs/adr/0003-database-portability-strategy.md` - ADR accepting a staged
  portability strategy:
  - SQLite remains the only implemented dialect for the current schema.
  - Migrations through `026_book_cover_generation.sql` are the documented
    SQLite baseline.
  - Future migrations must declare either
    `-- lit-ledger:db-portability portable` or
    `-- lit-ledger:db-portability sqlite-only-approved ADR-0003`.
  - Full Postgres support is deferred until there is an explicit dialect
    migration layout and a SQLite/Postgres repository contract harness.
- `scripts/check-db-portability-policy.sh` - validates ADR/PLAN presence and
  enforces portability markers for migrations after the baseline.
- `scripts/check-db-portability-policy.test.sh` - fixture-based self-test for
  the guardrail, covering baseline pass, unmarked migration failure, false
  portable claim failure, exact baseline-boundary enforcement, exact marker
  matching, expanded SQLite-only syntax denial, grep-error failure handling,
  and explicit SQLite-only approval.

## Changed

- `PLAN.md` - marked the Phase 3 portability strategy item complete and linked
  the ADR/guardrail.
- `Makefile` - added `check-db-portability-policy` and
  `test-db-portability-policy`; included the self-test in `test-scripts`.
- `package.json` - added `npm run check:db-portability`.

## Deferred

- No Postgres migration stream was added.
- No runtime dialect adapter was added.
- No repository test container harness was added. The ADR names this as the
  next gate before claiming Postgres support.

## Verification

Focused verification was run after implementation:

- `npx prettier --write -- docs/adr/0003-database-portability-strategy.md progress/session-025-database-portability-foundation.md PLAN.md package.json`
- `bash scripts/check-db-portability-policy.sh`
- `bash scripts/check-db-portability-policy.test.sh`
- `shellcheck -x scripts/check-db-portability-policy.sh scripts/check-db-portability-policy.test.sh`
- `make test-db-portability-policy`
- `bash scripts/makefile.test.sh`
- `bash scripts/lint-shell-files.sh scripts/check-db-portability-policy.sh scripts/check-db-portability-policy.test.sh`
- `bash scripts/preflight-agent-contracts.test.sh`
- `make check-runtime-contracts-early`
- `make check-agent-workflow-preflights`

`make agent-workflow-checks` was also run. It reached the backend test sweep
and then failed in the pre-existing supervisor image tag consistency contract:
`docker/docker-compose.dependencies.yml` and `docker/docker-compose.yml` pin
Calibre/Ollama tags newer than the canonical constants in
`internal/supervisor/dockerspecs.go`. That surface is outside this session's
ownership and was not changed.
