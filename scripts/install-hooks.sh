#!/usr/bin/env bash
set -euo pipefail

# Install git hooks from .githooks/ directory
# Usage: bash scripts/install-hooks.sh

REPO_ROOT="$(git rev-parse --show-toplevel)"
readonly REPO_ROOT
readonly HOOKS_DIR="$REPO_ROOT/.githooks"

echo "Installing git hooks..."

git config core.hooksPath "$HOOKS_DIR"

# Ensure hooks are executable
chmod +x "$HOOKS_DIR"/*

echo "Git hooks installed from $HOOKS_DIR"
echo "Hook path set to: $(git config core.hooksPath)"

echo ""
echo "Running dev startup reliability dependency preflight..."
if make -s -C "$REPO_ROOT" check-dev-reliability-deps; then
	echo "Dependency preflight passed"
else
	echo "Dependency preflight failed. Fix missing tools above and re-run: npm run hooks:install" >&2
	exit 1
fi
