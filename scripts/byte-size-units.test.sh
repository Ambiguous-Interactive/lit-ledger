#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

mb_pattern='[0-9]+[[:space:]]*MB\b'
body_limit_pattern='BodyLimit\("[0-9]+M"\)'

# Discriminate exit 1 (legitimate no-match) from exit ≥2 (scanner error
# such as invalid regex or unreadable file). The previous `|| true`
# idiom treated both as success.
#
# All of `_scan_matches`, `_scan_rc`, and `_scan_stderr_line` are returned
# via globals. The function MUST NOT be called inside `$(...)` because a
# command-substitution subshell would discard every global set here — an
# earlier revision of this file made that mistake, which silently re-opened
# the fail-open hole this script is meant to close. The companion self-test
# `scripts/byte-size-units-lib.test.sh` sources this file and exercises
# `_run_scan` directly (both the valid-regex and invalid-regex paths) so
# any regression to `$(...)` wrapping or cross-call stderr clobber fails
# CI closed. Do not change either file without updating the other.
_run_scan() {
  local pattern="$1"
  local roots=("${@:2}")
  local stderr_file raw stderr_output rc=0
  _scan_matches=""
  _scan_rc=0
  _scan_stderr_line=""
  stderr_file="$(mktemp)"
  # shellcheck disable=SC2064 # expand $stderr_file now so the trap captures THIS invocation's path
  trap "rm -f \"$stderr_file\"" RETURN
  if command -v rg >/dev/null 2>&1; then
    raw="$(rg -n --glob '**/*.go' --glob '!**/*_test.go' "$pattern" "${roots[@]}" 2>"$stderr_file")" || rc=$?
  elif command -v grep >/dev/null 2>&1; then
    raw="$(grep -REn --include='*.go' -- "$pattern" "${roots[@]}" 2>"$stderr_file")" || rc=$?
    if [[ "$rc" == 0 ]]; then
      # Drop test-file hits. A trailing no-match from the filter is ok
      # (the filter's rc is intentionally discarded — it only narrows
      # an already-materialized result set).
      raw="$(printf '%s\n' "$raw" | grep -Ev '_test\.go:' || true)"
    fi
  else
    echo "FAIL: neither rg nor grep is available; cannot enforce byte-size unit labeling guard"
    exit 1
  fi
  stderr_output="$(cat "$stderr_file")"
  _scan_matches="$raw"
  _scan_rc="$rc"
  _scan_stderr_line="${stderr_output%%$'\n'*}"
}

_run_byte_size_main() {
  _scan_matches=""
  _scan_rc=0
  _scan_stderr_line=""

  _run_scan "$mb_pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd"
  local mb_matches mb_rc mb_stderr_line
  mb_matches="$_scan_matches"
  mb_rc="$_scan_rc"
  mb_stderr_line="$_scan_stderr_line"

  _run_scan "$body_limit_pattern" "$REPO_ROOT/internal" "$REPO_ROOT/cmd"
  local body_limit_matches body_limit_rc body_limit_stderr_line
  body_limit_matches="$_scan_matches"
  body_limit_rc="$_scan_rc"
  body_limit_stderr_line="$_scan_stderr_line"

  # Iterate parallel (name, rc, stderr_line) triples so the diagnostic
  # prints the CORRECT stderr line for whichever scan failed.
  local _scan_names=("mb" "body_limit")
  local _scan_rcs=("$mb_rc" "$body_limit_rc")
  local _scan_stderrs=("$mb_stderr_line" "$body_limit_stderr_line")
  local _i _rc _name _stderr
  for _i in 0 1; do
    _rc="${_scan_rcs[$_i]}"
    if [[ "$_rc" != 0 && "$_rc" != 1 ]]; then
      _name="${_scan_names[$_i]}"
      _stderr="${_scan_stderrs[$_i]}"
      echo "FAIL: byte-size-unit scanner error (scan=${_name} exit=${_rc} stderr=${_stderr})"
      exit 1
    fi
  done

  local matches
  matches="$(printf '%s\n%s\n' "$mb_matches" "$body_limit_matches" | sed '/^$/d')"

  if [[ -n "$matches" ]]; then
    echo "FAIL: found ambiguous byte-size units in runtime Go code; use MiB labels and explicit byte counts for BodyLimit values"
    echo "$matches"
    exit 1
  fi

  echo "PASS: runtime Go byte-size labels avoid ambiguous MB units"
}

# Run the check only when executed directly. When sourced by the companion
# self-test, the file stops after the function definitions so the test can
# drive `_run_scan` against crafted inputs without running the full scan.
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  _run_byte_size_main "$@"
fi
