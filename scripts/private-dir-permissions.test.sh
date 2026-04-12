#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

pattern='os\.Mkdir(All)?\([^,]+,[[:space:]]*(0o755|0755)\)'

if command -v rg >/dev/null 2>&1; then
  matches="$(rg -n --glob '**/*.go' --glob '!**/*_test.go' "$pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" || true)"
elif command -v grep >/dev/null 2>&1; then
  matches="$({ grep -REn --include='*.go' "$pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" || true; } | grep -Ev '_test\.go:' || true)"
else
  echo "FAIL: neither rg nor grep is available; cannot enforce runtime directory permission guard"
  exit 1
fi

if [[ -n "$matches" ]]; then
  echo "FAIL: runtime Go code uses broad directory permissions (0o755/0755); use owner-only mode such as 0o700"
  echo "$matches"
  exit 1
fi

echo "PASS: runtime Go directory creation avoids broad 0o755/0755 permissions"
