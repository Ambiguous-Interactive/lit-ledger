#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

cd "$REPO_ROOT"

if ! command -v actionlint >/dev/null 2>&1; then
    echo "actionlint is required. Install with: go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12" >&2
    echo "Ensure \$(go env GOPATH)/bin is on PATH after install." >&2
    exit 1
fi

if ! command -v yamllint >/dev/null 2>&1; then
    echo "yamllint is required. Install with: python3 -m pip install --user yamllint" >&2
    exit 1
fi

actionlint .github/workflows/*.yml
yamllint -c .yamllint .github/workflows .github/dependabot.yml

echo "workflow lint checks passed"
