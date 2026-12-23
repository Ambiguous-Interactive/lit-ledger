---
name: "ci-single-gate"
description: "The single CI Success gate is the only required status check; every ci.yml job must be wired into its needs"
metadata:
  trigger: "ci gate, ci-success, alls-green, required status check, branch protection, ruleset, matrix check, aggregation job, edited event, false green, ruleset drift"
  category: "core"
---

# Skill: Single CI Gate (CI Success)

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
  [static-analysis-gates](../static-analysis-gates/SKILL.md).
- General pre-commit/pre-push gate policy — see
  [mandatory-gates](../mandatory-gates/SKILL.md).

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
remaining [pre-merge gates](../mandatory-gates/SKILL.md#tier-3-full-verify--pre-merge)
pass, merge under the standing authorization.

The GitHub semantics that make this load-bearing (skipped checks count as
passing, latest-run-wins, and the `pull_request: edited` false-green hole),
the never-violate rules derived from them, and the reasons a single
aggregation gate is required at all live in
[ci-single-gate-false-green](../ci-single-gate-false-green/SKILL.md).

How `platform-scope` sizes the backend/frontend/Windows/release matrices and
why a skip can never be silent lives in
[ci-single-gate-platform-scope](../ci-single-gate-platform-scope/SKILL.md).

The `check-ci-workflow-guards.mjs` enforcement, ruleset-as-code contract,
`apply-rulesets.sh` fail-closed semantics, live drift detection, and the
advisory (non-gating) checks live in
[ci-single-gate-rulesets](../ci-single-gate-rulesets/SKILL.md).

## Children

| Child                                                                      | Covers                                                                                                 |
| -------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| [ci-single-gate-false-green](../ci-single-gate-false-green/SKILL.md)       | Skipped-check semantics, the edited-event false-green hole, never-violate rules, single-gate rationale |
| [ci-single-gate-platform-scope](../ci-single-gate-platform-scope/SKILL.md) | Matrix selection via `platform-scope`, placeholder legs, per-event diff inputs                         |
| [ci-single-gate-rulesets](../ci-single-gate-rulesets/SKILL.md)             | Guard script enforcement, ruleset-as-code, apply-rulesets.sh, drift detection, advisory checks         |

---

## Related Skills

- [mandatory-gates](../mandatory-gates/SKILL.md) — the tiered pre-commit /
  pre-push / pre-merge gate policy this CI gate enforces.
- [static-analysis-gates](../static-analysis-gates/SKILL.md) — the linters that
  run inside the gated CI jobs.
- [red-team-review](../red-team-review/SKILL.md) — adversarial review for changes
  that touch the gate or branch protection.
