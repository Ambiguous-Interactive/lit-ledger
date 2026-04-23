#!/usr/bin/env bash
# Shared contract-assertion helpers for scripts/*-contracts.test.sh.
#
# Rationale: the original contract tests used copy-paste `grep -Eq` +
# `fail()` blocks that exited on the first mismatch. On a cascading refactor
# (e.g. a workflow rewrite that invalidates a dozen anchored literals) only
# the first violation surfaced, hiding the rest behind the early exit. This
# library collects all violations and prints them together so an investigator
# fixes the class of drift in one pass.
#
# Usage:
#   source "$REPO_ROOT/scripts/lib/contract-assertions.sh"
#   contract_init "workflow contracts"
#   contract_assert_file_exists "$FILE" "ci workflow must exist"
#   assert_pattern_in_file 'pattern' 'description' "$FILE"
#   assert_fixed_string_in_file 'literal' 'description' "$FILE"
#   assert_absent_pattern_in_file 'pattern' 'description' "$FILE"
#   assert_absent_fixed_string_in_file 'literal' 'description' "$FILE"
#   assert_guard_has_nonzero_exit 'guard_ERE' 'description' "$FILE"
#   assert_line_followed_by_pattern 'anchor_ERE' 'follow_ERE' 'description' "$FILE"
#   contract_record_failure 'description' "$FILE" 'kind' 'needle'
#   contract_finish   # prints PASS/FAIL and exits 1 on any failure
#
# Regex-pattern passing into awk: gawk strips unrecognised backslash
# escapes from `-v` variable assignments (with a warning on stderr) while
# mawk preserves them verbatim. A bash-quoted pattern like
# `'\[\[ ",\$labels_csv," == \*",automerge-blocked,"\* \]\]'` therefore
# arrives as `[[ ",$labels_csv," == *",automerge-blocked,"* ]]` under
# gawk — an invalid ERE that aborts the awk process with "Invalid range
# end". Regex patterns MUST be passed via per-invocation `ENVIRON`
# assignments (e.g. `__CONTRACT_AWK_PATTERN="$pattern" awk 'BEGIN{pat=ENVIRON["__CONTRACT_AWK_PATTERN"]} ...'`)
# so they survive both awk dialects unchanged. Numeric scalars and
# non-regex literals are safe via `-v`.

# Guard against double-source (a `source` that re-declares readonly state
# would otherwise abort the caller under `set -e`). A top-level `return` in
# a non-sourced script is a parse-time error, so this file is sourced-only
# by construction; a plain `return 0` is safe.
if [[ -n "${__CONTRACT_ASSERTIONS_SOURCED:-}" ]]; then
    return 0
fi
__CONTRACT_ASSERTIONS_SOURCED=1

# Caller-visible state. Not readonly: contract_init may be called again to
# reset the suite name/failures (e.g. between test subsections). Note that
# contract_finish exits the process on failure, so running multiple distinct
# suites in a single process is not supported.
CONTRACT_NAME=""
CONTRACT_FAILURES=()
# Files explicitly marked as missing. Subsequent assertions that target
# these paths are recorded as skipped rather than fed to grep (which would
# emit noisy "No such file" messages).
CONTRACT_MISSING_FILES=()

contract_init() {
    CONTRACT_NAME="${1:-contract}"
    CONTRACT_FAILURES=()
    CONTRACT_MISSING_FILES=()
}

# _contract_record_missing_auto notes that subsequent assertions targeting
# this file should be suppressed, so a missing file produces one structured
# failure rather than N duplicate grep-against-missing messages.
_contract_record_missing_auto() {
    local file="$1"
    if ! _contract_file_missing "$file"; then
        CONTRACT_MISSING_FILES+=("$file")
    fi
}

