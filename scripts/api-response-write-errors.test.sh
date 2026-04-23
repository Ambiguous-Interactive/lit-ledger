#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

# Runtime handlers should not discard Echo response write errors.
pattern='^[[:space:]]*_[[:space:]]*=[[:space:]]*c\.(NoContent|JSON|JSONPretty|JSONBlob|String|HTML|Blob|XML|XMLPretty|Stream|Attachment|Inline|File)\('

# Distinguish "no match" (exit 1, legitimate) from a true grep/rg error
# (exit ≥2, e.g. invalid regex or unreadable file). Previously both
# collapsed into `|| true`, which could silently mask a broken scanner
# as a pass.
scan_stderr="$(mktemp)"
trap 'rm -f "$scan_stderr"' EXIT INT TERM
scan_rc=0
if command -v rg >/dev/null 2>&1; then
  matches="$(rg -n --glob '**/*.go' --glob '!**/*_test.go' "$pattern" "$REPO_ROOT/internal/api" 2>"$scan_stderr")" || scan_rc=$?
  # rg exits 0 on match, 1 on no-match, 2 on error — same convention as grep.
elif command -v grep >/dev/null 2>&1; then
  raw_matches="$(grep -REn --include='*.go' "$pattern" "$REPO_ROOT/internal/api" 2>"$scan_stderr")" || scan_rc=$?
  if [[ "$scan_rc" == 0 ]]; then
    # Strip test files from the match set. An empty result here is fine.
    matches="$(printf '%s\n' "$raw_matches" | grep -Ev '_test\.go:' || true)"
  else
    matches=""
  fi
else
  echo "FAIL: neither rg nor grep is available; cannot enforce API response write-error guard"
  exit 1
fi
if [[ "$scan_rc" != 0 && "$scan_rc" != 1 ]]; then
  scan_stderr_line="$(head -n1 "$scan_stderr")"
  echo "FAIL: scanner error while hunting for discarded Echo write errors (exit=$scan_rc stderr=${scan_stderr_line})"
  exit 1
fi

if [[ -n "$matches" ]]; then
  echo "FAIL: ignored Echo response write errors found in runtime API code"
  echo "Do not discard c.<write>() errors; handle and log failures explicitly."
  echo "$matches"
  exit 1
fi

echo "PASS: runtime API code checks Echo response write errors"
