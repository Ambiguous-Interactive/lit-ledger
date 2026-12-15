# Session 352 · O5: untrack the supervisor binary; add the public-export contracts

Item: O5 (#370). Tracker: #360. Main at `9e54d9c4` was green (CI run
49612727028).

## What changed

- `git rm --cached supervisor`: the 11,367,680-byte (11.4 MB) ELF binary
  is no longer tracked. `.gitignore` now carries a root-anchored
  `/supervisor` rule (stray `go build ./cmd/supervisor` output), and
  `.gitattributes` no longer pins the binary stanza. Session 351 noted
  the tracked binary still embedded the retired module path, so
  untracking also removes that stale artifact from the export.
- `public-export.manifest`: the checked-in exclusion list ADR 0011 and
  O6 (#373) consume. Four entries, each with a reason:
  `FUTURE-EVOLUTION.md`, `GOAL.md`, `PLAN.md`, `progress/`.
- `scripts/public-export-contracts.test.sh` plus the reviewed
  `scripts/large-file-allowlist.txt` (empty today): any tracked file
  over 1 MiB (1048576 bytes) fails the contract unless allowlisted with
  a reason; the manifest must be well-formed, sorted, duplicate-free,
  fresh (every entry resolves to tracked content), and must cover every
  tracked path in the script's internal-path policy. Sizes come from the
  git index (`git ls-files --format='%(objectsize)%x09%(path)'`), so the
  gate measures tracked bytes, not worktree state.
- `scripts/public-export-contracts-unit.test.sh`: 15 fixture cases in
  throwaway repos covering both gates' pass and fail directions.
- Wiring: Makefile target `test-public-export-contracts` in
  `test-scripts-shell` (CI `Dev Script Reliability (shell)`) and in
  `agent-workflow-checks`; `scripts/preflight-agent-contracts.sh`
  dispatches the contract and its unit test for changes to the contract
  scripts, `public-export.manifest`, `scripts/large-file-allowlist.txt`,
  `.gitignore`, `.gitattributes`, and the Makefile
  (`preflight-agent-contracts.test.sh` gained the mirror assertions and
  two new functional fixtures that save/restore the new files instead of
  `git reset --hard`, which would delete staged-only files).

## Before / after

Baseline (before the change), contract run at `9e54d9c4` working tree:

```
Large-file diagnostics: tracked=2119 over-threshold=1 allowlisted=0 manifest-entries=0
Violations for public-export tree contracts (6):
- public-export manifest must exist
- manifest must cover every tracked internal path (policy): GOAL.md / PLAN.md / FUTURE-EVOLUTION.md / progress/
- tracked file over 1 MiB must be on the reviewed large-file allowlist (or untracked)
    file:    supervisor
    large-file: 11367680 bytes
FAIL: public-export tree contracts (6 violations)
```

After the change:

```
Large-file diagnostics: tracked=2118 over-threshold=0 allowlisted=0 manifest-entries=4
PASS: public-export tree contracts hold (large-file allowlist + exclusion manifest)
```

Fixture suite (fails on fixtures, passes clean ones):

```
PASS: public-export contract behavior fixtures (15 cases)
```

Gates: `make lint-dev-scripts` (shellcheck) clean;
`bash scripts/preflight-agent-contracts.test.sh` PASS;
`make test-public-export-contracts` PASS.

## Notes

- The "1 MB" of the O5 gate is implemented as 1 MiB = 1048576 bytes and
  documented in the contract header; `supervisor` (11,367,680 bytes)
  fails it by an order of magnitude and `package-lock.json`
  (623,285 bytes) stays under it, so the reading does not affect either
  side of the baseline.
- The allowlist starts empty by design: the binary that motivated it was
  untracked rather than reviewed. A future legitimately-large tracked
  file gets one entry with a reason.
- Follow-up (existing items, no new issue): O6 (#373) writes
  `scripts/export-public-tree.sh` and applies this manifest; #396 adds
  the gitleaks skip review next to it.
