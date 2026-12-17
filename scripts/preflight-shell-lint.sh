#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

readonly LINT_HELPER="$REPO_ROOT/scripts/lint-shell-files.sh"

is_shell_lint_target() {
    local path="$1"
    case "$path" in
        *.sh|.githooks/pre-commit|.githooks/pre-push)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

collect_files() {
    local -a tracked_files=()
    local -a untracked_files=()
    local -a unique_tracked_files=()
    local -a unique_untracked_files=()
    local path
    local existing
    local duplicate

    while IFS= read -r -d '' path; do
        if is_shell_lint_target "$path"; then
            tracked_files+=("$path")
        fi
    done < <(git -C "$REPO_ROOT" diff --name-only -z --diff-filter=ACMR)

    while IFS= read -r -d '' path; do
        if is_shell_lint_target "$path"; then
            tracked_files+=("$path")
        fi
    done < <(git -C "$REPO_ROOT" diff --name-only -z --cached --diff-filter=ACMR)

    while IFS= read -r -d '' path; do
        if is_shell_lint_target "$path"; then
            untracked_files+=("$path")
        fi
    done < <(git -C "$REPO_ROOT" ls-files --others --exclude-standard -z)

    for path in "${tracked_files[@]}"; do
        duplicate=false
        for existing in "${unique_tracked_files[@]}"; do
            if [[ "$existing" == "$path" ]]; then
                duplicate=true
                break
            fi
        done
        if [[ "$duplicate" == false ]]; then
            unique_tracked_files+=("$path")
        fi
    done

    for path in "${untracked_files[@]}"; do
        duplicate=false
        for existing in "${unique_untracked_files[@]}"; do
            if [[ "$existing" == "$path" ]]; then
                duplicate=true
                break
            fi
        done
        if [[ "$duplicate" == false ]]; then
            unique_untracked_files+=("$path")
        fi
    done

    tracked_files=("${unique_tracked_files[@]}")
    untracked_files=("${unique_untracked_files[@]}")

    if [[ ${#tracked_files[@]} -eq 0 && ${#untracked_files[@]} -eq 0 ]]; then
        echo "No changed shell/hook files detected for preflight shell lint"
        return 0
    fi

    echo "Running shell lint preflight for $((${#tracked_files[@]} + ${#untracked_files[@]})) changed shell/hook file(s)..."
    if [[ ${#tracked_files[@]} -gt 0 ]]; then
        bash "$LINT_HELPER" "${tracked_files[@]}"
    fi
    if [[ ${#untracked_files[@]} -gt 0 ]]; then
        LINT_SHELL_FILES_SKIP_MISSING=1 bash "$LINT_HELPER" "${untracked_files[@]}"
    fi
}

main() {
    if [[ ! -f "$LINT_HELPER" ]]; then
        echo "missing $LINT_HELPER" >&2
        exit 1
    fi

    collect_files
}

main "$@"
