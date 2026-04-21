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

echo "Running shift-left preflight before staging..."
npm run preflight:all-early

echo "Preflight passed. Staging requested paths/args..."
git add "$@"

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
