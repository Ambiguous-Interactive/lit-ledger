#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

readonly WORKFLOW_CONTRACT_SCRIPT="$REPO_ROOT/scripts/workflow-contracts.test.sh"
readonly RELEASE_CONTRACT_SCRIPT="$REPO_ROOT/scripts/release-contracts.test.sh"
readonly CHANGELOG_CONTRACT_SCRIPT="$REPO_ROOT/scripts/changelog-contracts.test.sh"
readonly HOOK_PREFLIGHT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/hook-preflight-contracts.test.sh"
readonly DEPENDABOT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/dependabot-contracts.test.sh"
readonly CONTRACT_ASSERTIONS_LIB_SCRIPT="$REPO_ROOT/scripts/contract-assertions-lib.test.sh"

append_unique_path() {
    local candidate="$1"
    local existing

    for existing in "${changed_paths[@]}"; do
        if [[ "$existing" == "$candidate" ]]; then
            return 0
        fi
    done

    changed_paths+=("$candidate")
}

collect_changed_paths() {
    local path=""

    while IFS= read -r -d '' path; do
        append_unique_path "$path"
    done < <(git -C "$REPO_ROOT" diff --name-only -z --diff-filter=ACMR)

    while IFS= read -r -d '' path; do
        append_unique_path "$path"
    done < <(git -C "$REPO_ROOT" diff --name-only -z --cached --diff-filter=ACMR)

    while IFS= read -r -d '' path; do
        append_unique_path "$path"
    done < <(git -C "$REPO_ROOT" ls-files --others --exclude-standard -z)
}

is_changelog_contract_path() {
    local path="$1"
    # Keep .llm/* broad so instruction/index drift still revalidates changelog guardrails.
    case "$path" in
        .github/workflows/ci.yml|.github/workflows/release.yml|.githooks/pre-commit|.githooks/pre-push|scripts/check-changelog.sh|scripts/stage-safe.sh|scripts/changelog-contracts.test.sh|.llm/*|package.json|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_workflow_contract_path() {
    local path="$1"
    case "$path" in
        .github/workflows/*|.github/dependabot.yml|.yamllint|scripts/check-workflows.sh|scripts/workflow-contracts.test.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_release_contract_path() {
    local path="$1"
    # check-changelog.sh intentionally appears in both changelog/release matchers.
    case "$path" in
        .github/workflows/release.yml|scripts/release-contracts.test.sh|scripts/check-changelog.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_hook_preflight_contract_path() {
    local path="$1"
    case "$path" in
        .githooks/pre-commit|.githooks/pre-push|scripts/hook-change-categories.sh|scripts/hook-preflight-contracts.test.sh|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_dependabot_contract_path() {
    local path="$1"
    case "$path" in
        .github/dependabot.yml|web/package.json|package.json|scripts/dependabot-contracts.test.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_contract_assertions_lib_path() {
    local path="$1"
    # Any change to the contract-assertions library or its self-test must
    # re-run the lib self-test so a regression in grep-error fail-closed
    # behavior (or in the awk guard detector) surfaces before staging.
    case "$path" in
        scripts/lib/contract-assertions.sh|scripts/contract-assertions-lib.test.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_llm_size_contract_path() {
    local path="$1"
    # In bash `case`, `*` can match `/`, so `.llm/*.md` already covers
    # nested markdown files such as `.llm/skills/foo.md`.
    # Keep a single branch to avoid SC2221/SC2222 overlap regressions.
    case "$path" in
        .llm/*.md)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

run_contract_if_needed() {
    local enabled="$1"
    local script_path="$2"
    local label="$3"

    if [[ "$enabled" != "true" ]]; then
        return 0
    fi

    if [[ ! -f "$script_path" ]]; then
        echo "missing $script_path" >&2
        exit 1
    fi

    echo "Running $label..."
    bash "$script_path"
}

main() {
    local changed_path=""
    local run_changelog_contracts=false
    local run_workflow_contracts=false
    local run_release_contracts=false
    local run_hook_preflight_contracts=false
    local run_dependabot_contracts=false
    local run_contract_assertions_lib=false
    local run_llm_size_contracts=false

    changed_paths=()
    collect_changed_paths

    if [[ ${#changed_paths[@]} -eq 0 ]]; then
        echo "No changed files detected for preflight guardrail contract checks"
        return 0
    fi

    for changed_path in "${changed_paths[@]}"; do
        if is_changelog_contract_path "$changed_path"; then
            run_changelog_contracts=true
        fi
        if is_workflow_contract_path "$changed_path"; then
            run_workflow_contracts=true
        fi
        if is_release_contract_path "$changed_path"; then
            run_release_contracts=true
        fi
        if is_hook_preflight_contract_path "$changed_path"; then
            run_hook_preflight_contracts=true
        fi
        if is_dependabot_contract_path "$changed_path"; then
            run_dependabot_contracts=true
        fi
        if is_contract_assertions_lib_path "$changed_path"; then
            run_contract_assertions_lib=true
        fi
        if is_llm_size_contract_path "$changed_path"; then
            run_llm_size_contracts=true
        fi
    done

    if [[ "$run_changelog_contracts" == false && "$run_workflow_contracts" == false && "$run_release_contracts" == false && "$run_hook_preflight_contracts" == false && "$run_dependabot_contracts" == false && "$run_contract_assertions_lib" == false && "$run_llm_size_contracts" == false ]]; then
        echo "No guardrail contract-sensitive file changes detected for preflight"
        return 0
    fi

    run_contract_if_needed "$run_changelog_contracts" "$CHANGELOG_CONTRACT_SCRIPT" "changelog contracts"
    run_contract_if_needed "$run_workflow_contracts" "$WORKFLOW_CONTRACT_SCRIPT" "workflow contracts"
    run_contract_if_needed "$run_release_contracts" "$RELEASE_CONTRACT_SCRIPT" "release contracts"
    run_contract_if_needed "$run_hook_preflight_contracts" "$HOOK_PREFLIGHT_CONTRACT_SCRIPT" "hook preflight contracts"
    run_contract_if_needed "$run_dependabot_contracts" "$DEPENDABOT_CONTRACT_SCRIPT" "dependabot contracts"
    run_contract_if_needed "$run_contract_assertions_lib" "$CONTRACT_ASSERTIONS_LIB_SCRIPT" "contract-assertions lib self-test"

    if [[ "$run_llm_size_contracts" == "true" ]]; then
        echo "Running LLM file size contracts..."
        make -C "$REPO_ROOT" lint-skill-sizes
    fi

    echo "Guardrail contract preflight passed"
}

main "$@"