# _contract_file_missing returns 0 iff the path was previously recorded
# as missing by contract_assert_file_exists.
_contract_file_missing() {
    local path="$1"
    local missing
    # Bash 3.2 safety: guard the empty-array iteration explicitly so this
    # loop does not depend on the "${arr[@]+"…"}" idiom. The idiom is kept
    # elsewhere for defensive parity.
    (( ${#CONTRACT_MISSING_FILES[@]} == 0 )) && return 1
    for missing in "${CONTRACT_MISSING_FILES[@]+"${CONTRACT_MISSING_FILES[@]}"}"; do
        if [[ "$missing" == "$path" ]]; then
            return 0
        fi
    done
    return 1
}

_contract_record() {
    local description="$1"
    local file="$2"
    local kind="$3"
    local needle="$4"
    CONTRACT_FAILURES+=("- ${description}
    file:    ${file}
    ${kind}: ${needle}")
}

# contract_record_failure is the public wrapper for appending a structured
# failure. External callers (e.g. test scripts that need to record a non-
# pattern invariant failure) should use this instead of touching
# CONTRACT_FAILURES directly so the formatting stays consistent.
contract_record_failure() {
    local description="$1"
    local file="$2"
    local kind="$3"
    local needle="$4"
    _contract_record "$description" "$file" "$kind" "$needle"
}

contract_assert_file_exists() {
    local file="$1"
    local description="$2"
    if [[ ! -f "$file" ]]; then
        _contract_record "$description" "$file" "status" "missing"
        CONTRACT_MISSING_FILES+=("$file")
    fi
}

# _contract_run_grep_presence runs grep against <file> with the supplied
# mode flag (`-E` for extended-regex, `-F` for fixed-string), capturing
# stderr so a grep error (exit 2) is reported as a distinct third state
# rather than conflated with "no match" (exit 1).
#
# Args: <mode_flag> <needle> <file> <description>
# Returns:
#   0 — pattern/literal found in file
#   1 — pattern/literal absent from file (grep exit 1)
#   2 — grep itself failed (invalid regex, I/O error, binary file refusal,
#       etc). The caller should NOT treat this as "absent"; this helper
#       has already recorded a structured `grep-error` failure carrying
#       the captured stderr and the raw exit status, so the caller just
#       needs to bail out of its normal found/absent decision.
#
# This is the single choke point for grep invocations inside the
# assertion helpers. Prior to this helper the four presence/absence
# assertions used `! grep -Eq ...` and silently treated exit 2 as "no
# match", which let an invalid regex pass an ABSENT assertion on an
# otherwise-conforming file — a fail-open regression hole. Keep new
# callers on this helper rather than reintroducing raw grep invocations.
_contract_run_grep_presence() {
    local mode_flag="$1"
    local needle="$2"
    local file="$3"
    local description="$4"
    local stderr_file stderr_output rc
    stderr_file="$(mktemp)"
    set +e
    grep "$mode_flag" -q -- "$needle" "$file" 2>"$stderr_file"
    rc=$?
    set -e
    stderr_output="$(cat "$stderr_file")"
    rm -f "$stderr_file"
    case "$rc" in
        0)
            return 0
            ;;
        1)
            return 1
            ;;
        *)
            # grep exited 2 (or higher). Record a structured failure that
            # preserves the raw exit status and the first line of stderr
            # so an investigator can distinguish "invalid regex" from
            # "permission denied" / "binary file" without re-running.
            local stderr_first_line="${stderr_output%%$'\n'*}"
            local diag="exit=${rc}"
            if [[ -n "$stderr_first_line" ]]; then
                diag="${diag} stderr=${stderr_first_line}"
            fi
            _contract_record "$description" "$file" "grep-error" "${needle} (${diag})"
            return 2
            ;;
    esac
}

assert_pattern_in_file() {
    local pattern="$1"
    local description="$2"
    local file="$3"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        _contract_record "$description" "$file" "pattern" "$pattern"
        _contract_record_missing_auto "$file"
        return 0
    fi
    local rc=0
    _contract_run_grep_presence -E "$pattern" "$file" "$description" || rc=$?
    case "$rc" in
        0) ;;
        1)
            _contract_record "$description" "$file" "pattern" "$pattern"
            ;;
        *)
            # grep-error already recorded by _contract_run_grep_presence.
            :
            ;;
    esac
}

