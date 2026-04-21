#!/usr/bin/env bash

# classify_hook_files classifies changed files for hook orchestration.
# Usage:
#   local dev_changed llm_changed workflow_changed
#   classify_hook_files dev_changed llm_changed workflow_changed "${files[@]}"
#   if $workflow_changed; then ...; fi
classify_hook_files() {
    if [[ $# -lt 3 ]]; then
        echo "classify_hook_files requires three output variable names" >&2
        return 1
    fi

    local out_dev_var="$1"
    local out_llm_var="$2"
    local out_workflow_var="$3"
    shift 3

    local changed_dev=false
    local changed_llm=false
    local changed_workflow=false

    local f
    for f in "$@"; do
        case "$f" in
            .github/workflows/*|.github/dependabot.yml|.yamllint)
                changed_workflow=true
                ;;
        esac

        case "$f" in
            .llm/*|scripts/lint-llm-instructions.ps1|scripts/lint-skill-sizes.ps1|scripts/generate-skills-index.ps1|scripts/llm-index-normalization.ps1|scripts/run-pwsh.sh)
                changed_llm=true
                ;;
        esac

        case "$f" in
            scripts/*.sh|.devcontainer/*.sh|scripts/dev.ps1|scripts/dev.ps1.test.ps1|web/vite.config.ts|.githooks/pre-commit|.githooks/pre-push|Makefile|package.json|.github/workflows/ci.yml)
                changed_dev=true
                ;;
        esac
    done

    printf -v "$out_dev_var" '%s' "$changed_dev"
    printf -v "$out_llm_var" '%s' "$changed_llm"
    printf -v "$out_workflow_var" '%s' "$changed_workflow"
}
