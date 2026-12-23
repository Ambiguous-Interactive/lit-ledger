---
name: "ci-single-gate-false-green"
description: "Why CI Success can never trust a skipped check: GitHub skipped-counts-as-passing and latest-run-wins semantics, the pull_request edited false-green hole and its history, the never-violate rules (no edited triggers, no PR-metadata job ifs, no base-retarget CI), disjoint concurrency keyspaces, and the rationale for requiring one stable aggregation gate instead of matrix or path-filtered checks. Use when editing ci.yml triggers, job-level ifs, or required check policy."
metadata:
  trigger: "false green, skipped check, pull_request edited, github.event.action, concurrency cancel-in-progress, base retarget, matrix check names, path-filtered workflow, waiting for status"
  category: "core"
---

# Skill: Single CI Gate — False-Green Rules

Child of [ci-single-gate](SKILL.md); the gate convention itself
lives in the parent.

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

## Related Skills

- [ci-single-gate](SKILL.md) — parent skill: the gate convention.
- [ci-single-gate-rulesets](../ci-single-gate-rulesets/SKILL.md) — the guard
  script that enforces these rules mechanically.
- [red-team-review](../red-team-review/SKILL.md) — adversarial review for
  changes that touch the gate or branch protection.
