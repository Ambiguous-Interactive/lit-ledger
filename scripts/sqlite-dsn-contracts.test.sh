#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

legacy_dsn_pattern='_(query_only|busy_timeout|foreign_keys)='

if command -v rg >/dev/null 2>&1; then
  matches="$(rg -n --glob '**/*.go' --glob '!**/*_test.go' "$legacy_dsn_pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" || true)"
elif command -v grep >/dev/null 2>&1; then
  matches="$({ grep -REn --include='*.go' "$legacy_dsn_pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" || true; } | grep -Ev '_test\.go:' || true)"
else
  echo "FAIL: neither rg nor grep is available; cannot enforce SQLite DSN pragma contract"
  exit 1
fi

if [[ -n "$matches" ]]; then
  echo "FAIL: found legacy SQLite DSN query parameters (_query_only/_busy_timeout/_foreign_keys) in runtime Go code"
  echo "Use modernc pragma parameters instead (for example: _pragma=query_only(ON), _pragma=busy_timeout(5000), _pragma=foreign_keys(ON))."
  echo "$matches"
  exit 1
fi

echo "PASS: runtime Go SQLite DSNs use modernc pragma parameters"
