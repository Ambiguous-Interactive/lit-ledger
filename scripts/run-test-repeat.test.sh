#!/usr/bin/env bash
# scripts/run-test-repeat.test.sh
# Behavioral tests for run-test-repeat.sh — the generic repeat runner backing
# the Test Repeat workflow_dispatch lane (issue #7 gate: a flaky test must
# pass -count=200 on macos-latest). PATH-stubs a fake `go` that records its
# arguments to a file and exits with a configurable code, so every case
# asserts exactly what the runner would have invoked — or that it never
# invoked go at all. Mirrors the *.test.sh pattern used by
# scripts/ci-select-export-context.test.sh (PASS/FAIL counters, `report`
# helper, mktemp -d stub dirs outside the repo, trap cleanup, exit 1 on any
# failure).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET="$SCRIPT_DIR/run-test-repeat.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# write_stub_go <dir> <args-file> <exit-code> [output]: installs a fake `go`
# whose argv (space-joined) lands in <args-file> and whose optional output
# prints before exiting with <exit-code>.
write_stub_go() {
  local bin="$1" args_file="$2" exit_code="$3" stub_output="${4:-}"
  mkdir -p "$bin"
  {
    printf '#!/usr/bin/env bash\n'
    # The generated line is: printf '%s\n' "$*" > <args-file>
    # so $* expands when the STUB runs, not while it is generated.
    printf "printf '%%s\\\\n' \"\$*\" > %s\n" "$args_file"
    if [[ -n "$stub_output" ]]; then
      printf "printf '%%s\\\\n' %s\n" "'$stub_output'"
    fi
    printf 'exit %s\n' "$exit_code"
  } >"$bin/go"
  chmod +x "$bin/go"
}

# run_case <dir> <stub-exit-code> [args...] — runs the target with the stub
# go on PATH, prints "rc=<n>"; the stub's recorded args are readable at
# <dir>/go-args (absent when go was never invoked) and the runner's output
# at <dir>/out.
run_case() {
  local dir="$1" stub_rc="$2"
  shift 2
  local bin="$dir/bin"
  rm -rf "$bin"
  write_stub_go "$bin" "$dir/go-args" "$stub_rc"
  rm -f "$dir/go-args"
  local rc=0
  PATH="$bin:$PATH" bash "$TARGET" "$@" >"$dir/out" 2>&1 || rc=$?
  printf 'rc=%s\n' "$rc"
}

case_dir="$(mktemp -d)"
trap 'rm -rf "$case_dir"' EXIT

# --- happy path: --run/--count pass through, package first -------------------

run_case "$case_dir/happy" 0 --run TestFlaky --count 200 -- ./internal/api >"$case_dir/happy.rc"
if grep -q '^rc=0$' "$case_dir/happy.rc" \
  && [[ "$(cat "$case_dir/happy/go-args")" == "test ./internal/api -run TestFlaky -count 200" ]] \
  && grep -q 'package=./internal/api pattern=TestFlaky count=200' "$case_dir/happy/out" \
  && grep -q 'go test ./internal/api -run TestFlaky -count 200' "$case_dir/happy/out"; then
  report "happy path passes --run/--count through with the package first" pass
else
  report "happy path passes --run/--count through with the package first" fail
fi

# --- --timeout is appended after --count -------------------------------------

run_case "$case_dir/timeout" 0 --run TestFlaky --count 3 --timeout 45m -- ./internal/db >"$case_dir/timeout.rc"
if grep -q '^rc=0$' "$case_dir/timeout.rc" \
  && [[ "$(cat "$case_dir/timeout/go-args")" == "test ./internal/db -run TestFlaky -count 3 -timeout 45m" ]]; then
  report "--timeout lands after --count in the go invocation" pass
else
  report "--timeout lands after --count in the go invocation" fail
fi

# --- missing --count fails fast without invoking go --------------------------

run_case "$case_dir/no-count" 0 --run TestFlaky -- ./internal/api >"$case_dir/no-count.rc"
if grep -q '^rc=2$' "$case_dir/no-count.rc" \
  && [[ ! -e "$case_dir/no-count/go-args" ]] \
  && grep -q 'Usage:' "$case_dir/no-count/out" \
  && grep -q 'missing required --count' "$case_dir/no-count/out"; then
  report "missing --count fails fast with usage and never invokes go" pass
else
  report "missing --count fails fast with usage and never invokes go" fail
fi

# --- missing --run fails fast without invoking go ----------------------------

run_case "$case_dir/no-run" 0 --count 5 -- ./internal/api >"$case_dir/no-run.rc"
if grep -q '^rc=2$' "$case_dir/no-run.rc" \
  && [[ ! -e "$case_dir/no-run/go-args" ]] \
  && grep -q 'missing required --run' "$case_dir/no-run/out"; then
  report "missing --run fails fast with usage and never invokes go" pass
else
  report "missing --run fails fast with usage and never invokes go" fail
fi

# --- count=0 is rejected ------------------------------------------------------

run_case "$case_dir/zero-count" 0 --run TestFlaky --count 0 -- ./internal/api >"$case_dir/zero-count.rc"
if grep -q '^rc=2$' "$case_dir/zero-count.rc" \
  && [[ ! -e "$case_dir/zero-count/go-args" ]] \
  && grep -q 'integer >= 1' "$case_dir/zero-count/out"; then
  report "count=0 is rejected without invoking go" pass
