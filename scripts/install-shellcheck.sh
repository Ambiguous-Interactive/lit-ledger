#!/usr/bin/env bash
set -euo pipefail

# install-shellcheck.sh — install the shellcheck CLI when it is missing,
# for the dev-script-reliability lane's shell leg.
#
# Extracted from the `Install shellcheck` step of the
# dev-script-reliability job in .github/workflows/ci.yml so the install
# lives in a runnable, testable script instead of inline workflow YAML
# (#23). The step is idempotent: a shellcheck already on PATH
# short-circuits without touching apt. Tests exercise the cold path by
# putting fake `sudo`/`apt-get` binaries on PATH — the script adds no
# seam of its own and never evaluates variable text.
#
# Usage:
#   bash scripts/install-shellcheck.sh
#
# Exit codes: 2 usage error (unexpected arguments); 1 a failed install
# command, or no shellcheck on PATH after a claimed install.

if [[ $# -gt 0 ]]; then
    echo "install-shellcheck: usage: $0 (no arguments)" >&2
    exit 2
fi

if command -v shellcheck >/dev/null 2>&1; then
    echo "Using shellcheck from PATH"
    exit 0
fi

sudo apt-get update
sudo apt-get install -y shellcheck

command -v shellcheck >/dev/null 2>&1 || {
    echo "install-shellcheck: no shellcheck on PATH after the install command; refusing to continue" >&2
    exit 1
}
