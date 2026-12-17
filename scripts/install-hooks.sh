#!/usr/bin/env bash
set -euo pipefail

# Install git hooks from .githooks/ directory
# Usage: bash scripts/install-hooks.sh

REPO_ROOT="$(git rev-parse --show-toplevel)"
readonly REPO_ROOT
readonly HOOKS_PATH=".githooks"
readonly HOOKS_DIR="$REPO_ROOT/$HOOKS_PATH"

echo "Installing git hooks..."

git config core.hooksPath "$HOOKS_PATH"
# shellcheck disable=SC2016 # Alias must preserve literal $ for evaluation when git stage-safe is invoked.
stage_safe_alias='!f() { repo_root="$(git rev-parse --show-toplevel)" && bash "$repo_root/scripts/stage-safe.sh" "$@"; }; f'
git config alias.stage-safe "$stage_safe_alias"

# Ensure hooks are executable
shopt -s nullglob
hook_files=("$HOOKS_DIR"/*)
shopt -u nullglob

for hook_file in "${hook_files[@]}"; do
	if ! chmod +x "$hook_file"; then
		if [[ ! -e "$hook_file" ]]; then
			continue
		fi
		exit 1
	fi
done

echo "Git hooks installed from $HOOKS_DIR"
echo "Hook path set to: $(git config core.hooksPath)"
echo "Git alias installed: git stage-safe -- <paths|git-add-args>"

echo ""
echo "Running dev startup reliability dependency preflight..."
if make -s -C "$REPO_ROOT" check-dev-reliability-deps; then
	echo "Dependency preflight passed"
else
	echo "Dependency preflight failed. Fix missing tools above and re-run: npm run hooks:install" >&2
	exit 1
fi
