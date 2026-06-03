#!/usr/bin/env bash
set -euo pipefail

# Self-test for scripts/lib/contract-assertions.sh. The core invariant
# under test is that grep-error exit codes (exit 2+) are treated as
# hard `grep-error` contract failures rather than silently conflated
# with "no match". A prior revision of the library used
# `! grep -Eq -- "$pattern" "$file"` forms that swallowed exit 2,
# which let an invalid regex pass an `assert_absent_pattern_in_file`
# check on any file — a fail-open regression hole.
#
# The test strategy is to source the library in this process, drive
# each public assertion helper against crafted fixtures, inspect
# CONTRACT_FAILURES directly (rather than driving through
# contract_finish which exits on failure), and assert the expected
# shape of the recorded failures. Each scenario calls contract_init
# to reset state.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# _detect_awk_and_run: when the test is invoked without a forced awk
# flavor, detect whether both gawk and mawk are available and, if so,
# re-exec this script once per flavor with a diagnostic banner so CI
# catches gawk-only regressions (like the `-v` backslash stripping that
# motivated this helper) regardless of which awk the runner has aliased
# to /usr/bin/awk. Uses PATH-prepended shims in a per-flavor tmpdir so
# `awk` invocations inside the library resolve to the selected binary.
_detect_awk_and_run() {
    if [[ -n "${__CONTRACT_SELFTEST_AWK_FLAVOR:-}" ]]; then
        echo "SELFTEST: running under ${__CONTRACT_SELFTEST_AWK_FLAVOR} (awk=$(command -v awk))"
        return 0
    fi
    local gawk_path mawk_path flavors flavor shim_dir overall_rc=0 flavor_rc=0
    gawk_path="$(command -v gawk 2>/dev/null || true)"
    mawk_path="$(command -v mawk 2>/dev/null || true)"
    flavors=()
    [[ -n "$gawk_path" ]] && flavors+=("gawk:$gawk_path")
    [[ -n "$mawk_path" ]] && flavors+=("mawk:$mawk_path")
    if (( ${#flavors[@]} <= 1 )); then
        local flavor_name
        if (( ${#flavors[@]} == 1 )); then
            flavor_name="${flavors[0]%%:*}"
        else
            flavor_name="$(awk --version 2>/dev/null | head -n1 || echo awk-unknown)"
        fi
        : "${flavor_name:=awk-unknown}"
        # CI images are the exact substrate where the gawk-vs-mawk divergence
        # this self-test exists to catch can hide. If CI runs with only one
        # flavor installed, the cross-flavor sweep silently degrades. Fail
        # loudly instead so the image loss is visible as a red build.
        #
        # This strict branch assumes CI runs ONLY on ubuntu-latest (the
        # `dev-script-reliability` workflow job); macOS runners lack mawk
        # and Windows lacks both, so moving this test into a matrix job
        # would require a matrix-aware toolchain policy before this branch
        # could trip on a non-Linux runner.
        if [[ "${CI:-}" == "true" || "${GITHUB_ACTIONS:-}" == "true" ]]; then
            echo "SELFTEST FAIL: CI detected but only one awk flavor on PATH (${flavor_name}); need both gawk and mawk installed" >&2
            exit 1
        fi
        echo "SELFTEST: only one awk flavor on PATH (${flavor_name}); running once"
        return 0
    fi
    echo "SELFTEST: detected multiple awk flavors — re-running under each"
    for flavor in "${flavors[@]}"; do
        local name="${flavor%%:*}"
        local path="${flavor#*:}"
        local resolved_path
        # readlink -f pins the terminal binary so alternatives-system
        # rewrites (e.g. /usr/bin/gawk → /etc/alternatives/gawk → …) do
        # not silently point the shim at a different flavor at runtime.
        resolved_path="$(readlink -f "$path" 2>/dev/null || printf '%s' "$path")"
        shim_dir="$(mktemp -d "${TMPDIR:-/tmp}/contract-assertions-awk-XXXXXX")"
        ln -sf "$resolved_path" "$shim_dir/awk"
        echo "SELFTEST: ===== flavor=${name} awk=${resolved_path} ====="
        flavor_rc=0
        PATH="$shim_dir:$PATH" __CONTRACT_SELFTEST_AWK_FLAVOR="$name" \
            bash "${BASH_SOURCE[0]}" || flavor_rc=$?
        if (( flavor_rc != 0 )); then
            echo "SELFTEST: ----- flavor=${name} FAIL (rc=${flavor_rc}) -----"
            overall_rc=$flavor_rc
        else
            echo "SELFTEST: ----- flavor=${name} PASS -----"
        fi
        rm -rf "$shim_dir"
    done
    exit "$overall_rc"
}
_detect_awk_and_run

# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

failures=0
pass_count=0
fail_count=0

# fail records a failed self-test assertion but does not exit — so the
# full suite runs and every mismatch surfaces at once.
fail() {
    echo "SELFTEST FAIL: $1" >&2
    failures=$((failures + 1))
    fail_count=$((fail_count + 1))
}

ok() {
    pass_count=$((pass_count + 1))
}

tmp_root=""
cleanup() {
    if [[ -n "$tmp_root" && -d "$tmp_root" ]]; then
        rm -rf "$tmp_root"
    fi
}
trap cleanup EXIT INT TERM

tmp_root="$(mktemp -d "${TMPDIR:-/tmp}/contract-assertions-lib-XXXXXX")"

fixture_present="$tmp_root/present.txt"
fixture_empty="$tmp_root/empty.txt"
fixture_missing="$tmp_root/does-not-exist.txt"
printf 'hello world\nfoo bar\n[literal brackets]\n' > "$fixture_present"
: > "$fixture_empty"

# _count_grep_error_failures returns the number of currently recorded
# failures whose `kind:` is `grep-error`. We inspect CONTRACT_FAILURES
# directly to avoid running contract_finish (which would exit 1 on any
# failure and truncate the test).
_count_failures_by_kind() {
    local kind="$1"
    local count=0
    local entry
    for entry in "${CONTRACT_FAILURES[@]+"${CONTRACT_FAILURES[@]}"}"; do
        if [[ "$entry" == *"${kind}:"* ]]; then
            count=$((count + 1))
        fi
    done
    printf '%d\n' "$count"
}

_assert_eq() {
    local expected="$1" actual="$2" desc="$3"
    if [[ "$expected" != "$actual" ]]; then
        fail "${desc}: expected '${expected}', got '${actual}'"
    else
        ok
    fi
}

# --- Scenario 1: happy-path assertions (all helpers) ---
contract_init "selftest-happy-path"
assert_pattern_in_file 'hello[[:space:]]+world' "pattern present" "$fixture_present"
assert_fixed_string_in_file 'foo bar' "literal present" "$fixture_present"
assert_absent_pattern_in_file 'nonexistent-pattern' "pattern absent" "$fixture_present"
assert_absent_fixed_string_in_file 'no such literal' "literal absent" "$fixture_present"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "happy-path assertions must record zero failures"

# --- Scenario 2: assert_pattern_in_file misses ---
contract_init "selftest-pattern-miss"
assert_pattern_in_file 'definitely-not-here' "pattern must be present (negative fixture)" "$fixture_present"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "missing pattern must record exactly one failure"
_assert_eq 1 "$(_count_failures_by_kind pattern)" "missing pattern failure must carry kind=pattern"

# --- Scenario 3: assert_fixed_string_in_file misses ---
contract_init "selftest-literal-miss"
assert_fixed_string_in_file 'zzz-no-such-literal-zzz' "literal must be present (negative fixture)" "$fixture_present"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "missing literal must record exactly one failure"
_assert_eq 1 "$(_count_failures_by_kind literal)" "missing literal failure must carry kind=literal"

# --- Scenario 4: assert_absent_pattern_in_file with pattern that matches ---
contract_init "selftest-absent-pattern-match"
assert_absent_pattern_in_file 'hello' "pattern must be absent (but is present)" "$fixture_present"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "matching absent-pattern must record one failure"
_assert_eq 1 "$(_count_failures_by_kind absent-pattern)" "matching absent-pattern failure must carry kind=absent-pattern"

# --- Scenario 5: assert_absent_fixed_string_in_file with literal that matches ---
contract_init "selftest-absent-literal-match"
assert_absent_fixed_string_in_file 'foo bar' "literal must be absent (but is present)" "$fixture_present"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "matching absent-literal must record one failure"
_assert_eq 1 "$(_count_failures_by_kind absent-literal)" "matching absent-literal failure must carry kind=absent-literal"

# --- Scenario 6: grep-error on assert_pattern_in_file with invalid regex ---
# `grep -E '['` rejects with exit 2 ("Invalid regular expression"). The
# library must record a structured `grep-error` failure rather than
# swallowing it into a "pattern" miss.
contract_init "selftest-pattern-grep-error"
assert_pattern_in_file '[' "invalid regex must surface grep-error not silent pass" "$fixture_present"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "invalid regex in assert_pattern_in_file must record one failure"
_assert_eq 1 "$(_count_failures_by_kind grep-error)" "invalid regex in assert_pattern_in_file must record kind=grep-error"
# Verify diagnostic carries exit-status context for debugging. Guard the
# indexed read behind a length check so a regression that inflates the
# failure count (e.g. a duplicate record) produces a specific selftest
# error rather than an unbound-variable crash.
if (( ${#CONTRACT_FAILURES[@]} == 1 )); then
    grep_error_entry="${CONTRACT_FAILURES[0]}"
    if [[ "$grep_error_entry" != *"exit=2"* ]]; then
        fail "grep-error diagnostic must include raw exit=2 (got: $grep_error_entry)"
    else
        ok
    fi
else
    fail "grep-error diagnostic probe requires exactly one failure, got ${#CONTRACT_FAILURES[@]}"
fi

# --- Scenario 7: CRITICAL — grep-error on assert_absent_pattern_in_file ---
# This is the regression this overhaul exists to prevent. Without the
# fix, exit 2 collapsed into "no match" and the absent assertion
# silently passed regardless of what the file contained.
contract_init "selftest-absent-pattern-grep-error"
assert_absent_pattern_in_file '[' "invalid regex in absent-pattern must NOT silently pass" "$fixture_present"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "invalid regex in assert_absent_pattern_in_file must record one failure"
_assert_eq 1 "$(_count_failures_by_kind grep-error)" "invalid regex in assert_absent_pattern_in_file must record kind=grep-error (fail-closed)"

# --- Scenario 8: assert_fixed_string_in_file on missing file ---
contract_init "selftest-literal-missing-file"
assert_fixed_string_in_file 'anything' "literal must be present in missing file" "$fixture_missing"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "missing file must record one failure on assert_fixed_string_in_file"
_assert_eq 1 "$(_count_failures_by_kind literal)" "missing-file failure on assert_fixed_string_in_file must carry kind=literal"

# --- Scenario 9: assert_absent_fixed_string_in_file on missing file ---
# Absent assertions on missing files pass silently (vacuously true).
contract_init "selftest-absent-literal-missing-file"
assert_absent_fixed_string_in_file 'anything' "absent-literal on missing file must pass" "$fixture_missing"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "absent-literal on missing file must pass vacuously"

# --- Scenario 10: assert_fixed_string_in_file on existing empty file ---
contract_init "selftest-literal-empty-file"
assert_fixed_string_in_file 'whatever' "literal must be present in empty file" "$fixture_empty"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "empty file missing literal must record one failure"

# --- Scenario 11: assert_absent_fixed_string_in_file on empty file ---
contract_init "selftest-absent-literal-empty-file"
assert_absent_fixed_string_in_file 'whatever' "absent-literal on empty file must pass" "$fixture_empty"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "empty file absent-literal must pass vacuously"

# --- Scenario 12: literal brackets handled by fixed-string helpers ---
# Using `-F` so `[literal brackets]` is not reinterpreted as a regex
# character class. This exercises the mode-flag routing in
# _contract_run_grep_presence.
contract_init "selftest-literal-brackets"
assert_fixed_string_in_file '[literal brackets]' "literal brackets must match via -F mode" "$fixture_present"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "fixed-string helper must find bracketed literal"

# --- Scenario 13: contract_assert_file_exists + suppression ---
# File marked missing should suppress downstream assertions.
contract_init "selftest-missing-suppression"
contract_assert_file_exists "$fixture_missing" "missing-file asserter"
assert_pattern_in_file 'anything' "downstream pattern on missing file must be suppressed" "$fixture_missing"
assert_fixed_string_in_file 'anything' "downstream literal on missing file must be suppressed" "$fixture_missing"
assert_absent_pattern_in_file 'anything' "downstream absent-pattern on missing file must be suppressed" "$fixture_missing"
# Exactly one failure (from contract_assert_file_exists) — the
# downstream assertions must short-circuit via _contract_file_missing.
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "contract_assert_file_exists must suppress downstream assertions"
# Tie the missing-file failure kind to the contract_assert_file_exists
# emitter so a future refactor that reorders kinds or drops the
# `status: missing` marker fails loudly.
_assert_eq 1 "$(_count_failures_by_kind status)" "contract_assert_file_exists failure must carry kind=status"

# --- Scenario 14: assert_guard_has_nonzero_exit sanity ---
# Drive the helper against a synthetic fixture so regressions in its
# inline nesting detector (previously paired with dead is_if_open)
# surface immediately. Build a fixture with three guard sites:
#  a) satisfied guard (exit 1 present before matching fi)
#  b) drift regression (no exit in body)
#  c) satisfied guard nested inside another if/then block
guard_fixture="$tmp_root/guard.sh"
cat > "$guard_fixture" <<'GUARD_EOF'
#!/usr/bin/env bash
if [ "$a" = "bad_a" ]; then
  echo "a bad" >&2
  exit 1
fi
if [ "$b" = "bad_b" ]; then
  echo "b bad" >&2
fi
if [ "$outer" = "1" ]; then
  if [ "$c" = "bad_c" ]; then
    echo "c bad" >&2
    exit 1
  fi
fi
GUARD_EOF
contract_init "selftest-guard-has-nonzero-exit"
# Guard (a): body contains `exit 1` → satisfied, must record 0 failures.
# shellcheck disable=SC2016  # matching literal shell variable reference in fixture
assert_guard_has_nonzero_exit '\[ "\$a" = "bad_a" \]' "guard a must not record failure when body has exit 1" "$guard_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "guard with exit 1 must be satisfied"

contract_init "selftest-guard-drift"
# Guard (b): body has no exit → must record exactly one guard-no-exit failure.
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$b" = "bad_b" \]' "guard b must record guard-no-exit failure" "$guard_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "guard without exit must record one failure"
_assert_eq 1 "$(_count_failures_by_kind guard-no-exit)" "guard drift failure must carry kind=guard-no-exit"

contract_init "selftest-guard-nested"
# Guard (c): nested inside another `if`. Must still correctly detect
# the inner exit 1 and not spuriously flag the inner guard.
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$c" = "bad_c" \]' "nested guard must not record failure when body has exit 1" "$guard_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "nested guard with exit 1 must be satisfied (inline nesting detector)"

# --- Scenario 15: assert_guard_has_nonzero_exit guard-missing branch ---
# A guard pattern that does not appear anywhere in the fixture must
# surface as exactly one `guard-missing` structured failure. This is
# distinct from the guard-drift scenario above (guard present but body
# lacks exit) and protects against a regression that silently treats a
# missing guard as "satisfied" on an empty/non-matching file.
contract_init "selftest-guard-missing"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$never" = "matches" \]' \
    "guard-missing must record a guard-missing failure when pattern never matches" \
    "$guard_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "guard-missing must record exactly one failure"
_assert_eq 1 "$(_count_failures_by_kind guard-missing)" "guard-missing failure must carry kind=guard-missing"

# --- Scenario 16: assert_line_followed_by_pattern happy paths ---
# Build a fixture with several anchor/follow relationships so every
# branch of the helper's awk scanner is exercised.
line_fixture="$tmp_root/line-follow.txt"
cat > "$line_fixture" <<'LINE_EOF'
anchor_only_line
follow_line
anchor_with_inline follow_inline
another_unrelated
anchor_wide_window
gap1
gap2
gap3
follow_wide
anchor_no_follow_in_window
gap_a
gap_b
gap_c
follow_outside_window
first_anchor
noise_a
noise_b
noise_c
noise_d
noise_e
noise_f
last_anchor
follow_last
LINE_EOF

# (a) Anchor followed by matching pattern inside default window (3 lines).
contract_init "selftest-line-follow-default-window"
assert_line_followed_by_pattern 'anchor_only_line' 'follow_line' \
    "anchor followed by pattern within default window must pass" "$line_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "anchor+follow within default window must record zero failures"

# (b) Anchor with follow on the SAME line (inline match).
contract_init "selftest-line-follow-inline"
assert_line_followed_by_pattern 'anchor_with_inline' 'follow_inline' \
    "inline anchor+follow must pass" "$line_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "inline anchor+follow must record zero failures"

# (c) Anchor absent entirely — must record anchor-missing.
contract_init "selftest-line-follow-anchor-missing"
assert_line_followed_by_pattern 'definitely-no-such-anchor' 'follow_line' \
    "anchor-missing must surface anchor-missing failure" "$line_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "absent anchor must record exactly one failure"
_assert_eq 1 "$(_count_failures_by_kind anchor-missing)" "absent anchor failure must carry kind=anchor-missing"

# (d) Anchor present but follow outside supplied window (within=1 and
# follow 3 lines after). Must record follow-missing.
contract_init "selftest-line-follow-outside-window"
assert_line_followed_by_pattern 'anchor_no_follow_in_window' 'follow_outside_window' \
    "follow outside supplied window must record follow-missing" "$line_fixture" 1
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "follow outside window must record one failure"
_assert_eq 1 "$(_count_failures_by_kind follow-missing)" "out-of-window failure must carry kind=follow-missing"

# (e) Multiple anchors — only the LAST satisfies. Countdown reset
# semantics must credit the last anchor's window and not penalise the
# earlier unsatisfied anchor. Default window is 3.
contract_init "selftest-line-follow-last-anchor-wins"
assert_line_followed_by_pattern '(first|last)_anchor' 'follow_last' \
    "multiple anchors where only the LAST satisfies must pass" "$line_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "countdown reset: last anchor match alone must be sufficient"

# (f) Missing file path — must record anchor-missing AND subsequent
# assertions against the same path must be suppressed (no duplicate
# failures from later helpers).
contract_init "selftest-line-follow-missing-file"
line_missing="$tmp_root/nonexistent-line.txt"
assert_line_followed_by_pattern 'anchor' 'follow' \
    "missing file must record anchor-missing on assert_line_followed_by_pattern" \
    "$line_missing"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "missing file on assert_line_followed_by_pattern must record one failure"
_assert_eq 1 "$(_count_failures_by_kind anchor-missing)" "missing-file failure on assert_line_followed_by_pattern must carry kind=anchor-missing"
# Subsequent assertions against the same now-marked-missing path must
# be suppressed by _contract_file_missing.
assert_pattern_in_file 'anything' "downstream pattern on line-missing file must be suppressed" "$line_missing"
assert_fixed_string_in_file 'anything' "downstream literal on line-missing file must be suppressed" "$line_missing"
assert_line_followed_by_pattern 'other' 'still' "downstream line-follow on line-missing file must be suppressed" "$line_missing"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "missing-file auto-record must suppress all downstream assertions on same path"

# --- Scenario 17: contract_record_failure direct invocation ---
# Exercise the public wrapper so a refactor that changes the recorded
# entry format fails loudly. Inspect the stored entry for all four
# pieces (description, file, kind label, needle text).
contract_init "selftest-contract-record-failure"
contract_record_failure "direct-record description text" "/path/to/file" "direct-kind" "direct-needle"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "contract_record_failure must append one entry"
if (( ${#CONTRACT_FAILURES[@]} == 1 )); then
    record_entry="${CONTRACT_FAILURES[0]}"
    if [[ "$record_entry" != *"direct-record description text"* ]]; then
        fail "contract_record_failure entry must contain description text"
    else
        ok
    fi
    if [[ "$record_entry" != *"file:    /path/to/file"* ]]; then
        fail "contract_record_failure entry must contain file: field"
    else
        ok
    fi
    if [[ "$record_entry" != *"direct-kind: direct-needle"* ]]; then
        fail "contract_record_failure entry must contain '<kind>: <needle>'"
    else
        ok
    fi
else
    fail "contract_record_failure entry probe requires exactly one failure, got ${#CONTRACT_FAILURES[@]}"
fi

# --- Scenario 18: suppression semantics for guard/line helpers ---
# After contract_assert_file_exists marks a path missing, both
# assert_guard_has_nonzero_exit and assert_line_followed_by_pattern
# must silently short-circuit against that path (no duplicate
# structured failures). Regression guard for future helpers that
# forget the _contract_file_missing check.
contract_init "selftest-suppression-guard-and-line"
suppression_missing="$tmp_root/suppression-missing.txt"
contract_assert_file_exists "$suppression_missing" "suppression fixture must be missing"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$anything" = "here" \]' \
    "guard helper must be suppressed on previously-missing file" "$suppression_missing"
assert_line_followed_by_pattern 'anchor' 'follow' \
    "line-follow helper must be suppressed on previously-missing file" "$suppression_missing"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "guard/line helpers must not double-record on missing file"
_assert_eq 1 "$(_count_failures_by_kind status)" "only the contract_assert_file_exists status failure must survive"

# --- Scenario 19: permission-denied on assert_pattern_in_file ---
# A chmod 000 file makes grep exit 2 with a "Permission denied" stderr
# line. The library must record this as a structured `grep-error`
# failure rather than swallowing it into a "pattern missing" branch.
# Skipped when the test runs as root (containers frequently do),
# because root bypasses DAC permission checks and grep would succeed.
contract_init "selftest-permission-denied"
if (( EUID == 0 )); then
    echo "SELFTEST SKIP (permission-denied): running as root (EUID=0)"
    ok
else
    perm_denied="$tmp_root/perm-denied.txt"
    printf 'unreadable content\n' > "$perm_denied"
    chmod 000 "$perm_denied"
    assert_pattern_in_file 'whatever' "chmod 000 file must surface grep-error not silent pass" "$perm_denied"
    # Restore readable perms so cleanup's rm -rf does not choke on
    # systems that enforce read-denial on parent dir traversal.
    chmod 600 "$perm_denied"
    _assert_eq 1 "${#CONTRACT_FAILURES[@]}" "chmod 000 file must record one grep-error failure"
    _assert_eq 1 "$(_count_failures_by_kind grep-error)" "chmod 000 file must record kind=grep-error"
fi

# --- Scenario 20: assert_pattern_in_block — pattern present in block ---
# The block-scoped analogue of assert_pattern_in_file. This helper is
# the backbone of recipe-body assertions in makefile.test.sh and
# build-artifacts.test.sh. A regression that re-conflated exit 2 with
# exit 1 here would fail open on invalid-regex inputs, so each of the
# three exit-code branches (present/absent/grep-error) gets direct
# CONTRACT_FAILURES inspection coverage rather than merely checking
# the returned status.
block_fixture='alpha line
beta line with pattern-target
gamma line'
contract_init "selftest-block-pattern-present"
_block_rc=0
assert_pattern_in_block "$block_fixture" 'pattern-target' \
    "present pattern must not record failure" \
    "/fake/file" 'pattern-target' || _block_rc=$?
_assert_eq 0 "$_block_rc" "assert_pattern_in_block must return 0 when pattern present"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "assert_pattern_in_block present path must record zero failures"

# --- Scenario 21: assert_pattern_in_block — pattern absent from block ---
# rc=1 is the caller's signal to record its own structured failure;
# the helper itself must NOT auto-record on miss (test-script shapes
# pair the miss with a bespoke description). Verify both halves: the
# return code AND the absence of any auto-recorded failure. Then the
# test manually drives contract_record_failure to confirm the full
# caller pattern records exactly one structured entry.
contract_init "selftest-block-pattern-absent"
_block_rc=0
assert_pattern_in_block "$block_fixture" 'never-appears-in-block' \
    "absent pattern must surface rc=1 without auto-record" \
    "/fake/file" 'never-appears-in-block' || _block_rc=$?
_assert_eq 1 "$_block_rc" "assert_pattern_in_block must return 1 when pattern absent"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "assert_pattern_in_block absent path must NOT auto-record (caller owns the message)"
# Simulate the idiomatic caller shape: the test script records its
# own failure on rc=1. Confirm the recorded entry has the expected
# shape so the caller contract stays intact.
if [[ "$_block_rc" -eq 1 ]]; then
    contract_record_failure "absent pattern must surface rc=1 without auto-record" \
        "/fake/file" "pattern" 'never-appears-in-block'
fi
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "caller-recorded absent-block failure must be exactly one entry"
_assert_eq 1 "$(_count_failures_by_kind pattern)" "caller-recorded absent-block failure must carry kind=pattern"

# --- Scenario 22: assert_pattern_in_block — invalid regex triggers grep-error ---
# This is the core fail-closed invariant the rename + self-test pair
# exists to lock in. `[` is an invalid ERE; grep exits 2. The helper
# must record a structured `grep-error` failure whose needle reflects
# the caller-supplied needle AND whose entry carries `exit=2` so the
# investigator can distinguish "invalid regex" from other exit-2 modes
# (binary file refusal, I/O) without re-running. Inspect CONTRACT_FAILURES
# directly rather than just the rc — a regression that dropped the
# structured record while still returning 2 would be caught here.
contract_init "selftest-block-pattern-grep-error"
_block_rc=0
assert_pattern_in_block "$block_fixture" '[' \
    "invalid regex in block must surface grep-error not silent pass" \
    "/fake/file" 'literal-bracket' || _block_rc=$?
_assert_eq 2 "$_block_rc" "assert_pattern_in_block must return 2 on grep error"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "invalid regex in assert_pattern_in_block must record one failure"
_assert_eq 1 "$(_count_failures_by_kind grep-error)" "invalid regex in assert_pattern_in_block must record kind=grep-error"
# Verify the diagnostic carries the supplied needle AND exit=2 so the
# caller's "literal-bracket" shows up verbatim for investigation.
if (( ${#CONTRACT_FAILURES[@]} == 1 )); then
    block_grep_error_entry="${CONTRACT_FAILURES[0]}"
    if [[ "$block_grep_error_entry" != *"exit=2"* ]]; then
        fail "assert_pattern_in_block grep-error diagnostic must include raw exit=2 (got: $block_grep_error_entry)"
    else
        ok
    fi
    if [[ "$block_grep_error_entry" != *"literal-bracket"* ]]; then
        fail "assert_pattern_in_block grep-error diagnostic must echo caller-supplied needle (got: $block_grep_error_entry)"
    else
        ok
    fi
else
    fail "assert_pattern_in_block grep-error probe requires exactly one failure, got ${#CONTRACT_FAILURES[@]}"
fi
unset _block_rc block_fixture block_grep_error_entry

# --- Scenario 23: contract_check_pattern_in_block — present path ---
# The DRY wrapper `contract_check_pattern_in_block` collapses the
# 3-branch rc discriminator every caller would otherwise hand-roll. On
# the happy path (pattern present in block), it must return 0 and record
# ZERO failures — the wrapper's book-keeping must not leak a spurious
# entry into CONTRACT_FAILURES when the inner helper said "found".
check_block_fixture='alpha
pattern-hit
gamma'
contract_init "selftest-check-wrapper-present"
_check_rc=0
contract_check_pattern_in_block "$check_block_fixture" 'pattern-hit' \
    "wrapper present path must not record" \
    "/fake/file" 'pattern-hit' || _check_rc=$?
_assert_eq 0 "$_check_rc" "contract_check_pattern_in_block must return 0 when pattern present"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "wrapper present path must record zero failures"

# --- Scenario 24: contract_check_pattern_in_block — absent path auto-records ---
# rc=1 from the inner helper must be absorbed by the wrapper into a
# structured `pattern` failure — this is the whole point of the wrapper
# (callers USED to have to record it themselves, and the
# implicit-fall-through hole from F-1 was the motivation for this DRY
# rewrite). Confirm both the returned rc AND the exact shape of the
# auto-recorded entry.
contract_init "selftest-check-wrapper-absent"
_check_rc=0
contract_check_pattern_in_block "$check_block_fixture" 'never-appears' \
    "wrapper absent path must auto-record" \
    "/fake/file" 'never-needle' || _check_rc=$?
_assert_eq 1 "$_check_rc" "contract_check_pattern_in_block must return 1 when pattern absent"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "wrapper absent path must auto-record exactly one failure"
_assert_eq 1 "$(_count_failures_by_kind pattern)" "wrapper absent failure must carry kind=pattern"
if (( ${#CONTRACT_FAILURES[@]} == 1 )); then
    check_absent_entry="${CONTRACT_FAILURES[0]}"
    if [[ "$check_absent_entry" != *"pattern: never-needle"* ]]; then
        fail "wrapper absent failure must echo caller-supplied needle (got: $check_absent_entry)"
    else
        ok
    fi
    if [[ "$check_absent_entry" != *"wrapper absent path must auto-record"* ]]; then
        fail "wrapper absent failure must echo caller-supplied description (got: $check_absent_entry)"
    else
        ok
    fi
fi

# --- Scenario 25: contract_check_pattern_in_block — grep-error pass-through ---
# An invalid regex (`[`) makes the inner helper record `grep-error` and
# return 2. The wrapper must NOT stack a second entry on top of the
# helper's own record — exactly one grep-error failure should appear.
contract_init "selftest-check-wrapper-grep-error"
_check_rc=0
contract_check_pattern_in_block "$check_block_fixture" '[' \
    "wrapper grep-error path must surface inner record only" \
    "/fake/file" 'literal-bracket' || _check_rc=$?
_assert_eq 2 "$_check_rc" "contract_check_pattern_in_block must return 2 on grep-error"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "wrapper grep-error path must not double-record"
_assert_eq 1 "$(_count_failures_by_kind grep-error)" "wrapper grep-error entry must carry kind=grep-error"

# --- Scenario 26: CRITICAL — contract_check_pattern_in_block rc=127 ---
# The F-1 finding motivated the rc=127 (helper missing / unresolved)
# closure: without the wrapper's `else` arm, rc=127 would fall through
# every caller's 3-branch if/elif silently, letting `command not found`
# on stderr pass as PASS. Simulate the unresolved-helper state by
# shimming `assert_pattern_in_block` to `return 127` in a subshell. The
# wrapper MUST record a structured `helper-invariant` failure carrying
# the observed rc AND the caller-supplied needle / description / file so
# an investigator can pinpoint which call site observed the broken
# invariant without re-running. We do this work in a subshell so the
# shim does not persist beyond this scenario; CONTRACT_FAILURES is read
# back from the subshell via a captured diagnostic string.
contract_init "selftest-check-wrapper-helper-invariant-rc127"
# The shim lives in a subshell so the real assert_pattern_in_block is
# restored automatically on exit. Inside the subshell we invoke the
# wrapper, then emit a line-oriented diagnostic that the parent scope
# inspects: `RC:<rc>` and `ENTRY:<each failure>`.
shim_output="$(
    assert_pattern_in_block() { return 127; }
    _inner_rc=0
    contract_check_pattern_in_block 'block' 'pat' \
        "rc=127 shim must surface helper-invariant" \
        "/fake/shim/file" 'shim-needle' || _inner_rc=$?
    printf 'RC:%s\n' "$_inner_rc"
    for _shim_entry in "${CONTRACT_FAILURES[@]+"${CONTRACT_FAILURES[@]}"}"; do
        # Collapse multi-line entries to a single observable line so a
        # regex match is straightforward. The real entry format has
        # embedded newlines; we replace them with `|` for the probe.
        printf 'ENTRY:%s\n' "${_shim_entry//$'\n'/|}"
    done
)"
# Expected: RC line reports 127 AND exactly one ENTRY line tagged
# `helper-invariant:` carries both `rc=127` and the caller-supplied
# needle. A regression that dropped the else-arm recording would
# produce zero ENTRY lines (silent fall-through — the exact F-1 hole).
rc_line="$(printf '%s\n' "$shim_output" | grep '^RC:' | head -n1)"
entry_lines="$(printf '%s\n' "$shim_output" | grep -c '^ENTRY:' || true)"
_assert_eq "RC:127" "$rc_line" "contract_check_pattern_in_block must propagate rc=127 from inner shim"
_assert_eq "1" "$entry_lines" "rc=127 shim must record exactly one structured failure (silent fall-through hole closed)"
helper_invariant_entry="$(printf '%s\n' "$shim_output" | grep '^ENTRY:' | head -n1)"
if [[ "$helper_invariant_entry" != *"helper-invariant:"* ]]; then
    fail "rc=127 shim failure must carry kind=helper-invariant (got: $helper_invariant_entry)"
else
    ok
fi
if [[ "$helper_invariant_entry" != *"rc=127"* ]]; then
    fail "rc=127 shim failure must echo observed rc=127 (got: $helper_invariant_entry)"
else
    ok
fi
if [[ "$helper_invariant_entry" != *"shim-needle"* ]]; then
    fail "rc=127 shim failure must echo caller-supplied needle (got: $helper_invariant_entry)"
else
    ok
fi
if [[ "$helper_invariant_entry" != *"/fake/shim/file"* ]]; then
    fail "rc=127 shim failure must echo caller-supplied file (got: $helper_invariant_entry)"
else
    ok
fi
if [[ "$helper_invariant_entry" != *"rc=127 shim must surface helper-invariant"* ]]; then
    fail "rc=127 shim failure must echo caller-supplied description (got: $helper_invariant_entry)"
else
    ok
fi
unset _check_rc check_block_fixture check_absent_entry shim_output rc_line entry_lines helper_invariant_entry

# --- Scenario 27: contract_finish should pass on empty CONTRACT_FAILURES ---
contract_init "selftest-finish-clean"
clean_output="$(contract_finish 2>&1)" || fail "contract_finish must exit 0 on clean state"
if [[ "$clean_output" != "PASS: selftest-finish-clean" ]]; then
    fail "contract_finish clean path must emit PASS line (got: $clean_output)"
else
    ok
fi

# --- Scenario 28: ENVIRON-based pattern preserves backslash escapes ---
# The exact pattern shape that failed in CI under gawk (5.2.1):
# `\[`, `\$`, `\*`, `\]` inside an ERE. Under gawk's `-v` the backslashes
# were stripped (with warnings), yielding the invalid regex
# `[[ ",$labels_csv," == *",automerge-blocked,"* ]]` which aborts awk
# with "Invalid range end". The fix migrates regex patterns to ENVIRON,
# which preserves them verbatim across every awk dialect. Drive both
# assertion helpers through a fixture that contains the matching guard
# and assert they produce zero failures (specifically NOT a grep-error,
# awk-error, guard-missing, or guard-no-exit kind).
escape_fixture="$tmp_root/escape-guards.sh"
cat > "$escape_fixture" <<'ESCAPE_EOF'
#!/usr/bin/env bash
if [[ ",$labels_csv," == *",automerge-blocked,"* ]]; then
  echo "blocked" >&2
  exit 1
fi
anchor_line_with_brackets: [literal]
follow_line_with_dollar: $value
ESCAPE_EOF
contract_init "selftest-guard-escape-metachars"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[\[ ",\$labels_csv," == \*",automerge-blocked,"\* \]\]' \
    "guard with \\[ \\\$ \\* \\] escapes must match verbatim under gawk and mawk" \
    "$escape_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "escape-heavy guard pattern must match verbatim on both awk flavors"

contract_init "selftest-line-follow-escape-metachars"
# shellcheck disable=SC2016
assert_line_followed_by_pattern 'anchor_line_with_brackets: \[literal\]' \
    'follow_line_with_dollar: \$value' \
    "anchor/follow with \\[ \\\$ \\] escapes must match verbatim under gawk and mawk" \
    "$escape_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "escape-heavy anchor+follow patterns must match verbatim on both awk flavors"

# --- Scenario 29: awk-error fails CLOSED when awk itself exits non-zero ---
# Shim `awk` in a subshell so every invocation returns 2 with a stderr
# line mimicking gawk's "fatal: invalid regexp" output. This directly
# simulates the CI failure mode (gawk rejects a malformed ERE and exits
# 2) without depending on any specific regex happening to be rejected
# by every awk dialect — gawk and mawk diverge on runtime regex
# strictness (gawk accepts `[z-a]` at runtime via ENVIRON, while mawk
# silently treats it as matching every line), so an invalid-regex
# literal is not a reliable trigger across awk flavors. The shim
# approach targets the helper's awk-error branch directly.
#
# Both helpers MUST record exactly one structured `awk-error` failure
# (NOT `guard-missing`, `guard-no-exit`, `anchor-missing`, or
# `follow-missing`) so an investigator sees the real cause. This
# mirrors `_contract_run_grep_presence`'s fail-closed discipline for
# grep exit 2.
#
# Own-fixture isolation: scenario 28 left $escape_fixture on disk and
# an earlier revision of this block reused it implicitly. Creating a
# dedicated fixture here means a future cleanup between scenarios can
# no longer silently change which helper branch the shim exercises.
awk_error_fixture="$tmp_root/awk-error-fixture.sh"
printf 'placeholder content for awk-error shim scenario\n' > "$awk_error_fixture"
# shellcheck disable=SC2317,SC2329  # invoked indirectly via export -f inside subshells.
_define_awk_error_shim() {
    awk() { printf 'fatal: invalid regexp: simulated\n' >&2; return 2; }
    export -f awk
}
_guard_shim_output="$(
    _define_awk_error_shim
    contract_init "selftest-guard-awk-error-shim"
    assert_guard_has_nonzero_exit 'anything' \
        "guard helper must surface awk-error when awk exits non-zero" \
        "$awk_error_fixture"
    printf 'COUNT:%d\n' "${#CONTRACT_FAILURES[@]}"
    for _entry in "${CONTRACT_FAILURES[@]+"${CONTRACT_FAILURES[@]}"}"; do
        printf 'ENTRY:%s\n' "${_entry//$'\n'/|}"
    done
)"
_guard_count_line="$(printf '%s\n' "$_guard_shim_output" | grep '^COUNT:')"
_assert_eq "COUNT:1" "$_guard_count_line" "guard awk-error shim must record exactly one failure"
_guard_entry_line="$(printf '%s\n' "$_guard_shim_output" | grep '^ENTRY:' | head -n1)"
if [[ "$_guard_entry_line" != *"awk-error:"* ]]; then
    fail "guard awk-error shim must record kind=awk-error (got: $_guard_entry_line)"
else
    ok
fi
if [[ "$_guard_entry_line" != *"exit=2"* ]]; then
    fail "guard awk-error shim entry must include exit=2 (got: $_guard_entry_line)"
else
    ok
fi
if [[ "$_guard_entry_line" != *"stderr=fatal: invalid regexp: simulated"* ]]; then
    fail "guard awk-error shim entry must include first stderr line (got: $_guard_entry_line)"
else
    ok
fi
if [[ "$_guard_entry_line" == *"guard-missing:"* || "$_guard_entry_line" == *"guard-no-exit:"* ]]; then
    fail "guard awk-error branch must NOT also record guard-missing / guard-no-exit (got: $_guard_entry_line)"
else
    ok
fi

_line_shim_output="$(
    _define_awk_error_shim
    contract_init "selftest-line-follow-awk-error-shim"
    assert_line_followed_by_pattern 'anchor' 'follow' \
        "line-follow helper must surface awk-error when awk exits non-zero" \
        "$awk_error_fixture"
    printf 'COUNT:%d\n' "${#CONTRACT_FAILURES[@]}"
    for _entry in "${CONTRACT_FAILURES[@]+"${CONTRACT_FAILURES[@]}"}"; do
        printf 'ENTRY:%s\n' "${_entry//$'\n'/|}"
    done
)"
_line_count_line="$(printf '%s\n' "$_line_shim_output" | grep '^COUNT:')"
_assert_eq "COUNT:1" "$_line_count_line" "line-follow awk-error shim must record exactly one failure"
_line_entry_line="$(printf '%s\n' "$_line_shim_output" | grep '^ENTRY:' | head -n1)"
if [[ "$_line_entry_line" != *"awk-error:"* ]]; then
    fail "line-follow awk-error shim must record kind=awk-error (got: $_line_entry_line)"
else
    ok
fi
if [[ "$_line_entry_line" != *"exit=2"* ]]; then
    fail "line-follow awk-error shim entry must include exit=2 (got: $_line_entry_line)"
else
    ok
fi
if [[ "$_line_entry_line" == *"anchor-missing:"* || "$_line_entry_line" == *"follow-missing:"* ]]; then
    fail "line-follow awk-error branch must NOT also record anchor-missing / follow-missing (got: $_line_entry_line)"
else
    ok
fi
unset _guard_shim_output _guard_count_line _guard_entry_line \
      _line_shim_output _line_count_line _line_entry_line

# --- Scenario 30A: assert_no_consecutive_pipestatus_reads — broken shape flagged ---
# Two adjacent `var=${PIPESTATUS[N]}` reads with no intervening snapshot
# must record exactly one `consecutive-pipestatus-reads` failure. This
# is the exact shape the CI workflow regressed into and the helper exists
# to fence against.
ps_broken_fixture="$tmp_root/pipestatus-broken.sh"
cat > "$ps_broken_fixture" <<'PS_BROKEN_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
npm_ci_rc=${PIPESTATUS[0]}
tee_rc=${PIPESTATUS[1]}
echo done
PS_BROKEN_EOF
contract_init "selftest-pipestatus-broken-shape"
assert_no_consecutive_pipestatus_reads \
    "broken consecutive PIPESTATUS reads must be flagged" \
    "$ps_broken_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "broken consecutive PIPESTATUS reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "broken consecutive PIPESTATUS reads failure must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30B: snapshot shape OK ---
# The canonical snapshot pattern (single-statement
# `pipestatus=("${PIPESTATUS[@]}")` before reads of `pipestatus[N]`) must
# record zero failures.
ps_snapshot_fixture="$tmp_root/pipestatus-snapshot.sh"
cat > "$ps_snapshot_fixture" <<'PS_SNAPSHOT_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
pipestatus=("${PIPESTATUS[@]}")
npm_ci_rc=${pipestatus[0]}
tee_rc=${pipestatus[1]}
echo done
PS_SNAPSHOT_EOF
contract_init "selftest-pipestatus-snapshot-shape"
assert_no_consecutive_pipestatus_reads \
    "snapshot PIPESTATUS form must not be flagged" \
    "$ps_snapshot_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "snapshot PIPESTATUS form must record zero failures"

# --- Scenario 30C: single isolated read OK ---
# A lone `rc=${PIPESTATUS[0]}` (no second read) is harmless and must NOT
# be flagged. The state machine only emits when a second consecutive
# broken-shape read appears.
ps_single_fixture="$tmp_root/pipestatus-single.sh"
cat > "$ps_single_fixture" <<'PS_SINGLE_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
rc=${PIPESTATUS[0]}
echo done
PS_SINGLE_EOF
contract_init "selftest-pipestatus-single-read"
assert_no_consecutive_pipestatus_reads \
    "single isolated PIPESTATUS read must not be flagged" \
    "$ps_single_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" "single isolated PIPESTATUS read must record zero failures"

# --- Scenario 30D: comment between reads still flagged ---
# The state machine skips blank and comment lines, so a comment placed
# between the two broken reads must NOT mask the bug — the violation
# still records.
ps_comment_fixture="$tmp_root/pipestatus-comment.sh"
cat > "$ps_comment_fixture" <<'PS_COMMENT_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
npm_ci_rc=${PIPESTATUS[0]}
# This intervening comment must not mask the broken consecutive reads.
tee_rc=${PIPESTATUS[1]}
echo done
PS_COMMENT_EOF
contract_init "selftest-pipestatus-comment-between"
assert_no_consecutive_pipestatus_reads \
    "comment between broken reads must not mask the violation" \
    "$ps_comment_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "comment-masked broken reads must still record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "comment-masked broken reads failure must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30E: missing-file suppression ---
# After contract_assert_file_exists marks a path missing, the helper
# must silently short-circuit on that path. Exactly one failure (the
# status: missing from contract_assert_file_exists) must survive.
contract_init "selftest-pipestatus-missing-suppression"
ps_missing="$tmp_root/pipestatus-does-not-exist.sh"
contract_assert_file_exists "$ps_missing" "pipestatus missing fixture must be missing"
assert_no_consecutive_pipestatus_reads \
    "pipestatus helper must be suppressed on previously-missing file" \
    "$ps_missing"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" "pipestatus helper must not double-record on missing file"
_assert_eq 1 "$(_count_failures_by_kind status)" "only the contract_assert_file_exists status failure must survive"

# --- Scenario 30F: awk-error fails CLOSED ---
# Drive the helper through `_define_awk_error_shim` so awk exits 2 with
# a synthetic stderr line. The helper must record exactly one structured
# `awk-error` failure (NOT a `consecutive-pipestatus-reads` failure).
ps_awk_error_fixture="$tmp_root/pipestatus-awk-error-fixture.sh"
printf 'placeholder content for pipestatus awk-error shim scenario\n' > "$ps_awk_error_fixture"
_ps_shim_output="$(
    _define_awk_error_shim
    contract_init "selftest-pipestatus-awk-error-shim"
    assert_no_consecutive_pipestatus_reads \
        "pipestatus helper must surface awk-error when awk exits non-zero" \
        "$ps_awk_error_fixture"
    printf 'COUNT:%d\n' "${#CONTRACT_FAILURES[@]}"
    for _entry in "${CONTRACT_FAILURES[@]+"${CONTRACT_FAILURES[@]}"}"; do
        printf 'ENTRY:%s\n' "${_entry//$'\n'/|}"
    done
)"
_ps_count_line="$(printf '%s\n' "$_ps_shim_output" | grep '^COUNT:')"
_assert_eq "COUNT:1" "$_ps_count_line" "pipestatus awk-error shim must record exactly one failure"
_ps_entry_line="$(printf '%s\n' "$_ps_shim_output" | grep '^ENTRY:' | head -n1)"
if [[ "$_ps_entry_line" != *"awk-error:"* ]]; then
    fail "pipestatus awk-error shim must record kind=awk-error (got: $_ps_entry_line)"
else
    ok
fi
if [[ "$_ps_entry_line" != *"exit=2"* ]]; then
    fail "pipestatus awk-error shim entry must include exit=2 (got: $_ps_entry_line)"
else
    ok
fi
if [[ "$_ps_entry_line" != *"stderr=fatal: invalid regexp: simulated"* ]]; then
    fail "pipestatus awk-error shim entry must include first stderr line (got: $_ps_entry_line)"
else
    ok
fi
if [[ "$_ps_entry_line" == *"consecutive-pipestatus-reads:"* ]]; then
    fail "pipestatus awk-error branch must NOT also record consecutive-pipestatus-reads (got: $_ps_entry_line)"
else
    ok
fi
unset ps_broken_fixture ps_snapshot_fixture ps_single_fixture \
      ps_comment_fixture ps_missing ps_awk_error_fixture \
      _ps_shim_output _ps_count_line _ps_entry_line

# --- Scenario 30G: three consecutive broken reads → 2 failures recorded ---
# Each NEW broken-shape read after the first records one violation, so
# THREE in a row records exactly two failures (read#2 vs read#1, and
# read#3 vs read#2). Guards against an off-by-one regression in the
# state machine.
ps_three_fixture="$tmp_root/pipestatus-three.sh"
cat > "$ps_three_fixture" <<'PS_THREE_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true | true
a_rc=${PIPESTATUS[0]}
b_rc=${PIPESTATUS[1]}
c_rc=${PIPESTATUS[2]}
echo done
PS_THREE_EOF
contract_init "selftest-pipestatus-three-broken"
assert_no_consecutive_pipestatus_reads \
    "three consecutive broken PIPESTATUS reads must record two failures" \
    "$ps_three_fixture"
_assert_eq 2 "${#CONTRACT_FAILURES[@]}" "three consecutive broken PIPESTATUS reads must record two failures"
_assert_eq 2 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "three-broken-read failures must both carry kind=consecutive-pipestatus-reads"

# --- Scenario 30H: snapshot between two broken reads → 0 failures ---
# A snapshot line BREAKS the chain. Read#1 → snapshot → Read#2 leaves
# both reads as isolated single reads, neither of which is a violation.
ps_snapshot_break_fixture="$tmp_root/pipestatus-snapshot-break.sh"
cat > "$ps_snapshot_break_fixture" <<'PS_SNAPSHOT_BREAK_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a_rc=${PIPESTATUS[0]}
false | true
pipestatus=("${PIPESTATUS[@]}")
b_rc=${PIPESTATUS[1]}
echo done
PS_SNAPSHOT_BREAK_EOF
contract_init "selftest-pipestatus-snapshot-breaks-chain"
assert_no_consecutive_pipestatus_reads \
    "snapshot between two broken reads must break the chain" \
    "$ps_snapshot_break_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "snapshot between two broken reads must record zero failures"

# --- Scenario 30I: local-prefixed broken reads → 1 failure ---
# Function-scoped bash produces the same bug via `local a_rc=...`.
# The Finding A regex broadening must catch this; before the broadening,
# the leading `local` would have hidden the violation from the detector.
ps_local_fixture="$tmp_root/pipestatus-local-prefix.sh"
cat > "$ps_local_fixture" <<'PS_LOCAL_EOF'
#!/usr/bin/env bash
set -euo pipefail
do_work() {
    false | true
    local a_rc=${PIPESTATUS[0]}
    local b_rc=${PIPESTATUS[1]}
    echo "$a_rc $b_rc"
}
do_work
PS_LOCAL_EOF
contract_init "selftest-pipestatus-local-prefix"
assert_no_consecutive_pipestatus_reads \
    "local-prefixed broken PIPESTATUS reads must be flagged" \
    "$ps_local_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "local-prefixed broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "local-prefixed broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30J: trailing-comment-on-second-read broken reads → 1 failure ---
# The Finding C end-anchor broadening (`([[:space:]].*)?$`) ensures a
# trailing `# comment` after the assignment does not mask the match.
ps_trailing_comment_fixture="$tmp_root/pipestatus-trailing-comment.sh"
cat > "$ps_trailing_comment_fixture" <<'PS_TRAILING_COMMENT_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a_rc=${PIPESTATUS[0]}
b_rc=${PIPESTATUS[1]} # capture stderr tee rc here
echo done
PS_TRAILING_COMMENT_EOF
contract_init "selftest-pipestatus-trailing-comment"
assert_no_consecutive_pipestatus_reads \
    "trailing-comment on second broken read must not mask the violation" \
    "$ps_trailing_comment_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "trailing-comment broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "trailing-comment broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30K: semicolon-chained-on-one-line → 1 multi-read-single-line ---
# Two `${PIPESTATUS[N]}` reads on a single line are caught by the same-line
# multi-read detector (Finding C part 2). Kind asserted to surface a future
# regression that records the wrong kind.
ps_semi_fixture="$tmp_root/pipestatus-semicolon.sh"
cat > "$ps_semi_fixture" <<'PS_SEMI_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a_rc=${PIPESTATUS[0]}; b_rc=${PIPESTATUS[1]}
echo done
PS_SEMI_EOF
contract_init "selftest-pipestatus-semicolon-chained"
assert_no_consecutive_pipestatus_reads \
    "semicolon-chained PIPESTATUS reads on one line must be flagged" \
    "$ps_semi_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "semicolon-chained reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind multi-read-single-line)" \
    "semicolon-chained reads must carry kind=multi-read-single-line"
_assert_eq 0 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "semicolon-chained reads must NOT also record consecutive-pipestatus-reads"

# --- Scenario 30K2: snapshot plus same-line raw reads → 1 multi-read-single-line ---
# A snapshot assignment must reset the cross-line chain, but it must not
# blind the scanner to raw `${PIPESTATUS[N]}` reads later on that same
# logical line.
ps_snapshot_raw_same_line_fixture="$tmp_root/pipestatus-snapshot-raw-same-line.sh"
cat > "$ps_snapshot_raw_same_line_fixture" <<'PS_SNAPSHOT_RAW_SAME_LINE_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true; pipestatus=("${PIPESTATUS[@]}"); a_rc=${PIPESTATUS[0]}; b_rc=${PIPESTATUS[1]}
echo "$a_rc $b_rc ${pipestatus[*]}"
PS_SNAPSHOT_RAW_SAME_LINE_EOF
contract_init "selftest-pipestatus-snapshot-raw-same-line"
assert_no_consecutive_pipestatus_reads \
    "same-line raw PIPESTATUS reads after snapshot must be flagged" \
    "$ps_snapshot_raw_same_line_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "same-line raw reads after snapshot must record one failure"
_assert_eq 1 "$(_count_failures_by_kind multi-read-single-line)" \
    "same-line raw reads after snapshot must carry kind=multi-read-single-line"

# --- Scenario 30K3: snapshot plus one same-line raw read → 1 multi-read-single-line ---
# Even one raw indexed read on the snapshot line is disallowed. The snapshot
# line should be review-obvious: capture PIPESTATUS once, then read only from
# the named snapshot array on later statements.
ps_snapshot_one_raw_same_line_fixture="$tmp_root/pipestatus-snapshot-one-raw-same-line.sh"
cat > "$ps_snapshot_one_raw_same_line_fixture" <<'PS_SNAPSHOT_ONE_RAW_SAME_LINE_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true; pipestatus=("${PIPESTATUS[@]}"); a_rc=${PIPESTATUS[0]}
echo "$a_rc ${pipestatus[*]}"
PS_SNAPSHOT_ONE_RAW_SAME_LINE_EOF
contract_init "selftest-pipestatus-snapshot-one-raw-same-line"
assert_no_consecutive_pipestatus_reads \
    "single same-line raw PIPESTATUS read after snapshot must be flagged" \
    "$ps_snapshot_one_raw_same_line_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "single same-line raw read after snapshot must record one failure"
_assert_eq 1 "$(_count_failures_by_kind multi-read-single-line)" \
    "single same-line raw read after snapshot must carry kind=multi-read-single-line"

# --- Scenario 30L: backslash-continuation-only broken pair → 0 failures ---
# A `var=${PIPESTATUS[0]} \` line joined to `b_rc=${PIPESTATUS[1]}` is
# ONE bash statement: two variable-assignments in a single command
# preamble with no command word. Both reads observe the SAME
# pre-statement PIPESTATUS. Empirical proof:
#     $ bash -c 'false|true; a=${P[0]} \
#     > b=${P[1]}; echo "a=$a b=$b"'
#     a=1 b=0   # b=0 here is genuine, both reads see PIPESTATUS[0..1]
# Therefore continuation-only joining (no statement separator inside the
# joined logical line) MUST NOT be flagged. Scenario 30Y below covers
# the continuation + `;` chain, which DOES flag.
ps_continuation_fixture="$tmp_root/pipestatus-continuation.sh"
cat > "$ps_continuation_fixture" <<'PS_CONTINUATION_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a_rc=${PIPESTATUS[0]} \
    b_rc=${PIPESTATUS[1]}
echo done
PS_CONTINUATION_EOF
contract_init "selftest-pipestatus-backslash-continuation-only"
assert_no_consecutive_pipestatus_reads \
    "continuation-only joined PIPESTATUS reads (no separator) must NOT be flagged" \
    "$ps_continuation_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "continuation-only joined reads must record zero failures (single statement, both reads see same PIPESTATUS)"

# --- Scenario 30M: spaced snapshot literal breaks chain ---
# After Finding D, the helper's snapshot detector accepts optional
# whitespace inside `( "${PIPESTATUS[@]}" )`. So a `pipestatus=( "${PIPESTATUS[@]}" )`
# (with spaces) line between two would-be-broken reads must break the
# chain → 0 failures. This preserves the asymmetry where the CI
# workflow's canonical no-space form is locked separately by the
# `assert_pattern_in_file` regex in `workflow-contracts.test.sh`.
ps_spaced_snapshot_fixture="$tmp_root/pipestatus-spaced-snapshot.sh"
cat > "$ps_spaced_snapshot_fixture" <<'PS_SPACED_SNAPSHOT_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a_rc=${PIPESTATUS[0]}
false | true
pipestatus=( "${PIPESTATUS[@]}" )
b_rc=${PIPESTATUS[1]}
echo done
PS_SPACED_SNAPSHOT_EOF
contract_init "selftest-pipestatus-spaced-snapshot"
assert_no_consecutive_pipestatus_reads \
    "spaced snapshot literal must still break the chain" \
    "$ps_spaced_snapshot_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "spaced snapshot literal must break chain and record zero failures"

unset ps_three_fixture ps_snapshot_break_fixture ps_local_fixture \
      ps_trailing_comment_fixture ps_semi_fixture \
      ps_snapshot_raw_same_line_fixture ps_snapshot_one_raw_same_line_fixture \
      ps_continuation_fixture ps_spaced_snapshot_fixture

# --- Scenario 30N: echo / printf with TWO PIPESTATUS reads on one line is OK ---
# A single command (echo/printf) with multiple `${PIPESTATUS[N]}`
# references is NOT buggy: parameter expansion happens BEFORE the
# command runs, so both reads observe the same PIPESTATUS from the
# preceding pipeline. The previous detector flagged this as
# `multi-read-single-line` based on naive "2+ reads on a line" — the
# refactored detector splits on `;`/`&&`/`||` and only flags when the
# reads are in different statement chunks. Verified empirically:
#     bash -c 'false | true; echo "a=${PIPESTATUS[0]} b=${PIPESTATUS[1]}"'
#     → a=1 b=0   (both reads see the same PIPESTATUS)
ps_echo_multiref_fixture="$tmp_root/pipestatus-echo-multiref.sh"
cat > "$ps_echo_multiref_fixture" <<'PS_ECHO_MULTIREF_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
echo "a=${PIPESTATUS[0]} b=${PIPESTATUS[1]}"
PS_ECHO_MULTIREF_EOF
contract_init "selftest-pipestatus-echo-multi-ref"
assert_no_consecutive_pipestatus_reads \
    "echo/printf with multiple PIPESTATUS references on one line must not be flagged" \
    "$ps_echo_multiref_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "echo with multiple PIPESTATUS references on one line must record zero failures"

# --- Scenario 30O: indexed-array-element reads are flagged ---
# `a[0]=${PIPESTATUS[0]}` / `a[1]=${PIPESTATUS[1]}` on consecutive lines
# exhibits the same fail-open: the first array-element assignment is
# itself a statement and resets PIPESTATUS. The refactored detector is
# context-free on the read side and catches this — the previous
# `<name>=` regex only matched scalar assignments.
ps_array_elem_fixture="$tmp_root/pipestatus-array-elem.sh"
cat > "$ps_array_elem_fixture" <<'PS_ARRAY_ELEM_EOF'
#!/usr/bin/env bash
set -euo pipefail
declare -a a
false | true
a[0]=${PIPESTATUS[0]}
a[1]=${PIPESTATUS[1]}
echo "${a[0]} ${a[1]}"
PS_ARRAY_ELEM_EOF
contract_init "selftest-pipestatus-array-element"
assert_no_consecutive_pipestatus_reads \
    "indexed-array-element broken PIPESTATUS reads must be flagged" \
    "$ps_array_elem_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "indexed-array-element broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "indexed-array-element broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30P: [[ ${PIPESTATUS[N]} ]] test reads flagged ---
# `[[ ]]` is a bash builtin — i.e. a statement that resets PIPESTATUS.
# Two consecutive `[[ "${PIPESTATUS[N]}" -ne 0 ]]` tests therefore see
# different PIPESTATUS values; the second test always observes the
# empty array from the first test's completion.
ps_bracket_test_fixture="$tmp_root/pipestatus-bracket-test.sh"
cat > "$ps_bracket_test_fixture" <<'PS_BRACKET_TEST_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
[[ "${PIPESTATUS[0]}" -ne 0 ]] && echo "first failed"
[[ "${PIPESTATUS[1]}" -ne 0 ]] && echo "second failed"
PS_BRACKET_TEST_EOF
contract_init "selftest-pipestatus-bracket-test"
assert_no_consecutive_pipestatus_reads \
    "[[ \${PIPESTATUS[N]} ]] consecutive test reads must be flagged" \
    "$ps_bracket_test_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "[[ ]] test broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "[[ ]] test broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30Q: printf -v capture broken pair flagged ---
# `printf -v` is itself a builtin invocation that resets PIPESTATUS,
# so two consecutive `printf -v <name> '%s' "${PIPESTATUS[N]}"` lines
# leak the same fail-open. The refactored detector catches it.
ps_printf_v_fixture="$tmp_root/pipestatus-printf-v.sh"
cat > "$ps_printf_v_fixture" <<'PS_PRINTF_V_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
printf -v a '%s' "${PIPESTATUS[0]}"
printf -v b '%s' "${PIPESTATUS[1]}"
echo "$a $b"
PS_PRINTF_V_EOF
contract_init "selftest-pipestatus-printf-v"
assert_no_consecutive_pipestatus_reads \
    "printf -v consecutive PIPESTATUS capture must be flagged" \
    "$ps_printf_v_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "printf -v broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "printf -v broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30R: command-substitution assignment broken pair flagged ---
# `a=$(echo "${PIPESTATUS[0]}")` runs a subshell pipeline (`echo …`),
# which is itself a one-command pipeline that resets PIPESTATUS in the
# outer shell once the substitution completes. So the second
# `b=$(echo "${PIPESTATUS[1]}")` reads the post-substitution PIPESTATUS,
# not the pre-pipeline one.
ps_cmdsub_fixture="$tmp_root/pipestatus-cmdsub.sh"
cat > "$ps_cmdsub_fixture" <<'PS_CMDSUB_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a=$(echo "${PIPESTATUS[0]}")
b=$(echo "${PIPESTATUS[1]}")
echo "$a $b"
PS_CMDSUB_EOF
contract_init "selftest-pipestatus-cmdsub"
assert_no_consecutive_pipestatus_reads \
    "command-substitution consecutive PIPESTATUS reads must be flagged" \
    "$ps_cmdsub_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "command-substitution broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "command-substitution broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30S: eval-string broken pair flagged ---
# `eval "a=\${PIPESTATUS[0]}"` runs the eval builtin, which is itself a
# statement that resets PIPESTATUS. The literal `${PIPESTATUS[0]}`
# substring (escaped via `\$` so it survives the outer parser) is
# still a PIPESTATUS read for detection purposes.
ps_eval_fixture="$tmp_root/pipestatus-eval.sh"
cat > "$ps_eval_fixture" <<'PS_EVAL_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
eval "a=\${PIPESTATUS[0]}"
eval "b=\${PIPESTATUS[1]}"
echo "$a $b"
PS_EVAL_EOF
contract_init "selftest-pipestatus-eval"
assert_no_consecutive_pipestatus_reads \
    "eval-string consecutive PIPESTATUS reads must be flagged" \
    "$ps_eval_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "eval-string broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "eval-string broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30T: variable-indexed reads flagged ---
# `${PIPESTATUS[$i]}` / `${PIPESTATUS[$j]}` (variable subscripts) on
# consecutive lines is the same bug. The previous detector required a
# literal `[0-9]+` subscript; the refactored read regex uses `[^]]+`
# which accepts any bash-legal subscript expression.
ps_varidx_fixture="$tmp_root/pipestatus-var-index.sh"
cat > "$ps_varidx_fixture" <<'PS_VARIDX_EOF'
#!/usr/bin/env bash
set -euo pipefail
i=0
j=1
false | true
a=${PIPESTATUS[$i]}
b=${PIPESTATUS[$j]}
echo "$a $b"
PS_VARIDX_EOF
contract_init "selftest-pipestatus-variable-index"
assert_no_consecutive_pipestatus_reads \
    "variable-subscript PIPESTATUS reads must be flagged" \
    "$ps_varidx_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "variable-subscript broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "variable-subscript broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30U: snapshot followed by ZERO subsequent reads → 0 failures ---
# A standalone `pipestatus=("${PIPESTATUS[@]}")` line with no following
# `${pipestatus[N]}` (or `${PIPESTATUS[N]}`) reads is not interesting
# but must NOT be flagged. The snapshot itself contains a literal
# `${PIPESTATUS[@]}` reference, and a regression that mis-classifies
# the snapshot as a read would emit a spurious chain-state advance.
ps_snapshot_only_fixture="$tmp_root/pipestatus-snapshot-only.sh"
cat > "$ps_snapshot_only_fixture" <<'PS_SNAPSHOT_ONLY_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
pipestatus=("${PIPESTATUS[@]}")
echo "done"
PS_SNAPSHOT_ONLY_EOF
contract_init "selftest-pipestatus-snapshot-only"
assert_no_consecutive_pipestatus_reads \
    "snapshot with no subsequent reads must record zero failures" \
    "$ps_snapshot_only_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "snapshot-only fixture must record zero failures"

unset ps_echo_multiref_fixture ps_array_elem_fixture ps_bracket_test_fixture \
      ps_printf_v_fixture ps_cmdsub_fixture ps_eval_fixture \
      ps_varidx_fixture ps_snapshot_only_fixture

# --- Scenario 30V: parameter-expansion modifier `:-0` broken pair → 1 failure ---
# `${PIPESTATUS[0]:-0}` is the most plausible "defensive" rewrite of the
# bare-read form. It is even more dangerous than the bare form because
# the modifier silently SUBSTITUTES 0 for the (now-empty) PIPESTATUS[1]
# on the second line, masking the bug entirely:
#     $ bash -c 'false|true; a=${PIPESTATUS[0]:-0}; b=${PIPESTATUS[1]:-0}; echo "a=$a b=$b"'
#     a=1 b=0    # b=0 is the DEFAULT, not the original status (was 0 anyway,
#                # but on a `cmd_a | cmd_b_fails` pipeline b would be 0 here
#                # instead of the cmd_b nonzero rc — silent fail-open).
# The H-3 fix drops the `\}` close-sequence anchor from the read pattern,
# so the helper now catches this and the other modifier forms.
ps_modifier_default_fixture="$tmp_root/pipestatus-modifier-default.sh"
cat > "$ps_modifier_default_fixture" <<'PS_MOD_DEFAULT_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a_rc=${PIPESTATUS[0]:-0}
b_rc=${PIPESTATUS[1]:-0}
echo done
PS_MOD_DEFAULT_EOF
contract_init "selftest-pipestatus-modifier-default"
assert_no_consecutive_pipestatus_reads \
    "\${PIPESTATUS[N]:-0} default-form broken pair must be flagged" \
    "$ps_modifier_default_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "default-form broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "default-form broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30V.b: alternate-form `:+x` broken pair → 1 failure ---
ps_modifier_alt_fixture="$tmp_root/pipestatus-modifier-alt.sh"
cat > "$ps_modifier_alt_fixture" <<'PS_MOD_ALT_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a_rc=${PIPESTATUS[0]:+x}
b_rc=${PIPESTATUS[1]:+x}
echo done
PS_MOD_ALT_EOF
contract_init "selftest-pipestatus-modifier-alternate"
assert_no_consecutive_pipestatus_reads \
    "\${PIPESTATUS[N]:+x} alternate-form broken pair must be flagged" \
    "$ps_modifier_alt_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "alternate-form broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "alternate-form broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30V.c: prefix-strip `##*` broken pair → 1 failure ---
ps_modifier_strip_fixture="$tmp_root/pipestatus-modifier-strip.sh"
cat > "$ps_modifier_strip_fixture" <<'PS_MOD_STRIP_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a_rc=${PIPESTATUS[0]##*}
b_rc=${PIPESTATUS[1]%x}
echo done
PS_MOD_STRIP_EOF
contract_init "selftest-pipestatus-modifier-strip"
assert_no_consecutive_pipestatus_reads \
    "\${PIPESTATUS[N]##*} / %x strip-form broken pair must be flagged" \
    "$ps_modifier_strip_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "strip-form broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "strip-form broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30V.d: substring `:0:1` broken pair → 1 failure ---
ps_modifier_substr_fixture="$tmp_root/pipestatus-modifier-substr.sh"
cat > "$ps_modifier_substr_fixture" <<'PS_MOD_SUBSTR_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a_rc=${PIPESTATUS[0]:0:1}
b_rc=${PIPESTATUS[1]:0:1}
echo done
PS_MOD_SUBSTR_EOF
contract_init "selftest-pipestatus-modifier-substring"
assert_no_consecutive_pipestatus_reads \
    "\${PIPESTATUS[N]:0:1} substring-form broken pair must be flagged" \
    "$ps_modifier_substr_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "substring-form broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "substring-form broken reads must carry kind=consecutive-pipestatus-reads"

# --- Scenario 30W: heredoc body PIPESTATUS reads → 0 failures ---
# A heredoc body is shell-expanded ONCE at heredoc-start, so multiple
# `${PIPESTATUS[N]}` references inside it all observe the SAME
# pre-heredoc PIPESTATUS — NOT a bug. The H-4 fix tracks heredoc state
# in the awk script and suspends read-pattern matching inside the body.
ps_heredoc_fixture="$tmp_root/pipestatus-heredoc.sh"
cat > "$ps_heredoc_fixture" <<'PS_HEREDOC_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
cat <<EOF
a_rc=${PIPESTATUS[0]}
b_rc=${PIPESTATUS[1]}
EOF
echo done
PS_HEREDOC_EOF
contract_init "selftest-pipestatus-heredoc-body"
assert_no_consecutive_pipestatus_reads \
    "heredoc body PIPESTATUS reads must NOT be flagged" \
    "$ps_heredoc_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "heredoc body PIPESTATUS reads must record zero failures (body expanded once)"

# --- Scenario 30W.b: heredoc with `<<-` tab-strip variant → 0 failures ---
# The closing delimiter on a `<<-` heredoc may be preceded by leading
# TABs (only) which are stripped from the line. The awk state machine
# strips leading tabs from the delimiter-line before comparison.
ps_heredoc_tabstrip_fixture="$tmp_root/pipestatus-heredoc-tabstrip.sh"
# shellcheck disable=SC2016 # fixture body must contain LITERAL `${PIPESTATUS[N]}`; single-quotes keep it unexpanded so the helper sees the same text it would see in a real script.
{
    printf '%s\n' '#!/usr/bin/env bash'
    printf '%s\n' 'set -euo pipefail'
    printf '%s\n' 'false | true'
    printf '%s\n' 'cat <<-EOF'
    printf '%s\n' 'a_rc=${PIPESTATUS[0]}'
    printf '%s\n' 'b_rc=${PIPESTATUS[1]}'
    printf '\t%s\n' 'EOF'
    printf '%s\n' 'echo done'
} > "$ps_heredoc_tabstrip_fixture"
contract_init "selftest-pipestatus-heredoc-tabstrip"
assert_no_consecutive_pipestatus_reads \
    "\`<<-\` heredoc body with tab-indented closer must NOT be flagged" \
    "$ps_heredoc_tabstrip_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "tab-stripped heredoc closer must still terminate body and produce zero failures"

# --- Scenario 30X: continuation-only joined broken pair → 0 failures ---
# Duplicate of the corrected Scenario 30L behaviour, expressed as an
# explicit named scenario for clarity in the new-scenario family. A
# continuation join with NO statement separator is one bash statement;
# both reads observe the same pre-statement PIPESTATUS.
ps_cont_only_fixture="$tmp_root/pipestatus-continuation-only.sh"
cat > "$ps_cont_only_fixture" <<'PS_CONT_ONLY_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
foo=${PIPESTATUS[0]} \
    bar=${PIPESTATUS[1]}
echo done
PS_CONT_ONLY_EOF
contract_init "selftest-pipestatus-continuation-only-30X"
assert_no_consecutive_pipestatus_reads \
    "continuation-only join (no separator) must NOT be flagged" \
    "$ps_cont_only_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "continuation-only joined pair must record zero failures (one statement)"

# --- Scenario 30Y: continuation + `;` chain broken pair → 1 failure ---
# Continuation joins the physical lines into one logical line. The
# joined text contains a `;` separator, so it splits into TWO chunks
# each containing a read — flagged as multi-read-single-line. Reported
# line number is the FIRST physical line of the joined block.
ps_cont_semi_fixture="$tmp_root/pipestatus-continuation-semi.sh"
cat > "$ps_cont_semi_fixture" <<'PS_CONT_SEMI_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
foo=${PIPESTATUS[0]}; \
    bar=${PIPESTATUS[1]}
echo done
PS_CONT_SEMI_EOF
contract_init "selftest-pipestatus-continuation-plus-semi"
assert_no_consecutive_pipestatus_reads \
    "continuation joined with \`;\` separator and 2 reads must be flagged" \
    "$ps_cont_semi_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "continuation + \`;\` chain must record one failure"
_assert_eq 1 "$(_count_failures_by_kind multi-read-single-line)" \
    "continuation + \`;\` chain must carry kind=multi-read-single-line"
_ps_cont_semi_entry=""
for _entry in "${CONTRACT_FAILURES[@]+"${CONTRACT_FAILURES[@]}"}"; do
    if [[ "$_entry" == *"multi-read-single-line:"* ]]; then
        _ps_cont_semi_entry="$_entry"
        break
    fi
done
if [[ "$_ps_cont_semi_entry" != *"line 4:"* ]]; then
    fail "continuation+\`;\` must report first physical line (line 4); got: $_ps_cont_semi_entry"
else
    ok
fi
unset _ps_cont_semi_entry

# --- Scenario 30Z: indirect `${!PIPESTATUS[0]}` broken pair → 1 failure ---
# Pathological but legal: `${!name}` is bash indirect expansion. The H-3
# fix adds an optional `[!#]?` prefix to the read regex so this and the
# length form `${#PIPESTATUS[0]}` are detected.
ps_indirect_fixture="$tmp_root/pipestatus-indirect.sh"
cat > "$ps_indirect_fixture" <<'PS_INDIRECT_EOF'
#!/usr/bin/env bash
set -euo pipefail
false | true
a_rc=${!PIPESTATUS[0]}
b_rc=${!PIPESTATUS[1]}
echo done
PS_INDIRECT_EOF
contract_init "selftest-pipestatus-indirect"
assert_no_consecutive_pipestatus_reads \
    "\${!PIPESTATUS[N]} indirect-form broken pair must be flagged" \
    "$ps_indirect_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "indirect-form broken reads must record one failure"
_assert_eq 1 "$(_count_failures_by_kind consecutive-pipestatus-reads)" \
    "indirect-form broken reads must carry kind=consecutive-pipestatus-reads"

unset ps_modifier_default_fixture ps_modifier_alt_fixture \
      ps_modifier_strip_fixture ps_modifier_substr_fixture \
      ps_heredoc_fixture ps_heredoc_tabstrip_fixture \
      ps_cont_only_fixture ps_cont_semi_fixture ps_indirect_fixture

# --- Scenario 31A: assert_no_path_clobbering — replacement env PATH flagged ---
# The historical "Lint Workflows" exit-127 failure: a step `env:` setting
# PATH to a value with an empty leading element and no `$PATH` reference
# REPLACES the system PATH so even `bash` cannot be found. Each clobber
# sub-class must record exactly one `path-clobber` failure.
path_clobber_leading_fixture="$tmp_root/path-clobber-leading.yml"
cat > "$path_clobber_leading_fixture" <<'PATH_CLOBBER_LEADING_EOF'
name: ci
env:
  PATH: :$HOME/go/bin:$HOME/.local/bin
jobs:
  build:
    runs-on: ubuntu-latest
PATH_CLOBBER_LEADING_EOF
contract_init "selftest-path-clobber-leading-empty-element"
assert_no_path_clobbering \
    "leading-empty-element PATH (historical exit-127 shape) must be flagged" \
    "$path_clobber_leading_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "leading-empty-element PATH clobber must record one failure"
_assert_eq 1 "$(_count_failures_by_kind path-clobber)" \
    "leading-empty-element PATH clobber must carry kind=path-clobber"

# --- Scenario 31B: full-replacement PATH (no inherited reference) flagged ---
path_clobber_replace_fixture="$tmp_root/path-clobber-replace.yml"
cat > "$path_clobber_replace_fixture" <<'PATH_CLOBBER_REPLACE_EOF'
name: ci
jobs:
  build:
    runs-on: ubuntu-latest
    env:
      PATH: /only/this/bin:/usr/bin
PATH_CLOBBER_REPLACE_EOF
contract_init "selftest-path-clobber-full-replacement"
assert_no_path_clobbering \
    "full-replacement PATH (no \$PATH reference) must be flagged" \
    "$path_clobber_replace_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "full-replacement PATH clobber must record one failure"
_assert_eq 1 "$(_count_failures_by_kind path-clobber)" \
    "full-replacement PATH clobber must carry kind=path-clobber"

# --- Scenario 31C: trailing-empty-element + middle `::` flagged even with $PATH ---
# A value that DOES reference $PATH is still a clobber when it carries an
# empty path element (trailing ":" or "::"), because the empty element
# expands to the current working directory on POSIX shells.
path_clobber_trailing_fixture="$tmp_root/path-clobber-trailing.yml"
cat > "$path_clobber_trailing_fixture" <<'PATH_CLOBBER_TRAILING_EOF'
name: ci
jobs:
  a:
    env:
      PATH: $PATH:/foo:
  b:
    env:
      PATH: /a::$PATH
PATH_CLOBBER_TRAILING_EOF
contract_init "selftest-path-clobber-empty-element-with-pathref"
assert_no_path_clobbering \
    "empty-element PATH values must be flagged even when they reference \$PATH" \
    "$path_clobber_trailing_fixture"
_assert_eq 2 "${#CONTRACT_FAILURES[@]}" \
    "trailing-colon and double-colon PATH clobbers must record two failures"
_assert_eq 2 "$(_count_failures_by_kind path-clobber)" \
    "empty-element PATH clobbers must both carry kind=path-clobber"

# --- Scenario 31D: inherited-PATH-extending env PATH NOT flagged ---
# The canonical, correct ways to extend PATH from an `env:` block:
# `$PATH:/x`, `${PATH}:/x`, `/x:$PATH`, and Windows `C:\tools;%PATH%`.
# None carry an empty element, so none are clobbers.
path_clobber_good_fixture="$tmp_root/path-clobber-good.yml"
cat > "$path_clobber_good_fixture" <<'PATH_CLOBBER_GOOD_EOF'
name: ci
jobs:
  a:
    env:
      PATH: $PATH:/usr/local/bin
  b:
    env:
      PATH: ${PATH}:/opt/bin
  c:
    env:
      PATH: /usr/local/bin:$PATH
  d:
    env:
      PATH: C:\tools;%PATH%
  e:
    env:
      PATH: "$PATH:/quoted/extra"
PATH_CLOBBER_GOOD_EOF
contract_init "selftest-path-extends-not-flagged"
assert_no_path_clobbering \
    "PATH values that reference the inherited PATH must NOT be flagged" \
    "$path_clobber_good_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "inherited-PATH-extending env PATH values must record zero failures"

# --- Scenario 31E: non-env PATH-like lines NOT flagged ---
# `PATH=` shell assignments, `echo "PATH=$PATH"` diagnostics, GITHUB_PATH
# appends, a `PATH:` line inside a `run:` shell block, and a grandchild
# `PATH:` two levels under `env:` are all NOT direct env assignments and
# MUST NOT false-positive.
path_clobber_nonenv_fixture="$tmp_root/path-clobber-nonenv.yml"
cat > "$path_clobber_nonenv_fixture" <<'PATH_CLOBBER_NONENV_EOF'
name: ci
jobs:
  diag:
    steps:
      - name: diagnostics
        run: |
          echo "PATH=$PATH"
          export PATH="/replace/me:$PATH"
          printf '%s\n' "$gopath/bin" >> "$GITHUB_PATH"
          cat "$GITHUB_EVENT_PATH"
          PATH: /not-an-env-this-is-run-content
  nested:
    env:
      group:
        PATH: /grandchild-not-direct-env-child
PATH_CLOBBER_NONENV_EOF
contract_init "selftest-path-clobber-non-env-lines"
assert_no_path_clobbering \
    "non-env PATH-like lines (shell, GITHUB_PATH, run-block, grandchild) must NOT be flagged" \
    "$path_clobber_nonenv_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "non-env PATH-like lines must record zero failures"

# --- Scenario 31F: inline flow-mapping env clobber flagged ---
# The flow form `env: { PATH: /replace }` must not bypass the block-form
# scan.
path_clobber_flow_fixture="$tmp_root/path-clobber-flow.yml"
cat > "$path_clobber_flow_fixture" <<'PATH_CLOBBER_FLOW_EOF'
name: ci
jobs:
  a:
    env: { FOO: bar, PATH: /flow-replace }
PATH_CLOBBER_FLOW_EOF
contract_init "selftest-path-clobber-inline-flow-map"
assert_no_path_clobbering \
    "inline flow-mapping env PATH clobber must be flagged" \
    "$path_clobber_flow_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "inline flow-mapping PATH clobber must record one failure"
_assert_eq 1 "$(_count_failures_by_kind path-clobber)" \
    "inline flow-mapping PATH clobber must carry kind=path-clobber"

# --- Scenario 31G: empty PATH value NOT flagged ---
# A bare `PATH:` with no value is not a replacement string; flagging it
# would be a noisy false positive.
path_clobber_empty_fixture="$tmp_root/path-clobber-empty.yml"
cat > "$path_clobber_empty_fixture" <<'PATH_CLOBBER_EMPTY_EOF'
name: ci
jobs:
  a:
    env:
      PATH:
PATH_CLOBBER_EMPTY_EOF
contract_init "selftest-path-clobber-empty-value"
assert_no_path_clobbering \
    "empty PATH value must NOT be flagged" \
    "$path_clobber_empty_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "empty PATH value must record zero failures"

# --- Scenario 31H: quoted PATH key clobber flagged ---
# A YAML-quoted key (`'PATH'` / `"PATH"`) must be recognised as the PATH
# env key.
path_clobber_quotedkey_fixture="$tmp_root/path-clobber-quotedkey.yml"
cat > "$path_clobber_quotedkey_fixture" <<'PATH_CLOBBER_QUOTEDKEY_EOF'
name: ci
jobs:
  a:
    env:
      'PATH': /replace/single-quoted-key
PATH_CLOBBER_QUOTEDKEY_EOF
contract_init "selftest-path-clobber-quoted-key"
assert_no_path_clobbering \
    "quoted PATH key clobber must be flagged" \
    "$path_clobber_quotedkey_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "quoted-key PATH clobber must record one failure"
_assert_eq 1 "$(_count_failures_by_kind path-clobber)" \
    "quoted-key PATH clobber must carry kind=path-clobber"

# --- Scenario 31I: missing-file suppression ---
# After contract_assert_file_exists marks a path missing, the helper must
# silently short-circuit. Exactly one failure (the status: missing from
# contract_assert_file_exists) must survive.
contract_init "selftest-path-clobber-missing-suppression"
path_clobber_missing="$tmp_root/path-clobber-does-not-exist.yml"
contract_assert_file_exists "$path_clobber_missing" "path-clobber missing fixture must be missing"
assert_no_path_clobbering \
    "path-clobber helper must be suppressed on previously-missing file" \
    "$path_clobber_missing"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "path-clobber helper must not double-record on missing file"
_assert_eq 1 "$(_count_failures_by_kind status)" \
    "only the contract_assert_file_exists status failure must survive"

# --- Scenario 31J: awk-error fails CLOSED ---
# Drive the helper through `_define_awk_error_shim` so awk exits 2 with a
# synthetic stderr line. The helper must record exactly one structured
# `awk-error` failure (NOT a `path-clobber` failure).
path_clobber_awk_error_fixture="$tmp_root/path-clobber-awk-error-fixture.yml"
printf 'placeholder content for path-clobber awk-error shim scenario\n' > "$path_clobber_awk_error_fixture"
_pc_shim_output="$(
    _define_awk_error_shim
    contract_init "selftest-path-clobber-awk-error-shim"
    assert_no_path_clobbering \
        "path-clobber helper must surface awk-error when awk exits non-zero" \
        "$path_clobber_awk_error_fixture"
    printf 'COUNT:%d\n' "${#CONTRACT_FAILURES[@]}"
    for _entry in "${CONTRACT_FAILURES[@]+"${CONTRACT_FAILURES[@]}"}"; do
        printf 'ENTRY:%s\n' "${_entry//$'\n'/|}"
    done
)"
_pc_count_line="$(printf '%s\n' "$_pc_shim_output" | grep '^COUNT:')"
_assert_eq "COUNT:1" "$_pc_count_line" "path-clobber awk-error shim must record exactly one failure"
_pc_entry_line="$(printf '%s\n' "$_pc_shim_output" | grep '^ENTRY:' | head -n1)"
if [[ "$_pc_entry_line" != *"awk-error:"* ]]; then
    fail "path-clobber awk-error shim must record kind=awk-error (got: $_pc_entry_line)"
else
    ok
fi
if [[ "$_pc_entry_line" != *"exit=2"* ]]; then
    fail "path-clobber awk-error shim entry must include exit=2 (got: $_pc_entry_line)"
else
    ok
fi
if [[ "$_pc_entry_line" != *"stderr=fatal: invalid regexp: simulated"* ]]; then
    fail "path-clobber awk-error shim entry must include first stderr line (got: $_pc_entry_line)"
else
    ok
fi
if [[ "$_pc_entry_line" == *"path-clobber:"* ]]; then
    fail "path-clobber awk-error branch must NOT also record path-clobber (got: $_pc_entry_line)"
else
    ok
fi

# --- Scenario 31K: dash-line step env clobber (own-line PATH child) ---
# The historical exit-127 bug was a STEP env. A step `env:` is commonly
# written on the sequence-dash line (`- env:`). The scope-tracker must
# strip the leading `- ` before extracting the key (otherwise the key
# parses as "- env" and the env scope never opens) and treat the own-line
# `PATH:` child as a direct env child. This MUST flag.
path_clobber_dash_step_fixture="$tmp_root/path-clobber-dash-step.yml"
cat > "$path_clobber_dash_step_fixture" <<'PATH_CLOBBER_DASH_STEP_EOF'
name: ci
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - env:
          PATH: /step-replace
        run: echo hi
PATH_CLOBBER_DASH_STEP_EOF
contract_init "selftest-path-clobber-dash-step"
assert_no_path_clobbering \
    "dash-line step env (- env: with own-line PATH child) clobber must be flagged" \
    "$path_clobber_dash_step_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "dash-line step env clobber must record one failure"
_assert_eq 1 "$(_count_failures_by_kind path-clobber)" \
    "dash-line step env clobber must carry kind=path-clobber"

# --- Scenario 31L: dash-line inline-flow step env clobber ---
# The inline-flow form on the sequence-dash line (`- env: { PATH: /x }`)
# must also be examined: the dash prefix is stripped, then the flow-map
# PATH entry is extracted. This MUST flag.
path_clobber_dash_flow_fixture="$tmp_root/path-clobber-dash-flow.yml"
cat > "$path_clobber_dash_flow_fixture" <<'PATH_CLOBBER_DASH_FLOW_EOF'
name: ci
jobs:
  build:
    steps:
      - env: { PATH: /flow-replace }
PATH_CLOBBER_DASH_FLOW_EOF
contract_init "selftest-path-clobber-dash-flow"
assert_no_path_clobbering \
    "dash-line inline-flow step env (- env: { PATH: ... }) clobber must be flagged" \
    "$path_clobber_dash_flow_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "dash-line inline-flow step env clobber must record one failure"
_assert_eq 1 "$(_count_failures_by_kind path-clobber)" \
    "dash-line inline-flow step env clobber must carry kind=path-clobber"

# --- Scenario 31M: workflow+job+step all-levels clobber flags all three ---
# Regression for the BLOCKER where a workflow+job+step fixture flagged only
# 2 of 3 because the step-level dash-form env was missed. All three env
# levels (workflow, job, dash-step) MUST flag.
path_clobber_three_level_fixture="$tmp_root/path-clobber-three-level.yml"
cat > "$path_clobber_three_level_fixture" <<'PATH_CLOBBER_THREE_LEVEL_EOF'
name: ci
env:
  PATH: /wf-replace
jobs:
  build:
    env:
      PATH: /job-replace
    steps:
      - env:
          PATH: /step-replace
        run: echo hi
PATH_CLOBBER_THREE_LEVEL_EOF
contract_init "selftest-path-clobber-three-level"
assert_no_path_clobbering \
    "workflow+job+step env clobbers must each be flagged (step dash-form must not be missed)" \
    "$path_clobber_three_level_fixture"
_assert_eq 3 "${#CONTRACT_FAILURES[@]}" \
    "workflow+job+step env clobbers must record three failures"
_assert_eq 3 "$(_count_failures_by_kind path-clobber)" \
    "workflow+job+step env clobbers must all carry kind=path-clobber"

# --- Scenario 31N: PATH-prefixed-distinct-var values flag (identifier boundary) ---
# A value referencing a DIFFERENT variable whose name merely STARTS with
# PATH ($PATHEXT, $PATH_HOME) does NOT extend the inherited PATH and is a
# full replacement. The bare-$PATH match requires a trailing non-identifier
# boundary, so both of these MUST flag.
path_clobber_pathprefix_fixture="$tmp_root/path-clobber-pathprefix.yml"
cat > "$path_clobber_pathprefix_fixture" <<'PATH_CLOBBER_PATHPREFIX_EOF'
name: ci
jobs:
  a:
    env:
      PATH: /replace:$PATHEXT
  b:
    env:
      PATH: $PATH_HOME/bin
PATH_CLOBBER_PATHPREFIX_EOF
contract_init "selftest-path-clobber-pathprefix-distinct-var"
assert_no_path_clobbering \
    "PATH values referencing a distinct PATH-prefixed var (\$PATHEXT/\$PATH_HOME) must be flagged" \
    "$path_clobber_pathprefix_fixture"
_assert_eq 2 "${#CONTRACT_FAILURES[@]}" \
    "PATH-prefixed-distinct-var clobbers must record two failures"
_assert_eq 2 "$(_count_failures_by_kind path-clobber)" \
    "PATH-prefixed-distinct-var clobbers must both carry kind=path-clobber"

# --- Scenario 31O: over-indented direct env child flags ---
# YAML allows non-2-space steps. An `env:` at indent 4 with a direct
# `PATH:` child at indent 8 (no intervening key) is a valid direct child
# and MUST flag — the matcher treats any deeper indent of the first child
# as the direct-child column.
path_clobber_overindent_fixture="$tmp_root/path-clobber-overindent.yml"
cat > "$path_clobber_overindent_fixture" <<'PATH_CLOBBER_OVERINDENT_EOF'
name: ci
jobs:
  a:
    env:
        PATH: /over-indented-replace
PATH_CLOBBER_OVERINDENT_EOF
contract_init "selftest-path-clobber-over-indented-child"
assert_no_path_clobbering \
    "over-indented direct env PATH child (env at 4, PATH at 8) must be flagged" \
    "$path_clobber_overindent_fixture"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "over-indented direct env PATH child must record one failure"
_assert_eq 1 "$(_count_failures_by_kind path-clobber)" \
    "over-indented direct env PATH child must carry kind=path-clobber"

# --- Scenario 31P: LD_LIBRARY_PATH key and a real $PATH extension NOT flagged ---
# Defense-in-depth no-flag confirmation alongside the new positive
# fixtures: a key that merely ENDS in PATH (LD_LIBRARY_PATH) is not the
# PATH key, and a genuine $PATH-extending value must stay clean. Both MUST
# record zero failures.
path_clobber_noflag_fixture="$tmp_root/path-clobber-noflag.yml"
cat > "$path_clobber_noflag_fixture" <<'PATH_CLOBBER_NOFLAG_EOF'
name: ci
jobs:
  a:
    env:
      LD_LIBRARY_PATH: /opt/lib
  b:
    env:
      PATH: /usr/local/bin:$PATH
PATH_CLOBBER_NOFLAG_EOF
contract_init "selftest-path-clobber-ldlibpath-and-extension-noflag"
assert_no_path_clobbering \
    "LD_LIBRARY_PATH key and a genuine \$PATH extension must NOT be flagged" \
    "$path_clobber_noflag_fixture"
_assert_eq 0 "${#CONTRACT_FAILURES[@]}" \
    "LD_LIBRARY_PATH key and a genuine \$PATH extension must record zero failures"

unset path_clobber_leading_fixture path_clobber_replace_fixture \
      path_clobber_trailing_fixture path_clobber_good_fixture \
      path_clobber_nonenv_fixture path_clobber_flow_fixture \
      path_clobber_empty_fixture path_clobber_quotedkey_fixture \
      path_clobber_missing path_clobber_awk_error_fixture \
      path_clobber_dash_step_fixture path_clobber_dash_flow_fixture \
      path_clobber_three_level_fixture path_clobber_pathprefix_fixture \
      path_clobber_overindent_fixture path_clobber_noflag_fixture \
      _pc_shim_output _pc_count_line _pc_entry_line

# --- Scenario 32: assert_no_awk_dash_v_regex_pattern (data-driven) ---
# The enforcement that fences the gawk `-v`-strips-backslash class. A
# regex operand passed via `awk -v VAR=...` (RHS of ~/!~, 2nd arg of
# match(, 1st arg of sub(/gsub(, 3rd arg of split(, or any concatenation
# into those) MUST be flagged; an identifier used ONLY as a numeric value
# or literal string (index(), ==, arithmetic) MUST NOT. Each case writes
# a tiny shell fixture and asserts the recorded `awk-dash-v-regex` count.
# The awk program bodies are single-quoted in the fixtures, exactly as the
# real scanner expects; the heredoc quoting keeps `$VAR` / `${VAR}`
# unexpanded so the scanner sees the literal source.
_awkv_fixture_dir="$tmp_root/awkv-cases"
mkdir -p "$_awkv_fixture_dir"

# POSITIVE: $0 ~ pat (bare RHS of match operator).
cat > "$_awkv_fixture_dir/pos_tilde.sh" <<'AWKV_POS_TILDE_EOF'
#!/usr/bin/env bash
scan() {
  awk -v pat="$1" '
    $0 ~ pat { print }
  ' "$2"
}
AWKV_POS_TILDE_EOF

# POSITIVE: concatenation into a ~ regex ($0 ~ ("^" t ":")).
cat > "$_awkv_fixture_dir/pos_concat.sh" <<'AWKV_POS_CONCAT_EOF'
#!/usr/bin/env bash
awk -v t="$target" '
  $0 ~ ("^" t ":[[:space:]]") { print }
' file
AWKV_POS_CONCAT_EOF

# POSITIVE: match($0, pat) — 2nd arg.
cat > "$_awkv_fixture_dir/pos_match.sh" <<'AWKV_POS_MATCH_EOF'
#!/usr/bin/env bash
awk -v pat="$p" 'BEGIN { off = match($0, pat) } { print }' f
AWKV_POS_MATCH_EOF

# POSITIVE: sub(re, ...) — 1st arg.
cat > "$_awkv_fixture_dir/pos_sub.sh" <<'AWKV_POS_SUB_EOF'
#!/usr/bin/env bash
awk -v re="$r" '{ sub(re, "x"); print }' f
AWKV_POS_SUB_EOF

# POSITIVE: gsub(re, ...) — 1st arg.
cat > "$_awkv_fixture_dir/pos_gsub.sh" <<'AWKV_POS_GSUB_EOF'
#!/usr/bin/env bash
awk -v re="$r" '{ gsub(re, "x"); print }' f
AWKV_POS_GSUB_EOF

# POSITIVE: split($0, arr, sep) — 3rd arg.
cat > "$_awkv_fixture_dir/pos_split.sh" <<'AWKV_POS_SPLIT_EOF'
#!/usr/bin/env bash
awk -v sep="$s" '{ n = split($0, a, sep); print n }' f
AWKV_POS_SPLIT_EOF

# POSITIVE: two -v on one invocation, BOTH used as regex operands → 2.
cat > "$_awkv_fixture_dir/pos_two.sh" <<'AWKV_POS_TWO_EOF'
#!/usr/bin/env bash
awk -v tool="$tool" -v field="$field" '
  $0 ~ ("\"" tool "\"") { in_tool = 1 }
  in_tool && $0 ~ ("\"" field "\"") { print }
' f
AWKV_POS_TWO_EOF

# NEGATIVE: numeric arithmetic (the float_ge shape).
cat > "$_awkv_fixture_dir/neg_numeric.sh" <<'AWKV_NEG_NUMERIC_EOF'
#!/usr/bin/env bash
awk -v a="$1" -v b="$2" 'BEGIN { exit !(a + 0 >= b + 0) }'
AWKV_NEG_NUMERIC_EOF

# NEGATIVE: numeric NR window (the lint-stat-card-link shape).
cat > "$_awkv_fixture_dir/neg_nrwindow.sh" <<'AWKV_NEG_NRWINDOW_EOF'
#!/usr/bin/env bash
awk -v a="$start" -v b="$lineno" 'NR>=a && NR<=b' "$file"
AWKV_NEG_NRWINDOW_EOF

# NEGATIVE: index() literal (the check-changelog shape).
cat > "$_awkv_fixture_dir/neg_index.sh" <<'AWKV_NEG_INDEX_EOF'
#!/usr/bin/env bash
awk -v header="## release" 'index($0, header) == 1 { found = 1; exit }' f
AWKV_NEG_INDEX_EOF

# NEGATIVE: string equality (the lint-runtime-gid-shared shape).
cat > "$_awkv_fixture_dir/neg_equality.sh" <<'AWKV_NEG_EQUALITY_EOF'
#!/usr/bin/env bash
awk -v target="$t" '{ if (key == target) { print "yes"; exit } }' f
AWKV_NEG_EQUALITY_EOF

# NEGATIVE: canonical ENVIRON usage (no -v regex at all).
cat > "$_awkv_fixture_dir/neg_environ.sh" <<'AWKV_NEG_ENVIRON_EOF'
#!/usr/bin/env bash
PAT="$x" awk 'BEGIN { p = ENVIRON["PAT"] } $0 ~ p { print }' f
AWKV_NEG_ENVIRON_EOF

# NEGATIVE: numeric `-v within` alongside an ENVIRON regex (the
# assert_line_followed_by_pattern shape). `within` is numeric; the regex
# operand `a` comes from ENVIRON, so nothing is flagged.
cat > "$_awkv_fixture_dir/neg_mixed.sh" <<'AWKV_NEG_MIXED_EOF'
#!/usr/bin/env bash
A="$anchor" awk -v within="$w" '
  BEGIN { a = ENVIRON["A"] }
  countdown > 0 { countdown-- }
  $0 ~ a { countdown = within }
' f
AWKV_NEG_MIXED_EOF

# --- M1: non-regex slots of sub/gsub/match/split must NOT be flagged. ---
# Only the exact regex-bearing arg of each function is a regex operand;
# the replacement/target/array/seps slots are NOT. The scanner must test
# ONLY sub/gsub arg1, match arg2, split arg3.

# NEGATIVE: sub(/foo/, repl) — `repl` is the REPLACEMENT (arg 2), not regex.
cat > "$_awkv_fixture_dir/neg_sub_repl.sh" <<'AWKV_NEG_SUB_REPL_EOF'
#!/usr/bin/env bash
awk -v repl="$x" '{ sub(/foo/, repl); print }' f
AWKV_NEG_SUB_REPL_EOF

# NEGATIVE: gsub(/x/, "y", field) — `field` is the TARGET (arg 3), not regex.
cat > "$_awkv_fixture_dir/neg_gsub_target.sh" <<'AWKV_NEG_GSUB_TARGET_EOF'
#!/usr/bin/env bash
awk -v field="$x" '{ gsub(/x/, "y", field); print }' f
AWKV_NEG_GSUB_TARGET_EOF

# NEGATIVE: match("abc", /b/, arr) — `arr` is the gawk 3-arg capture
# array (arg 3), not the regex (arg 2).
cat > "$_awkv_fixture_dir/neg_match_arr.sh" <<'AWKV_NEG_MATCH_ARR_EOF'
#!/usr/bin/env bash
awk -v arr="$x" '{ match("abc", /b/, arr); print }' f
AWKV_NEG_MATCH_ARR_EOF

# NEGATIVE: split($0, a, /,/, seps) — `seps` is the gawk 4-arg seps
# array (arg 4), not the regex (arg 3).
cat > "$_awkv_fixture_dir/neg_split_seps.sh" <<'AWKV_NEG_SPLIT_SEPS_EOF'
#!/usr/bin/env bash
awk -v seps="$x" '{ split($0, a, /,/, seps); print }' f
AWKV_NEG_SPLIT_SEPS_EOF

# POSITIVE companions proving the regex slot of the SAME functions still
# flags (guards against an over-correction that disables detection).
# sub(pat, "y") — `pat` IS the regex (arg 1).
cat > "$_awkv_fixture_dir/pos_sub_pat.sh" <<'AWKV_POS_SUB_PAT_EOF'
#!/usr/bin/env bash
awk -v pat="$x" '{ sub(pat, "y"); print }' f
AWKV_POS_SUB_PAT_EOF
# split($0, a, sep) — `sep` IS the regex (arg 3).
cat > "$_awkv_fixture_dir/pos_split_sep.sh" <<'AWKV_POS_SPLIT_SEP_EOF'
#!/usr/bin/env bash
awk -v sep="$x" '{ split($0, a, sep); print }' f
AWKV_POS_SPLIT_SEP_EOF

# --- m1: direct gawk/mawk/nawk and busybox awk `-v` must be flagged. ---
# gawk deterministically strips `-v` backslash escapes regardless of the
# `awk` symlink, so `gawk -v re=...` is the MOST dangerous shape; the
# boundary must still reject identifiers like `myawk`/`awkward`.

# POSITIVE: gawk -v re=... used as a regex.
cat > "$_awkv_fixture_dir/pos_gawk_direct.sh" <<'AWKV_POS_GAWK_EOF'
#!/usr/bin/env bash
gawk -v re="$x" '$0 ~ re { print }' f
AWKV_POS_GAWK_EOF
# POSITIVE: mawk -v re=... used as a regex.
cat > "$_awkv_fixture_dir/pos_mawk_direct.sh" <<'AWKV_POS_MAWK_EOF'
#!/usr/bin/env bash
mawk -v re="$x" '$0 ~ re { print }' f
AWKV_POS_MAWK_EOF
# POSITIVE: busybox awk -v re=... used as a regex.
cat > "$_awkv_fixture_dir/pos_busybox_direct.sh" <<'AWKV_POS_BUSYBOX_EOF'
#!/usr/bin/env bash
busybox awk -v re="$x" '$0 ~ re { print }' f
AWKV_POS_BUSYBOX_EOF
# NEGATIVE: an identifier like `myawk`/`awkward` near a -v must NOT be
# read as an awk command word. `myawk` here is a shell command, not awk;
# `awkward` is a plain word. Neither opens an awk invocation, so zero.
cat > "$_awkv_fixture_dir/neg_awklike_word.sh" <<'AWKV_NEG_AWKLIKE_EOF'
#!/usr/bin/env bash
# awkward prose and a non-awk tool named myawk
myawk -v re="$x" '$0 ~ re { print }' f
AWKV_NEG_AWKLIKE_EOF

# --- m2: a SECOND awk invocation on the same physical line. ---
# After the first awk program closes, the remainder of the line must keep
# being scanned so the regex `-v` in the second awk is caught.

# POSITIVE: `... | awk 'NF' | awk -v re=... '$1 ~ re'` — the violation is
# in the SECOND awk; the first (un-flagged) awk must not mask it.
cat > "$_awkv_fixture_dir/pos_second_awk.sh" <<'AWKV_POS_SECOND_EOF'
#!/usr/bin/env bash
cat f | awk 'NF' | awk -v re="$p" '$1 ~ re { print }'
AWKV_POS_SECOND_EOF

# --- m3: `-v` on a backslash-continuation line before the program quote. ---
# The pre-quote flag region spans continuation lines; the `-v` on the
# continuation must still be captured.
cat > "$_awkv_fixture_dir/pos_cont_flag.sh" <<'AWKV_POS_CONT_EOF'
#!/usr/bin/env bash
awk \
  -v pat="$1" \
  '$0 ~ pat { print }' f
AWKV_POS_CONT_EOF

# --- FIX-1: ~/!~ RHS over-scan false positives must be ZERO. ---
# In awk, ~/!~ bind tighter than &&, ||, and ?:, and concatenation binds
# tighter than ~. So the regex operand is only the FIRST concatenation
# after ~, ending at the first TOP-LEVEL &&/||/?/:. A numeric or
# comparison use of the -v ident AFTER such an operator is NOT a regex
# operand and must NOT be flagged. Each of these is legitimate awk where
# the ident is arithmetic/comparison, NOT a regex.

# NEGATIVE (r1): x is arithmetic after `&&` (regex operand is /foo/).
cat > "$_awkv_fixture_dir/neg_tilde_and_arith.sh" <<'AWKV_NEG_R1_EOF'
#!/usr/bin/env bash
awk -v x="$n" '$0 ~ /foo/ && x > 5 { print }' f
AWKV_NEG_R1_EOF
# NEGATIVE (r2): lim is arithmetic after `||` (regex operand is pat).
cat > "$_awkv_fixture_dir/neg_tilde_or_arith.sh" <<'AWKV_NEG_R2_EOF'
#!/usr/bin/env bash
awk -v lim="$n" '$1 ~ pat || NR > lim { print }' f
AWKV_NEG_R2_EOF
# NEGATIVE (r3): max is numeric after `&&` (regex operand is /ERROR/).
cat > "$_awkv_fixture_dir/neg_tilde_and_numeric.sh" <<'AWKV_NEG_R3_EOF'
#!/usr/bin/env bash
awk -v max="$n" '$0 ~ /ERROR/ && NR <= max' f
AWKV_NEG_R3_EOF
# NEGATIVE (r4): hi is an `==` operand after `||` (regex operand is low).
cat > "$_awkv_fixture_dir/neg_tilde_or_eq.sh" <<'AWKV_NEG_R4_EOF'
#!/usr/bin/env bash
awk -v hi="$x" '$0 ~ low || $1 == hi' f
AWKV_NEG_R4_EOF
# FAIL-CLOSED (r5): a `~` INSIDE a string literal with the ident also in
# that string is a DELIBERATE false positive. The body is scanned verbatim
# (no string stripping) because stripping mis-fires on `/.../` literals and
# fails OPEN (worse). Over-reporting here is safe (remedy: ENVIRON). Asserts
# 1 to pin the fail-closed direction and stop a future re-add of stripping.
cat > "$_awkv_fixture_dir/failclosed_tilde_in_string.sh" <<'AWKV_FC_R5_EOF'
#!/usr/bin/env bash
awk -v msg="$x" '/lit/ { print "value ~ " msg }' f
AWKV_FC_R5_EOF
# FAIL-CLOSED (r6): same, with the `~`+ident inside an awk `#` comment.
cat > "$_awkv_fixture_dir/failclosed_tilde_in_comment.sh" <<'AWKV_FC_R6_EOF'
#!/usr/bin/env bash
awk -v v="$x" '
  # match ~ v
  { print index($0, v) }
' f
AWKV_FC_R6_EOF
# REGRESSION GUARD (the reason stripping was removed): a `/.../` regex
# literal carrying a `#` or `"` on the SAME physical line as a genuine
# `-v`-regex use must STILL flag. Stripping comments/strings blanked the
# rest of the line after `/^#/` or `/"/` and MISSED the real `$0 ~ pat`
# use (fail OPEN). These assert 1 under both gawk and mawk.
cat > "$_awkv_fixture_dir/pos_regexlit_hash_then_match.sh" <<'AWKV_RL_HASH_EOF'
#!/usr/bin/env bash
awk -v pat="$x" '/^#/ { next } $0 ~ pat { print }' f
AWKV_RL_HASH_EOF
cat > "$_awkv_fixture_dir/pos_regexlit_quote_then_match.sh" <<'AWKV_RL_QUOTE_EOF'
#!/usr/bin/env bash
awk -v pat="$x" '{ gsub(/"/, "") } $0 ~ pat { print }' f
AWKV_RL_QUOTE_EOF

# --- FIX-1 regressions: genuine `-v` regex use STILL flags after the
# operand-region bound (top-level &&/||/?: termination). ---
# bare RHS of ~ (operand IS the ident).
cat > "$_awkv_fixture_dir/pos_fix1_tilde.sh" <<'AWKV_POS_F1T_EOF'
#!/usr/bin/env bash
awk -v pat="$x" '$0 ~ pat { print }' f
AWKV_POS_F1T_EOF
# parenthesised concatenation operand `("^" name "/")` — `name` is the
# concat operand between two string literals.
cat > "$_awkv_fixture_dir/pos_fix1_concat.sh" <<'AWKV_POS_F1C_EOF'
#!/usr/bin/env bash
awk -v name="$x" '$0 ~ ("^" name "/") { print }' f
AWKV_POS_F1C_EOF
# match($0, pat) — 2nd arg regex.
cat > "$_awkv_fixture_dir/pos_fix1_match.sh" <<'AWKV_POS_F1M_EOF'
#!/usr/bin/env bash
awk -v pat="$x" 'BEGIN { off = match($0, pat) }' f
AWKV_POS_F1M_EOF

# --- FIX-2: apostrophe inside a DOUBLE-quoted `-v` value must NOT desync
# program-quote tracking (it previously failed OPEN → 0). The value
# `it's` contains an apostrophe; the regex use of `re` must still flag. ---
cat > "$_awkv_fixture_dir/pos_fix2_apostrophe.sh" <<'AWKV_POS_F2_EOF'
#!/usr/bin/env bash
awk -v re="it's" '$0 ~ re' f
AWKV_POS_F2_EOF

# Data table: name|fixture|expected_flag_count. Each row resets contract
# state, runs the assertion, and verifies both the total recorded-failure
# count and that every recorded failure carries kind=awk-dash-v-regex.
while IFS='|' read -r _awkv_name _awkv_file _awkv_expect; do
    [[ -z "$_awkv_name" ]] && continue
    contract_init "selftest-awkv-${_awkv_name}"
    assert_no_awk_dash_v_regex_pattern \
        "awk -v regex case ${_awkv_name}" \
        "$_awkv_fixture_dir/$_awkv_file"
    _assert_eq "$_awkv_expect" "${#CONTRACT_FAILURES[@]}" \
        "awk -v case ${_awkv_name} must record ${_awkv_expect} failure(s)"
    _assert_eq "$_awkv_expect" "$(_count_failures_by_kind awk-dash-v-regex)" \
        "awk -v case ${_awkv_name} failures must all carry kind=awk-dash-v-regex"
done <<'AWKV_CASES'
pos-tilde|pos_tilde.sh|1
pos-concat|pos_concat.sh|1
pos-match|pos_match.sh|1
pos-sub|pos_sub.sh|1
pos-gsub|pos_gsub.sh|1
pos-split|pos_split.sh|1
pos-two-regex-vars|pos_two.sh|2
neg-numeric|neg_numeric.sh|0
neg-nr-window|neg_nrwindow.sh|0
neg-index-literal|neg_index.sh|0
neg-string-equality|neg_equality.sh|0
neg-environ|neg_environ.sh|0
neg-numeric-within-plus-environ|neg_mixed.sh|0
neg-m1-sub-replacement|neg_sub_repl.sh|0
neg-m1-gsub-target|neg_gsub_target.sh|0
neg-m1-match-array|neg_match_arr.sh|0
neg-m1-split-seps|neg_split_seps.sh|0
pos-m1-sub-regex|pos_sub_pat.sh|1
pos-m1-split-regex|pos_split_sep.sh|1
pos-m1-gawk-direct|pos_gawk_direct.sh|1
pos-m1-mawk-direct|pos_mawk_direct.sh|1
pos-m1-busybox-direct|pos_busybox_direct.sh|1
neg-m1-awklike-word|neg_awklike_word.sh|0
pos-m2-second-awk|pos_second_awk.sh|1
pos-m3-continuation-flag|pos_cont_flag.sh|1
neg-fix1-tilde-and-arith|neg_tilde_and_arith.sh|0
neg-fix1-tilde-or-arith|neg_tilde_or_arith.sh|0
neg-fix1-tilde-and-numeric|neg_tilde_and_numeric.sh|0
neg-fix1-tilde-or-eq|neg_tilde_or_eq.sh|0
failclosed-tilde-in-string|failclosed_tilde_in_string.sh|1
failclosed-tilde-in-comment|failclosed_tilde_in_comment.sh|1
pos-regexlit-hash-then-match|pos_regexlit_hash_then_match.sh|1
pos-regexlit-quote-then-match|pos_regexlit_quote_then_match.sh|1
pos-fix1-tilde|pos_fix1_tilde.sh|1
pos-fix1-concat|pos_fix1_concat.sh|1
pos-fix1-match|pos_fix1_match.sh|1
pos-fix2-apostrophe|pos_fix2_apostrophe.sh|1
AWKV_CASES

# Scenario 32 (cont.): missing-file suppression. After
# contract_assert_file_exists marks a path missing, the helper must
# short-circuit. Exactly one failure (status: missing) survives.
contract_init "selftest-awkv-missing-suppression"
_awkv_missing="$_awkv_fixture_dir/does-not-exist.sh"
contract_assert_file_exists "$_awkv_missing" "awk-v missing fixture must be missing"
assert_no_awk_dash_v_regex_pattern \
    "awk-v helper must be suppressed on previously-missing file" \
    "$_awkv_missing"
_assert_eq 1 "${#CONTRACT_FAILURES[@]}" \
    "awk-v helper must not double-record on missing file"
_assert_eq 1 "$(_count_failures_by_kind status)" \
    "only the contract_assert_file_exists status failure must survive"

# Scenario 32 (cont.): awk-error fails CLOSED. Drive the helper through
# `_define_awk_error_shim` so awk exits 2 with a synthetic stderr line;
# the helper must record exactly one structured `awk-error` failure (NOT
# an `awk-dash-v-regex` failure).
_awkv_awk_error_fixture="$_awkv_fixture_dir/awk-error-fixture.sh"
printf '%s\n' '#!/usr/bin/env bash' 'echo placeholder' > "$_awkv_awk_error_fixture"
_awkv_shim_output="$(
    _define_awk_error_shim
    contract_init "selftest-awkv-awk-error-shim"
    assert_no_awk_dash_v_regex_pattern \
        "awk-v helper must surface awk-error when awk exits non-zero" \
        "$_awkv_awk_error_fixture"
    printf 'COUNT:%d\n' "${#CONTRACT_FAILURES[@]}"
    for _entry in "${CONTRACT_FAILURES[@]+"${CONTRACT_FAILURES[@]}"}"; do
        printf 'ENTRY:%s\n' "${_entry//$'\n'/|}"
    done
)"
_awkv_count_line="$(printf '%s\n' "$_awkv_shim_output" | grep '^COUNT:')"
_assert_eq "COUNT:1" "$_awkv_count_line" "awk-v awk-error shim must record exactly one failure"
_awkv_entry_line="$(printf '%s\n' "$_awkv_shim_output" | grep '^ENTRY:' | head -n1)"
if [[ "$_awkv_entry_line" != *"awk-error:"* ]]; then
    fail "awk-v awk-error shim must record kind=awk-error (got: $_awkv_entry_line)"
else
    ok
fi
if [[ "$_awkv_entry_line" != *"exit=2"* ]]; then
    fail "awk-v awk-error shim entry must include exit=2 (got: $_awkv_entry_line)"
else
    ok
fi
if [[ "$_awkv_entry_line" == *"awk-dash-v-regex:"* ]]; then
    fail "awk-v awk-error branch must NOT also record awk-dash-v-regex (got: $_awkv_entry_line)"
else
    ok
fi

unset _awkv_fixture_dir _awkv_name _awkv_file _awkv_expect _awkv_missing \
      _awkv_awk_error_fixture _awkv_shim_output _awkv_count_line _awkv_entry_line

# --- Summary ---
_selftest_flavor_tag="${__CONTRACT_SELFTEST_AWK_FLAVOR:-single}"
if (( failures > 0 )); then
    echo "FAIL: contract-assertions-lib self-test ${fail_count} failed, ${pass_count} passed (under ${_selftest_flavor_tag})" >&2
    exit 1
fi
echo "PASS: contract-assertions-lib self-test (${pass_count} checks under ${_selftest_flavor_tag})"