else
  report "count=0 is rejected without invoking go" fail
fi

# --- negative count is rejected ----------------------------------------------

run_case "$case_dir/negative-count" 0 --run TestFlaky --count -3 -- ./internal/api >"$case_dir/negative-count.rc"
if grep -q '^rc=2$' "$case_dir/negative-count.rc" \
  && [[ ! -e "$case_dir/negative-count/go-args" ]] \
  && grep -q 'integer >= 1' "$case_dir/negative-count/out"; then
  report "negative count is rejected without invoking go" pass
else
  report "negative count is rejected without invoking go" fail
fi

# --- non-numeric count is rejected -------------------------------------------

run_case "$case_dir/non-numeric-count" 0 --run TestFlaky --count abc -- ./internal/api >"$case_dir/non-numeric-count.rc"
if grep -q '^rc=2$' "$case_dir/non-numeric-count.rc" \
  && [[ ! -e "$case_dir/non-numeric-count/go-args" ]]; then
  report "non-numeric count is rejected without invoking go" pass
else
  report "non-numeric count is rejected without invoking go" fail
fi

# --- leading-zero counts are normalized as base 10 ---------------------------

run_case "$case_dir/leading-zero-count" 0 --run TestFlaky --count 08 -- ./internal/api >"$case_dir/leading-zero-count.rc"
if grep -q '^rc=0$' "$case_dir/leading-zero-count.rc" \
  && [[ "$(cat "$case_dir/leading-zero-count/go-args")" == "test ./internal/api -run TestFlaky -count 8" ]]; then
  report "leading-zero count 08 is normalized to base-10 8" pass
else
  report "leading-zero count 08 is normalized to base-10 8" fail
fi

# --- all-zero counts are rejected --------------------------------------------

run_case "$case_dir/all-zero-count" 0 --run TestFlaky --count 000 -- ./internal/api >"$case_dir/all-zero-count.rc"
if grep -q '^rc=2$' "$case_dir/all-zero-count.rc" \
  && [[ ! -e "$case_dir/all-zero-count/go-args" ]] \
  && grep -q 'integer >= 1' "$case_dir/all-zero-count/out"; then
  report "all-zero count 000 is rejected without invoking go" pass
else
  report "all-zero count 000 is rejected without invoking go" fail
fi

# --- counts beyond bash's integer width are rejected --------------------------

run_case "$case_dir/overflow-count" 0 --run TestFlaky --count 18446744073709551617 -- ./internal/api >"$case_dir/overflow-count.rc"
if grep -q '^rc=2$' "$case_dir/overflow-count.rc" \
  && [[ ! -e "$case_dir/overflow-count/go-args" ]] \
  && grep -q 'got: 18446744073709551617' "$case_dir/overflow-count/out"; then
  report "20-digit count is rejected instead of wrapping" pass
else
  report "20-digit count is rejected instead of wrapping" fail
fi

# --- -- must not silently replace an earlier package --------------------------

run_case "$case_dir/duplicate-package" 0 --run TestFlaky --count 1 ./internal/api -- ./internal/storage >"$case_dir/duplicate-package.rc"
if grep -q '^rc=2$' "$case_dir/duplicate-package.rc" \
  && [[ ! -e "$case_dir/duplicate-package/go-args" ]] \
  && grep -q 'a package was already given' "$case_dir/duplicate-package/out"; then
  report "-- after a bare package is rejected without invoking go" pass
else
  report "-- after a bare package is rejected without invoking go" fail
fi

# --- an empty test selection must not read as PASS -----------------------------
# go exits 0 with "[no tests to run]" when the -run pattern matches nothing;
# the runner must fail instead of claiming completed repetitions.

no_tests_dir="$case_dir/no-tests"
mkdir -p "$no_tests_dir/bin"
write_stub_go "$no_tests_dir/bin" "$no_tests_dir/go-args" 0 "ok  ./internal/api 0.001s [no tests to run]"
no_tests_rc=0
PATH="$no_tests_dir/bin:$PATH" bash "$TARGET" --run 'TestNothingMatches' --count 200 \
  -- ./internal/api >"$no_tests_dir/out" 2>&1 || no_tests_rc=$?
if [[ "$no_tests_rc" != "0" ]] &&
  grep -q "matched no tests" "$no_tests_dir/out" &&
  ! grep -q "PASS (200 repeats)" "$no_tests_dir/out"; then
  report "an empty -run selection fails instead of reporting PASS" pass
else
  report "an empty -run selection fails instead of reporting PASS" fail
  sed -n '1,30p' "$no_tests_dir/out" >&2 || true
fi

# --- a nonzero go exit propagates verbatim -----------------------------------

run_case "$case_dir/go-failure" 7 --run TestFlaky --count 2 -- ./internal/api >"$case_dir/go-failure.rc"
if grep -q '^rc=7$' "$case_dir/go-failure.rc" \
  && grep -q 'FAIL (go test exit 7)' "$case_dir/go-failure/out"; then
  report "nonzero go exit code propagates verbatim" pass
else
  report "nonzero go exit code propagates verbatim" fail
fi

echo ""
echo "run-test-repeat tests: $PASS passed, $FAIL failed"
if [[ "$FAIL" -gt 0 ]]; then
  exit 1
fi