assert_fixed_string_in_file() {
    local literal="$1"
    local description="$2"
    local file="$3"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        _contract_record "$description" "$file" "literal" "$literal"
        _contract_record_missing_auto "$file"
        return 0
    fi
    local rc=0
    _contract_run_grep_presence -F "$literal" "$file" "$description" || rc=$?
    case "$rc" in
        0) ;;
        1)
            _contract_record "$description" "$file" "literal" "$literal"
            ;;
        *)
            :
            ;;
    esac
}

assert_absent_pattern_in_file() {
    local pattern="$1"
    local description="$2"
    local file="$3"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        return 0
    fi
    local rc=0
    _contract_run_grep_presence -E "$pattern" "$file" "$description" || rc=$?
    case "$rc" in
        0)
            _contract_record "$description" "$file" "absent-pattern" "$pattern"
            ;;
        1) ;;
        *)
            # A grep error MUST NOT be treated as "absent" — the whole
            # point of absent assertions is to fail closed. The structured
            # failure was already recorded by _contract_run_grep_presence.
            :
            ;;
    esac
}

assert_absent_fixed_string_in_file() {
    local literal="$1"
    local description="$2"
    local file="$3"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        return 0
    fi
    local rc=0
    _contract_run_grep_presence -F "$literal" "$file" "$description" || rc=$?
    case "$rc" in
        0)
            _contract_record "$description" "$file" "absent-literal" "$literal"
            ;;
        1) ;;
        *)
            :
            ;;
    esac
}

