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
readonly LLM_INSTRUCTIONS_WORKFLOW=".github/workflows/llm-instructions-lint.yml"
readonly RUN_PWSH_SCRIPT="scripts/run-pwsh.sh"

contract_init "pwsh wrapper contract"

contract_assert_file_exists "$PRE_COMMIT" "pre-commit hook must exist"
contract_assert_file_exists "$PRE_PUSH" "pre-push hook must exist"
contract_assert_file_exists "$MAKEFILE" "Makefile must exist"
contract_assert_file_exists "$PACKAGE_JSON" "package.json must exist"
contract_assert_file_exists "$LLM_INSTRUCTIONS_WORKFLOW" "llm-instructions-lint workflow must exist"
contract_assert_file_exists "$RUN_PWSH_SCRIPT" "run-pwsh wrapper must exist"

# Orchestration files must not invoke pwsh directly; they must go through
# the run-pwsh.sh wrapper. Use a negative ERE covering the preceding
# whitespace-or-BOL + `pwsh -NoProfile` pattern (anchoring via grep -E).
for file in "$PRE_COMMIT" "$PRE_PUSH" "$MAKEFILE" "$PACKAGE_JSON" "$LLM_INSTRUCTIONS_WORKFLOW"; do
    assert_absent_pattern_in_file '(^|[[:space:]])pwsh[[:space:]]+-NoProfile' \
        "direct pwsh invocation detected in $file" "$file"
done

assert_fixed_string_in_file 'scripts/run-pwsh.sh' \
    "Makefile must use scripts/run-pwsh.sh for PowerShell execution" "$MAKEFILE"

assert_fixed_string_in_file 'make lint-llm-instructions' \
    "pre-commit must invoke make lint-llm-instructions" "$PRE_COMMIT"
assert_fixed_string_in_file 'make lint-skill-sizes' \
    "pre-commit must invoke make lint-skill-sizes" "$PRE_COMMIT"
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
            test-hook-preflight-contracts \
            lint-backend-after-preflight \
            test-backend-after-preflight \
            dev-reliability-after-preflight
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

contract_finish
