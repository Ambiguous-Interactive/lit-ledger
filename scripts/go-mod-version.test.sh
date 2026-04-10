#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
GO_MOD="$REPO_ROOT/go.mod"

fail() {
  echo "FAIL: $1"
  exit 1
}

go_version="$(awk '/^go[[:space:]]+/ {print $2; exit}' "$GO_MOD")"
if [[ -z "$go_version" ]]; then
  fail "missing go directive in $GO_MOD"
fi

# Go tooling may emit canonical 1.N.0 while hand-edited files often use 1.N.
# Accept both, but reject non-zero patch directives (for example 1.24.5).
if [[ ! "$go_version" =~ ^1\.[0-9]+(\.0)?$ ]]; then
  fail "go directive must be 1.N or 1.N.0 (non-zero patch versions are not allowed); found: $go_version"
fi

toolchain_version="$(awk '/^toolchain[[:space:]]+/ {print $2; exit}' "$GO_MOD")"
if [[ -n "$toolchain_version" ]] && [[ ! "$toolchain_version" =~ ^go1\.[0-9]+(\.[0-9]+)?$ ]]; then
  fail "toolchain directive must look like go1.N or go1.N.P; found: $toolchain_version"
fi

echo "PASS: go.mod go directive/toolchain format is valid"