# assert_guard_has_nonzero_exit scans <file> for every line matching
# <guard_pattern_ERE> (an extended regular expression selecting an
# `if [ ... ]; then` anchor line) and requires that the matching
# then-block contains an `exit <nonzero>` statement before its
# terminating `fi`. This catches a failure mode the outer
# conditional-expression assertions miss entirely: a one-line deletion
# of `exit 1` inside the then-block silently converts a reject gate
# into a log statement. Records one structured failure per guard
# occurrence whose body is missing a non-zero exit, and one
# `guard-missing` failure if the guard pattern does not appear at all.
# Pure awk (no GNU-only extensions); skips silently if the file was
# marked missing by contract_assert_file_exists.
assert_guard_has_nonzero_exit() {
    local pattern="$1"
    local description="$2"
    local file="$3"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        _contract_record "$description" "$file" "guard-missing" "$pattern"
        _contract_record_missing_auto "$file"
        return 0
    fi
    # Awk emits one token per structured failure:
    #   M  → pattern never matched (guard-missing)
    #   N<line>  → guard matched at <line> but no non-zero exit in body
    local output stderr_file stderr_output rc=0
    stderr_file="$(mktemp)"
    # The inline nesting detection
    # (`$0 ~ /(^|[[:space:]])if[[:space:]].*;[[:space:]]*then([[:space:]]|$)/`)
    # below handles the only shape the workflows this helper scans
    # actually use: `if <cmd>; then` on a single line. Multi-line
    # `if` / then` on a separate subsequent line is NOT produced by our
    # workflow authors (verified by grepping .github/workflows/ — no
    # matches). A previous revision of this file carried a dead
    # `is_if_open()` awk function targeting the multi-line shape; it
    # was removed to avoid lingering dead code that would drift out of
    # sync with the real detector. If a multi-line `if/then` ever
    # appears in a workflow that this helper scans, extend the
    # single-line detector rather than resurrecting a parallel helper.
    # ENVIRON passes the pattern verbatim; gawk's `-v` strips
    # unrecognised backslash escapes (e.g. `\[`), which breaks regex
    # literals passed from bash callers.
    set +e
    output="$(__CONTRACT_AWK_GUARD_PATTERN="$pattern" awk '
        BEGIN { pat = ENVIRON["__CONTRACT_AWK_GUARD_PATTERN"] }
        {
            sub(/\r$/, "", $0)
        }
        # Track when we are inside a matched guard block.
        in_block == 1 {
            # Check for non-zero exit in body first so `exit 1; fi` on
            # the same trailing line is credited before nesting closes.
            if ($0 ~ /exit[[:space:]]+[1-9][0-9]*([[:space:]]|;|$)/) {
                satisfied = 1
            }
            # Nested `if ... ; then` opens another block. We do not
            # count the guard line itself (handled on match).
            if ($0 ~ /(^|[[:space:]])if[[:space:]].*;[[:space:]]*then([[:space:]]|$)/) {
                depth++
            }
            # A bare `fi` closes one nesting level. When depth returns
            # to zero, the guard block terminates.
            if ($0 ~ /^[[:space:]]*fi[[:space:]]*$/) {
                if (depth == 0) {
                    if (!satisfied) {
                        printf "N%d\n", guard_line
                    }
                    in_block = 0
                    satisfied = 0
                    guard_line = 0
                } else {
                    depth--
                }
                next
            }
        }
        # Detect a new guard anchor. A guard line is itself an
        # `if ... ; then` opener, so we start in_block immediately
        # without incrementing depth (the matching `fi` at depth 0
        # closes this block).
        $0 ~ pat {
            found = 1
            # If we were already inside a previous guard block (same
            # pattern appearing nested, which should not happen for our
            # call sites), close out the prior one conservatively —
            # treat the outer block as satisfied only if it had an
            # exit. Otherwise start fresh from this line.
            in_block = 1
            satisfied = 0
            depth = 0
            guard_line = NR
            next
        }
        END {
            if (!found) {
                print "M"
            }
            # Unterminated block (no matching `fi`) counts as a body
            # violation so drift is never silent.
            if (in_block == 1 && !satisfied) {
                printf "N%d\n", guard_line
            }
        }
    ' "$file" 2>"$stderr_file")"
    rc=$?
    set -e
    stderr_output="$(cat "$stderr_file")"
    rm -f "$stderr_file"
    if (( rc != 0 )); then
        # Fail CLOSED on awk errors (invalid regex, I/O). Record a
        # structured `awk-error` failure carrying rc + first stderr
        # line so an investigator can distinguish this from a genuine
        # guard-missing / guard-no-exit without re-running.
        local stderr_first_line="${stderr_output%%$'\n'*}"
        local diag="exit=${rc}"
        if [[ -n "$stderr_first_line" ]]; then
            diag="${diag} stderr=${stderr_first_line}"
        fi
        _contract_record "$description" "$file" "awk-error" "${pattern} (${diag})"
        return 0
    fi
    if [[ -z "$output" ]]; then
        return 0
    fi
    local line
    while IFS= read -r line; do
        case "$line" in
            M)
                _contract_record "$description" "$file" "guard-missing" "$pattern"
                ;;
            N*)
                _contract_record "$description" "$file" "guard-no-exit" "${pattern} (line ${line#N})"
                ;;
        esac
    done <<< "$output"
}

