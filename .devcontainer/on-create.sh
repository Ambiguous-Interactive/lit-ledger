#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — Dev Container: On-Create (heavy installs)
# Runs once when the container is first created.
# =============================================================================
set -uo pipefail

FAILED=()

# ---------------------------------------------------------------------------
# System packages (consolidated single apt-get update)
# ---------------------------------------------------------------------------
echo ">> Installing system packages..."
PACKAGES=()
command -v sqlite3 &>/dev/null || PACKAGES+=(sqlite3 libsqlite3-dev)
command -v shellcheck &>/dev/null || PACKAGES+=(shellcheck)

if [[ ${#PACKAGES[@]} -gt 0 ]]; then
  if sudo apt-get update -q && DEBIAN_FRONTEND=noninteractive sudo apt-get install -y -q --no-install-recommends "${PACKAGES[@]}"; then
    echo "   System packages done."
  else
    echo "   System packages FAILED (non-fatal)."
    FAILED+=("system packages: ${PACKAGES[*]}")
  fi
else
  echo "   System packages done (nothing to install)."
fi

# ---------------------------------------------------------------------------
# Go tools
# ---------------------------------------------------------------------------
echo ">> Installing Go tools..."
# @latest is intentional: gopls releases track Go minor releases; a pinned version causes
# VS Code Go extension compatibility warnings when the toolchain is newer than gopls.
go install golang.org/x/tools/gopls@latest \
  || FAILED+=("gopls")
go install github.com/go-delve/delve/cmd/dlv@v1.26.1 \
  || FAILED+=("dlv")
go install honnef.co/go/tools/cmd/staticcheck@v0.7.0 \
  || FAILED+=("staticcheck")
go install mvdan.cc/sh/v3/cmd/shfmt@v3.13.0 \
  || FAILED+=("shfmt")
echo "   Go tools done."

# golangci-lint — installed via go install for cryptographic integrity verification
echo ">> Installing golangci-lint..."
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.11.4 \
  || FAILED+=("golangci-lint")
echo "   golangci-lint done."

# ---------------------------------------------------------------------------
# Python dev tools (pinned)
# ---------------------------------------------------------------------------
echo ">> Installing Python dev tools..."
# Use `python3 -m pip` rather than bare `pip`: the `pip` executable may not
# be on PATH in all container environments, while `python3 -m pip` always
# resolves to the correct interpreter installed by the Python feature.
python3 -m pip install --no-cache-dir \
  ruff==0.15.9 mypy==1.20.0 pytest==9.0.2 \
  || FAILED+=("python dev tools")
echo "   Python dev tools done."

# ---------------------------------------------------------------------------
# Claude Code CLI
# ---------------------------------------------------------------------------
echo ">> Installing Claude Code CLI..."
# @latest is intentional: Claude Code ships frequent capability updates; a newer version
# is always a safe upgrade and ensures access to the latest model interactions.
npm install -g @anthropic-ai/claude-code@latest \
  || FAILED+=("claude-code CLI")
echo "   Claude Code CLI done."

# ---------------------------------------------------------------------------
# Report failures (non-fatal)
# ---------------------------------------------------------------------------
if [[ ${#FAILED[@]} -gt 0 ]]; then
  echo ""
  echo "WARNING: The following installs failed (non-fatal):"
  for f in "${FAILED[@]}"; do
    echo "  - $f"
  done
  echo "You may need to install them manually."
fi

echo ""
echo ">> on-create.sh complete."
