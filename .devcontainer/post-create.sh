#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — Dev Container: Post-Create (light configuration)
# Runs after the container is created and tools are installed.
# =============================================================================
set -uo pipefail

FAILED=()
workspace_root=""

if workspace_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"; then
  if ! git config --global --get-all safe.directory 2>/dev/null | grep -Fxq -- "$workspace_root"; then
    git config --global --add safe.directory "$workspace_root" || FAILED+=("git safe.directory: workspace")
  fi
else
  FAILED+=("git safe.directory: resolve workspace")
fi

# ---------------------------------------------------------------------------
# Git aliases (container-scoped, global within container is fine)
# ---------------------------------------------------------------------------
echo ">> Configuring git aliases..."
git config --global alias.co checkout || FAILED+=("git alias: co")
git config --global alias.br branch || FAILED+=("git alias: br")
git config --global alias.ci commit || FAILED+=("git alias: ci")
git config --global alias.st status || FAILED+=("git alias: st")
git config --global alias.lg "log --oneline --graph --decorate --all" || FAILED+=("git alias: lg")
git config --global alias.last "log -1 HEAD --stat" || FAILED+=("git alias: last")
git config --global alias.unstage "reset HEAD --" || FAILED+=("git alias: unstage")

# Repo-scoped preferences (don't override user's global prefs)
git config --local pull.rebase true || FAILED+=("git config: pull.rebase")

echo "   Git configured."

# ---------------------------------------------------------------------------
# Report failures (non-fatal)
# ---------------------------------------------------------------------------
if [[ ${#FAILED[@]} -gt 0 ]]; then
  echo ""
  echo "WARNING: The following configurations failed (non-fatal):"
  for f in "${FAILED[@]}"; do
    echo "  - $f"
  done
fi

# ---------------------------------------------------------------------------
# Welcome message
# ---------------------------------------------------------------------------
echo ""
echo "╔══════════════════════════════════════════════╗"
echo "║   lit-ledger dev container is ready! 📚   ║"
echo "╠══════════════════════════════════════════════╣"
echo "║                                              ║"
echo "║  Languages:                                  ║"
printf "║    Go     %-34s ║\n" "$(go env GOVERSION | sed 's/^go//')"
printf "║    Python %-34s ║\n" "$(python3 --version | awk '{print $2}')"
printf "║    Node   %-34s ║\n" "$(node --version)"
echo "║                                              ║"
echo "║  Tools:                                      ║"
echo "║    gopls, dlv, staticcheck, golangci-lint    ║"
echo "║    ruff, mypy, pytest, shfmt                 ║"
available_ai_tools=()
if command -v claude &>/dev/null; then
  available_ai_tools+=(claude)
fi
if command -v codex &>/dev/null; then
  available_ai_tools+=(codex)
fi
if command -v opencode &>/dev/null; then
  available_ai_tools+=(opencode)
fi
if command -v nanocoder &>/dev/null; then
  available_ai_tools+=(nanocoder)
fi

ai_tools_label="none"
if (( ${#available_ai_tools[@]} > 0 )); then
  joined_ai_tools=""
  for tool in "${available_ai_tools[@]}"; do
    if [[ -n "$joined_ai_tools" ]]; then
      joined_ai_tools+=", "
    fi
    joined_ai_tools+="$tool"
  done
  ai_tools_label="$joined_ai_tools"
fi
printf "║    %-41s ║\n" "AI: ${ai_tools_label}"
printf "║    %-41s ║\n" "gh, sqlite3, shellcheck, pwsh"
echo "║                                              ║"
echo "║  Theme: Catppuccin Mocha                     ║"
echo "╚══════════════════════════════════════════════╝"

if command -v codex &>/dev/null; then
  echo ""
  echo ">> Codex first run: execute 'codex' and choose 'Sign in with ChatGPT'."
fi