# assert_line_followed_by_pattern is a narrow helper for anchor→follow
# pairs that cannot be collapsed into a single regex without risking
# false positives. It records a structured failure if <anchor_ERE>
# is absent, or if no <follow_ERE> appears within `within` lines
# AFTER the last matching anchor line (default: 3). Pure awk; same
# missing-file semantics as the other helpers.
assert_line_followed_by_pattern() {
    local anchor="$1"
    local follow="$2"
    local description="$3"
    local file="$4"
    local within="${5:-3}"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        _contract_record "$description" "$file" "anchor-missing" "$anchor"
        _contract_record_missing_auto "$file"
        return 0
    fi
    local output stderr_file stderr_output rc=0
    stderr_file="$(mktemp)"
    # ENVIRON passes anchor/follow verbatim; gawk's `-v` strips
    # unrecognised backslash escapes (e.g. `\[`), which breaks regex
    # literals passed from bash callers. `within` stays as `-v` because
    # numeric scalars are not subject to escape processing.
    set +e
    output="$(__CONTRACT_AWK_LINE_ANCHOR="$anchor" __CONTRACT_AWK_LINE_FOLLOW="$follow" awk -v within="$within" '
        BEGIN {
            anchor = ENVIRON["__CONTRACT_AWK_LINE_ANCHOR"]
            follow = ENVIRON["__CONTRACT_AWK_LINE_FOLLOW"]
        }
        { sub(/\r$/, "", $0) }
        countdown > 0 {
            if ($0 ~ follow) {
                matched = 1
                countdown = 0
                next
            }
            countdown--
        }
        $0 ~ anchor {
            found = 1
            anchor_line = NR
            # Reset countdown so only the window after the most-recent
            # anchor counts. We also check the anchor line itself for
            # inline follow matches (rare but cheap).
            if ($0 ~ follow) {
                matched = 1
                countdown = 0
            } else {
                countdown = within
                matched = 0
            }
            next
        }
        END {
            if (!found) {
                print "M"
            } else if (!matched) {
                printf "F%d\n", anchor_line
            }
        }
    ' "$file" 2>"$stderr_file")"
    rc=$?
    set -e
    stderr_output="$(cat "$stderr_file")"
    rm -f "$stderr_file"
    if (( rc != 0 )); then
        local stderr_first_line="${stderr_output%%$'\n'*}"
        local diag="exit=${rc}"
        if [[ -n "$stderr_first_line" ]]; then
            diag="${diag} stderr=${stderr_first_line}"
        fi
        _contract_record "$description" "$file" "awk-error" "${anchor} → ${follow} (${diag})"
        return 0
    fi
    if [[ -z "$output" ]]; then
        return 0
    fi
    local line
    while IFS= read -r line; do
        case "$line" in
            M)
                _contract_record "$description" "$file" "anchor-missing" "$anchor"
                ;;
            F*)
                _contract_record "$description" "$file" "follow-missing" "${anchor} → ${follow} (anchor line ${line#F})"
                ;;
        esac
    done <<< "$output"
}

# assert_pattern_in_block runs `grep -Eq` against an in-memory block
# (string) with explicit exit-code discrimination, funnelling grep-error
# (exit 2+) into a structured contract failure rather than silently
# conflating it with "no match" (exit 1). This is the block-scoped
# analogue of `assert_pattern_in_file` (and shares the naming convention
# for symmetry); internally it reuses the same exit-code discipline as
# `_contract_run_grep_presence`. Used by test scripts that want to
# assert a pattern is present inside a previously-extracted text block
# (e.g. a Makefile target body or a build recipe).
#
# Args:
#   $1 block   — the text block (multi-line string) to scan.
#   $2 pattern — the extended-regex pattern to search for.
#   $3 description — human-readable description for structured failures.
#   $4 file    — file path for structured-failure attribution.
#   $5 needle  — literal pattern to echo in the "pattern missing" failure
#                (lets the caller supply a Makefile-shell-friendly form
#                of the pattern, e.g. with literal `$(MAKE)` tokens).
#
# Returns:
#   0 — pattern found in block (no failure recorded).
#   1 — pattern absent from block. The caller is expected to have
#       already recorded a structured failure (via contract_record_failure)
#       or to do so upon receiving rc=1; this helper does NOT record the
#       "pattern missing" failure automatically because the idiomatic
#       test-script shape pairs the check with a bespoke description.
#   2 — grep itself errored (invalid regex, I/O, etc). A structured
#       `grep-error` failure has already been recorded with the exit
#       status and first line of stderr.
#
# Usage:
#   if ! assert_pattern_in_block "$block" '^\s*thing' \
#       "desc" "$FILE" 'literal-thing'; then
#       contract_record_failure "desc" "$FILE" "pattern" 'literal-thing'
#   fi
# — OR, for sites whose block-search result is only consulted for a
# single "is present" boolean, replace the bare `grep -Eq ...` sites
# with an explicit rc capture and this helper so grep-error surfaces
# as a structured failure distinct from "absent".
assert_pattern_in_block() {
    local block="$1"
    local pattern="$2"
    local description="$3"
    local file="$4"
    local needle="$5"
    local stderr_file stderr_output rc=0
    stderr_file="$(mktemp)"
    set +e
    printf '%s\n' "$block" | grep -Eq -- "$pattern" 2>"$stderr_file"
    rc=$?
    set -e
    stderr_output="$(cat "$stderr_file")"
    rm -f "$stderr_file"
    case "$rc" in
        0) return 0 ;;
        1) return 1 ;;
        *)
            local stderr_first_line="${stderr_output%%$'\n'*}"
            local diag="exit=${rc}"
            if [[ -n "$stderr_first_line" ]]; then
                diag="${diag} stderr=${stderr_first_line}"
            fi
            _contract_record "$description" "$file" "grep-error" "${needle} (${diag})"
            return 2
            ;;
    esac
}

