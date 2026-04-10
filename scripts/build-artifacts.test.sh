#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
RELEASE_WORKFLOW="$REPO_ROOT/.github/workflows/release.yml"
CI_WORKFLOW="$REPO_ROOT/.github/workflows/ci.yml"
MAKEFILE="$REPO_ROOT/Makefile"

fail() {
  echo "FAIL: $1"
  exit 1
}

line_number() {
  local pattern="$1"
  local file="$2"
  grep -nE "$pattern" "$file" | head -n1 | cut -d: -f1 || true
}

release_mkdir_line="$(line_number 'mkdir -p dist' "$RELEASE_WORKFLOW")"
release_build_line="$(line_number 'go build .* -o dist/lit-ledger-linux-amd64 ./cmd/server' "$RELEASE_WORKFLOW")"

if [[ -z "$release_build_line" ]]; then
  fail "could not find release backend go build command in $RELEASE_WORKFLOW"
fi
if [[ -z "$release_mkdir_line" ]]; then
  fail "release workflow missing 'mkdir -p dist' before build"
fi
if (( release_mkdir_line > release_build_line )); then
  fail "release workflow creates dist after build command"
fi

ci_mkdir_line="$(line_number 'mkdir -p bin' "$CI_WORKFLOW")"
ci_build_line="$(line_number 'go build .* -o bin/lit-ledger ./cmd/server' "$CI_WORKFLOW")"

if [[ -z "$ci_build_line" ]]; then
  fail "could not find CI backend go build command in $CI_WORKFLOW"
fi
if [[ -z "$ci_mkdir_line" ]]; then
  fail "CI workflow missing 'mkdir -p bin' before build"
fi
if (( ci_mkdir_line > ci_build_line )); then
  fail "CI workflow creates bin after build command"
fi

build_backend_recipe="$(awk '
  /^build-backend:/ {in_recipe=1; next}
  in_recipe && /^[^[:space:]]/ {exit}
  in_recipe {print}
' "$MAKEFILE")"

if [[ -z "$build_backend_recipe" ]]; then
  fail "could not parse build-backend recipe from $MAKEFILE"
fi
if ! grep -Eq '^[[:space:]]*mkdir -p bin$' <<<"$build_backend_recipe"; then
  fail "Makefile build-backend recipe missing 'mkdir -p bin'"
fi
if ! grep -Eq '^[[:space:]]*go build -tags fts5 -o bin/lit-ledger ./cmd/server$' <<<"$build_backend_recipe"; then
  fail "Makefile build-backend recipe missing expected go build command"
fi

echo "PASS: build outputs create required directories before writing artifacts"
