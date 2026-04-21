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
    local -a files=()
    local -a unique_files=()
    local path
    local existing
    local duplicate

    while IFS= read -r -d '' path; do
        if is_shell_lint_target "$path"; then
            files+=("$path")
        fi
    done < <(git -C "$REPO_ROOT" diff --name-only -z --diff-filter=ACMR)

    while IFS= read -r -d '' path; do
        if is_shell_lint_target "$path"; then
            files+=("$path")
        fi
    done < <(git -C "$REPO_ROOT" diff --name-only -z --cached --diff-filter=ACMR)

    while IFS= read -r -d '' path; do
        if is_shell_lint_target "$path"; then
            files+=("$path")
        fi
    done < <(git -C "$REPO_ROOT" ls-files --others --exclude-standard -z)

    for path in "${files[@]}"; do
        duplicate=false
        for existing in "${unique_files[@]}"; do
            if [[ "$existing" == "$path" ]]; then
                duplicate=true
                break
            fi
        done
        if [[ "$duplicate" == false ]]; then
            unique_files+=("$path")
        fi
    done
    files=("${unique_files[@]}")

    if [[ ${#files[@]} -eq 0 ]]; then
        echo "No changed shell/hook files detected for preflight shell lint"
        return 0
    fi

    echo "Running shell lint preflight for ${#files[@]} changed shell/hook file(s)..."
    bash "$LINT_HELPER" "${files[@]}"
}

main() {
    if [[ ! -f "$LINT_HELPER" ]]; then
        echo "missing $LINT_HELPER" >&2
        exit 1
    fi

    collect_files
}

main "$@"
