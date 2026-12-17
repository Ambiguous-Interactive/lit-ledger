# Skill: Single CI Gate (CI Success)

<!-- trigger: ci gate, ci-success, alls-green, required status check, branch protection, ruleset, matrix check, aggregation job, edited event, false green, ruleset drift | The single CI Success gate is the only required status check; every ci.yml job must be wired into its needs | Core -->

**Trigger**: Editing `.github/workflows/ci.yml`, adding or removing a CI
job, or changing the repo's required status checks / branch protection.

---

## When to Use

- Adding, removing, or renaming any job in `.github/workflows/ci.yml`
- Changing what merges into `main` require (required status checks,
  branch protection, rulesets)
- Editing `.github/rulesets/main.json` or the `ci-success` gate job
- Triaging a PR stuck in "Expected — waiting for status to be reported"

## When NOT to Use

- Adding/relaxing a specific linter inside a job — see
  [static-analysis-gates](./static-analysis-gates.md).
- General pre-commit/pre-push gate policy — see
  [mandatory-gates](./mandatory-gates.md).

---

## The convention

`ci-success` (published `name:` `CI Success`) is the ONE aggregation gate
for the whole repo. It:

- `needs:` EVERY other job in `ci.yml` (and nothing else, and never
  itself).
- Runs under `if: ${{ always() }}` (exactly that — nothing more) so it
  executes and turns RED via alls-green even when an upstream job fails.
  Without `always()` a failed dependency would auto-skip the gate, and a
  skipped required check counts as PASSING (false green).
- Has exactly ONE step that uses `re-actors/alls-green@release/v1` with
  `jobs: ${{ toJSON(needs) }}`. That action fails unless every needed job
  succeeded ('skipped'/'cancelled'/'failure' all FAIL it), so the gate is
  red whenever any CI job is red or skipped.

