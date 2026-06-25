# Session 094 - Design-System Source And AWS Plan Contracts

## Summary

Completed the Phase 6.5 decision on the long-term role of `design-system/` and
hardened the Phase 10 AWS production skeleton plan so cost, architecture, and
CI/preflight contracts match the intended low-cost bootstrap.

This session fully completes one PLAN item. The AWS production skeleton remains
future implementation work; this session made its PLAN text and guardrails
specific enough to prevent false-green drift back toward an ALB/ECS/NAT style
stack or an unbounded cost target.

## PLAN items completed

Phase 6.5 - Product UX And Design System Foundation:

- [x] Decide the long-term role of `design-system/`: canonical reference,
      exploratory prototype, or generator input.

One PLAN item was fully completed this session.

## What changed

### Design-system source of truth

- `.llm/design-system.md` now states that the production design-system sources
  of truth are `.llm/design-system.md`, `web/src/index.css`,
  `web/src/components/ui/`, and `apps/mobile/src/theme/`.
- `design-system/` is documented as a checked-in reference artifact only, not a
  runtime dependency and not a generator input.
- Added `docs/adr/0004-design-system-source-of-truth.md` to capture the
  decision, consequences, and future promotion requirements.
- `scripts/check-design-system-contracts.mjs` now scans production JS/TS roots
  and rejects imports from `design-system/`, including:
  - ESM imports and re-exports.
  - dynamic `import()`.
  - direct `require(...)`.
  - TypeScript `import X = require(...)`.
- The design-system contract runs from `lint-frontend` in CI and from local
  preflight dispatch when production web/app/package source files change.

### AWS low-cost PLAN contract

- Reframed Phase 10 as a right-sized `us-west-1` production bootstrap:
  EC2 `t4g.micro`, private RDS PostgreSQL `db.t4g.micro`, S3, Caddy, SSM,
  GitHub OIDC, ECR, and Terraform under `infra/aws-lowcost`.
- Replaced the old default ALB/ECS/staging shape with an explicit low-cost
  bill of materials and checked `$34.73/month` estimate.
- Kept strict `<$30/month` as experimental until it passes the same runtime
  validation as the default profile.
- Added explicit exclusions for NAT Gateway, ALB, ECS/Fargate, Multi-AZ RDS,
  public RDS, permanent staging, always-on observability stacks, and other
  scale-up/HA costs.
- Added production readiness requirements for `DB_DIALECT=postgres`,
  `DATABASE_URL`, dialect-aware DB open/migrations, SQLite backup replacement
  under Postgres, DB-backed deploy leases, bounded host-local state, and
  backup/restore limits.
- Added CPU-credit caveats and alarms for EC2 T4g Unlimited and RDS T4g/T3
  overage risk.
- Added `scripts/check-plan-aws-lowcost.mjs` plus red-green tests for:
  bill-of-material drift, unexpected rows, missing low-cost path, old ECS/ALB
  defaults, missing Postgres readiness, missing CPU-credit caveats, and locked
  decision masking.
- Wired the AWS PLAN contract into Makefile, package scripts, local preflight
  dispatch, and CI workflow guard tests.

### Changelog

- Added an `[Unreleased]` changelog entry for the prior branch-range
  user-visible observability chart palette and warning-contrast changes.

## Red / Green

- Red: added a production-source fixture importing
  `../../design-system/shells.jsx`; the contract initially allowed it.
- Green: production roots now reject design-system imports and the fixture
  passes.
- Red: added a TypeScript import-equals fixture using
  `import X = require("../../design-system/...")`; the contract initially
  allowed it.
- Green: `TSImportEqualsDeclaration` now feeds the same design-system import
  predicate.
- Red: added AWS PLAN tests for bill-of-material drift, unexpected rows,
  ECS/Fargate default runtime language, missing CPU-credit caveats, and generic
  Terraform text without `infra/aws-lowcost`.
- Green: Phase 10 PLAN text and the checker now enforce the low-cost shape.
- Red: CI workflow guard mutations could remove or weaken the AWS PLAN steps.
- Green: workflow guard tests now require the strict PLAN checker/test steps
  and reject any `continue-on-error` key on the PLAN job or low-cost AWS steps,
  including expression-valued forms.
