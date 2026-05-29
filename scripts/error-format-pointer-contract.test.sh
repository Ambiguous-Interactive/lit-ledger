#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

if ! command -v go >/dev/null 2>&1; then
  echo "FAIL: go is required to enforce pointer-format contract"
  exit 1
fi

gocache="${GOCACHE:-/tmp/lit-ledger-go-build-cache}"
mkdir -p "$gocache"

if output="$(cd "$REPO_ROOT" && GOCACHE="$gocache" go test -tags fts5 ./internal/api -run '^TestRuntimeGoDisallowsPointerFormatVerb$' -count=1 2>&1)"; then
  echo "PASS: runtime Go code avoids fmt.Sprintf/fmt.Errorf %p pointer formatting"
else
  echo "FAIL: pointer-format contract test failed"
  echo "$output"
  exit 1
fi
