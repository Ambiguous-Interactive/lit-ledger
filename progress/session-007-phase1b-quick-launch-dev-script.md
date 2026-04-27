# Session 007 — Phase 1b: Quick-Launch Dev Script

**Date**: 2026-04-06
**Phase**: 1b — Quick-Launch Dev Script
**Status**: Complete

---

## Summary

Implemented zero-build-step developer scripts that start Vite HMR + Go backend in parallel on auto-detected free ports, then print a clickable terminal hyperlink to the local URL. Includes Bash and PowerShell implementations, a self-contained test suite, and LLM skill documentation.

---

## Implemented Steps (8/8)

### Step 1: Parameterize Vite Proxy

- Modified `web/vite.config.ts` to read `process.env.LIT_LEDGER_API_PORT ?? '8080'` instead of hardcoded `'http://localhost:8080'`
- Enables dynamic port coordination between the dev script and Vite's API proxy

### Step 2: Create `scripts/dev.sh`

- Bash quick-launch script (`set -euo pipefail`) with 4 helper functions:
  - `find_free_port(start)` — `/dev/tcp` connect-probe with python3 socket-bind fallback, port upper bound validation
  - `wait_healthy(api_port)` — `curl -sf` health poll (30x 0.5s = 15s), curl prerequisite check
  - `print_clickable_url(url)` — OSC-8 terminal hyperlink escape sequence
  - `cleanup()` — Process group kill (`kill -- -"$pid"`) with direct kill fallback, `setsid` for proper process group creation
- `main()` flow: `--backend-only` flag, auto-port selection, concurrent Go + Vite startup, health wait, clickable URL output

### Step 3: Create `scripts/dev.ps1`

- PowerShell 7+ equivalent with `Find-FreePort`, `Wait-Healthy`, `Write-ClickableUrl`
- TcpListener bind-probe for port finding (more reliable than connect-probe)
- `try/finally` cleanup with child-process tree kill
- `Register-EngineEvent PowerShell.Exiting` for Ctrl+C safety net
- Parameters: `-BackendOnly`, `-ApiStartPort`, `-ViteStartPort`

### Step 4: Update Makefile

- Added `quick-launch` target (delegates to `bash scripts/dev.sh`)
- Added `test-scripts` target (runs `bash scripts/dev.test.sh`)
- Updated `test` to include `test-scripts`
- Updated `.PHONY` declarations

### Step 5: Update Root `package.json`

- Added `"dev:quick": "bash scripts/dev.sh"` to scripts

### Step 6: Create `scripts/dev.test.sh`

- Self-contained test suite (no external framework)
- 3 test cases: valid range, actually free, skips occupied
- All tests pass with exit code 0

### Step 7: Create `.llm/skills/quick-launch-dev.md`

- LLM skill documenting all Phase 1b patterns (192 lines, under 300-line limit)
- Covers: port-finding idioms, OSC-8 sequences, env var contract, `--strictPort false`, health poll, process cleanup, terminal compatibility, future extensions

### Step 8: Regenerate `.llm/skills-index.md`

- Regenerated via `generate-skills-index.ps1`
- `quick-launch-dev` entry added to Feature Skills table

---

## Files Changed

| File                              | Action      | Purpose                                                              |
| --------------------------------- | ----------- | -------------------------------------------------------------------- |
| `web/vite.config.ts`              | Modified    | `LIT_LEDGER_API_PORT` env var in Vite proxy target                   |
| `scripts/dev.sh`                  | Created     | Bash quick-launch: auto ports, HMR + backend, OSC-8 URL              |
| `scripts/dev.ps1`                 | Created     | PowerShell quick-launch: same behavior on Windows/PS7                |
| `scripts/dev.test.sh`             | Created     | 3-case self-contained port-finding test suite                        |
| `Makefile`                        | Modified    | Added `quick-launch`, `test-scripts`; added `test-scripts` to `test` |
| `package.json` (root)             | Modified    | Added `"dev:quick": "bash scripts/dev.sh"`                           |
| `.llm/skills/quick-launch-dev.md` | Created     | LLM skill documenting all patterns                                   |
| `.llm/skills-index.md`            | Regenerated | via `generate-skills-index.ps1`                                      |

---

## Adversarial Review Summary

### Round 1 — Initial Review

Found 6 actionable + 7 informational findings:

1. **Process cleanup orphaned child processes** — `go run` spawns a child binary; killing `go run` PID doesn't kill its child. Fixed with process group kill (`kill -- -"$pid"`) and `setsid` for group creation.
2. **Missing Register-EngineEvent in PowerShell** — Spec required `Register-EngineEvent PowerShell.Exiting`. Added.
3. **Missing curl prerequisite check** — Silent 15s timeout if curl absent. Added upfront `command -v curl` check.
4. **Skill file missing terminal entries** — Missing VS Code terminal, Kitty, Windows Terminal version. Added all required entries.
5. **Missing TcpListener reliability explanation** — Spec required explanation of why bind-probe is more reliable. Added.
6. **Port upper bound validation** — `find_free_port` could exceed 65535. Added bounds check.

### Round 2 — Adversarial Recheck #1

All 6 fixes verified. 0 actionable findings. 3 informational notes (process group kill in non-interactive bash, single-level PowerShell tree kill, Register-EngineEvent handler simplicity).

### Round 3 — Adversarial Recheck #2 (Consensus)

Fresh-eyes validation. All tests pass. Shellcheck clean (0 warnings, 0 errors). Full PLAN.md spec compliance confirmed. 0 actionable findings.

**Quality rating: 104/110** (before polish), improved with `setsid` process group creation and comment fix.

**Consensus achieved**: 2 consecutive clean adversarial rechecks with 0 actionable findings.

---

## Verification Checklist

- [x] `bash scripts/dev.test.sh` — All 3 tests pass, exit code 0
- [x] `make help` — Shows `quick-launch` and `test-scripts` targets
- [x] Shellcheck — 0 warnings, 0 errors
- [x] Skill file — Under 300-line limit (192 lines)
- [x] Skills index — Regenerated with `quick-launch-dev` entry
- [x] TypeScript — vite.config.ts type-checks correctly
- [x] Makefile — Tabs for recipes, `.PHONY` updated
