# Session 350 · CI1b: select the Windows ARM64 lanes and release snapshots by their inputs

Item: CI1b (#417), split from CI1 (#314). Tracker: #360. Main at
`b419d3d1` was green; the workflow reached `CI Success` with all checks
passing before the branch.

## What changed

`scripts/ci-platform-scope.mjs` now sizes four matrices. Besides the
backend and frontend test matrices, it emits:

- `dev-windows-matrix` — the `windows-11-arm` leg of
  `dev-script-reliability-windows` when a change touches the lane's
  inputs (`scripts/dev.ps1`, `scripts/dev.ps1.test.ps1`,
  `scripts/test-windows-workspace-recovery.ps1`,
  `scripts/clean-node-modules.ps1`,
  `.github/actions/setup-npm/action.yml`, shared selector inputs).
- `release-matrix` — the `ubuntu-latest` leg of `release-snapshot` and
  the `windows-11-arm` leg of `smoke-windows-arm64` when a change
  touches packaging inputs (`.goreleaser.yml`,
  `scripts/verify-windows-release-archives.sh`,
  `scripts/smoke-release-binary.ps1`,
  `scripts/smoke-release-binary.test.ps1`,
  `.github/actions/download-frontend-assets/action.yml`). A Go-only
  change selects neither: the `build` job already cross-compiles five
  targets on every event, so packaging is the snapshot's unique surface
  (#314: "build routine release snapshots on packaging changes"). Both
  release jobs share one selection because the smoke job downloads the
  archive the snapshot builds in the same run — by its per-attempt
  artifact name, which replaces the old `windows-artifact-id` plumbing.

An unselected lane never loses its job. The matrix carries a placeholder
leg on `ubuntu-slim` — GitHub's new 1-core Linux container runner,
billed at $0.002/min against $0.006/min for `ubuntu-latest` and
$0.010/min for `windows-11-arm` — that runs one echo step instead of the
real work. Every job still starts and reports a verdict, so
`ci-success` stays strict (no `allowed-skips`, which
`scripts/check-ci-workflow-guards.mjs` rejects) and a selected leg that
fails still turns `CI Success` red. `platform-scope` and `ci-success`
themselves moved to `ubuntu-slim` (9–12s and 4s jobs that run on every
event). The release build stays on `ubuntu-latest`: it took 71–456s on a
2-core VM, and the slim tier's 1 CPU and 15-minute job cap make it
unsuitable. `ubuntu-slim` runners are free for public repositories, so
the placeholder cost also disappears at the O7 cutover.

Rule 55 was revised in `.llm/context.md`; `.llm/skills/ci-single-gate.md`
and `.llm/skills/dev-launcher-contracts.md` describe the selection. The
guard (`check-ci-workflow-guards.mjs`) pins the new matrix expressions,
the selector outputs, the placeholder steps, and the leg conditions
(`if: ${{ matrix.os == 'windows-11-arm' }}` and the release/smoke
equivalents); `pwsh-wrapper-contract.test.sh` checks the lane shape and
that the selector pins `windows-11-arm` and `ubuntu-slim`.

## Evidence

Baseline (issue #417, 2026-11-06..12-06 @ b04fd29): 676 Windows ARM
minutes on the dev lane ($6.76), 149 on the smoke ($1.49), and 376 Linux
minutes on the snapshot ($2.26) — $10.51 per 30 days.

Measured per-run durations on recent main runs (run ids 49441818708,
49440545923, 49043751654, 47985014141, 47974007345, 47617350674): dev
lane 29–50s, snapshot 71–456s, smoke 17–23s, Platform Test Scope 8–12s,
CI Success 4s. GitHub bills per started minute, so an unselected event
pays $0.006 for the three slim placeholders instead of $0.04–$0.14 for
the three real legs.

Replay of the selector over the 144 changes landed on main between
2026-11-15 and 2026-12-15 (diffed parent-to-child, with `ci.yml` treated
conservatively as a fail-open selector of every lane): the dev lane is
selected by 33 changes (22.9%) and the release lanes by 32 (22.2%). The
real selector narrows `ci.yml` edits to the changed job blocks, so these
are upper bounds. Per the replay, an unselected event — docs, Go-only,
web-only, or unrelated infra — starts no Windows ARM64 job and no
release snapshot; the docs-only #418 commit selects
`dev-windows-matrix = {"include":[{"os":"ubuntu-slim"}]}` and
`release-matrix = {"include":[{"snapshotOs":"ubuntu-slim","smokeOs":"ubuntu-slim"}]}`.

Tests first: 5 new selector tests failed against the old selector and
the guard fixtures failed against the old guards before the change; all
23 selector tests and 103 guard tests pass after it, and
`node scripts/check-ci-workflow-guards.mjs` passes against the real
workflow. `npm run preflight:all-early`, `make lint-workflows`
(actionlint 1.7.12 + yamllint), `make check-agent-workflow-preflights`,
and `bash scripts/pwsh-wrapper-contract.test.sh` all pass.

## First run findings (PR #430, run 49487524401)

The PR's own fail-open run caught two defects, both fixed:

- The smoke job raced the snapshot: with its needs cut back to
  `platform-scope` alone, it reached the download step 21s into the run
  and failed with `Artifact not found for name:
  lit-ledger-windows-arm64-release-attempt-1`. The snapshot dependency
  is back in `needs: [platform-scope, release-snapshot]` — for ordering
  only, since the steps consume no snapshot outputs — and the selector's
  needs-form table, the guards, and the selector tests pin it.
- `scripts/release-contracts.test.sh` (part of the launcher reliability
  group) pinned the old `artifact-ids:
  ${{ needs.release-snapshot.outputs.windows-artifact-id }}` download
  without knowing about the ordering needs line; it now pins both, and
  `make test-scripts-launcher` and `make dev-reliability-shell` pass
  locally with the fix.

A review pass on the failing head raised two more findings, both
addressed before the retry:

- `Verify Windows release archives` was not required to carry the leg
  condition; the guard now pins it (a placeholder leg must never run the
  verifier without a checkout).
- A smoke-only rerun increments `github.run_attempt` without re-running
  the snapshot, so a run-attempt-suffixed artifact NAME would point at an
  archive that was never uploaded. The artifact-id plumbing is back: the
  snapshot exposes `windows-artifact-id`, the smoke job verifies it with
  `require-single-artifact-id` and downloads by `artifact-ids`, and the
  selector's slice keeps the snapshot block because the smoke job
  consumes its output. The upload keeps its per-attempt name so snapshot
  reruns never collide. `scripts/build-frontend-assets.sh` and
  `.github/actions/require-single-artifact-id/action.yml` joined
  `RELEASE_INPUTS`.

Everything else went green on the first run, including the new lanes on
the fail-open selection: `Dev Script Reliability (Windows ARM64)
(windows-11-arm)`, `Build Release Snapshot (ubuntu-latest,
windows-11-arm)`, all eight test legs, and `Platform Test Scope` in 24s
on `ubuntu-slim`. The gate correctly turned red with the two failures
and recovered after the fix push.

This PR changes `ci.yml`, so its run fail-opens and selects every lane —
the windows-11-arm legs and the snapshot build run and must be green on
it. The first docs-only and first Go-only events after the merge are the
post-rollout proof that the placeholders run instead; the issue block
records them.

## Post-merge check

PR #430 merged as e5c632ed with all checks green on head 57bdbc1a. The
review bot raised five findings on the failing first head; each got a
fix (smoke ordering, verifier leg-gate, release inputs, artifact-id
rerun safety) and its thread resolved with the evidence.

The post-merge push run for e5c632ed changed `ci.yml` and the lane
inputs, so it failed open onto the real legs and passed: the Windows
ARM64 dev lane in 45s, the release snapshot in 92s, and the Windows
ARM64 smoke — run 49493822103, `CI Success` green. The selector tests,
the guards, and the replay cover the placeholder path; the push run
after this docs-only note is the live placeholder proof.
