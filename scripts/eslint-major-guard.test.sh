#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
GUARD_SCRIPT="$REPO_ROOT/web/scripts/guard-eslint-major.mjs"

failures=0

fail() {
  printf 'FAIL: %s\n' "$1" >&2
  failures=$((failures + 1))
}

run_case() {
  local name="$1" package_json="$2" required_major="$3" want_rc="$4" want_mismatches="$5"
  local tmp report rc mismatches success
  tmp="$(mktemp -d)"
  report="$tmp/eslint-stack-report.json"
  printf '%s\n' "$package_json" >"$tmp/package.json"

  set +e
  (
    cd "$tmp"
    ESLINT_REQUIRED_MAJOR="$required_major" ESLINT_STACK_REPORT_PATH="$report" node "$GUARD_SCRIPT"
  ) >/tmp/lit-ledger-eslint-guard-stdout.txt 2>/tmp/lit-ledger-eslint-guard-stderr.txt
  rc=$?
  set -e

  if [[ "$rc" -ne "$want_rc" ]]; then
    fail "$name: exit code $rc, want $want_rc; stdout=$(cat /tmp/lit-ledger-eslint-guard-stdout.txt) stderr=$(cat /tmp/lit-ledger-eslint-guard-stderr.txt)"
  fi
  if [[ ! -f "$report" ]]; then
    fail "$name: report was not written at $report"
  else
    mismatches="$(node -e 'const fs=require("fs"); const r=JSON.parse(fs.readFileSync(process.argv[1],"utf8")); console.log(r.mismatches.length)' "$report")"
    success="$(node -e 'const fs=require("fs"); const r=JSON.parse(fs.readFileSync(process.argv[1],"utf8")); console.log(String(r.success))' "$report")"
    if [[ "$mismatches" != "$want_mismatches" ]]; then
      fail "$name: report mismatches=$mismatches, want $want_mismatches"
    fi
    if [[ "$want_rc" -eq 0 && "$success" != "true" ]]; then
      fail "$name: report success=$success, want true"
    fi
    if [[ "$want_rc" -ne 0 && "$success" != "false" ]]; then
      fail "$name: report success=$success, want false"
    fi
  fi

  rm -r "$tmp"
}

run_case "declared eslint 9 stack passes default policy" \
  '{"devDependencies":{"eslint":"^9.39.4","@eslint/js":"^9.39.4"}}' \
  9 0 0

run_case "declared eslint 10 stack passes explicit 10 policy" \
  '{"devDependencies":{"eslint":"^10.3.0","@eslint/js":"^10.0.1"}}' \
  10 0 0

run_case "declared eslint 10 stack passes default sync policy" \
  '{"devDependencies":{"eslint":"^10.3.0","@eslint/js":"^10.0.1"}}' \
  "" 0 0

run_case "declared eslint 10 stack fails explicit 9 policy" \
  '{"devDependencies":{"eslint":"^10.3.0","@eslint/js":"^10.0.1"}}' \
  9 1 2

run_case "mismatched eslint companion fails default sync policy" \
  '{"devDependencies":{"eslint":"^10.3.0","@eslint/js":"^9.39.4"}}' \
  "" 1 1

run_case "missing eslint package fails default sync policy" \
  '{"devDependencies":{"@eslint/js":"^10.0.1"}}' \
  "" 1 2

run_case "missing entire eslint stack fails default sync policy" \
  '{"devDependencies":{}}' \
  "" 1 2

run_case "missing companion package fails with one mismatch" \
  '{"devDependencies":{"eslint":"^9.39.4"}}' \
  "" 1 1

live_report="$(mktemp)"
trap 'rm -f "$live_report" /tmp/lit-ledger-eslint-guard-stdout.txt /tmp/lit-ledger-eslint-guard-stderr.txt' EXIT
(
  cd "$REPO_ROOT/web"
  ESLINT_STACK_REPORT_PATH="$live_report" node "$GUARD_SCRIPT"
) >/tmp/lit-ledger-eslint-guard-stdout.txt 2>/tmp/lit-ledger-eslint-guard-stderr.txt || {
  fail "live web/package.json must satisfy default ESLint guard; stdout=$(cat /tmp/lit-ledger-eslint-guard-stdout.txt) stderr=$(cat /tmp/lit-ledger-eslint-guard-stderr.txt)"
}

if [[ "$failures" -ne 0 ]]; then
  printf 'Results: %d failed\n' "$failures" >&2
  exit 1
fi

printf 'Results: eslint major guard contract passed\n'
