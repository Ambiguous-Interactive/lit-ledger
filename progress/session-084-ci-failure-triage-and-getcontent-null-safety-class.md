# Session 084 — CI Failure Triage + `Get-Content` Null-Safety Class Hardening

## Summary

Investigated the CI/CD failures in `logs_72413101679.zip` (three runs spanning
the `dev/wallstop/plan-23` branch), classified each as production / config /
test, and applied complete, class-level fixes. The headline finding: of all the
red jobs across the three runs, **only one is a live failure on the current
HEAD** — the `changelog-gate`. The rest are either intentional fail-closed
cascade or already-fixed historical failures.

Then, per the standing adversarial sub-agent loop, did a repo-wide sweep of the
PowerShell footgun class that caused one historical failure and added a contract
to prevent the whole class, plus CI speed + de-duplication work.

## Failures investigated + classification

| Red job(s)                                                                                                                         | Run                  | Root cause                                                                                                                                                                                | Type                        | Status on HEAD                                                                                                            |
| ---------------------------------------------------------------------------------------------------------------------------------- | -------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `changelog-gate` → cascades to `test-backend ×3`, `test-backend-coverage`, `postgres-migrations`, `dev-script-reliability-windows` | 72413101679 (latest) | The branch's user-visible changes (8 `internal/*` files from the library-admin work) had no `CHANGELOG.md` entry                                                                          | **Config / process**        | 🔴 LIVE — the only real current failure                                                                                   |
| `dev-script-reliability-windows`                                                                                                   | 71568449089          | `(Get-Content -Path $markerFile -Raw).Trim()` → "cannot call a method on a null-valued expression" (empty file → `Get-Content -Raw` returns `[AutomationNull]`) at `dev.ps1.test.ps1:931` | **Test bug** (fragile test) | ✅ Already fixed (null-safe `Read-FileRawOrEmpty` helpers + data-driven `Test-ReadFileHelpersHandleEmptyAndMissingFiles`) |
| `lint-backend` (staticcheck) → cascades                                                                                            | 71574807168          | `ImportService.newImportRecord` unused (U1000 dead code)                                                                                                                                  | **Production** (dead code)  | ✅ Already fixed (renamed `newImportRecordForLibrary`, now used)                                                          |

Key conclusions:

- **The cascade is by design, not a set of independent bugs.** When
  `changelog-gate` fails, `lint-backend` is skipped, and the downstream jobs'
  "Verify ... prerequisite" guard steps `exit 1` with attribution. The real
  security gate is `ci-success` (alls-green, `needs:` all 17 jobs, empty
  allowed-skips/failures) — it alone enforces no red→green laundering. The
  per-job guards are attribution-only and are pinned by
  `scripts/check-ci-workflow-guards.mjs`. They were left intact (gutting them
  would weaken a deliberate security boundary).
- **The only fix needed to turn CI green is the missing `CHANGELOG.md` entry.**

## What changed

### W1 — `CHANGELOG.md` (turns CI green)

Added an `[Unreleased] → Added` entry for the library-admin authorization work
(commit `fa49907`, the Session-083 `admin_scope: library` wiring): library
admins can now manage source configs + run imports for libraries they
administer; per-resource enforcement (404 existence-hiding on cross-library
lookups, 403 on caller-named target writes); SQL-filtered listings. At the
time, the remaining route families without a `library_id` dimension stayed
instance-admin-only; Session 085 later completed the sync config/event slice,
leaving enrichment jobs as the deferred family. Verified the gate passes via a
non-destructive `git stash create` dangling commit
(`origin/main...<dangling>`).

### W2 — `Get-Content` null-safety class (prevent the whole class)

The PowerShell footgun that caused the historical Windows failure is the class:
`Get-Content -Raw` returns `[System.Management.Automation.Internal.AutomationNull]`
on an **empty** file, so any method call on the result throws.

- **Repo-wide sweep + fixes:** audited all 10 tracked `.ps1`/`.psm1`. Found and
  fixed 2 live (latent) footguns beyond the already-fixed marker read —
  `dev.ps1.test.ps1:860` and `:1991` (`$contents = Get-Content -Raw` then
  `.IndexOf()`), each guarded with `if ($null -eq $contents) { $contents = '' }`.
  Every other read was already null-tolerant (`-match`/pipeline/argument) or
  guarded.
- **New contract test** `scripts/ps1-getcontent-null-safety-contracts.test.sh`
  (mirrors the `ps1-array-unrolling-contracts.test.sh` precedent): a pure-bash,
  autocrlf-immune static scanner over every tracked `.ps1`, with a **data-driven
  self-test of 40 fixtures** (positive `flags_*` + negative `allows_*`). Wired
  into `Makefile` (`.PHONY`, `test-ps1-getcontent-null-safety-contracts`,
  `agent-workflow-checks`, `test-scripts`).