- Red: critical CI contract steps could still be skipped with a step-level
  `if`, made advisory with `continue-on-error`, or wrapped in a multi-line run
  block where the expected command was present but unreachable.
- Green: strict run-step validation now rejects any `if` key, any
  `continue-on-error` key, and any run body that is not exactly the expected
  command for frontend design-system contract steps and PLAN low-cost AWS
  contract steps.

## Adversarial review loop

- Initial explorer review recommended using the Phase 6.5 design-system role
  decision and Phase 10 AWS contract hardening as the highest-priority
  actionable slice.
- First adversarial reviewer found no-ship issues in the AWS PLAN checker:
  unexpected BOM rows were ignored, ECS/Fargate exclusion checks were too
  narrow, the contract was not wired into the local full agent gate, CPU-credit
  overage caveats were missing, and CI labels/comments were stale.
- Fixes added strict BOM parsing, better forbidden-default detection,
  Makefile/package/preflight/CI wiring, CPU-credit text and tests, and updated
  CI labels.
- Second adversarial reviewer found no-ship issues in production design-system
  import enforcement, AWS CI protection, and the Terraform path contract.
- Fixes added production-root scanning, lint-frontend CI wiring, workflow guard
  protection for the design-system contract, stricter `infra/aws-lowcost`
  checks, and related tests.
- Third adversarial reviewer found no-ship gaps for step/job
  `continue-on-error` and TypeScript import-equals syntax.
- Fixes rejected any advisory `continue-on-error` key on the PLAN job/steps and
  added TypeScript import-equals handling.
- Final reviewer confirmed the TypeScript import-equals issue was closed and
  found one remaining expression-valued `continue-on-error` bypass.
- Fix rejected any `continue-on-error` key regardless of value, including
  `${{ true }}`, `${{ always() }}`, string, boolean, and explicit false forms.
- Follow-up reviewer found step-level `if` bypasses on PLAN low-cost AWS steps
  and `if`/`continue-on-error` bypasses on the frontend design-system contract
  step.
- Fix introduced strict critical run-step validation for required frontend lint
  contract steps and PLAN low-cost AWS steps.
- Follow-up reviewer found a remaining unreachable-command false green where a
  multi-line run block contained the expected command after an earlier `exit 0`.
- Fix made strict critical steps require the trimmed run body to be exactly the
  expected command.
- Final reviewer: SHIP. Direct mutations for `if`, `continue-on-error`, and
  unreachable multi-line commands now fail for PLAN low-cost AWS steps and the
  frontend design-system contract step.

## Verification

- `node scripts/check-design-system-contracts.mjs` - passed.
- `node --test scripts/check-design-system-contracts.test.mjs` - passed.
- `npm run check:plan-aws-lowcost` - passed.
- `npm run test:plan-aws-lowcost` - passed.
- `npm run check:plan-checkboxes` - passed.
- `node scripts/check-ci-workflow-guards.mjs` - passed.
- `node --test scripts/check-ci-workflow-guards.test.mjs` - passed.
- `bash scripts/preflight-agent-contracts.test.sh` - passed.
- `make test-workflow-contracts` - passed.
- `make lint-workflows` - passed.
- `npx prettier --check -- scripts/check-ci-workflow-guards.mjs scripts/check-ci-workflow-guards.test.mjs progress/session-094-design-system-source-and-aws-plan-contracts.md`
  - passed.
- `git diff --check` - passed.
- `make check-agent-workflow-preflights` - passed after final reviewer
  consensus. The target still printed existing warning-only LLM file size
  critical notices; exit code was 0.
- `bash scripts/check-changelog.sh --working-tree` - passed.
- `make agent-workflow-checks` - ran through the embedded preflight/runtime
  checks and then failed at `make changelog-check` for the same branch-range
  reason below.
- `make changelog-check` - still fails in branch-range mode until the working
  tree `CHANGELOG.md` entry is committed into `HEAD`; the changelog content is
  present in this session's diff.

## Remaining work

- Continue migrating high-value web surfaces to shared primitives.
- Define reader-facing mobile/web screen patterns.
- Add critical-route desktop/mobile visual-regression coverage.
- Implement the Phase 10 AWS infrastructure/runtime work now that the plan and
  contract are specific.
