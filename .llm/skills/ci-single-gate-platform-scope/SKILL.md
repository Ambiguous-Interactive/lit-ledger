---
name: "ci-single-gate-platform-scope"
description: "How ci.yml platform-scope sizes test matrices: fromJSON matrix outputs with an always-on Ubuntu leg, macOS/Windows legs added only when the diff touches files a suite compiles or runs, placeholder legs on ubuntu-slim so unselected lanes still report, per-event diff bases (PR merge commit, last successful push CI, merge groups run everything), and the strace-derived input sets plus selector guard tests. Use when changing CI test matrices or the platform-scope selector."
metadata:
  trigger: "platform-scope, ci-platform-scope.mjs, dev-windows-matrix, release-matrix, ubuntu-slim placeholder, matrix selection, strace input sets, ci-platform-scope.test.mjs"
  category: "core"
---

# Skill: Single CI Gate — Platform Test Scope

Child of [ci-single-gate](SKILL.md); the gate convention lives in
the parent.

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

## Related Skills

- [ci-single-gate](SKILL.md) — parent skill: the gate convention and
  why skips can never count as passes.
- [platform-test-matrix](../platform-test-matrix/SKILL.md) — the platform
  coverage matrix these lanes realize in CI.