- The scanner flags: inline `(Get-Content…).Method(`; assign-then-method (later
  line OR same-line `;`-joined); `[string](Get-Content…)` / `$x=[string]$x`
  rebind (the `[string]` cast does NOT coerce `[AutomationNull]`, verified in
  pwsh 7.6.2); typed-decl `[string]$x = Get-Content…; $x.Method(` (coercion is
  scope-dependent — safe at top level, throws in functions, so conservatively
  flagged); line-mode `[N].Method(`; aliases `gc`/`cat`/`type`. It exempts the
  genuinely safe forms (`if ($null -eq …)` guard, `@(…)`, `[string]@(…)`,
  property access, null-tolerant operators, method-text inside string literals
  incl. doubled- and backtick-escaped quotes). Documented residual: multi-line
  here-strings (repo-absent).

### W3 — CI speed + de-duplication + drift contract

- **Speed:** `lint-backend` (~367s) and `vulncheck-backend` re-`go install`ed
  their lint tools every run (setup-go's go.sum-keyed cache does not cover them;
  ~80–120s/run wasted). Added `actions/cache@v4` on `~/go/bin` keyed on the
  pinned tool versions + `command -v` install guards.
- **De-dup:** trimmed the redundant multi-line `$GITHUB_STEP_SUMMARY` blocks out
  of the four "Verify ... prerequisite" guard steps (kept the `if` gate, a
  single `::error::` with inlined attribution, and `exit 1`) — less duplicated
  surface to drift.
- **Anti-drift contract:** added a `workflow-contracts.test.sh` cross-check that
  the cache-key version of each tool matches its `go install …@<version>`
  literal (both directions, fails closed), plus a comment-line skip so prose
  banners can't poison the capture. Pinned the previously-unpinned goimports +
  govulncheck install literals.

## Sub-agent adversarial review loop

Followed the standing implement → adversarial-review → fix loop to the 110/100
bar (mirrors `.llm/skills/agentic-retrospective-loop.md`). Highlights:

- **W3** reached consensus in round 1 (all 6 security invariants verified
  empirically); round-2 added the anti-drift contract; one LOW (comment-poison)
  hardened. **Final: CONSENSUS, zero must-fix.**
- **W2** took 4 fix rounds — the adversarial reviewers caught real holes that
  empirical pwsh testing (with **0-byte files, inside functions**) exposed:
  1. Round 1 BLOCKER: the scanner exempted `[string](Get-Content…)`, which
     provably crashes (`[AutomationNull]` is not coerced by `[string]`), and the
     diagnostic _recommended that broken fix_.
  2. Round 2 BLOCKER: `[string]$x = Get-Content…` coerces to `''` only at script
     top level — inside a function/scriptblock (the dominant context) it throws;
     plus a same-line `;`-joined assign-then-method false-negative.
  3. Round 3: a string-literal false-positive (`"$raw.Trim()"`).
  4. Round 4: a backtick-escaped-quote (`` `" ``) fail-open + an inaccurate
     "can only fail-closed" doc invariant.
     Each was fixed and re-verified; severity converged BLOCKER → HIGH → MEDIUM →
     doc-nit. **Final: CONSENSUS, zero must-fix** — all 40 fixtures confirmed to
     match pwsh 7.6.2 runtime reality.

## Verification

All green (run locally):

- `bash scripts/check-changelog.sh --range origin/main...<dangling>` — passes.
- `bash scripts/ps1-getcontent-null-safety-contracts.test.sh` — 40 self-tests +
  repo sweep (0 violations).
- `bash scripts/ps1-array-unrolling-contracts.test.sh` — no regression.
- `shellcheck -x` on the new contract — clean.
- `pwsh -File scripts/dev.ps1.test.ps1` — full suite passes.
- `make lint-workflows`, `make test-ci-workflow-guards`,
  `node --test scripts/check-ci-workflow-guards.test.mjs`,
  `bash scripts/workflow-contracts.test.sh` — all pass; `actionlint` clean.
- `make -n agent-workflow-checks` — wiring graph resolves.

## Notes / deferred

- **The changes are uncommitted.** The `changelog-gate` compares
  `origin/main...HEAD` (committed), so the `CHANGELOG.md` entry must be
  committed for CI to go green (verified it will, via the dangling-commit test).
- **`<1min` per CI phase is not achievable for the heavy jobs** without weakening
  protective tests: `dev-script-reliability` (~872s on Windows ARM64)
  deliberately deletes + reinstalls `node_modules` to exercise the workspace
  heal path; the Go test matrix runs 130–370s (race already moved to nightly per
  rule 53). Delivered the achievable, safe win (lint-tool caching). Going
  further would require gutting the heal-path / cross-OS coverage — not done.
- **Deferred follow-ups** (not blocking; flagged by reviewers):
  - The `Get-Content` null-safety scanner does not model multi-line here-strings
    (`@"…"@`/`@'…'@`); repo-absent today, documented in the scanner.
  - No contract pins the "guard step is first, before checkout" ordering for the
    `test-backend`/`test-backend-coverage`/`test-frontend`/`postgres-migrations`
    guards (pre-existing; only `dev-script-reliability` ordering is pinned). A
    future edit could regress fail-fast without tripping a contract.