It is the only required status check in branch protection. Before merging,
confirm an explicit `success` conclusion on the current PR revision. Once the
remaining [pre-merge gates](./mandatory-gates.md#tier-3-full-verify--pre-merge)
pass, merge under the standing authorization.

## The false-green-on-edit rule (DO NOT VIOLATE)

GitHub semantics that make this load-bearing:

- A job SKIPPED via a job-level `if:` produces a check run with
  conclusion `skipped`, which SATISFIES a required check (it counts as
  passing). (A whole-workflow skip via `on.paths`/`on.branches` creates
  NO check run and instead hangs the PR in "Expected — waiting".)
- For one commit SHA, the LATEST run of a given check-name wins; a later
  `skipped` overrides an earlier `failure`/`success`.

Therefore the required gate (and every job feeding it):

1. MUST NEVER trigger on `pull_request: edited`. `on.pull_request.types`
   is `[opened, synchronize, reopened, ready_for_review]` — no `edited`.
   A trivial title/body edit (cursor[bot]/Copilot/humans do this
   constantly) must not be able to start, let alone skip, the gate.
2. MUST NEVER carry a job-level `if:` that depends on PR metadata.
   Diagnostics jobs may check cancellation to stop superseded work. The old
   bug combined `always()` with an
   edited/`github.event.changes.base`/`github.event.action` guard; on a
   trivial edit that expression was false, so `always() && false` skipped
   the whole workflow INCLUDING the gate, emitting `CI Success [skipped]`
   = pass and laundering a real failing/pending gate into a FALSE GREEN.
   `scripts/check-ci-workflow-guards.mjs` now REJECTS any job `if` that
   references `github.event.action`, `'edited'`, or `github.event.changes`.
3. The base-branch-retarget edge case (changing a PR's base) now simply
   does not re-run CI on the `edited` activity. That degrades to "blocked
   until the next push" (safe) instead of the false-green — which is the
   correct trade: a stale-but-blocked gate never lets bad code merge.

`concurrency.cancel-in-progress` is the literal `true`: PR runs key on
the PR number, push on `github.ref`, merge_group on its unique queued
ref, so those keyspaces are disjoint and `true` never cross-cancels PR vs
push vs merge-queue runs.

The Windows ARM64 workspace fixture and PowerShell tests start alongside
independent lint and test jobs. All start as
soon as runners are available. Binary builds and Playwright consume the
same frontend artifact. Each producer and consumer is a direct dependency
of `CI Success`, so a failed producer also blocks the merge. Every job
declares `timeout-minutes` to bound hangs.

Reasons for requiring a single aggregation gate include the following.

- Matrix legs publish dynamic check names. The backend matrix includes
  OS and shard, while the binary matrix includes target, OS and architecture.
  GitHub branch protection needs a stable check name. If an axis changes,
  the aggregate check continues to cover every leg.
- Path-filtered separate workflows (jobs that only run when certain paths
  change) cannot be required directly: on a PR that doesn't touch those
  paths the check never reports, and GitHub hangs the PR in
  "Expected — waiting for status to be reported" forever.

Requiring only `CI Success` sidesteps both: it always runs and rolls up
every job's result into one stable, required context.

## Platform test scope

`test-backend` and `test-frontend` take their matrix from the
`platform-scope` job through
`fromJSON(needs.platform-scope.outputs.<suite>-matrix)`. The Ubuntu leg
runs on every event. `scripts/ci-platform-scope.mjs` adds the macOS and
Windows legs when the change touches a file that suite compiles, reads or
runs. A skip would count as passing, so a matrix is never empty and no job
is skipped. When the selector fails, both test jobs are skipped and
`CI Success` turns red.

The same selector sizes the Windows ARM64 dev-script lane
(`dev-windows-matrix`) and the release snapshot with its Windows ARM64
smoke (`release-matrix`). An unselected lane never loses its job: the
matrix carries a placeholder leg on `ubuntu-slim` — a 1-core container
runner billed at $0.002/min against $0.006–0.01 for the paid legs — that
runs one echo step instead of the real work. Every job always starts and
reports a verdict, which is what keeps the gate strict (no
`allowed-skips`): a selected leg that fails still turns `CI Success` red.
The two release jobs share one selection because the smoke job downloads
the archive the snapshot builds in the same run.

- **Pull requests** diff the test merge commit against its base parent.
- **Pushes** diff against the last commit whose CI push run succeeded.
  When that commit is unknown, every leg runs.
- **Merge groups**, unknown events and unknown change lists run every leg.
- **`ci.yml`** counts for a suite unless every change is inside other
  jobs. A suite job that needs more than `platform-scope` always counts.

The input sets come from strace captures of the Linux suites, and from
reading the scripts each selected job executes (the dev.ps1 tests run
against fake go/npm, and a Go-only change cannot break packaging because
the build job cross-compiles five targets every event). When a job starts
reading a file outside the sets, add the file to the selector and a case
to `scripts/ci-platform-scope.test.mjs`. The capture command is in
`progress/session-347-ci-platform-scope.md`. The guard pins the matrix
expressions, the selector job's steps and outputs, the four-leg test
inventory, the placeholder-leg steps, and the leg conditions.

## Adding or changing a CI job

ANY new job added to `ci.yml` MUST also be added to `ci-success.needs`.
This is not optional — `scripts/check-ci-workflow-guards.mjs`
(`validateGateJob`) FAILS the build if the gate's `needs` is not exactly
the set of every other job id. The guard runs three ways:

- directly: `node scripts/check-ci-workflow-guards.mjs`
- via make: the `test-ci-workflow-guards` target
- in CI: the `dev-script-reliability` job (itself one of the gated jobs)

Never neuter the gate. The guard also rejects all of these on the
`ci-success` job or its step:

- `allowed-failures` / `allowed-skips` (or any `with:` key other than
  `jobs`) — these let jobs fail or skip without failing the gate
- `continue-on-error: true`
- a step-level `if:` — it could skip the alls-green verification while the
  job still reports success

Live drift detection runs in `.github/workflows/ruleset-drift.yml`, NOT
in the PR gate. It runs `scripts/check-live-required-check.mjs` (read-only)
against GitHub's live rulesets and active branch rules on push to `main`,
on a daily schedule (06:00 UTC, deliberately offset from
`dep-image-pull.yml`'s 04:00 UTC), and on manual dispatch. This catches
the operational failure mode where the committed ruleset is correct but has
not been applied to GitHub yet: the scheduled/push run goes red instead of
silently allowing un-gated merges.

WHY it is NOT a `ci-success` need: a PR's `GITHUB_TOKEN` (and especially a
FORK PR's token) is read-only and scoped to the fork, not the base repo,
so it cannot reliably read base-repo rulesets — the live check failed on
every fork PR and flaked on same-repo PRs (low-priv tokens get empty/
filtered ruleset data). Because it was in `ci-success.needs`, it reddened
the real gate, which the old `edited`-skip then laundered to green. Moving
it to a non-fork (push/schedule) context fixes both: the base-repo token
can actually read rulesets, and a PR can never go red/green for a token
artifact. `scripts/check-ci-workflow-guards.mjs` now BANS a
`live-required-check` job in `ci.yml` so it cannot creep back into the PR
gate. Classic branch-protection audits remain in
`scripts/apply-rulesets.sh` because that endpoint needs admin access.

## Required check is code

`.github/rulesets/main.json` is the source of truth for branch
protection. It declares EXACTLY ONE required status check whose
`context` is `CI Success`, with `enforcement: active` targeting
`refs/heads/main`. Apply it to GitHub with `scripts/apply-rulesets.sh`
(needs an admin-capable token; a maintainer one-time / on-change action,
NOT run in CI — CI has no admin credential and must not mutate branch
protection).

`apply-rulesets.sh` AUTO-DETECTS the target repo from the current `gh`
repo (the clone's remote + any `gh repo set-default`); there is no
hardcoded default, so a fork/clone never mutates an upstream repo by
accident. Override with `REPO=owner/name`. Detection is fail-closed: if
it cannot resolve a valid `owner/name` it refuses to run. After a successful
create/update, the script audits live classic branch protection and other
rulesets for stale or duplicate required checks, and exits nonzero until the
live required-check configuration is clean.

`scripts/ruleset-contracts.test.sh` pins the ruleset's single required
check name to the gate job's `name:` in `ci.yml` (parsed from YAML) and
asserts the count is exactly one. If the gate is renamed, or a
flaky/matrix check is re-added to the ruleset, this contract fails in CI
before the drift reaches `main`.

Ruleset JSON parsing is centralized in
`scripts/lib/ruleset-status-checks.sh`. The parser treats malformed
`required_status_checks` rules (missing `parameters`, missing
`required_status_checks`, missing/non-string `context`) as hard failures
instead of letting `jq` abort with raw output. `apply-rulesets.sh` also
fails closed before any GitHub mutation unless the committed ruleset has
exactly one non-empty required context.

- Applying the ruleset does NOT remove pre-existing classic or other
  required checks. Remove a stale "LLM Instructions Lint" (or any
  non-`CI Success`) required check or PRs will hang in
  "Expected — waiting"; `apply-rulesets.sh` audits and warns about these.
  The audit inspects BOTH the legacy `contexts` array and the modern
  app-scoped `checks` required checks (GitHub is deprecating `contexts`
  in favor of `checks`), so an app-registered stale check is not missed.

## Advisory (non-gating) checks

These run but are intentionally NOT required status checks, so they never
block a merge on their own:

- **Cursor Bugbot** — external review app; advisory only.
- **`dep-image-pull.yml` Docker Hub probe** — path-scoped (only on
  `docker/**` and related paths) and scheduled nightly; a path-filtered
  check can never be safely required (see above).
- **`ruleset-drift.yml` live required-check verifier** — runs on push to
  `main` + daily schedule + manual dispatch in a non-fork context so the
  base-repo token can read live rulesets; intentionally OUT of the PR
  gate (a PR/fork token cannot reliably read rulesets).
- **Dependabot Auto-Merge** (`dependabot-auto-merge.yml`) — automation,
  not a quality gate.

---

## Related Skills

- [mandatory-gates](./mandatory-gates.md) — the tiered pre-commit /
  pre-push / pre-merge gate policy this CI gate enforces.
- [static-analysis-gates](./static-analysis-gates.md) — the linters that
  run inside the gated CI jobs.
- [red-team-review](./red-team-review.md) — adversarial review for changes
  that touch the gate or branch protection.
