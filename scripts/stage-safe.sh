#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

if [[ $# -eq 0 ]]; then
    echo "usage: npm run stage:safe -- <git-add-args>" >&2
    echo "example: npm run stage:safe -- internal/api web/src" >&2
    echo "example: npm run stage:safe -- -A" >&2
    exit 1
fi

cd "$REPO_ROOT"

# Pre-warm the workflow-lint tool cache when any argument matches a workflow
# path (.github/workflows/*, .github/dependabot.yml, .yamllint, the workflow
# tool dispatcher itself, or the workflow lint registry). This makes the
# pre-commit hook's workflow lint pass cache-warm even when preflight:all-early
# is skipped (e.g. -A staging or non-workflow-touching scopes that still
# include a workflow file in the path set).
stage_safe_should_warm_tools() {
    local arg
    for arg in "$@"; do
        case "$arg" in
            .github/workflows/*|.github/dependabot.yml|.yamllint|\
            scripts/tools/tool-dispatch.sh|scripts/tools/tool-dispatch.ps1|\
            scripts/tools/registry.json)
                return 0
                ;;
        esac
    done
    return 1
}

if stage_safe_should_warm_tools "$@"; then
    echo "Workflow path detected in stage args; warming tool-dispatch cache..."
    bash "$REPO_ROOT/scripts/tools/tool-dispatch.sh" warm actionlint yamllint
fi

echo "Running shift-left preflight before staging..."
LIT_LEDGER_SKIP_PREFLIGHT_EXEC_BIT_FIX=1 npm run preflight:all-early

echo "Preflight passed. Staging requested paths/args..."
git add "$@"

echo "Repairing/verifying staged shebang executable modes..."
bash "$REPO_ROOT/scripts/exec-bit-contracts.test.sh" --staged --fix

# Keep staged changelog state aligned with user-visible staged changes.
if [[ -x "$REPO_ROOT/scripts/check-changelog.sh" ]]; then
    if ! bash "$REPO_ROOT/scripts/check-changelog.sh" --staged >/dev/null 2>&1; then
        if git diff --name-only -- CHANGELOG.md | grep -q '^CHANGELOG\.md$'; then
            echo "Detected unstaged CHANGELOG.md update; staging it automatically..."
            git add CHANGELOG.md
        fi

        if ! bash "$REPO_ROOT/scripts/check-changelog.sh" --staged; then
            echo "stage:safe aborted: staged files must satisfy changelog gate" >&2
            exit 1
        fi
    fi
fi

echo "stage:safe completed"
