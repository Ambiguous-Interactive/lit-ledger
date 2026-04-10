#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

# Runtime handlers should not discard Echo response write errors.
pattern='^[[:space:]]*_[[:space:]]*=[[:space:]]*c\.(NoContent|JSON|JSONPretty|JSONBlob|String|HTML|Blob|XML|XMLPretty|Stream|Attachment|Inline|File)\('

if command -v rg >/dev/null 2>&1; then
  matches="$(rg -n --glob '**/*.go' --glob '!**/*_test.go' "$pattern" "$REPO_ROOT/internal/api" || true)"
elif command -v grep >/dev/null 2>&1; then
  matches="$({ grep -REn --include='*.go' "$pattern" "$REPO_ROOT/internal/api" || true; } | grep -Ev '_test\.go:' || true)"
else
  echo "FAIL: neither rg nor grep is available; cannot enforce API response write-error guard"
  exit 1
fi

if [[ -n "$matches" ]]; then
  echo "FAIL: ignored Echo response write errors found in runtime API code"
  echo "Do not discard c.<write>() errors; handle and log failures explicitly."
  echo "$matches"
  exit 1
fi

echo "PASS: runtime API code checks Echo response write errors"
