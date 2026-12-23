---
name: "ci-single-gate-rulesets"
description: "CI gate enforcement and ruleset-as-code: check-ci-workflow-guards.mjs validateGateJob needs-exactness plus banned gate constructs, why ruleset-drift.yml lives outside the PR gate (fork token scoping), .github/rulesets/main.json as the single required check applied via fail-closed apply-rulesets.sh, ruleset-contracts.test.sh name pinning, centralized ruleset parsing, stale-check audits, and the advisory non-gating checks list. Use when changing the gate job, required checks, or branch protection automation."
metadata:
  trigger: "check-ci-workflow-guards, validateGateJob, allowed-skips, continue-on-error, ruleset drift, apply-rulesets, ruleset-contracts, required_status_checks, CI Success context, advisory checks, dependabot auto-merge"
  category: "core"
---

# Skill: Single CI Gate — Guards & Rulesets

Child of [ci-single-gate](../ci-single-gate/SKILL.md); the gate convention lives in
the parent.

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
  check can never be safely required (see
  [ci-single-gate-false-green](../ci-single-gate-false-green/SKILL.md)).
- **`ruleset-drift.yml` live required-check verifier** — runs on push to
  `main` + daily schedule + manual dispatch in a non-fork context so the
  base-repo token can read live rulesets; intentionally OUT of the PR
  gate (a PR/fork token cannot reliably read rulesets).
- **Dependabot Auto-Merge** (`dependabot-auto-merge.yml`) — automation,
  not a quality gate.

## Related Skills

- [ci-single-gate](../ci-single-gate/SKILL.md) — parent skill: the gate convention.
- [ci-single-gate-false-green](../ci-single-gate-false-green/SKILL.md) — the
  false-green rules the guard script enforces.
- [dep-image-pinning](../dep-image-pinning/SKILL.md) — the nightly probe's
  image-tag contract.
