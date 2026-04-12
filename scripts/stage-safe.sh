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

echo "stage:safe completed"
