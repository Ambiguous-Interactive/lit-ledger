#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — Dev Container: On-Create (heavy installs)
# Runs once when the container is first created.
# =============================================================================
set -uo pipefail

FAILED=()

install_npm_cli_latest() {
  local package_name="$1"
  local binary_name="$2"
  local label="$3"
  local version=""

  echo ">> Installing ${label}..."

  if ! command -v npm &>/dev/null; then
    echo "   ${label} install FAILED (npm not found)."
    FAILED+=("${label} (npm not found)")
    return 0
  fi

  if npm install -g "${package_name}@latest"; then
    if command -v "$binary_name" &>/dev/null; then
      version="$($binary_name --version 2>/dev/null | head -n1 || true)"
      if [[ -n "$version" ]]; then
        echo "   ${label} done (${version})."
      else
        echo "   ${label} done."
      fi
    else
      echo "   ${label} install FAILED (${binary_name} binary not on PATH after install)."
      FAILED+=("${label} (${binary_name} missing after install)")
    fi
  else
    echo "   ${label} install FAILED (non-fatal)."
    FAILED+=("${label}")
  fi
}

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
  ruff==0.15.9 mypy==1.20.0 pytest==9.0.2 yamllint==1.37.1 \
  || FAILED+=("python dev tools")
echo "   Python dev tools done."

# ---------------------------------------------------------------------------
# Workflow lint tools (align local devcontainer with CI checks)
# ---------------------------------------------------------------------------
echo ">> Installing actionlint..."
if command -v actionlint &>/dev/null; then
  echo "   actionlint already present."
else
  if go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12; then
    gopath="$(go env GOPATH)"
    if [[ -z "$gopath" ]]; then
      gopath="${HOME}/go"
    fi
    actionlint_bin="$gopath/bin/actionlint"
    if [[ ! -x "$actionlint_bin" ]]; then
      echo "   actionlint install FAILED (compiled binary missing at $actionlint_bin)."
      FAILED+=("actionlint (go install succeeded but binary was not found in GOPATH/bin)")
    elif sudo install -m 0755 "$actionlint_bin" /usr/local/bin/actionlint; then
      echo "   actionlint done."
    else
      echo "   actionlint install FAILED (could not install binary to /usr/local/bin)."
      FAILED+=("actionlint (required for workflow-file commits; pre-commit/push preflights enforce this)")
    fi
  else
    echo "   actionlint install FAILED (non-fatal for setup, required for workflow commits)."
    FAILED+=("actionlint (required for workflow-file commits; pre-commit/push preflights enforce this)")
  fi
fi

# ---------------------------------------------------------------------------
# AI coding CLIs
# ---------------------------------------------------------------------------
# @latest is intentional: Claude Code ships frequent capability updates; a newer version
# is always a safe upgrade and ensures access to the latest model interactions.
install_npm_cli_latest "@anthropic-ai/claude-code" "claude" "Claude Code CLI"

# @latest is intentional per Codex CLI guidance for frequent releases.
install_npm_cli_latest "@openai/codex" "codex" "Codex CLI"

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
