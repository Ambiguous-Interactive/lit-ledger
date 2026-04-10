#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

pattern='\blog\.(Print|Printf|Println|Fatal|Fatalf|Panic|Panicf)\('

if command -v rg >/dev/null 2>&1; then
  matches="$(rg -n --glob '**/*.go' --glob '!**/*_test.go' "$pattern" "$REPO_ROOT/internal/api" || true)"
elif command -v grep >/dev/null 2>&1; then
  matches="$({ grep -REn --include='*.go' "$pattern" "$REPO_ROOT/internal/api" || true; } | grep -Ev '_test\.go:' || true)"
else
  echo "FAIL: neither rg nor grep is available; cannot enforce API logger usage guard"
  exit 1
fi

if [[ -n "$matches" ]]; then
  echo "FAIL: stdlib log.* usage found in runtime API code; use Echo logger (c.Logger() or injected echo.Logger)"
  echo "$matches"
  exit 1
fi

echo "PASS: runtime API code avoids stdlib log.* calls"
