#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT
CHANGELOG_FILE="$REPO_ROOT/CHANGELOG.md"
readonly CHANGELOG_FILE
# The export provenance file marks a fresh export repository (ADR 0011);
# see resolve_auto_range's single-commit skip.
EXPORT_PROVENANCE_FILE="$REPO_ROOT/.public-export.json"
readonly EXPORT_PROVENANCE_FILE

# export_provenance_is_valid reports whether the provenance file parses
# as JSON and carries the export schema with the fields the writer
# always emits: a 40-hex sourceCommit and a positive fileCount. An
# ordinary single-commit repository with a stray, malformed, or
# incomplete provenance file must not reach the single-commit skip
# below.
export_provenance_is_valid() {
    if ! command -v node >/dev/null 2>&1; then
        return 1
    fi
    node -e 'const p = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8")); const hex40 = /^[0-9a-f]{40}$/.test(String(p?.sourceCommit ?? "")); process.exit(p && typeof p === "object" && p.schema === 1 && hex40 && Number.isInteger(p.fileCount) && p.fileCount > 0 ? 0 : 1);' \
        "$EXPORT_PROVENANCE_FILE" >/dev/null 2>&1
}

MODE="auto"
RELEASE_TAG=""
RANGE_OVERRIDE=""

# A fresh export repository holds exactly one commit (the export itself;
# ADR 0011). There is no history to compare, so the gate has nothing to
# enforce; resolve_auto_range returns this sentinel and the main flow
# exits successfully.
readonly SINGLE_COMMIT_RANGE="SINGLE_COMMIT"

emit_effective_changelog() {
    if [[ "$MODE" == "staged" ]]; then
        git show ':CHANGELOG.md' 2>/dev/null
        return $?
    fi

    cat "$CHANGELOG_FILE"
}

