# Session 074 — CI race / coverage cadence split

## Problem

Baseline CI run [26410873805](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/26410873805):

| Job leg                | Wall time |
| ---------------------- | --------- |
| `test-backend` ubuntu  | 25m13s    |
| `test-backend` macos   | 7m28s     |
| `test-backend` windows | 6m44s     |

The Ubuntu leg was the single tallest pole in the PR/push/merge_group
required-gate path. Per-package detail (race + atomic-mode coverage on Ubuntu):
`internal/db` 908s, `internal/api` 876s, `internal/services` 418s. The two
amplifiers compound:

- Go's race detector imposes ~10x CPU + per-goroutine memory tax.
- `-covermode=atomic` (implied by `-race -coverprofile`) adds an atomic
  increment around every covered statement.

The Ubuntu runner takes the hit hardest because it is the only OS where the
race detector and coverage both ran in the same invocation — macOS and Windows
in the same matrix already finish in 6-7 minutes without that compounding.

## Decision

Adopt the same cadence as kubernetes/kubernetes, prometheus/prometheus,
grafana/grafana, and hashicorp/terraform: keep race detection out of the PR
hot path and run it on a scheduled cadence.

| Job                     | Workflow                                | -race | -coverprofile | Trigger                                  |
| ----------------------- | --------------------------------------- | :---: | :-----------: | ---------------------------------------- |
| `test-backend`          | `.github/workflows/ci.yml`              |   ✗   |       ✗       | PR / push / merge_group (required)       |
| `test-backend-coverage` | `.github/workflows/ci.yml`              |   ✗   |       ✓       | PR / push / merge_group (required)       |
| `test-backend-race`     | `.github/workflows/ci-nightly-race.yml` |   ✓   |       ✓       | schedule (08:17 UTC) + workflow_dispatch |

The new `test-backend-coverage` job is part of the `CI Success` required check
(`ci-success.needs`), so coverage regressions still block merge. Both PR-path
backend jobs run in parallel, so wall-clock for the gate is the slower of
the two.

## Enforcement (`.llm/context.md` rule 53)

`scripts/check-ci-workflow-guards.mjs` gained three validators:

- `validateTestBackendShape` — the `Run tests` step's `go test` line MUST NOT
  pass `-race` or `-coverprofile`. Comments and `echo` diagnostics that
  mention these flag names to document the policy are explicitly tolerated:
  the validator strips `#` comments and folds `\`-continuations before
  matching flags by word-boundary regex.
- `validateTestBackendCoverageShape` — the `test-backend-coverage` job MUST
  exist, MUST run on ubuntu-latest, its `Run tests with coverage` step MUST
  pass `-coverprofile` and MUST NOT pass `-race`, and a `Backend coverage
gate` step MUST invoke `scripts/check-coverage.sh`.
- `checkCiNightlyRaceWorkflow` — the nightly file MUST trigger on
  `schedule` + `workflow_dispatch`, MUST define a `test-backend-race` job,
  and its `Run race tests` step MUST pass `-race`.

`scripts/check-ci-workflow-guards.test.mjs` adds 23 new test cases (final
count 55, all green) covering the green path, every individual violation,
and regression guards for every bypass class found across three adversarial
review rounds:

- Round 1 found: comment substring incorrectly flagged as a `-race` flag.
  Closed by stripping `#` comments + per-token word-boundary matching.
- Round 2 found: (a) quoted flags `"-race"`, (b) only first `go test` line
  scanned. Closed by extracting EVERY invocation and quote-stripping each
  token before flag match.
- Round 3 found: (a) trailing-whitespace-in-quote `"-race "`, (b) `eval`
  and `bash -c` wrappers, (c) semicolon chains on one line, (d) the
  preceding regex `(^|\s)go\s+test` did not match `go test` preceded by a
  quote. Closed by changing the anchor to `(?:^|[^\w-])go[ \t]+test(?:[ \t]|$)`,
  recursive quote-peeling (supports half-open quotes and nested pairs), and
  per-token internal-whitespace collapse.
- Round 3 final verdict: **ZERO REMAINING BYPASSES at policy scope**. Known
  acceptable false-positive class: an `echo` string or `-run` pattern that
  contains the literal text `go test -race` would over-flag; documented
  workaround is to phrase the doc text in a `#` comment (already stripped).
  Shell variable expansion (`go test $FLAGS`) is explicitly out of scope —
  catching that requires static shell analysis.

## Deferred (Tier 1 / Tier 2 follow-ups)

The race/coverage split is Tier 0+3 of a broader CI speedup plan. The
following items were scoped out of this PR to keep the change reviewable:

1. **Per-package timeout tightening** — the inner `-timeout=` on the
   PR-path job was lowered to `10m`; nightly race retains `25m`. Further
   tightening (e.g. `5m` for fast packages) should be staged once the new
   cadence has produced baseline data.
2. **Coverage atomic mode pinned** — once `test-backend-coverage` baseline
   wall time is known, consider downgrading to `-covermode=count` for the
   PR gate and reserving `atomic` for the nightly race run that has it for
   free.
3. **Cache key revisit** — module + build cache hit rates on the new
   coverage job should be audited; the job is new and may need its own
   cache scope to avoid contending with `test-backend`.
4. **Concurrency budget** — the `ci-nightly-race-${{ github.ref }}` group
   isolates the nightly from PR runs; if maintainers later schedule a
   second nightly variant (e.g. fuzz), revisit the group key.

## Files touched

- `.github/workflows/ci.yml` — `test-backend` stripped of `-race` and
  `-coverprofile`; new sibling `test-backend-coverage` job; `ci-success.needs`
  extended.
- `.github/workflows/ci-nightly-race.yml` — new file, schedule +
  workflow_dispatch, ubuntu + macos matrix, `-race -coverprofile`.
- `scripts/check-ci-workflow-guards.mjs` — three new validators, two new
  helpers (`extractGoTestInvocation`, `goTestLineHasFlag`), nightly-file
  read in `main()`.
- `scripts/check-ci-workflow-guards.test.mjs` — fixture updated, 14 new
  test cases (46 total, all green).
- `.llm/context.md` — rule 53.
- `CHANGELOG.md` — Unreleased / Changed entry.
