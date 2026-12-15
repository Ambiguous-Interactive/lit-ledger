#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

cd "$REPO_ROOT"

readonly PRE_COMMIT=".githooks/pre-commit"
readonly PRE_PUSH=".githooks/pre-push"
readonly MAKEFILE="Makefile"
readonly PACKAGE_JSON="package.json"
readonly CI_WORKFLOW=".github/workflows/ci.yml"
readonly WINDOWS_RECOVERY_SCRIPT="scripts/test-windows-workspace-recovery.ps1"
readonly RUN_PWSH_SCRIPT="scripts/run-pwsh.sh"

contract_init "pwsh wrapper contract"

contract_assert_file_exists "$PRE_COMMIT" "pre-commit hook must exist"
contract_assert_file_exists "$PRE_PUSH" "pre-push hook must exist"
contract_assert_file_exists "$MAKEFILE" "Makefile must exist"
contract_assert_file_exists "$PACKAGE_JSON" "package.json must exist"
contract_assert_file_exists "$CI_WORKFLOW" "ci workflow must exist"
contract_assert_file_exists "$RUN_PWSH_SCRIPT" "run-pwsh wrapper must exist"

# Orchestration files must not invoke pwsh directly; they must go through
# the run-pwsh.sh wrapper. Use a negative ERE covering the preceding
# whitespace-or-BOL + `pwsh -NoProfile` pattern (anchoring via grep -E).
for file in "$PRE_COMMIT" "$PRE_PUSH" "$MAKEFILE" "$PACKAGE_JSON" "$CI_WORKFLOW"; do
    assert_absent_pattern_in_file '(^|[[:space:]])pwsh[[:space:]]+-NoProfile' \
        "direct pwsh invocation detected in $file" "$file"
done

assert_fixed_string_in_file 'scripts/run-pwsh.sh' \
    "Makefile must use scripts/run-pwsh.sh for PowerShell execution" "$MAKEFILE"

assert_absent_fixed_string_in_file 'make lint-llm-instructions' \
    "pre-commit must not invoke full LLM lint in the fast default hook" "$PRE_COMMIT"
assert_fixed_string_in_file 'run_staged_skill_size_check' \
    "pre-commit must use the fast staged skill-size check" "$PRE_COMMIT"
assert_pattern_in_file '\.llm/context\.md' \
    "pre-commit Step 9 must include .llm/context.md trigger" "$PRE_COMMIT"
assert_absent_fixed_string_in_file 'make check-llm-lint-deps' \
    "pre-commit must not run separate LLM dependency preflights in the fast default hook" "$PRE_COMMIT"
assert_absent_fixed_string_in_file 'make check-workflow-lint-deps' \
    "pre-commit must not run separate workflow dependency preflights in the fast default hook" "$PRE_COMMIT"
assert_fixed_string_in_file 'preflight:all-early' \
    "package.json must retain explicit full early preflight coverage" "$PACKAGE_JSON"
assert_fixed_string_in_file 'scripts/hook-change-categories.sh' \
    "pre-commit must source shared hook change category logic" "$PRE_COMMIT"

assert_fixed_string_in_file 'npm run check:agent-workflow' \
    "pre-push must provide agent-workflow remediation guidance" "$PRE_PUSH"
assert_absent_fixed_string_in_file 'make lint-llm-instructions' \
    "pre-push must not run make lint-llm-instructions directly" "$PRE_PUSH"
assert_absent_fixed_string_in_file 'make lint-skill-sizes' \
    "pre-push must not run make lint-skill-sizes directly" "$PRE_PUSH"
assert_absent_fixed_string_in_file 'make check-workflow-lint-deps' \
    "pre-push must not run make check-workflow-lint-deps directly" "$PRE_PUSH"
assert_fixed_string_in_file 'scripts/hook-change-categories.sh' \
    "pre-push must source shared hook change category logic" "$PRE_PUSH"

assert_fixed_string_in_file 'scripts/dev.ps1.test.ps1' \
    "Makefile PowerShell parse checks must include scripts/dev.ps1.test.ps1" "$MAKEFILE"
assert_fixed_string_in_file 'Parser]::ParseInput' \
    "run-pwsh.sh --check must validate PowerShell parser availability" "$RUN_PWSH_SCRIPT"
assert_fixed_string_in_file 'pwsh probe ok' \
    "run-pwsh.sh --check must validate PowerShell script execution" "$RUN_PWSH_SCRIPT"