collect_changed_files_from_git() {
    local description="$1"
    shift
    local output_file=""
    output_file="$(mktemp)"

    if ! "$@" >"$output_file"; then
        rm -f "$output_file"
        echo "failed to collect changed files for ${description}" >&2
        return 1
    fi

    while IFS= read -r -d '' f; do
        changed_files+=("$f")
    done <"$output_file"

    rm -f "$output_file"
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --staged)
            MODE="staged"
            shift
            ;;
        --working-tree)
            MODE="working-tree"
            shift
            ;;
        --release-tag)
            if [[ $# -lt 2 ]]; then
                echo "--release-tag requires a tag value" >&2
                exit 1
            fi
            RELEASE_TAG="$2"
            shift 2
            ;;
        --range)
            if [[ $# -lt 2 ]]; then
                echo "--range requires a git diff range value" >&2
                exit 1
            fi
            RANGE_OVERRIDE="$2"
            shift 2
            ;;
        *)
            echo "unknown argument: $1" >&2
            exit 1
            ;;
    esac
done

if [[ "$MODE" != "staged" && ! -f "$CHANGELOG_FILE" ]]; then
    echo "missing CHANGELOG.md" >&2
    exit 1
fi

if ! changelog_content="$(emit_effective_changelog)"; then
    if [[ "$MODE" == "staged" ]]; then
        if git diff --name-only -- CHANGELOG.md | grep -q '^CHANGELOG\.md$'; then
            echo "CHANGELOG.md updates are unstaged while user-visible files are staged" >&2
            echo "fix: stage CHANGELOG.md (git add CHANGELOG.md)" >&2
        else
            echo "CHANGELOG.md must be present in the git index for staged-mode changelog checks" >&2
            echo "fix: ensure CHANGELOG.md exists and is tracked, then stage it" >&2
        fi
    else
        echo "unable to read CHANGELOG.md" >&2
    fi
    exit 1
fi

if ! grep -q '^## \[Unreleased\]' <<< "$changelog_content"; then
    echo "CHANGELOG.md must contain an [Unreleased] section" >&2
    exit 1
fi

changelog_has_release_section() {
    local tag="$1"
    awk -v header="## [${tag}]" 'index($0, header) == 1 { found=1; exit } END { exit(found ? 0 : 1) }' <<< "$changelog_content"
}

resolve_auto_range() {
    local upstream_ref=""
    local origin_head_ref=""

    if [[ -n "${CHANGELOG_DIFF_RANGE:-}" ]]; then
        printf '%s\n' "$CHANGELOG_DIFF_RANGE"
        return 0
    fi

    if [[ -n "${GITHUB_BASE_REF:-}" ]]; then
        git fetch --no-tags --depth=1 origin "$GITHUB_BASE_REF" >/dev/null 2>&1 || true
        if git rev-parse --verify "origin/$GITHUB_BASE_REF" >/dev/null 2>&1; then
            printf '%s\n' "origin/$GITHUB_BASE_REF...HEAD"
            return 0
        fi
    fi

    if upstream_ref="$(git rev-parse --abbrev-ref --symbolic-full-name '@{u}' 2>/dev/null)" &&
        git rev-parse --verify "$upstream_ref" >/dev/null 2>&1; then
        printf '%s\n' "$upstream_ref...HEAD"
        return 0
    fi

    if origin_head_ref="$(git symbolic-ref --quiet refs/remotes/origin/HEAD 2>/dev/null)" &&
        git rev-parse --verify "$origin_head_ref" >/dev/null 2>&1; then
        printf '%s\n' "$origin_head_ref...HEAD"
        return 0
    fi

    if git rev-parse --verify HEAD~1 >/dev/null 2>&1; then
        printf '%s\n' "HEAD~1...HEAD"
        return 0
    fi

    # A fresh export repository holds exactly one commit (the export
    # itself; ADR 0011) and carries valid export provenance, and the
    # skip only applies while the export gate runner (or, after the
    # O7 cutover, the public repo's own reviewed CI) announces the
    # export context. Any other single-commit repository — or one whose
    # provenance file is missing, malformed, incomplete, or forged
    # without the signal — still fails below: the skip must not launder
    # a missing range.
    if [[ "${LIT_LEDGER_PUBLIC_EXPORT:-}" == "1" ]] &&
        [[ "$(git rev-list --count HEAD 2>/dev/null)" == "1" ]] &&
        [[ -f "$EXPORT_PROVENANCE_FILE" ]] &&
        export_provenance_is_valid; then
        printf '%s\n' "$SINGLE_COMMIT_RANGE"
        return 0
    fi

    printf '\n'
}

if [[ -n "$RELEASE_TAG" ]]; then
    if ! changelog_has_release_section "$RELEASE_TAG"; then
        echo "CHANGELOG.md must contain a section for $RELEASE_TAG before release" >&2
        exit 1
    fi
fi

changed_files=()

if [[ "$MODE" == "staged" ]]; then
    if ! collect_changed_files_from_git "staged diff" git diff --cached --name-only -z --diff-filter=ACMRD; then
        exit 1
    fi
elif [[ "$MODE" == "working-tree" ]]; then
    if ! collect_changed_files_from_git "working tree diff" git diff --name-only -z --diff-filter=ACMRD HEAD; then
        exit 1
    fi

    if ! collect_changed_files_from_git "untracked files" git ls-files --others --exclude-standard -z; then
        exit 1
    fi
else
    range="$RANGE_OVERRIDE"
    single_commit_skip=false
    if [[ -z "$range" ]]; then
        range="$(resolve_auto_range)"
        if [[ "$range" == "$SINGLE_COMMIT_RANGE" ]]; then
            # The sentinel only ever comes from auto resolution: an
            # explicit --range/CHANGELOG_DIFF_RANGE value is honored
            # literally, never treated as the skip.
            single_commit_skip=true
            range=""
        fi
    fi

    if [[ "$single_commit_skip" == true ]]; then
        echo "single-commit repository: the changelog gate has no earlier commit to compare"
        exit 0
    fi

    if [[ -z "$range" ]]; then
        echo "unable to determine changelog diff range; set CHANGELOG_DIFF_RANGE or pass --range" >&2
        exit 1
    fi

    echo "changelog gate comparing range: $range"
    if ! collect_changed_files_from_git "range '$range'" git diff --name-only -z --diff-filter=ACMRD "$range"; then
        echo "invalid changelog diff range: $range" >&2
        exit 1
    fi
fi

if [[ ${#changed_files[@]} -eq 0 ]]; then
    echo "no changed files detected for changelog gate"
    exit 0
fi

is_user_visible_file() {
    local file="$1"

    case "$file" in
        *_test.go|*.test.sh|*.test.ps1|*.test.*)
            return 1
            ;;
        web/src/test/*|*__tests__/*)
            return 1
            ;;
        */testdata/*|*/fixtures/*|*/mocks/*|*/testutil/*)
            return 1
            ;;
        .goreleaser.yml|docker/*|docker-compose.yml|.github/workflows/release.yml)
            return 0
            ;;
        *.md|docs/*|progress/*|.llm/*|scripts/*|.githooks/*|.github/*)
            return 1
            ;;
        internal/*|cmd/server/*|web/src/*)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

has_user_visible=false
changelog_changed=false
user_visible_files=()

for f in "${changed_files[@]}"; do
    if [[ "$f" == "CHANGELOG.md" ]]; then
        changelog_changed=true
    fi
    if is_user_visible_file "$f"; then
        has_user_visible=true
        user_visible_files+=("$f")
    fi
done

if ! $has_user_visible; then
    echo "no user-visible file changes detected; changelog gate passed"
    exit 0
fi

if ! $changelog_changed; then
    if [[ "$MODE" == "staged" ]] && git diff --name-only -- CHANGELOG.md | grep -q '^CHANGELOG\.md$'; then
        echo "user-visible changes detected, but CHANGELOG.md updates are unstaged" >&2
        echo "stage CHANGELOG.md with: git add CHANGELOG.md" >&2
    else
        echo "user-visible changes detected, but CHANGELOG.md is not updated" >&2
    fi
    echo "changelog gate diagnostics: mode=$MODE changed_files=${#changed_files[@]} user_visible_files=${#user_visible_files[@]} changelog_changed=$changelog_changed" >&2
    echo "user-visible files requiring changelog coverage:" >&2
    for f in "${user_visible_files[@]}"; do
        echo "  - $f" >&2
    done
    exit 1
fi

unreleased_block=$(awk '
    /^## \[Unreleased\]/ { in_block=1; next }
    /^## \[/ && in_block { exit }
    in_block { print }
' <<< "$changelog_content")

if ! grep -Eq '^- ' <<< "$unreleased_block"; then
    echo "CHANGELOG.md [Unreleased] section must include at least one bullet entry for user-visible changes" >&2
    exit 1
fi

if [[ "$MODE" == "working-tree" ]]; then
    echo "changelog gate passed (working-tree preflight): detected ${#user_visible_files[@]} user-visible file(s), CHANGELOG.md updated"
else
    echo "changelog gate passed"
fi
