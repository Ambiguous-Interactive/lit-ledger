# Session 186: Reader-Facing Pattern Contract

## Scope

- Completed the Phase 6.5 reader-facing mobile/web screen pattern definition
  item.
- Kept Phase 6.6 production screen migration and mobile patron parity
  implementation open.

## Changes

- Added canonical reader-facing patterns to `.llm/design-system.md` for catalog
  browse/search, book detail, checkout/request/hold, shelf/progress, loans,
  notifications, and settings/profile.
- Extended `scripts/check-design-system-contracts.mjs` so design-system docs
  must retain the reader-facing pattern section and every named flow.
- Added a negative contract test for missing reader-pattern documentation.
- Updated `PLAN.md` to mark the pattern-definition item complete without
  checking the still-open implementation items.
- Fixed a shuffled `internal/services` test fragility surfaced by the full gate:
  `TestSourceScheduler_HonorsRateLimited` now drives `runTick` synchronously
  before asserting `pausedUntil` and the in-window cooldown skip.
- Tightened the reader-pattern contract after adversarial review so it parses an
  actual fenced-code-aware markdown section and requires labeled bullets with
  substantive guidance.
- Tightened the source-scheduler rate-limit test after adversarial review so it
  drives `runTick` synchronously and proves the in-window cooldown skip branch
  actually executes without invoking `Sync`.

## Red-Green

- Red: design-system contract fixture with the reader pattern heading removed
  fails with a targeted diagnostic.
- Green: canonical docs and valid fixtures include the required section and
  flows.

## Verification

- `npx prettier --write -- .llm/design-system.md PLAN.md progress/session-186-reader-facing-pattern-contract.md scripts/check-design-system-contracts.mjs scripts/check-design-system-contracts.test.mjs`
  passed.
- `node --test scripts/check-design-system-contracts.test.mjs` passed.
- `make lint-design-system-contracts` passed.
- `npm run check:plan-checkboxes` passed.
- `make lint-skill-sizes` passed.
- `npm run preflight:all-early` passed.
- Initial `make agent-workflow-checks` run exposed a shuffled scheduler test
  failure in `internal/services`; fixed the rate-limit test to drive the tick
  synchronously.
- `go test -timeout=2m -shuffle=1782797725486170744 -count=1 -tags fts5 ./internal/services -run TestSourceScheduler_HonorsRateLimited -v`
  passed.
- `go test -timeout=5m -shuffle=1782797725486170744 -count=1 -tags fts5 ./internal/services -run 'TestSourceScheduler' -v`
  passed.
- `go test -timeout=10m -shuffle=on -count=1 -tags fts5 ./internal/services`
  passed.
- Adversarial sub-agent found the first reader-pattern contract was too
  phrase-based and the cooldown skip assertion did not prove the second tick ran;
  both issues were fixed.
- `node --test scripts/check-design-system-contracts.test.mjs` passed after the
  adversarial fixes.
- `make lint-design-system-contracts` passed after the adversarial fixes.
- `go test -timeout=10m -shuffle=on -count=1 -tags fts5 ./internal/services`
  passed after the adversarial fixes.
- Final `npm run preflight:all-early` passed after the adversarial fixes.
- Final `make agent-workflow-checks` passed after the adversarial fixes.
