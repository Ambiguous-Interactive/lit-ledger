#!/usr/bin/env bash
set -euo pipefail

# shellcheck source=scripts/hook-change-categories.sh
source "scripts/hook-change-categories.sh"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assert_flags() {
    local actual_dev="$1"
    local actual_llm="$2"
    local actual_workflow="$3"
    local expected_dev="$4"
    local expected_llm="$5"
    local expected_workflow="$6"
    local label="$7"

    if [[ "$actual_dev" != "$expected_dev" ]]; then
        fail "$label: expected dev reliability=$expected_dev, got $actual_dev"
    fi
    if [[ "$actual_llm" != "$expected_llm" ]]; then
        fail "$label: expected llm=$expected_llm, got $actual_llm"
    fi
    if [[ "$actual_workflow" != "$expected_workflow" ]]; then
        fail "$label: expected workflow=$expected_workflow, got $actual_workflow"
    fi
}

dev=false
llm=false
workflow=false

classify_hook_files dev llm workflow
assert_flags "$dev" "$llm" "$workflow" false false false "empty input"

classify_hook_files dev llm workflow ".github/workflows/ci.yml"
assert_flags "$dev" "$llm" "$workflow" true false true "workflow file"

classify_hook_files dev llm workflow ".github/workflows/ci.yaml"
assert_flags "$dev" "$llm" "$workflow" false false true "workflow yaml file"

classify_hook_files dev llm workflow ".github/dependabot.yml"
assert_flags "$dev" "$llm" "$workflow" false false true "dependabot file"

classify_hook_files dev llm workflow ".llm/context.md"
assert_flags "$dev" "$llm" "$workflow" false true false "llm file"

classify_hook_files dev llm workflow "scripts/lint-llm-instructions.ps1"
assert_flags "$dev" "$llm" "$workflow" false true false "llm lint script"

classify_hook_files dev llm workflow "scripts/dev.ps1.test.ps1"
assert_flags "$dev" "$llm" "$workflow" true false false "dev reliability script"

classify_hook_files dev llm workflow "scripts/check-workflows.sh"
assert_flags "$dev" "$llm" "$workflow" true false true "workflow lint script is reliability- and workflow-sensitive"

classify_hook_files dev llm workflow "scripts/check-ci-workflow-guards.mjs"
assert_flags "$dev" "$llm" "$workflow" false false true "CI workflow semantic guard is workflow-sensitive"

classify_hook_files dev llm workflow "scripts/check-ci-workflow-guards.test.mjs"
assert_flags "$dev" "$llm" "$workflow" false false true "CI workflow semantic guard test is workflow-sensitive"

classify_hook_files dev llm workflow "scripts/check-live-required-check.mjs"
assert_flags "$dev" "$llm" "$workflow" false false true "live required-check guard is workflow-sensitive"

classify_hook_files dev llm workflow "scripts/check-live-required-check.test.mjs"
assert_flags "$dev" "$llm" "$workflow" false false true "live required-check guard test is workflow-sensitive"

classify_hook_files dev llm workflow "Makefile"
assert_flags "$dev" "$llm" "$workflow" true false true "Makefile is reliability- and workflow-sensitive"

if ! hook_should_run_actionlint_install_contracts ".github/workflows/ci.yml"; then
    fail "actionlint install contracts must run for .yml workflow files"
fi

if ! hook_should_run_actionlint_install_contracts ".github/workflows/ci.yaml"; then
    fail "actionlint install contracts must run for .yaml workflow files"
fi

if hook_should_run_actionlint_install_contracts "README.md"; then
    fail "actionlint install contracts must not run for unrelated files"
fi

classify_hook_files dev llm workflow ".devcontainer/on-create.sh"
assert_flags "$dev" "$llm" "$workflow" true false false "devcontainer shell script is reliability-sensitive"

classify_hook_files dev llm workflow ".devcontainer/devcontainer.json"
assert_flags "$dev" "$llm" "$workflow" true false false "devcontainer config is reliability-sensitive"

classify_hook_files dev llm workflow ".devcontainer/devcontainer-lock.json"
assert_flags "$dev" "$llm" "$workflow" true false false "devcontainer lockfile is reliability-sensitive"

classify_hook_files dev llm workflow ".devcontainer/Dockerfile"
assert_flags "$dev" "$llm" "$workflow" true false false "devcontainer Dockerfile is reliability-sensitive"

classify_hook_files dev llm workflow "README.md"
assert_flags "$dev" "$llm" "$workflow" false false false "unrelated file"

echo "hook change category tests passed"
