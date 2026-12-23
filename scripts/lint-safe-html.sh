#!/usr/bin/env bash
# =============================================================================
# lint-safe-html.sh
#
# Guardrail: every use of `dangerouslySetInnerHTML` in the frontend tree
# MUST live inside the single sanctioned wrapper,
# web/src/components/SafeHtml.tsx. This is the belt half of a
# belt-and-suspenders setup — the ESLint rule
# `lit-ledger/no-raw-dangerous-html` is the authoritative suspenders at
# authoring time. See .llm/skills/ui-safe-html/SKILL.md.
#
# Exits:
#   0 — no violations
#   1 — at least one violation (printed to stderr)
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

SEARCH_ROOT="$REPO_ROOT/web/src"
ALLOW_FILE="web/src/components/SafeHtml.tsx"

if [[ ! -d "$SEARCH_ROOT" ]]; then
    echo "lint-safe-html: $SEARCH_ROOT not present, skipping" >&2
    exit 0
fi

# Collect files to scan via git so we honor .gitignore and only check
# source-controlled .tsx/.ts files. Fall back to find when outside a git repo.
files=()
if git -C "$REPO_ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    while IFS= read -r line; do
        [[ -z "$line" ]] && continue
        files+=("$REPO_ROOT/$line")
    done < <(git -C "$REPO_ROOT" ls-files --cached --others --exclude-standard -- \
        'web/src/**/*.tsx' 'web/src/**/*.ts' 'web/src/*.tsx' 'web/src/*.ts')
else
    while IFS= read -r -d '' line; do
        files+=("$line")
    done < <(find "$SEARCH_ROOT" -type f \( -name '*.tsx' -o -name '*.ts' \) -print0)
fi

if [[ ${#files[@]} -eq 0 ]]; then
    echo "lint-safe-html: no .ts/.tsx files found under web/src" >&2
    exit 0
fi

violations=0
raw_matches="$(mktemp)"
# shellcheck disable=SC2064
trap "rm -f '$raw_matches'" EXIT

if grep -HnI --fixed-strings -- 'dangerouslySetInnerHTML' "${files[@]}" \
    >"$raw_matches" 2>/dev/null; then
    :
fi

if [[ -s "$raw_matches" ]]; then
    while IFS= read -r line; do
        # Strip the repo root prefix for allowlist comparison.
        file="${line%%:*}"
        rel="${file#"$REPO_ROOT"/}"
        if [[ "$rel" == "$ALLOW_FILE" ]]; then
            continue
        fi
        if [[ $violations -eq 0 ]]; then
            echo "" >&2
            echo "[lint-safe-html] Raw dangerouslySetInnerHTML usage detected outside $ALLOW_FILE." >&2
            echo "" >&2
        fi
        echo "  $line" >&2
        violations=$((violations + 1))
    done < "$raw_matches"
fi

if [[ $violations -gt 0 ]]; then
    echo "" >&2
    echo "Use <SafeHtml> from @/components/SafeHtml instead of raw" >&2
    echo "dangerouslySetInnerHTML. See .llm/skills/ui-safe-html/SKILL.md." >&2
    echo "" >&2
    echo "[lint-safe-html] FAIL: $violations violation(s)" >&2
    exit 1
fi

echo "[lint-safe-html] OK: no raw dangerouslySetInnerHTML outside $ALLOW_FILE" >&2
exit 0
