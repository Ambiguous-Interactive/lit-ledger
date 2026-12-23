#!/usr/bin/env bash
# =============================================================================
# posttooluse-skill-sizes.sh
#
# Claude Code PostToolUse hook. Triggered after Edit/Write on files under
# .llm/skills/ or on .llm/context.md. Measures the line count of just the
# edited file and blocks if it exceeds the hard limit (and warns if it sits
# in the critical band): SKILL.md files use the issue #26 bands (150 hard /
# 140 critical); .llm/context.md keeps the original bands (300 / 280).
#
# Single-file scoping: the repo-wide `make lint-skill-sizes` still runs at
# pre-commit and in `preflight:all-early`, so latent overflow in sibling
# files is still caught there. The hook's job is to give the agent INSTANT
# feedback on the file it just touched — blocking an edit to `foo.md` with
# an error about an unrelated sibling `bar.md` is a false positive that
# erodes trust in the hook.
#
# Semantics:
#   - exit 0: file is outside skills/context scope OR size within limits OR
#             jq unavailable (warn-only)
#   - exit 2: size overflow — blocks the tool result and surfaces stderr
# =============================================================================
set -euo pipefail

# Limits mirror scripts/lint-skill-sizes.ps1 and .llm/context.md guidance.
# Issue #26: SKILL.md hard line count is 150; context.md keeps 300.
readonly SKILL_HARD_LIMIT=150
readonly SKILL_CRITICAL_THRESHOLD=140
readonly CONTEXT_HARD_LIMIT=300
readonly CONTEXT_CRITICAL_THRESHOLD=280

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

if ! command -v jq >/dev/null 2>&1; then
    echo "[claude-hook:skill-sizes] jq unavailable, skipping" >&2
    exit 0
fi

payload="$(cat)"
file_path="$(printf '%s' "$payload" | jq -r '.tool_input.file_path // empty' 2>/dev/null || true)"

if [[ -z "$file_path" ]]; then
    exit 0
fi

case "$file_path" in
    /*) abs="$file_path" ;;
    *)  abs="$REPO_ROOT/$file_path" ;;
esac

case "$abs" in
    "$REPO_ROOT"/*) ;;
    *) exit 0 ;;
esac

rel="${abs#"$REPO_ROOT"/}"

case "$rel" in
    .llm/skills/*/SKILL.md)
        hard_limit=$SKILL_HARD_LIMIT
        critical_threshold=$SKILL_CRITICAL_THRESHOLD
        ;;
    .llm/context.md)
        hard_limit=$CONTEXT_HARD_LIMIT
        critical_threshold=$CONTEXT_CRITICAL_THRESHOLD
        ;;
    *) exit 0 ;;
esac

if [[ ! -f "$abs" ]]; then
    exit 0
fi

# wc -l counts newline terminators. A final line without a trailing newline
# is still a logical line the PowerShell linter counts, so match that by
# adding 1 when the file is non-empty and does not end with \n.
line_count="$(wc -l < "$abs" | tr -d ' ')"
if [[ -s "$abs" ]] && [[ "$(tail -c1 "$abs" | wc -l | tr -d ' ')" -eq 0 ]]; then
    line_count=$((line_count + 1))
fi

if (( line_count > hard_limit )); then
    {
        echo "[claude-hook:skill-sizes] HARD LIMIT EXCEEDED"
        echo "  file:              $rel"
        echo "  current lines:     $line_count"
        echo "  hard limit:        $hard_limit"
        echo "  critical threshold: $critical_threshold (split at this point)"
        echo "  guidance:          .llm/skills/manage-skills/SKILL.md"
        echo "  run locally:       make lint-skill-sizes"
    } >&2
    exit 2
fi

if (( line_count >= critical_threshold )); then
    {
        echo "[claude-hook:skill-sizes] WARNING: critical band (soft warn, not blocking)"
        echo "  file:              $rel"
        echo "  current lines:     $line_count"
        echo "  critical threshold: $critical_threshold"
        echo "  hard limit:        $hard_limit"
        echo "  guidance:          .llm/skills/manage-skills/SKILL.md"
    } >&2
fi

exit 0
