#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

MAKEFILE="$REPO_ROOT/Makefile"
CI_WORKFLOW="$REPO_ROOT/.github/workflows/ci.yml"
FORMAT_CHECK_SCRIPT="$REPO_ROOT/scripts/check-go-format.sh"

if [[ ! -f "$MAKEFILE" || ! -f "$CI_WORKFLOW" || ! -f "$FORMAT_CHECK_SCRIPT" ]]; then
  echo "FAIL: required files are missing for go format scope guard"
  exit 1
fi

if ! grep -Fq "bash scripts/check-go-format.sh" "$MAKEFILE"; then
  echo "FAIL: Makefile must run scripts/check-go-format.sh for Go formatting checks"
  exit 1
fi

if ! grep -Fq "bash scripts/check-go-imports.sh" "$MAKEFILE"; then
  echo "FAIL: Makefile must run scripts/check-go-imports.sh for Go import checks"
  exit 1
fi

if ! grep -Fq "bash scripts/check-go-format.sh" "$CI_WORKFLOW"; then
  echo "FAIL: CI workflow must run scripts/check-go-format.sh for Go formatting checks"
  exit 1
fi

if ! grep -Fq "bash scripts/check-go-imports.sh" "$CI_WORKFLOW"; then
  echo "FAIL: CI workflow must run scripts/check-go-imports.sh for Go import checks"
  exit 1
fi

if grep -Eq 'gofmt[[:space:]]+-l[[:space:]]+\.' "$MAKEFILE" "$CI_WORKFLOW"; then
  echo "FAIL: root-wide gofmt scan (gofmt -l .) is forbidden in Makefile/CI"
  grep -En 'gofmt[[:space:]]+-l[[:space:]]+\.' "$MAKEFILE" "$CI_WORKFLOW" || true
  exit 1
fi

if grep -Eq 'goimports[[:space:]]+-l[[:space:]]+\.' "$MAKEFILE" "$CI_WORKFLOW"; then
  echo "FAIL: root-wide goimports scan (goimports -l .) is forbidden in Makefile/CI"
  grep -En 'goimports[[:space:]]+-l[[:space:]]+\.' "$MAKEFILE" "$CI_WORKFLOW" || true
  exit 1
fi

if ! grep -Fq "ls-files -z -- '*.go'" "$FORMAT_CHECK_SCRIPT"; then
  echo "FAIL: scripts/check-go-format.sh must enumerate tracked Go files with git ls-files -z"
  exit 1
fi

if ! grep -Fq "xargs -0 gofmt -l" "$FORMAT_CHECK_SCRIPT"; then
  echo "FAIL: scripts/check-go-format.sh must run gofmt using null-delimited xargs"
  exit 1
fi

if ! grep -Fq "ls-files -z -- '*.go'" "$REPO_ROOT/scripts/check-go-imports.sh"; then
  echo "FAIL: scripts/check-go-imports.sh must enumerate tracked Go files with git ls-files -z"
  exit 1
fi

if ! grep -Fq "xargs -0 goimports -l" "$REPO_ROOT/scripts/check-go-imports.sh"; then
  echo "FAIL: scripts/check-go-imports.sh must run goimports using null-delimited xargs"
  exit 1
fi

echo "PASS: Go format scope guard passed"
