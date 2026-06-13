#!/usr/bin/env bash
set -euo pipefail

# Exec-bit contract for shebang-bearing scripts. By default it verifies every
# tracked file whose first byte is a shebang (`#!`) has git mode 100755 in the
# index — regardless of the directory it lives in. With `--staged`, it checks
# only staged additions/copies/modifications so hooks can run a fast commit-
# scoped guard. With `--staged --fix`, safe violations are repaired by updating
# the git index mode; on filemode-aware worktrees the worktree mode is repaired
# too. On native Windows/filemode-blind mounts the index repair is sufficient.
#
# Failure mode this guards against: on WSL2 / devcontainer mounts the
# filesystem reports `-rwxrwxrwx` for everything regardless of git's stored
# mode, so a contributor who creates a new script and tests it locally with
# `./scripts/foo.sh` sees it work — but `git add foo.sh` records mode
# 100644, and the very same path on Windows / Linux CI runners is
# unexecutable. Several scripts in commit 9152bb3 ("Fix dev scripts")
# landed this way, breaking clean-node-modules-contracts.test.sh with:
#     scripts/clean-node-modules.sh must be executable.
# This contract is the shift-left fence so the same class never recurs.
#
# Coverage: every tracked file in the repo. Per-directory globs were
# previously used (scripts/, .githooks/) but that missed real shebang
# scripts under .claude/hooks/ and .devcontainer/. The shebang-byte test is
# the only reliable selector — anything else is a maintenance burden that
# silently drifts.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$REPO_ROOT"

mode="tracked"
fix_mode=false
while [[ $# -gt 0 ]]; do
    case "${1:-}" in
        --staged)
            mode="staged"
            ;;
        --fix)
            fix_mode=true
            ;;
        *)
            echo "usage: $0 [--staged] [--fix]" >&2
            exit 2
            ;;
    esac
    shift
done

if [[ "$fix_mode" == "true" && "$mode" != "staged" ]]; then
    echo "usage: $0 [--staged] [--fix]" >&2
    echo "--fix requires --staged; refusing to mutate the full tracked index" >&2
    exit 2
fi

if [[ "$mode" == "staged" ]]; then
    contract_init "exec-bit invariants on staged shebang-bearing scripts"
else
    contract_init "exec-bit invariants on shebang-bearing scripts"
fi

# scripts/lib/* is sourced (`source path/to/lib.sh`), never executed. POSIX
# does not require sourced files to be executable, and forcing +x there
# would mislead readers about the intended invocation surface.
#
candidate_paths=()
if [[ "$mode" == "staged" ]]; then
    while IFS= read -r -d '' path; do
        candidate_paths+=("$path")
    done < <(git diff --cached --name-only -z --diff-filter=ACMR)
else
    while IFS= read -r -d '' path; do
        candidate_paths+=("$path")
    done < <(git ls-files -z)
fi

checked_shebangs=0
skipped_source_only=0
fixed_modes=0
repair_failed=false
shebang_candidate_paths=()
index_modes=()
index_shas=()
index_paths=()

quote_shell_arg() {
    printf '%q' "$1"
}

literal_pathspec() {
    printf ':(literal)%s' "$1"
}

