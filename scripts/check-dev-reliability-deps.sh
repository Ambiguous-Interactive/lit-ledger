#!/usr/bin/env bash
# Verify dependencies required by dev startup reliability checks.
#
# Extracted from the `check-dev-reliability-deps` Makefile recipe so that
# GNU Make on Windows (which defaults its recipe SHELL to cmd.exe when
# /bin/sh is unavailable) can invoke this preflight without trying — and
# failing — to parse POSIX shell syntax such as `${VAR:-}` or `if [ ... ]`.
# The Makefile recipe is now a single `bash scripts/check-dev-reliability-deps.sh`
# line that cmd.exe can execute verbatim.
#
# Honored environment variables:
#   SKIP_DEV_RELIABILITY_DEPS=1   Skip all checks (short-circuit success).
#                                  Passed through by `make ... SKIP_DEV_RELIABILITY_DEPS=1`
#                                  (Make exports command-line variables to recipes).

set -euo pipefail

if [ "${SKIP_DEV_RELIABILITY_DEPS:-}" = "1" ]; then
    echo "Dev startup reliability dependency preflight skipped (SKIP_DEV_RELIABILITY_DEPS=1)"
    exit 0
fi

missing=""
for tool in shellcheck bash node npm; do
    if ! command -v "$tool" >/dev/null 2>&1; then
        missing="$missing $tool"
    fi
done

if [ -n "$missing" ]; then
    {
        echo "Missing required tools for dev-reliability:$missing"
        echo "Install guidance:"
        echo "  Debian/Ubuntu: sudo apt-get update && sudo apt-get install -y shellcheck bash nodejs npm"
        echo "  macOS (Homebrew): brew install shellcheck bash node"
        echo "  Windows (Scoop): scoop install shellcheck nodejs (bash via Git for Windows)"
        echo "  PowerShell: install a working pwsh runtime (required for dev.ps1 checks)"
        echo "    - Debian/Ubuntu: follow Microsoft PowerShell install docs"
        echo "    - macOS (Homebrew): brew install --cask powershell"
        echo "    - Windows (Scoop): scoop install pwsh"
        echo "If you are in a dev container and tools are unexpectedly missing:"
        echo "  1. Rebuild/reopen container so .devcontainer/on-create.sh runs"
        echo "  2. Re-run: make check-dev-reliability-deps"
    } >&2
    exit 1
fi

if ! node --input-type=module -e 'await import("yaml")' >/dev/null 2>&1; then
    {
        echo "Node workspace dependencies are missing for dev-reliability (cannot import package: yaml)"
        echo "Run: npm ci"
        echo "Then re-run: make check-dev-reliability-deps"
    } >&2
    exit 1
fi

# Resolve the repo root so we can locate run-pwsh.sh regardless of the caller's
# working directory. Falling back to the script's own directory means callers
# do not have to cd into the repo root before invoking the preflight (the
# Makefile recipe and install-hooks.* both invoke us from the repo root, but
# this keeps the script robust for ad-hoc invocations).
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if repo_root="$(git -C "$script_dir" rev-parse --show-toplevel 2>/dev/null)"; then
    :
else
    repo_root="$(cd "$script_dir/.." && pwd)"
fi

if ! bash "$repo_root/scripts/run-pwsh.sh" --check >/dev/null 2>&1; then
    if command -v pwsh >/dev/null 2>&1; then
        {
            echo "PowerShell runtime is present but unusable for dev-reliability checks"
            echo "Run: bash scripts/run-pwsh.sh --check for diagnostics"
            echo "If you are in a dev container, rebuild/reopen the container and retry"
        } >&2
    else
        {
            echo "PowerShell runtime is missing for dev-reliability checks"
            echo "Install pwsh, then run: bash scripts/run-pwsh.sh --check"
        } >&2
    fi
    exit 1
fi

echo "Dev startup reliability dependencies are present"
