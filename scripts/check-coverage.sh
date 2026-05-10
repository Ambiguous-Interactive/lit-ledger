#!/usr/bin/env bash
# check-coverage.sh — backend coverage gate.
#
# Mirrors the frontend's `web/vitest.config.ts` ratchet floor for the Go
# backend. The frontend gates at 27% lines / 16% functions / 18% branches /
# 25% statements; Go's `cover` tool only reports statement-level coverage
# natively, so we use `go tool cover -func=` totals as a proxy for lines and
# enforce a separate function-coverage threshold.
#
# Usage:
#   bash scripts/check-coverage.sh <coverage-profile>
#
# Environment overrides (defaults match the frontend ratchet floor):
#   MIN_COVERAGE_LINES      Minimum statement coverage % (default 27.0)
#   MIN_COVERAGE_FUNCTIONS  Minimum function coverage %  (default 16.0)
#
# Exit status:
#   0 — both thresholds met
#   1 — threshold failure or unrecoverable parse error
#
# To ratchet upward: bump MIN_COVERAGE_LINES / MIN_COVERAGE_FUNCTIONS in the
# Makefile / CI workflow once the actual coverage exceeds the new floor by a
# safe margin (typically 2–3 percentage points so a single deleted test does
# not flip the gate red).

set -euo pipefail

readonly DEFAULT_MIN_LINES="27.0"
readonly DEFAULT_MIN_FUNCS="16.0"

usage() {
  cat >&2 <<EOF
Usage: $0 <coverage-profile>

Reads a Go coverage profile (e.g. produced by 'go test -coverprofile=...'),
runs 'go tool cover -func=', and gates on:
  - statement coverage >= MIN_COVERAGE_LINES (default ${DEFAULT_MIN_LINES}%)
  - function  coverage >= MIN_COVERAGE_FUNCTIONS (default ${DEFAULT_MIN_FUNCS}%)
EOF
}

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  usage
  exit 0
fi

if [[ $# -ne 1 ]]; then
  usage
  exit 1
fi

profile="$1"

if [[ ! -f "$profile" ]]; then
  echo "FAIL: coverage profile not found: $profile" >&2
  echo "Hint: run 'go test -tags fts5 -coverprofile=$profile ./...' first" >&2
  exit 1
fi

if [[ ! -s "$profile" ]]; then
  echo "FAIL: coverage profile is empty: $profile" >&2
  echo "Hint: tests may have failed before producing coverage data" >&2
  exit 1
fi

if ! command -v go >/dev/null 2>&1; then
  echo "FAIL: 'go' is required to parse coverage profiles" >&2
  exit 1
fi

min_lines="${MIN_COVERAGE_LINES:-$DEFAULT_MIN_LINES}"
min_funcs="${MIN_COVERAGE_FUNCTIONS:-$DEFAULT_MIN_FUNCS}"

# Validate threshold inputs are numeric (allow integer or decimal).
numeric_re='^[0-9]+(\.[0-9]+)?$'
if [[ ! "$min_lines" =~ $numeric_re ]]; then
  echo "FAIL: MIN_COVERAGE_LINES is not numeric: '$min_lines'" >&2
  exit 1
fi
if [[ ! "$min_funcs" =~ $numeric_re ]]; then
  echo "FAIL: MIN_COVERAGE_FUNCTIONS is not numeric: '$min_funcs'" >&2
  exit 1
fi

# Run `go tool cover -func=` and capture all lines. The trailing line is of
# the form: "total:\t(statements)\t<NN.N>%". Per-function lines are of the
# form: "<file>:<line>:\t<funcname>\t<NN.N>%".
if ! cover_output="$(go tool cover -func="$profile" 2>&1)"; then
  echo "FAIL: 'go tool cover -func=$profile' failed" >&2
  echo "$cover_output" >&2
  exit 1
fi

# Extract the trailing total line for statement coverage.
total_line="$(printf '%s\n' "$cover_output" | awk '/^total:/{ last = $0 } END { print last }')"
if [[ -z "$total_line" ]]; then
  echo "FAIL: could not find 'total:' line in 'go tool cover' output" >&2
  echo "$cover_output" >&2
  exit 1
fi

statements_pct="$(printf '%s\n' "$total_line" | awk '{ pct = $NF; sub(/%$/, "", pct); print pct }')"
if [[ -z "$statements_pct" ]]; then
  echo "FAIL: could not parse statement coverage % from: $total_line" >&2
  exit 1
fi

# Compute function coverage as: (functions with >0% coverage) / (total
# functions). `go tool cover -func=` lists every function on its own line
# plus the trailing "total:" line, so we filter the total line out and
# count.
functions_pct="$(printf '%s\n' "$cover_output" | awk '
  /^total:/ { next }
  NF >= 3 {
    total++
    pct = $NF
    sub(/%$/, "", pct)
    if (pct + 0 > 0) covered++
  }
  END {
    if (total == 0) {
      print "0.0"
    } else {
      printf "%.1f", (covered / total) * 100.0
    }
  }
')"

# Compare floats portably with awk (bash arithmetic does integers only).
float_ge() {
  awk -v a="$1" -v b="$2" 'BEGIN { exit !(a + 0 >= b + 0) }'
}

lines_status="PASS"
funcs_status="PASS"
overall_status="PASS"

if ! float_ge "$statements_pct" "$min_lines"; then
  lines_status="FAIL"
  overall_status="FAIL"
fi

if ! float_ge "$functions_pct" "$min_funcs"; then
  funcs_status="FAIL"
  overall_status="FAIL"
fi

# Human-readable summary.
echo "Backend coverage gate (profile: $profile)"
echo "  statements: ${statements_pct}% (threshold ${min_lines}%) [${lines_status}]"
echo "  functions:  ${functions_pct}% (threshold ${min_funcs}%) [${funcs_status}]"

if [[ "$overall_status" == "FAIL" ]]; then
  echo
  echo "FAIL: backend coverage below ratchet floor."
  if [[ "$lines_status" == "FAIL" ]]; then
    echo "  - statement coverage ${statements_pct}% < required ${min_lines}%"
  fi
  if [[ "$funcs_status" == "FAIL" ]]; then
    echo "  - function coverage  ${functions_pct}% < required ${min_funcs}%"
  fi
  echo
  echo "To investigate locally:"
  echo "  go test -tags fts5 -coverprofile=/tmp/lit-ledger-coverage.out ./..."
  echo "  go tool cover -html=/tmp/lit-ledger-coverage.out"
  echo
  echo "If you intentionally lowered coverage, do not lower the gate — restore tests."
  echo "To raise the floor instead (after coverage is comfortably above), bump"
  echo "MIN_COVERAGE_LINES / MIN_COVERAGE_FUNCTIONS in Makefile + .github/workflows/ci.yml."

  # Machine-readable summary line (parsable by CI consumers).
  echo "coverage.statements=${statements_pct}% threshold=${min_lines}% status=${lines_status} coverage.functions=${functions_pct}% threshold=${min_funcs}% status=${funcs_status} overall=FAIL"
  exit 1
fi

echo "PASS: backend coverage meets ratchet floor."
echo "coverage.statements=${statements_pct}% threshold=${min_lines}% status=${lines_status} coverage.functions=${functions_pct}% threshold=${min_funcs}% status=${funcs_status} overall=PASS"
exit 0