# contract_check_pattern_in_block is the DRY wrapper around
# assert_pattern_in_block that collapses the 3-branch rc discriminator
# every caller would otherwise hand-roll. Each call site used to expand
# into roughly:
#
#   _rc=0
#   assert_pattern_in_block "$block" "$pat" "$desc" "$file" "$needle" || _rc=$?
#   if [[ "$_rc" -eq 1 ]]; then
#       contract_record_failure "$desc" "$file" "pattern" "$needle"
#   elif [[ "$_rc" -eq 2 ]]; then
#       : # grep-error already recorded
#   fi
#
# The implicit fall-through (any other rc, most notably 127 if the helper
# were ever unresolved — e.g. a source refactor that broke the symbol)
# silently vanished: `command not found` on stderr while the test still
# printed PASS and exited 0. This wrapper closes that hole by making the
# rc discriminator exhaustive: every non-{0,1,2} observation lands in a
# structured `helper-invariant` failure that carries the observed rc AND
# the file/description for traceability.
#
# Args (identical ordering to assert_pattern_in_block so the wrapper is a
# drop-in at every call site):
#   $1 block       — multi-line text to scan
#   $2 pattern     — ERE pattern
#   $3 description — human-readable description for structured failures
#   $4 file        — source path for failure attribution
#   $5 needle      — literal form of the pattern to echo in structured
#                    failures (Makefile-shell-friendly, e.g. literal
#                    `$(MAKE)` tokens rather than the ERE-escaped form)
#
# Returns 0 on present, 1 on absent (already recorded), 2 on grep-error
# (already recorded), other (already recorded as helper-invariant). The
# return codes are preserved so a caller that wants to branch further
# (e.g. to abort a loop) can do so, but the recording is complete either
# way — the caller NEVER needs to add its own contract_record_failure
# for the absent branch anymore.
contract_check_pattern_in_block() {
    local block="$1"
    local pattern="$2"
    local description="$3"
    local file="$4"
    local needle="$5"
    local rc=0
    assert_pattern_in_block "$block" "$pattern" "$description" "$file" "$needle" || rc=$?
    case "$rc" in
        0) ;;
        1)
            _contract_record "$description" "$file" "pattern" "$needle"
            ;;
        2)
            # grep-error already recorded by assert_pattern_in_block.
            :
            ;;
        *)
            # Any other rc — most notably 127 if the helper becomes
            # unresolved — MUST fail loud, not fall through silently.
            # Record a structured `helper-invariant` failure carrying
            # both the observed rc and the needle/file/description so an
            # investigator can pinpoint which call site saw the broken
            # invariant without re-running.
            _contract_record "$description" "$file" "helper-invariant" "${needle} (rc=${rc})"
            ;;
    esac
    return "$rc"
}

contract_finish() {
    local count="${#CONTRACT_FAILURES[@]}"
    if [[ "$count" -eq 0 ]]; then
        echo "PASS: ${CONTRACT_NAME}"
        return 0
    fi
    {
        echo "Violations for ${CONTRACT_NAME} (${count}):"
        local failure
        for failure in "${CONTRACT_FAILURES[@]}"; do
            echo "$failure"
        done
        echo "FAIL: ${CONTRACT_NAME} (${count} violations)"
    } >&2
    exit 1
}