load_index_metadata() {
    local path pathspecs=() record meta mode_field sha_field stage_field record_path

    index_modes=()
    index_shas=()
    index_paths=()

    if [[ ${#candidate_paths[@]} -eq 0 ]]; then
        return 0
    fi

    for path in "${candidate_paths[@]}"; do
        pathspecs+=("$(literal_pathspec "$path")")
    done

    while IFS= read -r -d '' record; do
        meta="${record%%$'\t'*}"
        record_path="${record#*$'\t'}"
        # shellcheck disable=SC2086 # git ls-files metadata is three whitespace-separated fields.
        set -- $meta
        mode_field="${1:-}"
        sha_field="${2:-}"
        stage_field="${3:-}"
        [[ "$stage_field" != "0" ]] && continue
        index_modes+=("$mode_field")
        index_shas+=("$sha_field")
        index_paths+=("$record_path")
    done < <(git ls-files --stage -z -- "${pathspecs[@]}")
}

lookup_index_metadata() {
    local path="$1"
    local out_mode_var="$2"
    local out_sha_var="$3"
    local i

    for ((i = 0; i < ${#index_paths[@]}; i++)); do
        if [[ "${index_paths[$i]}" == "$path" ]]; then
            printf -v "$out_mode_var" '%s' "${index_modes[$i]}"
            printf -v "$out_sha_var" '%s' "${index_shas[$i]}"
            return 0
        fi
    done

    printf -v "$out_mode_var" '%s' ''
    printf -v "$out_sha_var" '%s' ''
    return 1
}

git_tracks_filemode() {
    local value
    if value="$(git config --type=bool core.filemode 2>/dev/null)"; then
        [[ "$value" == "true" ]]
        return
    fi
    return 1
}

repair_executable_modes() {
    local paths=("$@")
    local path git_mode git_sha failed=0 tracks_filemode=false index_info_tmp

    if [[ ${#paths[@]} -eq 0 ]]; then
        return 0
    fi

    if git_tracks_filemode; then
        tracks_filemode=true
    fi
    if ! contract_assign_temp_file \
        index_info_tmp \
        "executable mode repair index-info temp file must be creatable" \
        "$0" \
        "tempfile"; then
        return 1
    fi
    trap 'rm -f "$index_info_tmp"' RETURN

    for path in "${paths[@]}"; do
        git_mode=""
        git_sha=""
        if ! lookup_index_metadata "$path" git_mode git_sha || [[ -z "$git_sha" ]]; then
            echo "cannot repair executable git mode for missing index entry: $path" >&2
            failed=1
            continue
        fi

        if [[ "$tracks_filemode" == true && -e "$path" ]]; then
            if ! chmod +x -- "$path"; then
                echo "cannot repair executable worktree mode: $path" >&2
                failed=1
            fi
        fi

        printf '100755 %s\t%s\0' "$git_sha" "$path" >>"$index_info_tmp"
    done

    if [[ -s "$index_info_tmp" ]] && ! git update-index -z --index-info <"$index_info_tmp"; then
        echo "cannot repair executable git index modes" >&2
        failed=1
    fi

    rm -f "$index_info_tmp"
    trap - RETURN
    return "$failed"
}

prefilter_shebang_candidates() {
    local tmp rc=0 pathspecs=() path line _match

    if [[ ${#candidate_paths[@]} -eq 0 ]]; then
        return 0
    fi

    for path in "${candidate_paths[@]}"; do
        pathspecs+=("$(literal_pathspec "$path")")
    done

    if ! contract_assign_temp_file \
        tmp \
        "shebang prefilter temp file must be creatable" \
        "$0" \
        "tempfile"; then
        contract_finish
    fi
    set +e
    git grep -n -z --cached -e '^#!' -- "${pathspecs[@]}" >"$tmp"
    rc=$?
    set -e
    if [[ "$rc" -eq 0 ]]; then
        while IFS= read -r -d '' path && IFS= read -r -d '' line && IFS= read -r _match; do
            if [[ "$line" == "1" ]]; then
                shebang_candidate_paths+=("$path")
            fi
        done <"$tmp"
        rm -f "$tmp"
        return 0
    fi

    rm -f "$tmp"
    if [[ "$rc" -eq 1 ]]; then
        return 0
    fi

    echo "git grep failed while prefiltering shebang-bearing files (exit=$rc)" >&2
    exit "$rc"
}

load_index_metadata
prefilter_shebang_candidates

repair_paths=()
for path in "${shebang_candidate_paths[@]+"${shebang_candidate_paths[@]}"}"; do
    [[ -z "$path" ]] && continue
    git_mode=""

    case "$path" in
        scripts/lib/*)
            skipped_source_only=$((skipped_source_only + 1))
            continue
            ;;
    esac

    checked_shebangs=$((checked_shebangs + 1))
    lookup_index_metadata "$path" git_mode _unused_sha || true
    if [[ "$git_mode" != "100755" ]]; then
        if [[ "$fix_mode" == "true" ]]; then
            repair_paths+=("$path")
            continue
        fi
        quoted_path="$(quote_shell_arg "./$path")"
        if [[ -e "$path" ]]; then
            if [[ -x "$path" ]]; then
                worktree_exec="yes"
            else
                worktree_exec="no"
            fi
        else
            worktree_exec="missing"
        fi
        contract_record_failure \
            "shebang-bearing script must have git mode 100755" \
            "$path" \
            "git-index-mode (currently ${git_mode:-missing}; worktree-executable=$worktree_exec)" \
            "git update-index --chmod=+x -- $quoted_path"
    fi
done

if [[ "$fix_mode" == "true" && ${#repair_paths[@]} -gt 0 ]]; then
    if ! repair_executable_modes "${repair_paths[@]}"; then
        echo "batch executable git-mode repair failed for ${#repair_paths[@]} path(s)" >&2
        repair_failed=true
    fi

    load_index_metadata
    for path in "${repair_paths[@]}"; do
        git_mode=""
        lookup_index_metadata "$path" git_mode _unused_sha || true
        if [[ "$git_mode" == "100755" ]]; then
            fixed_modes=$((fixed_modes + 1))
            echo "Auto-repaired executable git mode: $path"
            continue
        fi

        quoted_path="$(quote_shell_arg "./$path")"
        if [[ -e "$path" ]]; then
            if [[ -x "$path" ]]; then
                worktree_exec="yes"
            else
                worktree_exec="no"
            fi
        else
            worktree_exec="missing"
        fi
        contract_record_failure \
            "shebang-bearing script must have git mode 100755" \
            "$path" \
            "git-index-mode (currently ${git_mode:-missing}; worktree-executable=$worktree_exec)" \
            "git update-index --chmod=+x -- $quoted_path"
    done
fi

if [[ "$repair_failed" == "true" ]]; then
    contract_record_failure \
        "executable mode repair must complete without worktree or index errors" \
        "$0" \
        "repair" \
        "see repair diagnostics above"
fi

echo "Exec-bit diagnostics: mode=$mode fix=$fix_mode paths=${#candidate_paths[@]} prefilter=${#shebang_candidate_paths[@]} shebangs=$checked_shebangs skipped-source-only=$skipped_source_only fixed=$fixed_modes"

contract_finish
