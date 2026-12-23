#!/usr/bin/env bash
# =============================================================================
# lint-path-inputs.sh
#
# Guardrail against bare <Input> fields for server-side filesystem paths.
# Every UI that collects a filesystem path MUST use <PathInputWithBrowser>
# from @/components/filesystem. See .llm/skills/ui-path-inputs/SKILL.md.
#
# This is the "belt" half of a belt-and-suspenders setup. The custom
# ESLint rule `lit-ledger/no-bare-path-input` (see
# web/eslint-rules/no-bare-path-input.js) is the authoritative "suspenders"
# half — it walks the JSX AST, handles template literals, honors disable
# comments, and is what you should rely on during authoring. This grep
# script is a narrow, fast, last-mile sanity check for pre-push and CI,
# deliberately scoped to the three most common string-literal shapes.
#
# Exits:
#   0 — no violations
#   1 — at least one violation (message printed to stderr)
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

SEARCH_ROOT="$REPO_ROOT/web/src"

if [[ ! -d "$SEARCH_ROOT" ]]; then
    # No frontend tree — nothing to lint. Exit clean so the target is a no-op
    # on stripped-down checkouts (e.g. backend-only CI matrix cells).
    echo "lint-path-inputs: $SEARCH_ROOT not present, skipping" >&2
    exit 0
fi

# Patterns that indicate a bare <Input> is collecting a filesystem path.
# Kept narrow on purpose — the authoritative check is the ESLint rule.
# Three shapes only:
#   1. double-quoted JSX attribute: placeholder="/path/to/..."
#   2. single-quoted JSX attribute: placeholder='/path/to/...'
#   3. bare "/path" or "/path/..." literal inside a double-quoted attribute
#
# A line is reported as a violation only if:
#   - it matches one of the patterns below, AND
#   - it does NOT carry the escape-hatch marker AS A JSX ATTRIBUTE on the
#     same line (see ESCAPE_HATCH_RE below).
PATTERNS=(
    'placeholder="[^"]*/path/to/[^"]*"'
    "placeholder='[^']*/path/to/[^']*'"
    'placeholder="/path(/[^"]*)?"'
)

# Escape-hatch marker. To avoid bypass via comments that merely mention the
# string, require it to appear as a JSX attribute: preceded by whitespace or
# `<` / start-of-line, with either a double- or single-quoted value.
# Matching is case-sensitive on the attribute name (JSX attrs are).
ESCAPE_HATCH_RE='(^|[[:space:]<])data-pathinput-override=("allowed"|'"'"'allowed'"'"')'

# Comment guard: if the marker appears inside a /* ... */ block-comment span
# on the same line, it must NOT count. This prevents the obvious bypass
# `<Input placeholder="/path/to/x" /* data-pathinput-override="allowed" */ />`.
# We approximate "inside a /* ... */ on this line" as: the character run
# `/\*[^*]*data-pathinput-override=` on the same line, where no intervening
# `*/` closes the comment before the marker.
COMMENT_BYPASS_RE='/\*([^*]|\*[^/])*data-pathinput-override='

# Collect files to scan via git so we honor .gitignore and only check
# source-controlled .tsx files. Fall back to find when outside a git repo
# (e.g. sparse CI checkout without history).
tsx_files=()
if git -C "$REPO_ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    # Include both tracked files and untracked (but not ignored) files so
    # an in-progress regression file that hasn't been `git add`ed yet is
    # still caught by lint/CI/hook invocations.
    while IFS= read -r line; do
        [[ -z "$line" ]] && continue
        tsx_files+=("$REPO_ROOT/$line")
    done < <(git -C "$REPO_ROOT" ls-files --cached --others --exclude-standard -- \
        'web/src/**/*.tsx' 'web/src/*.tsx')
else
    while IFS= read -r -d '' line; do
        tsx_files+=("$line")
    done < <(find "$SEARCH_ROOT" -type f -name '*.tsx' -print0)
fi

if [[ ${#tsx_files[@]} -eq 0 ]]; then
    echo "lint-path-inputs: no .tsx files found under web/src" >&2
    exit 0
fi

violations=0
tmp_matches="$(mktemp)"
raw_matches="$(mktemp)"
# shellcheck disable=SC2064
trap "rm -f '$tmp_matches' '$raw_matches'" EXIT

grep_path_matches() {
    local pattern="$1"
    local stderr_file rc
    stderr_file="$(mktemp)"
    set +e
    grep -EHnIi -- "$pattern" "${tsx_files[@]}" >>"$raw_matches" 2>"$stderr_file"
    rc=$?
    set -e
    if [[ "$rc" -eq 0 || "$rc" -eq 1 ]]; then
        rm -f "$stderr_file"
        return "$rc"
    fi
    echo "lint-path-inputs: grep failed while scanning path placeholders (exit=$rc)" >&2
    echo "  pattern: $pattern" >&2
    if [[ -s "$stderr_file" ]]; then
        sed 's/^/  /' "$stderr_file" >&2
    fi
    rm -f "$stderr_file"
    exit "$rc"
}

for pattern in "${PATTERNS[@]}"; do
    # grep -E, -I (ignore binary), -n (line number), -H (filename), -i (case insensitive)
    # No -r so we explicitly control the file list.
    grep_path_matches "$pattern" || true
done

# Deduplicate: the same line can match more than one pattern (e.g. both
# "/path/" and "/path/to/"). Report each violating line once.
if [[ -s "$raw_matches" ]]; then
    sort -u "$raw_matches" > "$tmp_matches"
fi

if [[ -s "$tmp_matches" ]]; then
    # Filter out lines that carry the escape-hatch marker *as a JSX attribute*.
    # A raw substring match would let a comment like
    #   /* data-pathinput-override="allowed" */
    # silently bypass the grep guardrail; the regex-anchored form below
    # requires whitespace or `<` (or start-of-line) before the attribute name,
    # matching how JSX attributes actually appear. We additionally reject
    # lines where the marker is clearly inside a block comment span.
    while IFS= read -r line; do
        if [[ "$line" =~ $ESCAPE_HATCH_RE ]] \
            && ! [[ "$line" =~ $COMMENT_BYPASS_RE ]]; then
            continue
        fi
        if [[ $violations -eq 0 ]]; then
            echo "" >&2
            echo "[lint-path-inputs] Bare <Input> path placeholders detected." >&2
            echo "" >&2
        fi
        echo "  $line" >&2
        violations=$((violations + 1))
    done < "$tmp_matches"
fi

if [[ $violations -gt 0 ]]; then
    echo "" >&2
    echo "Use <PathInputWithBrowser> from @/components/filesystem for any" >&2
    echo "server-side filesystem path field. See:" >&2
    echo "  .llm/skills/ui-path-inputs/SKILL.md" >&2
    echo "  web/src/components/filesystem/PathInputWithBrowser.tsx" >&2
    echo "" >&2
    echo "If this is genuinely NOT a server filesystem path, mark the element" >&2
    echo 'with data-pathinput-override="allowed" and add an eslint-disable' >&2
    echo "comment explaining the exemption." >&2
    echo "" >&2
    echo "[lint-path-inputs] FAIL: $violations violation(s)" >&2
    exit 1
fi

# Success message goes to stderr to keep stdout clean for composability
# (e.g. piping into other tools). Callers that want quiet success can
# redirect 2>/dev/null.
echo "[lint-path-inputs] OK: no bare <Input> path placeholders found" >&2
exit 0
