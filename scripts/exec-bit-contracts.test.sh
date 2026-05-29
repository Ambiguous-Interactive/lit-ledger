#!/usr/bin/env bash
set -euo pipefail

# Exec-bit contract for shebang-bearing scripts. By default it verifies every
# tracked file whose first byte is a shebang (`#!`) has git mode 100755 in the
# index — regardless of the directory it lives in. With `--staged`, it checks
# only staged additions/copies/modifications so hooks can run a fast commit-
# scoped guard.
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
case "${1:-}" in
    "")
        ;;
    --staged)
        mode="staged"
        ;;
    *)
        echo "usage: $0 [--staged]" >&2
        exit 2
        ;;
esac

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
shebang_candidate_paths=()

quote_shell_arg() {
    printf '%q' "$1"
}

literal_pathspec() {
    printf ':(literal)%s' "$1"
}

index_first_bytes() {
    local path="$1"
    local blob_sha first_bytes

    blob_sha="$(git ls-files --stage -- "$(literal_pathspec "$path")" | awk 'NR == 1 {print $2}')"
    if [[ -z "$blob_sha" ]]; then
        return 0
    fi

    # Read only the first two INDEX bytes (autocrlf-immune, binary-safe).
    # Using `git cat-file blob <sha> | head -c 2` keeps memory bounded AND avoids
    # bash's "command substitution: ignored null byte" warning that fires
    # when piping binary blobs (PNG, etc.) through $(...).
    #
    # `git cat-file | head -c 2` closes the read end of the pipe early; under
    # `set -o pipefail` the producer's SIGPIPE would normally turn the
    # whole pipeline into a failure. We disable pipefail just for this
    # one read to keep the producer's exit code from masking the result.
    set +o pipefail
    first_bytes=$(git cat-file blob "$blob_sha" 2>/dev/null | head -c 2)
    set -o pipefail

    printf '%s' "$first_bytes"
}

prefilter_shebang_candidates() {
    local tmp rc=0 pathspecs=() path

    if [[ ${#candidate_paths[@]} -eq 0 ]]; then
        return 0
    fi

    for path in "${candidate_paths[@]}"; do
        pathspecs+=("$(literal_pathspec "$path")")
    done

    tmp="$(mktemp)"
    set +e
    git grep -lz --cached -e '^#!' -- "${pathspecs[@]}" >"$tmp"
    rc=$?
    set -e
    if [[ "$rc" -eq 0 ]]; then
        while IFS= read -r -d '' path; do
            shebang_candidate_paths+=("$path")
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

prefilter_shebang_candidates

for path in "${shebang_candidate_paths[@]+"${shebang_candidate_paths[@]}"}"; do
    [[ -z "$path" ]] && continue

    first_bytes="$(index_first_bytes "$path")"
    if [[ "$first_bytes" != '#!' ]]; then
        continue
    fi

    case "$path" in
        scripts/lib/*)
            skipped_source_only=$((skipped_source_only + 1))
            continue
            ;;
    esac

    checked_shebangs=$((checked_shebangs + 1))
    git_mode=$(git ls-files --stage -- "$(literal_pathspec "$path")" | awk 'NR == 1 {print $1}')
    if [[ "$git_mode" != "100755" ]]; then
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

echo "Exec-bit diagnostics: mode=$mode paths=${#candidate_paths[@]} prefilter=${#shebang_candidate_paths[@]} shebangs=$checked_shebangs skipped-source-only=$skipped_source_only"

contract_finish
