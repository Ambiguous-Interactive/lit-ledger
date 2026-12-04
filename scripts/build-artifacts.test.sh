#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
RELEASE_WORKFLOW="$REPO_ROOT/.github/workflows/release.yml"
CI_BUILD_SCRIPT="$SCRIPT_DIR/build-ci-artifact.sh"
MAKEFILE="$REPO_ROOT/Makefile"

contract_init "build artifact workflows"

fail() {
  echo "FAIL: $1"
  exit 1
}

line_number() {
  local pattern="$1"
  local file="$2"
  local grep_out rc=0
  # Explicit exit-code discrimination so a grep error (invalid regex,
  # I/O) does not masquerade as "no match". A bare pipeline would mask
  # the grep exit via `cut`, and a trailing `|| true` would silently
  # swallow exit 2, producing a misleading "could not find" diagnostic
  # downstream.
  : > "$line_number_grep_stderr"
  grep_out="$(grep -nE -- "$pattern" "$file" 2>"$line_number_grep_stderr")" || rc=$?
  local stderr_output
  stderr_output="$(cat "$line_number_grep_stderr")"
  case "$rc" in
    0) ;;
    1)
      # Legitimate no-match → produce empty output so existing
      # `-z $var` checks continue to surface the missing-line error.
      return 0
      ;;
    *)
      local stderr_first_line="${stderr_output%%$'\n'*}"
      fail "grep error while searching for '$pattern' in $file (exit=$rc stderr=${stderr_first_line})"
      ;;
  esac
  printf '%s\n' "$grep_out" | head -n1 | cut -d: -f1
}

line_number_grep_stderr=""
if ! contract_assign_temp_file \
  line_number_grep_stderr \
  "line_number grep stderr temp file must be creatable" \
  "$CI_BUILD_SCRIPT" \
  "tempfile"; then
  contract_finish
fi

# Use assert_fixed_string_in_file so a grep-error on the whole-file
# presence check surfaces as a structured `grep-error` failure rather
# than silently passing through `|| true`. The literal is a fixed
# string, so the exit-2 risk is zero today, but consistency across all
# contract scripts matters more than per-site micro-documentation.
assert_fixed_string_in_file 'goreleaser/goreleaser-action' \
    "release workflow must build artifacts through goreleaser" \
    "$RELEASE_WORKFLOW"

ci_mkdir_line="$(line_number '^mkdir -p bin$' "$CI_BUILD_SCRIPT")"
ci_build_line="$(line_number '^go build -tags fts5 -o "[$]out" \./cmd/server$' "$CI_BUILD_SCRIPT")"
rm -f "$line_number_grep_stderr"

if [[ -z "$ci_build_line" ]]; then
  fail "could not find CI backend go build command in $CI_BUILD_SCRIPT"
fi
if [[ -z "$ci_mkdir_line" ]]; then
  fail "CI artifact script missing 'mkdir -p bin' before build"
fi
if (( ci_mkdir_line > ci_build_line )); then
  fail "CI artifact script creates bin after build command"
fi

build_backend_recipe="$(awk '
  /^build-backend:/ {in_recipe=1; next}
  in_recipe && /^[^[:space:]]/ {exit}
  in_recipe {print}
' "$MAKEFILE")"
build_frontend_recipe="$(awk '
  /^build-frontend:/ {in_recipe=1; next}
  in_recipe && /^[^[:space:]]/ {exit}
  in_recipe {print}
' "$MAKEFILE")"

if [[ -z "$build_backend_recipe" ]]; then
  fail "could not parse build-backend recipe from $MAKEFILE"
fi
if [[ -z "$build_frontend_recipe" ]]; then
  fail "could not parse build-frontend recipe from $MAKEFILE"
fi

contract_check_pattern_in_block "$build_frontend_recipe" '^[[:space:]]*npm ci$' \
    "Makefile build-frontend recipe must install from root workspace" \
    "$MAKEFILE" 'npm ci' || true

contract_check_pattern_in_block "$build_frontend_recipe" '^[[:space:]]*npm run build:packages$' \
    "Makefile build-frontend recipe must build shared packages before web" \
    "$MAKEFILE" 'npm run build:packages' || true

contract_check_pattern_in_block "$build_frontend_recipe" '^[[:space:]]*npm run build --workspace web$' \
    "Makefile build-frontend recipe must build web from root workspace" \
    "$MAKEFILE" 'npm run build --workspace web' || true

packages_build_line="$(printf '%s\n' "$build_frontend_recipe" | grep -nE '^[[:space:]]*npm run build:packages$' | head -n1 | cut -d: -f1 || true)"
web_build_line="$(printf '%s\n' "$build_frontend_recipe" | grep -nE '^[[:space:]]*npm run build --workspace web$' | head -n1 | cut -d: -f1 || true)"
if [[ -n "$packages_build_line" && -n "$web_build_line" ]] && (( packages_build_line > web_build_line )); then
  contract_record_failure \
      "Makefile build-frontend recipe must build shared packages before web" \
      "$MAKEFILE" "recipe-order" "npm run build:packages before npm run build --workspace web"
fi
unset packages_build_line web_build_line

if [[ "$build_frontend_recipe" == *"cd web && npm ci"* ]]; then
  contract_record_failure \
      "Makefile build-frontend recipe must not use web-local npm install" \
      "$MAKEFILE" "forbidden" "cd web && npm ci"
fi

# Route the recipe-presence checks through contract_check_pattern_in_block,
# the DRY wrapper sourced from scripts/lib/contract-assertions.sh. The
# wrapper records a structured `pattern` failure on rc=1, leaves
# grep-error's `grep-error` record in place on rc=2, AND records a
# `helper-invariant` failure on any rc outside {0,1,2} — closing the
# silent-fall-through hole that would let rc=127 (helper missing) slip
# past as PASS. The bespoke `fail`/`contract_finish` branching that
# used to live here hard-exited on the first absent pattern, masking
# any second violation on the same recipe; routing every violation
# through CONTRACT_FAILURES lets `contract_finish` report every drift
# together on a single run.
contract_check_pattern_in_block "$build_backend_recipe" '^[[:space:]]*mkdir -p bin$' \
    "Makefile build-backend recipe missing 'mkdir -p bin'" \
    "$MAKEFILE" 'mkdir -p bin' || true

contract_check_pattern_in_block "$build_backend_recipe" '^[[:space:]]*go build -tags fts5 -o bin/lit-ledger \./cmd/server$' \
    "Makefile build-backend recipe missing expected go build command" \
    "$MAKEFILE" 'go build -tags fts5 -o bin/lit-ledger ./cmd/server' || true

# Surface any structured failures (from any of the checks above — the
# fixed-string presence assertion, the two recipe-pattern checks, or
# `fail()` upstream) before printing the PASS banner.
if (( ${#CONTRACT_FAILURES[@]} > 0 )); then
  contract_finish
fi

echo "PASS: build artifact workflows use expected directory creation and GoReleaser contracts"
