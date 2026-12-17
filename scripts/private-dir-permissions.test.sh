#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

pattern='os\.Mkdir(All)?\([^,]+,[[:space:]]*(0o755|0755)\)'

# Discriminate scanner exit codes: exit 1 (no match) is a legitimate
# pass, exit ≥2 (scanner error — invalid regex, unreadable file) must
# fail loudly. Previously `|| true` swallowed both classes, risking a
# fail-open regression on broken scanner invocations.
scan_stderr="$(mktemp)"
trap 'rm -f "$scan_stderr"' EXIT INT TERM
scan_rc=0
if command -v rg >/dev/null 2>&1; then
  matches="$(rg -n --glob '**/*.go' --glob '!**/*_test.go' "$pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" 2>"$scan_stderr")" || scan_rc=$?
elif command -v grep >/dev/null 2>&1; then
  raw_matches="$(grep -REn --include='*.go' -- "$pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd" 2>"$scan_stderr")" || scan_rc=$?
  if [[ "$scan_rc" == 0 ]]; then
    matches="$(printf '%s\n' "$raw_matches" | grep -Ev '_test\.go:' || true)"
  else
    matches=""
  fi
else
  echo "FAIL: neither rg nor grep is available; cannot enforce runtime directory permission guard"
  exit 1
fi
if [[ "$scan_rc" != 0 && "$scan_rc" != 1 ]]; then
  scan_stderr_line="$(head -n1 "$scan_stderr")"
  echo "FAIL: directory-permission scanner error (exit=$scan_rc stderr=${scan_stderr_line})"
  exit 1
fi

if [[ -n "$matches" ]]; then
  echo "FAIL: runtime Go code uses broad directory permissions (0o755/0755); use owner-only mode such as 0o700"
  echo "$matches"
  exit 1
fi

echo "PASS: runtime Go directory creation avoids broad 0o755/0755 permissions"
