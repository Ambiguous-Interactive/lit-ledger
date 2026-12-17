#!/usr/bin/env bash
set -euo pipefail

# Workflow lint dependency preflight.
#
# Delegates to the hermetic tool dispatcher at scripts/tools/tool-dispatch.sh
# so yamllint resolves as `<python> -m yamllint` (no PATH-based wrapper
# discovery — fixes the Windows hook failure where pip reported
# "Requirement already satisfied" yet `command -v yamllint` failed because
# the user-base Scripts directory was not on PATH) and actionlint resolves
# from a repo-local checksum-verified cache under .cache/tools/.
#
# Pinned reference for actionlint-install-contracts.test.sh / fallback
# guidance (the contract scans for these literal strings; they remain the
# documented one-shot manual recovery when the dispatcher itself fails):
#   actionlint: go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
#   yamllint: python3 -m pip install --user yamllint==1.38.0

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

if ! bash "$REPO_ROOT/scripts/tools/tool-dispatch.sh" warm actionlint yamllint; then
    {
        echo "Failed to warm workflow lint tool cache via tool-dispatch."
        echo "Manual recovery (pinned):"
        echo "  actionlint: go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12"
        echo "  yamllint:   python3 -m pip install --user yamllint==1.38.0"
        echo "If your environment ships pwsh, retrying with scripts/run-pwsh.sh may provide better diagnostics."
    } >&2
    exit 1
fi

echo "Workflow lint dependencies are present"
