#!/usr/bin/env bash
# =============================================================================
# posttooluse-shell-lint.sh
#
# Claude Code PostToolUse hook. Triggered after Edit/Write on shell scripts
# and git hooks. Reads the Claude Code hook JSON from stdin, extracts
# tool_input.file_path, and runs scripts/lint-shell-files.sh against just
# that file.
#
# Semantics:
#   - exit 0: file is outside the shell-lint scope OR shellcheck/jq is
#             missing (warn-only, do not block)
#   - exit 2: shellcheck found issues — blocks the tool result and surfaces
#             stderr back to Claude per Claude Code hook contract
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

if ! command -v jq >/dev/null 2>&1; then
    echo "[claude-hook:shell-lint] jq unavailable, skipping" >&2
    exit 0
fi

payload="$(cat)"
file_path="$(printf '%s' "$payload" | jq -r '.tool_input.file_path // empty' 2>/dev/null || true)"

if [[ -z "$file_path" ]]; then
    exit 0
fi

# Resolve to repo-relative; skip anything outside the workspace.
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
    *.sh|.githooks/pre-commit|.githooks/pre-push) ;;
    *) exit 0 ;;
esac

if [[ ! -f "$abs" ]]; then
    exit 0
fi

if ! command -v shellcheck >/dev/null 2>&1; then
    echo "[claude-hook:shell-lint] shellcheck unavailable, skipping $rel" >&2
    exit 0
fi

lint_log="$(mktemp)"
trap 'rm -f "$lint_log"' EXIT INT TERM HUP

rc=0
bash "$REPO_ROOT/scripts/lint-shell-files.sh" "$rel" >"$lint_log" 2>&1 || rc=$?
if [[ "$rc" -eq 0 ]]; then
    exit 0
fi

{
    echo "[claude-hook:shell-lint] shell lint failed for $rel"
    echo "--- lint-shell-files.sh output ---"
    cat "$lint_log"
    echo "--- end ---"
    echo "Fix the shellcheck findings above before re-running. Run locally: bash scripts/lint-shell-files.sh $rel"
} >&2

exit 2
