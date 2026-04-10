#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — Dev Container: Post-Create (light configuration)
# Runs after the container is created and tools are installed.
# =============================================================================
set -uo pipefail

FAILED=()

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
git config --local pull.rebase true 2>/dev/null || true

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
echo "║    claude, gh, sqlite3, shellcheck           ║"
echo "║                                              ║"
echo "║  Theme: Catppuccin Mocha                     ║"
echo "╚══════════════════════════════════════════════╝"
