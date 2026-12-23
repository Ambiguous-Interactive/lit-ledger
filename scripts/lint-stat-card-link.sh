#!/usr/bin/env bash
# =============================================================================
# lint-stat-card-link.sh
#
# Belt-guard against ad-hoc "<StatCard>" uses that are neither wrapped in a
# <Link>/<a> ancestor nor carry a `to`/`href`/`as="static"` attribute —
# cases where the authoritative ESLint rule
# `lit-ledger/stat-card-must-link` would fire.
#
# This is the "belt" half. The ESLint rule is the authoritative suspenders
# that walks the JSX AST, handles aliases, and respects the full exemption
# set. The grep script is a narrow, fast last-mile check scoped to the
# common string-literal shape (`<StatCard ...`). See
# `.llm/skills/ui-ux-patterns/SKILL.md#clickability-contract`.
#
# For every `<StatCard` occurrence under web/src/ we inspect the line plus
# the preceding 10 lines. If NONE of these markers appear in that window,
# we report the site as a violation:
#   - `<Link`                     (ancestor JSX Link opener)
#   - `to=`                       (`to=` prop on StatCard itself)
#   - `href=`                     (`href=` prop on StatCard itself)
#   - `as="static"`               (explicit opt-out prop — primary escape hatch)
#
# Note: alias imports like `import { StatCard as Foo }` are not matched by
# the grep (which looks for `<StatCard`). The authoritative ESLint rule
# walks the AST and honors the underlying identifier.
#
# Files StatCard.tsx (the primitive) and web/src/components/__tests__/** are
# skipped — they legitimately instantiate the bare/static branches.
#
# Exits:
#   0 — no violations
#   1 — at least one violation
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

SEARCH_ROOT="$REPO_ROOT/web/src"

if [[ ! -d "$SEARCH_ROOT" ]]; then
    echo "lint-stat-card-link: $SEARCH_ROOT not present, skipping" >&2
    exit 0
fi

CONTEXT_LINES=10

# Collect .tsx files via git so we honor .gitignore and pick up untracked
# working-tree files; fall back to `find` when not in a git repo (e.g. a
# fixture run from a sparse tmpdir).
tsx_files=()
if git -C "$REPO_ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    while IFS= read -r rel; do
        [[ -z "$rel" ]] && continue
        tsx_files+=("$REPO_ROOT/$rel")
    done < <(git -C "$REPO_ROOT" ls-files --cached --others --exclude-standard -- \
        'web/src/**/*.tsx' 'web/src/*.tsx')
else
    while IFS= read -r -d '' f; do
        tsx_files+=("$f")
    done < <(find "$SEARCH_ROOT" -type f -name '*.tsx' -print0)
fi

if [[ ${#tsx_files[@]} -eq 0 ]]; then
    echo "lint-stat-card-link: no .tsx files found under web/src" >&2
    exit 0
fi

violations=0
LINK_MARKER_RE='<Link|to=|href=|as="static"'

is_exempt() {
    local file="$1"
    # Normalize in case callers pass an abs or rel path.
    case "$file" in
        *"/components/StatCard.tsx") return 0 ;;
        *"/components/__tests__/"*) return 0 ;;
    esac
    return 1
}

report() {
    if [[ $violations -eq 0 ]]; then
        echo "" >&2
        echo "[lint-stat-card-link] <StatCard> usages without link wrapper / to / as=\"static\":" >&2
        echo "" >&2
    fi
    echo "  $1" >&2
    violations=$((violations + 1))
}

grep_statcard_matches() {
    local file="$1"
    local output_file="$2"
    local stderr_file rc
    stderr_file="$(mktemp)"
    set +e
    grep -nE '<StatCard([[:space:]]|/)' "$file" >"$output_file" 2>"$stderr_file"
    rc=$?
    set -e
    if [[ "$rc" -eq 0 || "$rc" -eq 1 ]]; then
        rm -f "$stderr_file"
        return "$rc"
    fi
    echo "lint-stat-card-link: grep failed while scanning $file (exit=$rc)" >&2
    if [[ -s "$stderr_file" ]]; then
        sed 's/^/  /' "$stderr_file" >&2
    fi
    rm -f "$stderr_file"
    exit "$rc"
}

for file in "${tsx_files[@]}"; do
    if is_exempt "$file"; then
        continue
    fi
    # Collect matching lines (line-numbered). grep exit 1 = no matches; any
    # other non-zero is a hard error, surface it to the caller.
    # Only match real JSX openers: `<StatCard ` (attributes follow) or
    # `<StatCard/` (self-closing). A bare `<StatCard>` without attributes
    # would always fail the rule anyway, but rejecting it here would also
    # flag prose like "<Card> or <StatCard>" in comments. We accept the
    # narrow false-negative (an attribute-less StatCard closer in prose)
    # in exchange for no false positives on comments.
    matches_file="$(mktemp)"
    grep_statcard_matches "$file" "$matches_file" || {
        rm -f "$matches_file"
        continue
    }
    matches="$(cat "$matches_file")"
    rm -f "$matches_file"
    if [[ -z "$matches" ]]; then
        continue
    fi
    while IFS= read -r hit; do
        [[ -z "$hit" ]] && continue
        lineno="${hit%%:*}"
        # Build a window: up to CONTEXT_LINES before the hit line through
        # the hit line itself. awk is robust to CRLF / tabs.
        start=$(( lineno - CONTEXT_LINES ))
        if [[ $start -lt 1 ]]; then start=1; fi
        window="$(awk -v a="$start" -v b="$lineno" 'NR>=a && NR<=b' "$file")"

        if [[ "$window" =~ $LINK_MARKER_RE ]]; then
            continue
        fi
        rel="${file#"$REPO_ROOT"/}"
        report "$rel:$lineno: ${hit#*:}"
    done <<< "$matches"
done

if [[ $violations -gt 0 ]]; then
    cat >&2 <<'EOF'

Every <StatCard> must be wrapped in a <Link to=...> or set a `to`/`href` prop
(or `as="static"` for deliberately non-navigable stats).
See .llm/skills/ui-ux-patterns/SKILL.md#clickability-contract.

If this is genuinely a non-navigable stat surface, either:
    - set `as="static"` on the <StatCard> (typed opt-out).

EOF
    echo "[lint-stat-card-link] FAIL: $violations violation(s)" >&2
    exit 1
fi

echo "[lint-stat-card-link] OK: every <StatCard> has a link wrapper / prop / opt-out" >&2
exit 0
