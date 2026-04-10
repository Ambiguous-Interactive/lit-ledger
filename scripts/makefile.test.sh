#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
MAKEFILE="$REPO_ROOT/Makefile"

extract_deps() {
  local target="$1"
  local line deps
  line="$(grep -E "^${target}:" "$MAKEFILE" | head -n1 || true)"
  deps="${line#*:}"
  deps="${deps%%##*}"
  printf '%s\n' "$deps" | xargs
}

build_deps="$(extract_deps "build")"
build_backend_deps="$(extract_deps "build-backend")"

if [[ -z "$build_deps" ]]; then
  echo "FAIL: could not read build dependencies from $MAKEFILE"
  exit 1
fi

if [[ "$build_deps" != "build-backend" ]]; then
  echo "FAIL: build target should depend only on build-backend"
  echo "  got: $build_deps"
  exit 1
fi

if [[ "$build_backend_deps" != "build-frontend" ]]; then
  echo "FAIL: build-backend target should depend on build-frontend"
  echo "  got: ${build_backend_deps:-<none>}"
  exit 1
fi

migrate_block="$(awk '
  BEGIN { in_target=0 }
  /^migrate:[[:space:]]/ { in_target=1 }
  /^[^[:space:]#].*:/ && $0 !~ /^migrate:[[:space:]]/ { if (in_target) exit; in_target=0 }
  in_target { print }
' "$MAKEFILE")"

if [[ -z "$migrate_block" ]]; then
  echo "FAIL: could not locate migrate target in $MAKEFILE"
  exit 1
fi

if ! printf '%s\n' "$migrate_block" | grep -E 'go run[[:space:]]+-tags[[:space:]]+fts5[[:space:]]+\./cmd/server' >/dev/null; then
  echo "FAIL: migrate guidance must mention go run -tags fts5 ./cmd/server"
  exit 1
fi

echo "PASS: Makefile build dependencies and migrate guidance are valid"