# agent-workflow-checks: the target must exist and include the full set of
# required dependencies. The target is spread across continuation lines in
# the Makefile, so join continuation lines into a single logical line before
# asserting on its contents.
if [[ -f "$MAKEFILE" ]]; then
    agent_workflow_line="$(awk '
        /^agent-workflow-checks:/ { joining = 1 }
        joining {
            sub(/\r$/, "", $0)
            if ($0 ~ /\\$/) {
                sub(/\\$/, "", $0)
                printf "%s ", $0
                next
            }
            print $0
            exit
        }
    ' "$MAKEFILE")"
    if [[ -z "$agent_workflow_line" ]]; then
        contract_record_failure \
            "Makefile must define agent-workflow-checks target" \
            "$MAKEFILE" \
            "pattern" \
            "^agent-workflow-checks:"
    else
        for required_dep in \
            check-agent-workflow-preflights \
            changelog-check \
            lint-workflows \
            lint-frontend \
            test-hook-preflight-contracts \
            lint-backend-after-preflight \
            test-backend-after-preflight \
            dev-reliability-after-preflight \
            test-live-required-check
        do
            if [[ "$agent_workflow_line" != *"$required_dep"* ]]; then
                contract_record_failure \
                    "agent-workflow-checks must include $required_dep" \
                    "$MAKEFILE" \
                    "dependency" \
                    "$required_dep"
            fi
        done
    fi
fi

# Windows dev-script reliability lane: a dedicated Windows ARM64 lane must run
# the dev.ps1 PowerShell tests and workspace fixture on a real Windows
# kernel. platform-scope selects the lane by its inputs (see
# DEV_WINDOWS_INPUTS in scripts/ci-platform-scope.mjs); events that change no
# input run a placeholder leg on ubuntu-slim so the lane still reports a
# verdict to the single-gate ci-success aggregation, where a red lane cannot
# launder green.
assert_fixed_string_in_file '  dev-script-reliability-windows:' \
    "ci.yml must define the dev-script-reliability-windows job" "$CI_WORKFLOW"
assert_fixed_string_in_file 'name: Dev Script Reliability (Windows ARM64)' \
    "dev-script-reliability-windows job must publish the Windows ARM64 reliability name" "$CI_WORKFLOW"
assert_fixed_string_in_file "matrix: \${{ fromJSON(needs.platform-scope.outputs.dev-windows-matrix) }}" \
    "dev-script-reliability-windows must select its leg from platform-scope" "$CI_WORKFLOW"
assert_pattern_in_file 'os:[[:space:]]*"windows-11-arm"' \
    "the selector must pin the dev-script lane to windows-11-arm" "scripts/ci-platform-scope.mjs"
assert_pattern_in_file 'os:[[:space:]]*"ubuntu-slim"' \
    "the selector must pin the dev-script placeholder leg to ubuntu-slim" "scripts/ci-platform-scope.mjs"
assert_fixed_string_in_file "if: \${{ matrix.os == 'windows-11-arm' }}" \
    "the dev-script lane steps must run only on the windows-11-arm leg" "$CI_WORKFLOW"
# Version-agnostic on purpose: the invariant is that the lane sets Node up at
# all, not which major it pins. A literal `@v6` here made every routine
# Dependabot actions bump fail a contract that has nothing to say about action
# versions. This matches how check-ci-workflow-guards.mjs already tests it
# (`stepUses(step).startsWith("actions/setup-node@")`).
assert_pattern_in_file 'uses:[[:space:]]*actions/setup-node@v[0-9]+' \
    "dev-script-reliability-windows must setup Node.js" "$CI_WORKFLOW"
assert_fixed_string_in_file 'run: ./scripts/test-windows-workspace-recovery.ps1' \
    "Windows CI must exercise the workspace recovery fixture" "$CI_WORKFLOW"
assert_pattern_in_file '^[[:space:]]*& npm ci[[:space:]]*$' \
    "recovery must start with a real lockfile installation" "$WINDOWS_RECOVERY_SCRIPT"
assert_fixed_string_in_file "Assert-FrontendDepsUsable -RepoRoot \$testRoot" \
    "full recovery must invoke the launcher's Vite executable probe" "$WINDOWS_RECOVERY_SCRIPT"
# The Windows lane MUST drive the dev.ps1 tests through `shell: pwsh` + a bare
# script path so GitHub injects the pwsh invocation; the absent-pattern check
# above (line ~31) already proves no `pwsh -NoProfile` token leaked into the
# workflow.
assert_fixed_string_in_file 'shell: pwsh' \
    "dev-script-reliability-windows must use shell: pwsh for the dev.ps1 tests" "$CI_WORKFLOW"
assert_pattern_in_file '(&[[:space:]]+)?\./scripts/dev\.ps1\.test\.ps1' \
    "dev-script-reliability-windows must run ./scripts/dev.ps1.test.ps1 via a bare script path" "$CI_WORKFLOW"
assert_fixed_string_in_file '- dev-script-reliability-windows' \
    "ci-success needs must include dev-script-reliability-windows so a red Windows lane cannot launder green" "$CI_WORKFLOW"

contract_finish
