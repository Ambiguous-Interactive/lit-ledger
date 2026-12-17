#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

legacy_dsn_pattern='_(query_only|busy_timeout|foreign_keys)='

# Discriminate scanner exit codes so an invalid regex or I/O error does
# not silently masquerade as "no match" (a fail-open bug). Exit 1 is
# the legitimate "no legacy DSN found" signal; anything else is a real
# error and must fail loudly.
scan_stderr="$(mktemp)"
trap 'rm -f "$scan_stderr"' EXIT INT TERM
scan_rc=0
if command -v rg >/dev/null 2>&1; then
  matches="$(rg -n --glob '**/*.go' --glob '!**/*_test.go' "$legacy_dsn_pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" 2>"$scan_stderr")" || scan_rc=$?
elif command -v grep >/dev/null 2>&1; then
  raw_matches="$(grep -REn --include='*.go' -- "$legacy_dsn_pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" 2>"$scan_stderr")" || scan_rc=$?
  if [[ "$scan_rc" == 0 ]]; then
    matches="$(printf '%s\n' "$raw_matches" | grep -Ev '_test\.go:' || true)"
  else
    matches=""
  fi
else
  echo "FAIL: neither rg nor grep is available; cannot enforce SQLite DSN pragma contract"
  exit 1
fi
if [[ "$scan_rc" != 0 && "$scan_rc" != 1 ]]; then
  scan_stderr_line="$(head -n1 "$scan_stderr")"
  echo "FAIL: SQLite DSN scanner error (exit=$scan_rc stderr=${scan_stderr_line})"
  exit 1
fi

if [[ -n "$matches" ]]; then
  echo "FAIL: found legacy SQLite DSN query parameters (_query_only/_busy_timeout/_foreign_keys) in runtime Go code"
  echo "Use modernc pragma parameters instead (for example: _pragma=query_only(ON), _pragma=busy_timeout(5000), _pragma=foreign_keys(ON))."
  echo "$matches"
  exit 1
fi

echo "PASS: runtime Go SQLite DSNs use modernc pragma parameters"
