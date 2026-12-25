#!/usr/bin/env bash
# scripts/record-export-provenance.test.sh
# Behavioral tests for record-export-provenance.sh — the extracted
# "Record export provenance" ci.yml step. The script must append the
# export manifest as a fenced JSON block under the step-summary heading,
# read both the export directory and the summary target from the caller,
# and fail loudly when the manifest or the summary is missing.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RUNNER="$SCRIPT_DIR/record-export-provenance.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

expect_success() {
  local name="$1"
  shift
  if "$@" >/dev/null 2>&1; then
    report "$name" pass
  else
    report "$name" fail
  fi
}

expect_failure() {
  local name="$1"
  shift
  if "$@" >/dev/null 2>&1; then
    report "$name" fail
  else
    report "$name" pass
  fi
}

make_export() {
  local dir="$1" body="$2"
  mkdir -p "$dir"
  printf '%s\n' "$body" >"$dir/.public-export.json"
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# 1. A complete run appends the heading, the fence, the manifest bytes,
#    and the closing fence to the summary file.
make_export "$work/export" '{"commit":"abc123","verified":true}'
summary="$work/summary.md"
: >"$summary"
GITHUB_STEP_SUMMARY="$summary" expect_success "writes the provenance block" \
  env GITHUB_STEP_SUMMARY="$summary" "$RUNNER" "$work/export"
if [[ $(cat "$summary") == $'## Public export provenance\n```json\n{"commit":"abc123","verified":true}\n```' ]]; then
  report "block matches the inline step byte-for-byte" pass
else
  report "block matches the inline step byte-for-byte" fail
fi

# 2. A second run appends rather than overwrites, like the inline block.
GITHUB_STEP_SUMMARY="$summary" "$RUNNER" "$work/export" >/dev/null 2>&1
if [[ $(grep -c '## Public export provenance' "$summary") -eq 2 ]]; then
  report "repeated runs append" pass
else
  report "repeated runs append" fail
fi

# 3. A missing manifest fails loudly instead of recording an empty block.
make_export "$work/empty-export" ''
rm -f "$work/empty-export/.public-export.json"
empty_summary="$work/empty-summary.md"
: >"$empty_summary"
expect_failure "missing manifest fails" \
  env GITHUB_STEP_SUMMARY="$empty_summary" "$RUNNER" "$work/empty-export"
if [[ ! -s $empty_summary ]]; then
  report "missing manifest records nothing" pass
else
  report "missing manifest records nothing" fail
fi

# 4. A missing GITHUB_STEP_SUMMARY fails instead of silently dropping the
#    record.
unset_summary_export="$work/export"
expect_failure "unset GITHUB_STEP_SUMMARY fails" \
  env -u GITHUB_STEP_SUMMARY "$RUNNER" "$unset_summary_export"

# 5. The wrong argument count fails with the usage line.
expect_failure "missing argument fails" env GITHUB_STEP_SUMMARY="$summary" "$RUNNER"
expect_failure "extra arguments fail" \
  env GITHUB_STEP_SUMMARY="$summary" "$RUNNER" "$work/export" extra

echo
echo "passed: $PASS failed: $FAIL"
[[ $FAIL -eq 0 ]]
