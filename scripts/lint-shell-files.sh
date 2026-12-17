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

readonly LINT_SHELL_FILES_SKIP_MISSING="${LINT_SHELL_FILES_SKIP_MISSING:-0}"

validate_shellcheck_disable_pairs() {
    local file="$1"
    local line_num=""
    local directive=""
    local trap_line=""
    local trap_target=""
    local function_line=""
    local function_pattern=""
    local preceding_line=""
    local disable_codes=""
    local disable_csv=""
    local has_sc2317=false
    local has_sc2329=false

    while IFS=: read -r line_num directive; do
        [[ -z "$line_num" ]] && continue

        disable_codes="${directive#*disable=}"
        disable_codes="${disable_codes%%#*}"
        disable_codes="${disable_codes//[[:space:]]/}"
        disable_csv=",${disable_codes},"
        has_sc2317=false
        has_sc2329=false
        [[ "$disable_csv" == *,SC2317,* ]] && has_sc2317=true
        [[ "$disable_csv" == *,SC2329,* ]] && has_sc2329=true

        if [[ "$has_sc2317" == true || "$has_sc2329" == true ]]; then
            if [[ "$has_sc2317" != "$has_sc2329" ]]; then
                echo "lint-shell-files: $file:$line_num shellcheck disables for indirect-invocation suppressions must pair SC2317 and SC2329" >&2
                echo "lint-shell-files: use '# shellcheck disable=SC2317,SC2329'" >&2
                return 1
            fi
        fi
    done < <(grep -nE '^[[:space:]]*#[[:space:]]*shellcheck[[:space:]]+disable=' "$file" || true)

    # Test scripts frequently embed shell fixtures in heredocs. Keep
    # directive pairing enforced, but skip trap-target adjacency checks.
    if [[ "$file" == *.test.sh ]]; then
        return 0
    fi

    # Trap-invoked functions need a paired disable directly above the
    # function definition because shellcheck can report either SC2317 or
    # SC2329 depending on version and control-flow inference changes.
    while IFS=: read -r trap_line trap_target; do
        [[ -z "$trap_target" ]] && continue

        function_pattern="^[[:space:]]*(function[[:space:]]+)?${trap_target}[[:space:]]*\(\)[[:space:]]*\{"
        function_line="$(grep -nE "$function_pattern" "$file" | head -n 1 | cut -d: -f1)"
        [[ -z "$function_line" ]] && continue

        preceding_line=""
        if [[ "$function_line" -gt 1 ]]; then
            preceding_line="$(sed -n "$((function_line - 1))p" "$file")"
        fi

        if [[ "$preceding_line" != *"shellcheck"*"disable="* || "$preceding_line" != *SC2317* || "$preceding_line" != *SC2329* ]]; then
            echo "lint-shell-files: $file:$function_line trap target '$trap_target' must be preceded by '# shellcheck disable=SC2317,SC2329'" >&2
            echo "lint-shell-files: trap reference at line $trap_line" >&2
            return 1
        fi
    done < <(awk '
        /^[[:space:]]*trap[[:space:]]+[A-Za-z_][A-Za-z0-9_]*[[:space:]]/ {
            target = $2
            if (!(target in seen)) {
                print NR ":" target
                seen[target] = 1
            }
        }
    ' "$file")
}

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
skipped_missing=0
for file in "$@"; do
    normalized_path="$(to_repo_relative_if_under_root "$file")"

    if [[ -d "$REPO_ROOT/$normalized_path" ]]; then
        # Directory inputs expand recursively to tracked shell scripts under repo root.
        dir_path="${normalized_path%/}"
        while IFS= read -r match; do
            lint_files+=("$match")
        done < <(git -C "$REPO_ROOT" ls-files -- "$dir_path/*.sh" "$dir_path/**/*.sh")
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

    if [[ "$LINT_SHELL_FILES_SKIP_MISSING" == "1" ]]; then
        echo "lint-shell-files: skipping missing volatile file: $file" >&2
        skipped_missing=$((skipped_missing + 1))
        continue
    fi

    echo "lint-shell-files: missing file or pattern: $file (restore or unstage removed files before linting)" >&2
    exit 1
done

if [[ ${#lint_files[@]} -eq 0 ]]; then
    if [[ "$LINT_SHELL_FILES_SKIP_MISSING" == "1" && "$skipped_missing" -gt 0 ]]; then
        echo "lint-shell-files: no shell files remained after skipping volatile missing files"
        exit 0
    fi
    echo "lint-shell-files: no shell files resolved from input" >&2
    exit 1
fi

(
    cd "$REPO_ROOT"
    checked_files=()
    for file in "${lint_files[@]}"; do
        if [[ "$LINT_SHELL_FILES_SKIP_MISSING" == "1" && ! -e "$file" ]]; then
            echo "lint-shell-files: skipping missing volatile file: $file" >&2
            skipped_missing=$((skipped_missing + 1))
            continue
        fi
        validate_shellcheck_disable_pairs "$file"
        checked_files+=("$file")
    done

    if [[ ${#checked_files[@]} -eq 0 ]]; then
        if [[ "$LINT_SHELL_FILES_SKIP_MISSING" == "1" && "$skipped_missing" -gt 0 ]]; then
            echo "lint-shell-files: no shell files remained after skipping volatile missing files"
            exit 0
        fi
        echo "lint-shell-files: no shell files resolved from input" >&2
        exit 1
    fi

    if [[ "$LINT_SHELL_FILES_SKIP_MISSING" != "1" ]]; then
        shellcheck -x -- "${checked_files[@]}"
        exit
    fi

    shellcheck_status=0
    for file in "${checked_files[@]}"; do
        if [[ ! -e "$file" ]]; then
            echo "lint-shell-files: skipping missing volatile file: $file" >&2
            continue
        fi
        if ! shellcheck -x -- "$file"; then
            if [[ ! -e "$file" ]]; then
                echo "lint-shell-files: skipping missing volatile file: $file" >&2
                continue
            fi
            shellcheck_status=1
        fi
    done
    exit "$shellcheck_status"
)
