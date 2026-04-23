#!/usr/bin/env bash
set -euo pipefail

# Self-test for `_run_scan` in scripts/byte-size-units.test.sh.
#
# The bug this test exists to catch: an earlier revision exported scan
# results via a single top-level `scan_stderr="$(mktemp)"` whose stderr
# was overwritten by each subsequent invocation, so a first-scan failure
# printed the second scan's stderr. A later revision tried to pass rc
# and stderr through globals but wrapped the call in `$(...)`, which
# runs the function in a subshell and discards those globals entirely.
# Both shapes silently re-opened the "grep exit ≥2 treated as no match"
# fail-open hole the main script exists to close.
#
# The test sources byte-size-units.test.sh (its main body is gated on
# `[[ "${BASH_SOURCE[0]}" == "$0" ]]` so sourcing defines `_run_scan`
# without running the scan) and drives `_run_scan` directly, verifying:
#   1. A valid regex against a non-empty roots list returns rc 0 or 1
#      with empty stderr.
#   2. An invalid regex returns rc ≥2 with a non-empty stderr line.
#   3. Calling _run_scan twice in sequence does NOT clobber the first
#      call's captured rc/stderr after the caller has stashed them into
#      locals — this is the exact drift class that an accidental
#      reintroduction of shared top-level state or `$(...)` wrapping
#      would regress.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
# shellcheck source=scripts/byte-size-units.test.sh
source "$SCRIPT_DIR/byte-size-units.test.sh"

FAILURES=()
record() {
  FAILURES+=("- $1")
}

# Scenario 1: valid regex, real roots. Expect rc 0 or 1, empty stderr.
_run_scan '[0-9]+[[:space:]]*MB\b' "$REPO_ROOT/internal" "$REPO_ROOT/cmd"
valid_rc="$_scan_rc"
valid_stderr="$_scan_stderr_line"
if [[ "$valid_rc" != 0 && "$valid_rc" != 1 ]]; then
  record "valid regex unexpectedly returned rc=${valid_rc} (stderr=${valid_stderr})"
fi
if [[ -n "$valid_stderr" ]]; then
  record "valid regex produced non-empty stderr line: [${valid_stderr}]"
fi

# Scenario 2: invalid regex. Expect rc ≥2 with a non-empty stderr line
# that mentions the regex error (rg and grep both emit a diagnostic).
_run_scan '[invalid(ere' "$REPO_ROOT/internal" "$REPO_ROOT/cmd" || true
invalid_rc="$_scan_rc"
invalid_stderr="$_scan_stderr_line"
if [[ "$invalid_rc" == 0 || "$invalid_rc" == 1 ]]; then
  record "invalid regex returned benign rc=${invalid_rc} — the globals did not propagate or the scanner swallowed the error"
fi
if [[ -z "$invalid_stderr" ]]; then
  record "invalid regex produced no stderr line — stderr capture is broken"
fi

# Scenario 3: first call fails, second call succeeds — saved-locals
# pattern must preserve the first call's diagnostics.
_run_scan '[invalid(ere' "$REPO_ROOT/internal" "$REPO_ROOT/cmd" || true
first_rc="$_scan_rc"
first_stderr="$_scan_stderr_line"
_run_scan '[0-9]+[[:space:]]*MB\b' "$REPO_ROOT/internal" "$REPO_ROOT/cmd"
# After the second (valid) call, the saved first_rc/first_stderr MUST
# still reflect the invalid call. If they now match the second call's
# globals, the caller pattern has regressed into shared state.
if [[ "$first_rc" == 0 || "$first_rc" == 1 ]]; then
  record "cross-call attribution regressed: stashed first_rc=${first_rc} after second valid call"
fi
if [[ -z "$first_stderr" ]]; then
  record "cross-call attribution regressed: stashed first_stderr emptied after second valid call"
fi
if [[ "$first_rc" == "$_scan_rc" && "$first_stderr" == "$_scan_stderr_line" ]]; then
  record "cross-call attribution regressed: first/second diagnostics indistinguishable"
fi

# Scenario 4: static lint. The dynamic scenarios above prove the contract
# when _run_scan is called directly, but a future regression where the
# MAIN script (byte-size-units.test.sh) wraps `_run_scan` in `$(...)` —
# rerunning it in a command-substitution subshell that discards the
# globals — would not be caught by them (the self-test calls the function
# directly). Scan the main script's source for that shape explicitly and
# fail closed if any occurrence is found. The fence covers both `$(` and
# `` ` `` command-substitution forms to leave no bypass.
main_script="$SCRIPT_DIR/byte-size-units.test.sh"
# shellcheck disable=SC2016 # literal '$(' and '`' patterns are intentional; we are MATCHING command substitution, not performing it.
while IFS= read -r line; do
  # Skip comment lines — prose references to `_run_scan` and backtick-
  # quoted mentions inside comments are not real command substitutions.
  case "$line" in
    *[![:space:]]*) ;;  # non-blank
    *) continue ;;
  esac
  case "${line#"${line%%[![:space:]]*}"}" in
    '#'*) continue ;;
  esac
  case "$line" in
    *'$(_run_scan'*|*'$( _run_scan'*|*'`_run_scan'*|*'` _run_scan'*)
      record "static lint: byte-size-units.test.sh must not wrap _run_scan in command substitution — subshell discards the rc/stderr globals (offending line: $line)"
      ;;
  esac
done < "$main_script"

if (( ${#FAILURES[@]} != 0 )); then
  {
    echo "FAIL: byte-size-units _run_scan self-test (${#FAILURES[@]} violations):"
    for f in "${FAILURES[@]}"; do
      echo "$f"
    done
  } >&2
  exit 1
fi

echo "PASS: byte-size-units _run_scan self-test"
