#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

if [[ $# -eq 0 ]]; then
    echo "Usage: bash scripts/lint-shell-files.sh <file> [<file> ...]" >&2
    exit 1
fi

if ! command -v shellcheck >/dev/null 2>&1; then
    echo "shellcheck is required for shell linting" >&2
    exit 1
fi

to_repo_relative_if_under_root() {
    local path="$1"
    local abs_path
    local parent_dir

    if [[ "$path" == /* ]]; then
        abs_path="$path"
    else
        abs_path="$PWD/$path"
    fi

    parent_dir="$(dirname "$abs_path")"
    if [[ ! -d "$parent_dir" ]]; then
        printf '%s\n' "$path"
        return
    fi

    abs_path="$(cd "$parent_dir" && pwd)/$(basename "$abs_path")"
    if [[ "$abs_path" == "$REPO_ROOT/"* ]]; then
        printf '%s\n' "${abs_path#"$REPO_ROOT/"}"
        return
    fi
    printf '%s\n' "$path"
}

lint_files=()
for file in "$@"; do
    normalized_path="$(to_repo_relative_if_under_root "$file")"

    if [[ -d "$REPO_ROOT/$normalized_path" ]]; then
        # Directory inputs expand to tracked shell scripts under repo root.
        dir_path="${normalized_path%/}"
        while IFS= read -r match; do
            lint_files+=("$match")
        done < <(git -C "$REPO_ROOT" ls-files -- "$dir_path/*.sh")
        continue
    fi

    if [[ -e "$REPO_ROOT/$normalized_path" ]]; then
        # Preserve repo-relative path so shellcheck -x source paths resolve consistently.
        lint_files+=("$normalized_path")
        continue
    fi

    if [[ -d "$file" ]]; then
        echo "lint-shell-files: directory input must be inside repo root: $file" >&2
        exit 1
    fi

    if [[ -e "$file" ]]; then
        lint_files+=("$file")
        continue
    fi

    if [[ "$file" == *'*'* || "$file" == *'?'* || "$file" == *'['* ]]; then
        has_glob_matches=false
        while IFS= read -r expanded; do
            [[ -z "$expanded" ]] && continue
            has_glob_matches=true
            lint_files+=("${expanded#"$REPO_ROOT/"}")
        done < <(compgen -G "$REPO_ROOT/$file" || true)
        if [[ "$has_glob_matches" == true ]]; then
            continue
        fi
    fi

    echo "lint-shell-files: missing file or pattern: $file (restore or unstage removed files before linting)" >&2
    exit 1
done

if [[ ${#lint_files[@]} -eq 0 ]]; then
    echo "lint-shell-files: no shell files resolved from input" >&2
    exit 1
fi

(
    cd "$REPO_ROOT"
    shellcheck -x -- "${lint_files[@]}"
)
