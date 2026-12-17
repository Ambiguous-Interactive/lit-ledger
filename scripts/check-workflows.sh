#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

cd "$REPO_ROOT"

shopt -s nullglob
workflow_files=(.github/workflows/*.yml .github/workflows/*.yaml)
shopt -u nullglob

if [[ ${#workflow_files[@]} -eq 0 ]]; then
    echo "No GitHub workflow files found under .github/workflows" >&2
    exit 1
fi

case "$(uname -s 2>/dev/null || echo unknown)" in
    MINGW*|MSYS*|CYGWIN*)
        if [[ -z "${TOOL_DISPATCH_PWSH_OK:-}" ]]; then
            if bash "$REPO_ROOT/scripts/run-pwsh.sh" --check >/dev/null 2>&1; then
                TOOL_DISPATCH_PWSH_OK=1
            else
                TOOL_DISPATCH_PWSH_OK=0
            fi
            export TOOL_DISPATCH_PWSH_OK
        fi
        ;;
esac

bash "$REPO_ROOT/scripts/tools/tool-dispatch.sh" run actionlint "${workflow_files[@]}"
bash "$REPO_ROOT/scripts/tools/tool-dispatch.sh" run yamllint --strict -c .yamllint .github/workflows .github/dependabot.yml

echo "workflow lint checks passed"
