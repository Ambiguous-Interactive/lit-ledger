#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

mb_pattern='[0-9]+[[:space:]]*MB\b'
body_limit_pattern='BodyLimit\("[0-9]+M"\)'

if command -v rg >/dev/null 2>&1; then
  mb_matches="$(rg -n --glob '**/*.go' --glob '!**/*_test.go' "$mb_pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" || true)"
  body_limit_matches="$(rg -n --glob '**/*.go' --glob '!**/*_test.go' "$body_limit_pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" || true)"
elif command -v grep >/dev/null 2>&1; then
  mb_matches="$({ grep -REn --include='*.go' "$mb_pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" || true; } | grep -Ev '_test\.go:' || true)"
  body_limit_matches="$({ grep -REn --include='*.go' "$body_limit_pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" || true; } | grep -Ev '_test\.go:' || true)"
else
  echo "FAIL: neither rg nor grep is available; cannot enforce byte-size unit labeling guard"
  exit 1
fi

matches="$(printf '%s\n%s\n' "$mb_matches" "$body_limit_matches" | sed '/^$/d')"

if [[ -n "$matches" ]]; then
  echo "FAIL: found ambiguous byte-size units in runtime Go code; use MiB labels and explicit byte counts for BodyLimit values"
  echo "$matches"
  exit 1
fi

echo "PASS: runtime Go byte-size labels avoid ambiguous MB units"
