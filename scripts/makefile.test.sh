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

extract_target_block() {
  local target="$1"
  awk -v t="$target" '
    BEGIN { in_target=0 }
    $0 ~ ("^" t ":[[:space:]]") { in_target=1 }
    /^[^[:space:]#].*:/ && $0 !~ ("^" t ":[[:space:]]") { if (in_target) exit; in_target=0 }
    in_target { print }
  ' "$MAKEFILE"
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

lint_backend_deps="$(extract_deps "lint-backend")"
if [[ "$lint_backend_deps" != *"check-backend-lint-deps"* ]]; then
  echo "FAIL: lint-backend target must depend on check-backend-lint-deps"
  echo "  got: ${lint_backend_deps:-<none>}"
  exit 1
fi

test_backend_deps="$(extract_deps "test-backend")"
if [[ "$test_backend_deps" != *"check-backend-test-deps"* ]]; then
  echo "FAIL: test-backend target must depend on check-backend-test-deps"
  echo "  got: ${test_backend_deps:-<none>}"
  exit 1
fi

check_backend_lint_block="$(extract_target_block "check-backend-lint-deps")"
if ! printf '%s\n' "$check_backend_lint_block" | grep -Eq '\$\(MAKE\)[[:space:]]+check-golangci-lint-deps'; then
  echo "FAIL: check-backend-lint-deps must invoke check-golangci-lint-deps"
  exit 1
fi

if ! printf '%s\n' "$check_backend_lint_block" | grep -Eq '\$\(MAKE\)[[:space:]]+check-goimports-deps'; then
  echo "FAIL: check-backend-lint-deps must invoke check-goimports-deps"
  exit 1
fi

agent_preflight_deps="$(extract_deps "check-agent-workflow-preflights")"
gate_dep_targets="$(grep -E '^(lint|test)-[a-zA-Z0-9_-]+:.*check-[a-zA-Z0-9_-]+-deps' "$MAKEFILE" | grep -oE 'check-[a-zA-Z0-9_-]+-deps' | sort -u || true)"
if [[ -z "$gate_dep_targets" ]]; then
  echo "FAIL: expected at least one test/lint dependency preflight target"
  exit 1
fi

while IFS= read -r dep; do
  [[ -z "$dep" ]] && continue
  if [[ " $agent_preflight_deps " != *" $dep "* ]]; then
    echo "FAIL: check-agent-workflow-preflights must include $dep"
    echo "  got: ${agent_preflight_deps:-<none>}"
    exit 1
  fi
done <<< "$gate_dep_targets"

if [[ " $agent_preflight_deps " != *" check-runtime-contracts-early "* ]]; then
  echo "FAIL: check-agent-workflow-preflights must include check-runtime-contracts-early"
  echo "  got: ${agent_preflight_deps:-<none>}"
  exit 1
fi

if [[ " $agent_preflight_deps " != *" check-agent-contracts-early "* ]]; then
  echo "FAIL: check-agent-workflow-preflights must include check-agent-contracts-early"
  echo "  got: ${agent_preflight_deps:-<none>}"
  exit 1
fi

runtime_contracts_block="$(extract_target_block "check-runtime-contracts-early")"
for required_script in scripts/private-dir-permissions.test.sh scripts/webhook-auth-order.test.sh scripts/byte-size-units.test.sh scripts/api-logger-usage.test.sh scripts/api-response-write-errors.test.sh scripts/error-format-pointer-contract.test.sh scripts/sqlite-driver-registration-contract.test.sh; do
  if ! printf '%s\n' "$runtime_contracts_block" | grep -Eq "bash[[:space:]]+$required_script"; then
    echo "FAIL: check-runtime-contracts-early must run $required_script"
    exit 1
  fi
done

agent_workflow_deps="$(extract_deps "agent-workflow-checks")"
for required_dep in lint-backend-after-preflight test-backend-after-preflight; do
  if [[ " $agent_workflow_deps " != *" $required_dep "* ]]; then
    echo "FAIL: agent-workflow-checks must include $required_dep"
    echo "  got: ${agent_workflow_deps:-<none>}"
    exit 1
  fi
done

if ! grep -Eq '^check-backend-test-deps:.*## Verify dependencies required by backend tests' "$MAKEFILE"; then
  echo "FAIL: check-backend-test-deps target must exist with backend test dependency guidance"
  exit 1
fi

if ! grep -Eq '^test-backend-after-preflight:[[:space:]]*SKIP_BACKEND_TEST_DEPS=1' "$MAKEFILE"; then
  echo "FAIL: test-backend-after-preflight must pin SKIP_BACKEND_TEST_DEPS=1"
  exit 1
fi

if ! grep -Eq '^lint-backend-after-preflight:[[:space:]]*SKIP_BACKEND_LINT_DEPS=1' "$MAKEFILE"; then
  echo "FAIL: lint-backend-after-preflight must pin SKIP_BACKEND_LINT_DEPS=1"
  exit 1
fi

if ! grep -Eq 'SKIP_BACKEND_TEST_DEPS' "$MAKEFILE"; then
  echo "FAIL: check-backend-test-deps must support SKIP_BACKEND_TEST_DEPS short-circuiting"
  exit 1
fi

if ! printf '%s\n' "$check_backend_lint_block" | grep -Eq 'SKIP_BACKEND_LINT_DEPS'; then
  echo "FAIL: check-backend-lint-deps must support SKIP_BACKEND_LINT_DEPS short-circuiting"
  exit 1
fi

if ! grep -Eq 'go env GOCACHE' "$MAKEFILE"; then
  echo "FAIL: backend test dependency preflight must validate Go build cache accessibility"
  exit 1
fi

if ! grep -Eq '^[[:space:]]*GOLANGCI_LINT_CACHE=.*golangci-lint run --timeout=5m' "$MAKEFILE"; then
  echo "FAIL: lint-backend target must run golangci-lint with explicit cache path"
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
