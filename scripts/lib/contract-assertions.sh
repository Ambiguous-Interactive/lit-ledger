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

contract_assign_temp_file() {
    local out_var="$1"
    local description="$2"
    local file="$3"
    local kind="${4:-tempfile}"
    local template="${5:-}"
    local tmp_path
    if [[ -n "$template" ]]; then
        if ! tmp_path="$(mktemp "$template" 2>/dev/null)"; then
            _contract_record "$description" "$file" "$kind" "mktemp failed"
            printf -v "$out_var" '%s' ""
            return 1
        fi
    elif ! tmp_path="$(mktemp 2>/dev/null)"; then
        _contract_record "$description" "$file" "$kind" "mktemp failed"
        printf -v "$out_var" '%s' ""
        return 1
    fi
    printf -v "$out_var" '%s' "$tmp_path"
}

contract_assign_temp_dir() {
    local out_var="$1"
    local description="$2"
    local file="$3"
    local kind="${4:-tempdir}"
    local template="${5:-}"
    local tmp_path
    if [[ -n "$template" ]]; then
        if ! tmp_path="$(mktemp -d "$template" 2>/dev/null)"; then
            _contract_record "$description" "$file" "$kind" "mktemp -d failed"
            printf -v "$out_var" '%s' ""
            return 1
        fi
    elif ! tmp_path="$(mktemp -d 2>/dev/null)"; then
        _contract_record "$description" "$file" "$kind" "mktemp -d failed"
        printf -v "$out_var" '%s' ""
        return 1
    fi
    printf -v "$out_var" '%s' "$tmp_path"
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
    if ! contract_assign_temp_file stderr_file "$description temporary stderr file must be creatable" "$file" "tempfile"; then
        return 2
    fi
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
    if ! contract_assign_temp_file stderr_file "$description temporary stderr file must be creatable" "$file" "tempfile"; then
        return 0
    fi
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
    if ! contract_assign_temp_file stderr_file "$description temporary stderr file must be creatable" "$file" "tempfile"; then
        return 0
    fi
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

# assert_no_consecutive_pipestatus_reads scans <file> for the broken
# shape:
#
#     foo_rc=${PIPESTATUS[0]}
#     bar_rc=${PIPESTATUS[1]}
#
# This pattern is silently fail-open: the first line that READS
# `${PIPESTATUS[N]}` is itself a one-command pipeline (any statement
# that touches PIPESTATUS — assignment, `[[ ]]`, `printf -v`,
# command-substitution, `eval`, etc.), which resets PIPESTATUS to `(0)`
# BEFORE the second line reads from it. The second read therefore
# always returns the empty string (or, when a parameter-expansion
# modifier supplies a default such as `${PIPESTATUS[1]:-0}`, the
# silently-substituted default value), breaking any failure path that
# depends on it. Empirical proof:
#     $ bash -c 'false | true; a=${PIPESTATUS[0]}; b=${PIPESTATUS[1]}; echo "a=$a b=${b:-EMPTY}"'
#     a=1 b=EMPTY
#     $ bash -c 'false | true; a=${PIPESTATUS[0]:-0}; b=${PIPESTATUS[1]:-0}; echo "a=$a b=$b"'
#     a=1 b=0      # b=0 is the DEFAULT, not the original status
#
# The only safe form is to snapshot the array in a single statement
# before reading individual indices:
#     pipestatus=("${PIPESTATUS[@]}")
#     rc_a=${pipestatus[0]}
#     rc_b=${pipestatus[1]}
#
# Args:
#   $1 description — human-readable description for structured failures.
#   $2 file        — path to scan.
#
# Returns: always 0 (records structured failures into CONTRACT_FAILURES
# rather than returning rc directly, matching the rest of the helper
# family).
#
# Semantics — logical-line PIPESTATUS-read accounting:
#   - Physical lines are joined on backslash continuation into LOGICAL
#     lines; the reported line number is the FIRST physical line of the
#     joined block (the actionable line for investigators).
#   - Blank-only and comment-only logical lines are skipped WITHOUT
#     resetting the consecutive-read chain (so a stray comment between
#     two broken reads cannot mask the violation).
#   - A snapshot-form line (regex
#     `=\([[:space:]]*"\$\{PIPESTATUS\[@\]\}"[[:space:]]*\)`,
#     permissive on whitespace inside the array literal) RESETS the
#     chain to zero. It must be the ONLY raw PIPESTATUS access in that
#     logical line: any same-line indexed `${PIPESTATUS[N]}` read is
#     flagged, even a single one, because it mixes safe and unsafe forms
#     and makes the command-order dependency hard to review.
#   - Each remaining logical line is checked for occurrences of any
#     `${PIPESTATUS[<index>]}` READ (regex
#     `\$\{[!#]?PIPESTATUS\[[^]]+\]`). The trailing `\}` close-sequence
#     is INTENTIONALLY absent so parameter-expansion modifier forms are
#     also detected — see below. The `[^]]+` subscript form catches
#     literal indices (`[0]`, `[1]`), variable indices (`[$i]`, `[i]`,
#     `[idx]`), and any other bash-legal subscript expression. The
#     optional `[!#]?` prefix detects indirect (`${!PIPESTATUS[0]}`) and
#     length (`${#PIPESTATUS[0]}`) forms; both are pathological but
#     would otherwise silently bypass detection. Modifier forms
#     `${PIPESTATUS[0]:-0}` (default), `${PIPESTATUS[0]:+x}` (alternate),
#     `${PIPESTATUS[0]##*}` / `${PIPESTATUS[0]%x}` (strip),
#     `${PIPESTATUS[0]:0:1}` (substring) are all matched by the dropped
#     close-sequence anchor. Detection is context-free: it does not
#     care whether the read sits in a `name=…` assignment, an `a[i]=`
#     array element, a `[[ … ]]` test, a `printf -v` capture, a
#     `$( … )` command substitution, or an `eval "…"` string. Any line
#     that reads PIPESTATUS is itself a statement that resets PIPESTATUS.
#   - Statement boundaries within a logical line are detected by
#     splitting on `;`, `&&`, or `||` (the pipe character `|` is NOT a
#     separator here — a single pipeline is a single statement, and all
#     pipe segments observe the SAME pre-pipeline PIPESTATUS at
#     parameter-expansion time, so multiple reads inside one pipeline
#     are NOT a bug). If the split produces 2+ chunks each containing a
#     read, the line records ONE `multi-read-single-line` failure.
#   - Backslash-continuation joins multiple physical lines into one
#     LOGICAL line. The continuation itself is NOT a statement boundary
#     — bash parses the joined block as a single command. Empirical
#     proof:
#       $ bash -c 'false|true; a=${PIPESTATUS[0]} \
#       > b=${PIPESTATUS[1]}; echo "a=$a b=$b"'
#       a=1 b=0     # both reads observe the same pre-statement PIPESTATUS
#     A continuation-only joined logical line with multiple reads is
#     therefore NOT a bug, and is NOT flagged. To trigger
#     multi-read-single-line on a continuation-joined logical line, the
#     joined text must also contain an explicit statement separator
#     (`;`, `&&`, or `||`).
#   - A logical line with exactly one chunk containing a read records
#     a `consecutive-pipestatus-reads` failure ONLY if the previous
#     non-blank-non-comment non-snapshot line ALSO contained a read.
#     The chain is then advanced (next read line will flag again).
#   - A logical line with zero reads resets the chain.
#   - A `multi-read-single-line` flag is already loud; the chain is
#     reset (`chain_state = 0`) after emitting one so we never
#     double-flag a line that already failed.
#   - Awk patterns are passed via ENVIRON, not `-v` (gawk strips
#     unrecognised backslash escapes from `-v` assignments — see the
#     header docstring of this file).
#   - Fails CLOSED on awk exit != 0 with a structured `awk-error`
#     failure carrying exit status and first stderr line.
#   - Files previously marked missing by contract_assert_file_exists
#     are suppressed; otherwise a missing path records one
#     `pipestatus-no-snapshot` failure and auto-marks the path missing
#     so downstream assertions short-circuit.
#
# Detection coverage (positive — flagged correctly):
#   - Scalar assignment: `name=${PIPESTATUS[N]}` (plain or
#     `local`/`declare`/`export`/`readonly`/`typeset` prefixed).
#   - Indexed-array element: `a[0]=${PIPESTATUS[0]}` /
#     `a[1]=${PIPESTATUS[1]}`.
#   - `[[ … ]]` test: `[[ "${PIPESTATUS[0]}" -ne 0 ]]` /
#     `[[ "${PIPESTATUS[1]}" -ne 0 ]]` — `[[ ]]` is a builtin (statement)
#     so the second test sees an empty PIPESTATUS[1].
#   - `printf -v` capture: `printf -v a '%s' "${PIPESTATUS[0]}"`.
#   - Command-substitution assignment:
#     `a=$(echo "${PIPESTATUS[0]}")` — the inner pipeline resets
#     PIPESTATUS.
#   - `eval`-string reads: `eval "a=\${PIPESTATUS[0]}"`.
#   - Variable subscripts: `${PIPESTATUS[$i]}`, `${PIPESTATUS[i]}`,
#     `${PIPESTATUS[idx]}`.
#   - Trailing comment / whitespace tail does not mask any of the above.
#   - Semicolon / `&&` / `||` chains on a single physical line. A
#     continuation-joined logical line that ALSO contains a `;`/`&&`/`||`
#     separator between its reads is flagged the same way.
#   - Parameter-expansion modifier forms on the same logical line:
#     `${PIPESTATUS[0]:-0}`, `${PIPESTATUS[0]:+x}`, `${PIPESTATUS[0]##*}`,
#     `${PIPESTATUS[0]%x}`, `${PIPESTATUS[0]:0:1}`,
#     `${!PIPESTATUS[0]}` (indirect), `${#PIPESTATUS[0]}` (length).
#   - Heredoc body content is EXEMPT from the read scan: when the awk
#     state machine sees an opening `<<[-]?['"]?DELIM['"]?` it suspends
#     read-pattern matching until it sees the closing `^[[:space:]]*DELIM
#     [[:space:]]*$` line (with leading-tab strip for `<<-` form). A
#     heredoc body is shell-expanded ONCE at heredoc-start, so multiple
#     `${PIPESTATUS[N]}` references inside the body all observe the SAME
#     pre-heredoc PIPESTATUS — they are NOT a bug.
#
# Known out-of-scope shapes (NOT detected — silent miss OR documented
# false positive class):
#   - `case` clauses with reads in different arms (silent miss, false
#     positive avoided): `case "$x" in a) rc=${P[0]} ;; b) rc=${P[1]}
#     ;; esac`. Only one arm runs per invocation so the surviving arm's
#     read is fine; the detector would flag if it tracked arms. Hard to
#     classify per-arm without a real parser; accepted limitation.
#   - Single-`&` background separator (silent miss):
#     `a=${P[0]} & b=${P[1]}`. The detector splits only on
#     `;`/`&&`/`||`; widening to include `&` would false-positive on
#     arithmetic `(( a & b ))` and `[[ $a -gt 0 & 1 ]]`. Vanishingly rare.
#   - Single-quoted literal `${PIPESTATUS[0]}` (silent miss):
#     `a='${PIPESTATUS[0]}'`. The literal is never expanded, so this is
#     not a bug per se; the detector would flag it as a read because it
#     is line-based. Vanishingly rare.
#   - Reads spanning function-boundaries (silent miss): a function that
#     reads PIPESTATUS, called twice in succession. The reads happen on
#     different physical lines so the detector cannot join the chain.
#   - Reads across multiple stacked heredocs on one line (silent miss):
#     `cmd <<A <<B` etc. The state machine tracks one heredoc at a time.
#   - Reads inside the BODY of a `case` clause whose body is also a
#     heredoc (silent miss): heredoc-state and case-arm-state interact
#     pathologically. Vanishingly rare.
#   - Pipeline cross-segment reads (correctly NOT flagged): all segments
#     of a single pipeline observe the SAME pre-pipeline PIPESTATUS at
#     parameter-expansion time, so `echo "${PIPESTATUS[0]}" | tee ...`
#     followed by other reads on the next line is not a multi-statement
#     read; the detector splits chunks on `;`/`&&`/`||` only.
#   - Intentionally-disabled-but-non-canonically-expressed CI guards
#     (e.g. `if: github.actor == 'nobody'`) — the `guard-disabled`
#     detector in `scripts/workflow-contracts.test.sh` covers the
#     canonical `if: false`, `if: ${{ false }}`, `if: never()` family
#     explicitly (including the GitHub-Actions multi-line `if:\n  ${{
#     false }}` shape). Constant-folded equivalents such as `${{ !true
#     }}` or `${{ 1 == 2 }}` are out of scope because the universe of
#     constant-foldable expressions is unbounded; bounded coverage of
#     the canonical idioms is the deliberate trade-off.
assert_no_consecutive_pipestatus_reads() {
    local description="$1"
    local file="$2"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        _contract_record "$description" "$file" "pipestatus-no-snapshot" "<file missing>"
        _contract_record_missing_auto "$file"
        return 0
    fi
    local output stderr_file stderr_output rc=0 line kind lineno body
    if ! contract_assign_temp_file stderr_file "$description temporary stderr file must be creatable" "$file" "tempfile"; then
        return 0
    fi
    set +e
    output="$(__CONTRACT_AWK_PS_PATTERN='\$\{[!#]?PIPESTATUS\[[^]]+\]' \
              __CONTRACT_AWK_PS_SNAPSHOT='=\([[:space:]]*"\$\{PIPESTATUS\[@\]\}"[[:space:]]*\)' \
              __CONTRACT_AWK_HEREDOC_OPEN='<<[-]?[[:space:]]*["'\'']?[A-Za-z_][A-Za-z0-9_]*["'\'']?' \
              awk '
        BEGIN {
            read_pat   = ENVIRON["__CONTRACT_AWK_PS_PATTERN"]
            snap_pat   = ENVIRON["__CONTRACT_AWK_PS_SNAPSHOT"]
            heredoc_pat = ENVIRON["__CONTRACT_AWK_HEREDOC_OPEN"]
            chain_state  = 0
            joined       = ""
            joined_start = 0
            joined_count = 0
            in_heredoc   = 0
            heredoc_delim = ""
            heredoc_strip_tabs = 0
        }
        {
            sub(/\r$/, "", $0)
            # Heredoc body handling: while inside a heredoc, the body is
            # shell-expanded ONCE at heredoc-start, so multiple reads in
            # the body all observe the same pre-heredoc PIPESTATUS — not
            # a bug. Skip the line entirely (do not reset chain_state
            # either; the chain pertains to lines OUTSIDE heredocs).
            if (in_heredoc == 1) {
                delim_line = $0
                if (heredoc_strip_tabs == 1) {
                    sub(/^\t+/, "", delim_line)
                }
                if (delim_line ~ ("^[[:space:]]*" heredoc_delim "[[:space:]]*$")) {
                    in_heredoc = 0
                    heredoc_delim = ""
                    heredoc_strip_tabs = 0
                }
                next
            }
            if (joined != "") {
                line = joined " " $0
                joined_count++
            } else {
                line = $0
                joined_start = NR
                joined_count = 1
            }
            # Backslash-continuation: accumulate and read next physical line.
            if (line ~ /\\$/) {
                joined = substr(line, 1, length(line) - 1)
                next
            }
            joined = ""
            # Skip blank / comment-only logical lines without resetting
            # the consecutive-read chain. A stray comment between two
            # broken reads must not mask the violation (Scenario 30D).
            if (line ~ /^[[:space:]]*(#|$)/) {
                next
            }
            # Detect heredoc-open BEFORE the read scan so that an opener
            # like `cat <<EOF` (no body reads on this line) does not
            # disturb the chain via the body content that follows.
            # Capture the closing delimiter word.
            heredoc_open_text = line
            if (match(heredoc_open_text, heredoc_pat) > 0) {
                opener = substr(heredoc_open_text, RSTART, RLENGTH)
                # Distinguish `<<-` (tab-strip) from `<<`.
                if (opener ~ /<<-/) {
                    heredoc_strip_tabs = 1
                } else {
                    heredoc_strip_tabs = 0
                }
                # Strip leading `<<` / `<<-` and any whitespace.
                sub(/^<</, "", opener)
                sub(/^-/, "", opener)
                sub(/^[[:space:]]+/, "", opener)
                # Strip surrounding quotes if any.
                if (substr(opener, 1, 1) == "\"" || substr(opener, 1, 1) == "\047") {
                    opener = substr(opener, 2)
                    sub(/["\047].*$/, "", opener)
                }
                # Truncate at first non-identifier char.
                sub(/[^A-Za-z0-9_].*$/, "", opener)
                heredoc_delim = opener
                in_heredoc = 1
                # The opener line itself may legitimately reference
                # PIPESTATUS (e.g. `tee >(...)` with PIPESTATUS read
                # in the same logical line). The opener IS a statement
                # — fall through to the read scan so any same-line
                # reads still get counted.
            }
            # Snapshot form RESETS the chain. Remove the snapshot
            # expression from the line before scanning so the required
            # `${PIPESTATUS[@]}` reference is not mis-counted. Any raw
            # indexed read that remains on the snapshot line is flagged
            # below, even when there is only one of them.
            scan_line = line
            snapshot_seen = 0
            if (line ~ snap_pat) {
                chain_state = 0
                snapshot_seen = 1
                gsub(snap_pat, "", scan_line)
            }
            # Count total reads on the logical line.
            tmp = scan_line
            total_reads = 0
            while (match(tmp, read_pat) > 0) {
                total_reads++
                tmp = substr(tmp, RSTART + RLENGTH)
            }
            if (total_reads == 0) {
                chain_state = 0
                next
            }
            if (snapshot_seen == 1) {
                body = line
                sub(/^[[:space:]]+/, "", body)
                printf "M%d:%s\n", joined_start, body
                chain_state = 0
                next
            }
            # Statement boundaries: split on `;`, `&&`, `||`. The pipe
            # character `|` is NOT a separator — a pipeline is a single
            # statement and all segments observe the same pre-pipeline
            # PIPESTATUS at parameter-expansion time. Backslash
            # continuation also is NOT a separator: it joins physical
            # lines into one logical line that bash parses as a single
            # command.
            n_chunks = split(scan_line, chunks, /;|&&|\|\|/)
            chunks_with_reads = 0
            for (i = 1; i <= n_chunks; i++) {
                if (chunks[i] ~ read_pat) chunks_with_reads++
            }
            if (chunks_with_reads >= 2) {
                body = line
                sub(/^[[:space:]]+/, "", body)
                printf "M%d:%s\n", joined_start, body
                chain_state = 0
                next
            }
            # Exactly one chunk with a read on this logical line.
            if (chain_state > 0) {
                body = line
                sub(/^[[:space:]]+/, "", body)
                printf "L%d:%s\n", joined_start, body
            }
            chain_state = joined_start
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
        _contract_record "$description" "$file" "awk-error" \
            "consecutive-pipestatus-reads scan (${diag})"
        return 0
    fi
    if [[ -z "$output" ]]; then
        return 0
    fi
    while IFS= read -r line; do
        # Split <kindTag><NR>:<body> where kindTag is L (consecutive) or M (multi).
        local tag="${line:0:1}"
        local rest="${line:1}"
        lineno="${rest%%:*}"
        body="${rest#*:}"
        if [[ "$tag" == "M" ]]; then
            kind="multi-read-single-line"
        else
            kind="consecutive-pipestatus-reads"
        fi
        _contract_record "$description" "$file" "$kind" \
            "line ${lineno}: ${body}"
    done <<< "$output"
}

# assert_no_path_clobbering scans a GitHub Actions workflow <file> for an
# `env:` mapping (at workflow, job, or step level) that sets a `PATH`
# value which REPLACES rather than EXTENDS the inherited PATH.
#
# Motivation: a historical CI failure (job "Lint Workflows", exit 127,
# `bash: command not found`) was caused by a step whose `env:` set
#     PATH: :$HOME/go/bin:$HOME/.local/bin
# This REPLACES the system PATH (note the empty leading element from the
# leading `:`, and the absence of any `$PATH` reference) so even `bash`
# could not be located. GitHub Actions does NOT shell-expand `env:`
# values, so the only ways to extend PATH from an `env:` block are to
# reference the inherited value literally (`$PATH` / `${PATH}` on
# POSIX, `%PATH%` on Windows). A value that does neither silently
# clobbers PATH. This helper fences the whole class.
#
# Args:
#   $1 description — human-readable description for structured failures.
#   $2 file        — workflow path to scan.
#
# Returns: always 0 (records structured failures into CONTRACT_FAILURES
# like the rest of the helper family). Failure kind: `path-clobber`,
# carrying `line <N>: PATH=<value>`.
#
# Matching logic (lexical YAML, no heavyweight parser — consistent with
# the other workflow assertions):
#   - Scope tracking: an `env:` key (optionally quoted, at any indent)
#     opens an env mapping whose direct children sit at env_indent + 2.
#     The scope closes when indentation returns to env_indent or
#     shallower. Only `PATH:` keys that are DIRECT children of an `env:`
#     mapping are considered — a `PATH:` line inside a `run:` shell block
#     (or a grandchild key) is NOT an env assignment and is ignored, so
#     shell content like `echo "PATH=$PATH"` (uses `=`, not a `:`
#     key/value separator) and `printf ... >> "$GITHUB_PATH"` never
#     false-positive.
#   - Key match: `^[[:space:]]*("PATH"|'PATH'|PATH)[[:space:]]*:`
#     followed by whitespace or end-of-line. The trailing space/EOL after
#     the colon distinguishes a YAML key/value separator from `PATH=...`
#     shell (no colon) and keeps the key exactly `PATH` (not
#     `GITHUB_PATH` / `MY_PATH`, which require a non-identifier boundary
#     the anchored `^...PATH` form already enforces).
#   - Inline flow-mapping `env: { PATH: <value>, ... }` is also handled:
#     the `PATH` entry up to the next comma or closing brace is extracted
#     and checked, so the flow form cannot bypass the block-form scan.
#   - Value normalization: strip a trailing ` #...` inline comment
#     (YAML requires whitespace before `#`), strip surrounding whitespace,
#     then strip one layer of surrounding quotes.
#   - Empty value (`PATH:` with nothing) is NOT flagged — it is not a
#     replacement string (e.g. a block-mapping parent or an intentional
#     unset), and flagging it would be a noisy false positive.
#   - A non-empty value is a CLOBBER (recorded) when EITHER:
#       (a) it does NOT reference the inherited PATH — i.e. contains none
#           of the literal substrings `$PATH`, `${PATH}`, `%PATH%`
#           (a full replacement; note `${{ env.PATH }}` is NOT one of
#           these — the Actions `env` context does not carry the runner's
#           inherited PATH, so `PATH: foo:${{ env.PATH }}` collapses to
#           `foo:` and is correctly flagged), OR
#       (b) it has an empty path element — a leading `:`, a trailing `:`,
#           or a `::` run — even if it also references `$PATH`. The
#           historical bug had BOTH a leading `:` and no `$PATH`.
#   - Pure-awk regex literals embedded in the program body (single quotes
#     written as `\047` so the whole program stays single-quoted). No
#     `-v` regex passing (gawk strips unrecognised backslash escapes from
#     `-v`), so the scan is identical under gawk and mawk.
#   - Fails CLOSED on awk exit != 0 with a structured `awk-error` failure
#     carrying the exit status and first stderr line.
#   - Files previously marked missing by contract_assert_file_exists are
#     suppressed; an otherwise-missing path records one `path-clobber`
#     failure (`<file missing>`) and auto-marks the path missing so
#     downstream assertions short-circuit.
assert_no_path_clobbering() {
    local description="$1"
    local file="$2"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        _contract_record "$description" "$file" "path-clobber" "<file missing>"
        _contract_record_missing_auto "$file"
        return 0
    fi
    local output stderr_file stderr_output rc=0 line lineno body
    if ! contract_assign_temp_file stderr_file "$description temporary stderr file must be creatable" "$file" "tempfile"; then
        return 0
    fi
    set +e
    output="$(awk '
        function trim(s) {
            sub(/^[[:space:]]+/, "", s)
            sub(/[[:space:]]+$/, "", s)
            return s
        }
        function leading_spaces(s,    n) {
            n = 0
            while (substr(s, n + 1, 1) == " ") n++
            return n
        }
        function strip_quotes(s) {
            if (length(s) >= 2 &&
                ((substr(s, 1, 1) == "\"" && substr(s, length(s), 1) == "\"") ||
                 (substr(s, 1, 1) == "\047" && substr(s, length(s), 1) == "\047"))) {
                return substr(s, 2, length(s) - 2)
            }
            return s
        }
        function clean_value(v) {
            if (match(v, /[[:space:]]#.*$/) > 0) {
                v = substr(v, 1, RSTART - 1)
            }
            v = trim(v)
            v = strip_quotes(v)
            return v
        }
        # A non-empty PATH value clobbers when it does not reference the
        # inherited PATH ($PATH / ${PATH} / %PATH%), OR when it carries an
        # empty path element (leading/trailing ":" or "::").
        #
        # The bare `$PATH` form is matched with a trailing identifier
        # boundary (`\$PATH([^A-Za-z0-9_]|$)`) so a DIFFERENT variable
        # whose name merely starts with PATH does NOT count as extending
        # the inherited PATH: e.g. `$PATHEXT` (Windows file-extension list)
        # and `$PATH_HOME` are distinct vars, so `PATH: /x:$PATHEXT` and
        # `PATH: $PATH_HOME/bin` are full replacements and MUST flag. The
        # braced (`${PATH}`) and percent (`%PATH%`) forms already carry a
        # terminator, so a substring index() test is sufficient for them
        # (`${PATH}` does NOT contain the literal substring `$PATH` — the
        # char after `$` is `{` — so the bare-form regex never spuriously
        # credits a braced reference).
        function value_is_clobber(value,    extends, empty_element) {
            if (value == "") return 0
            extends = (value ~ /\$PATH([^A-Za-z0-9_]|$)/ ||
                       index(value, "${PATH}") > 0 ||
                       index(value, "%PATH%") > 0)
            empty_element = (substr(value, 1, 1) == ":" ||
                             substr(value, length(value), 1) == ":" ||
                             index(value, "::") > 0)
            return (!extends || empty_element)
        }
        # report_path_value records a clobber (if the cleaned value is a
        # replacement) for line NR. A bare block-scalar indicator value
        # (`|`, `>`, with optional chomping `-`/`+` and an explicit indent
        # digit) means the literal multi-line body REPLACES PATH; the
        # lexical scanner only sees the indicator on the key line, so we
        # record a clearer detail than the raw block-scalar token (NIT 4).
        function report_path_value(value) {
            if (!value_is_clobber(value)) {
                return
            }
            if (value ~ /^[|>][0-9]*[-+]?$/) {
                printf "C%d:<block-scalar %s> (literal body replaces PATH)\n", NR, value
            } else {
                printf "C%d:%s\n", NR, value
            }
        }
        BEGIN { in_env = 0; env_indent = -1; child_indent = -1 }
        {
            sub(/\r$/, "", $0)
            line = $0
            trimmed = trim(line)
            indent = leading_spaces(line)
            if (trimmed == "" || substr(trimmed, 1, 1) == "#") {
                next
            }
            # Close env scope when indentation returns to env_indent or
            # shallower (a sibling/ancestor key ends the mapping).
            if (in_env == 1 && indent <= env_indent) {
                in_env = 0
                env_indent = -1
                child_indent = -1
            }
            # Strip one or more leading sequence indicators ("- ", and
            # nested compact forms like "- - ") before extracting the
            # mapping key. The historical clobber was a STEP env written
            # as `- env:`; without this strip the key parses as "- env"
            # and the env scope never opens. dash_width is the byte width
            # of the stripped prefix; for a dash-introduced mapping the
            # first key (and its sibling keys) sit at column
            # indent+dash_width, the env scope reference indent.
            keypart = trimmed
            sub(/^(-[[:space:]]+)+/, "", keypart)
            dash_width = length(trimmed) - length(keypart)
            cpos = index(keypart, ":")
            if (cpos > 0) {
                rawkey = strip_quotes(trim(substr(keypart, 1, cpos - 1)))
                if (rawkey == "env") {
                    in_env = 1
                    env_indent = indent + dash_width
                    child_indent = -1
                    # Inline flow-mapping: env: { PATH: <value>, ... },
                    # including the dash form `- env: { PATH: ... }` (the
                    # leading `- ` was stripped into keypart above).
                    envval = trim(substr(keypart, cpos + 1))
                    if (envval ~ /^\{/ &&
                        match(envval, /("PATH"|\047PATH\047|PATH)[[:space:]]*:/) > 0) {
                        pv = substr(envval, RSTART + RLENGTH)
                        # Value ends at the first comma or closing brace.
                        sub(/[},].*$/, "", pv)
                        pv = clean_value(pv)
                        report_path_value(pv)
                    }
                    next
                }
            }
            # Inside an open env mapping, the first key deeper than the
            # env line establishes the direct-child indent. Keys at that
            # exact indent are direct env children; keys deeper are
            # grandchildren (a nested mapping value — not valid env, but
            # guarded so e.g. `env:`/`group:`/`PATH:` does NOT
            # false-positive). env values are scalars, so an over-indented
            # but still-direct child (env at 4, PATH at 8 with no
            # intervening key) is matched too (MINOR 3).
            if (in_env == 1 && indent > env_indent) {
                if (child_indent == -1) {
                    child_indent = indent
                }
                if (indent == child_indent &&
                    line ~ /^[[:space:]]*("PATH"|\047PATH\047|PATH)[[:space:]]*:([[:space:]]|$)/) {
                    colon = index(line, ":")
                    value = clean_value(substr(line, colon + 1))
                    report_path_value(value)
                }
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
        _contract_record "$description" "$file" "awk-error" \
            "path-clobber scan (${diag})"
        return 0
    fi
    if [[ -z "$output" ]]; then
        return 0
    fi
    while IFS= read -r line; do
        # Each line is C<NR>:<value>.
        local rest="${line#C}"
        lineno="${rest%%:*}"
        body="${rest#*:}"
        _contract_record "$description" "$file" "path-clobber" \
            "line ${lineno}: PATH=${body}"
    done <<< "$output"
}

# assert_no_awk_dash_v_regex_pattern scans a shell <file> for `awk`
# invocations that pass a regex operand through a `-v VAR=value`
# assignment.
#
# Motivation: a historical CI failure (`dev-script-reliability`, the
# `dev-launcher-workspace-resolution-contracts` contract) was caused by
# `awk -v pat="$pattern" '... match($0, pat) ...'` where `$pattern`
# carried a regex anchor `\$`. gawk (Ubuntu 24.04 CI / gawk 5.2.x) runs
# `-v` assignments through escape processing as soon as it reads the
# program and STRIPS unrecognised backslash escapes (with a
# `escape sequence ... treated as plain` warning), so `..."\$` arrived
# as `..."$` — an end-of-line anchor right after the quote — and the real
# `$DEV_REPO_ROOT"` call site no longer matched, producing a false
# "call site is missing". mawk (the historical default in the dev
# container) preserves the escape, so the bug hid locally. The canonical
# fix is to pass the regex via a per-invocation `ENVIRON` assignment
# (`VAR=value awk 'BEGIN{ pat = ENVIRON["VAR"] } ...'`), whose value is
# delivered verbatim across every awk dialect. This helper fences the
# whole class so a future `-v`-regex cannot regress.
#
# Args:
#   $1 description — human-readable description for structured failures.
#   $2 file        — shell path to scan.
#
# Returns: always 0 (records structured failures into CONTRACT_FAILURES
# like the rest of the helper family). Failure kind: `awk-dash-v-regex`,
# carrying `line <N>: -v <ident> is used as a regex operand; pass it via
# ENVIRON`.
#
# Detection (lexical, no shell parser — consistent with the other
# scanners in this file):
#   - The scanner walks the file with a two-state machine: OUTSIDE (shell
#     code) and INPROG (inside an awk program body). An `awk` word-token
#     opens an invocation; the `-v IDENT=` flags that precede the
#     single-quoted program body are captured, then the program body is
#     accumulated (newlines folded to spaces) from the opening `'` to the
#     matching close `'` — so MULTI-LINE awk programs are handled.
#   - The program body is accumulated VERBATIM (no comment/string
#     stripping). Stripping was rejected because blanking a `#`/`"` inside
#     a `/.../` regex literal would blank the rest of the line and MISS a
#     real `-v`-regex use (fail open) — see the in-body NOTE and the
#     out-of-scope list.
#   - For each captured `-v` IDENT, the accumulated program body is tested
#     for use of that identifier as a REGEX operand: the right-hand side
#     of `~` / `!~` (including a parenthesised concatenation such as
#     `$0 ~ ("^" t ":")`), the 2nd argument of `match(`, the 1st argument
#     of `sub(` / `gsub(`, or the 3rd argument of `split(`. The `~`/`!~`
#     operand is bounded by awk precedence: `~` binds tighter than `&&`,
#     `||`, and `?:`, so only the first concatenation after `~` (up to the
#     first TOP-LEVEL `&&`/`||`/`?`/`:`/`;`/`{`/`}`, paren-depth aware) is
#     the operand — a numeric/comparison use AFTER such an operator (e.g.
#     `$0 ~ /foo/ && x > 5`) is NOT a regex use and is NOT flagged.
#     Function-call arguments are parsed with balanced-paren tracking and
#     split on top-level commas so a regex operand nested inside another
#     call is still seen. An IDENT used ONLY as a literal string
#     (`index()`, `==`, `print`, output concatenation) or a number
#     (arithmetic, `NR` comparisons) is NOT flagged — `-v` is idiomatic
#     and safe for those.
#   - The scanner is backslash-escape-strip-safe itself: its own regex
#     literals live in the program body (single-quoted) and the only
#     value passed from bash is the `-v`-token matcher, delivered via
#     ENVIRON (never `-v`).
#   - Fails CLOSED on awk exit != 0 with a structured `awk-error` failure
#     carrying the exit status and first stderr line.
#   - Files previously marked missing by contract_assert_file_exists are
#     suppressed; an otherwise-missing path records one
#     `awk-dash-v-regex` failure (`<file missing>`) and auto-marks the
#     path missing so downstream assertions short-circuit.
#
# Known out-of-scope shapes (NOT detected — bounded by the same lexical
# trade-off the sibling scanners accept):
#   - awk programs supplied via a double-quoted shell string or a `-f
#     progfile` rather than the single-quoted inline form (the repo uses
#     the single-quoted inline form exclusively).
#   - A `-v` value that is itself single-quoted on the invocation line
#     (the first single quote would be read as the program-open quote);
#     the repo's `-v` values are double-quoted (`-v t="$target"`). A
#     double-quoted value MAY contain an apostrophe (`-v re="..."`); that
#     case is handled (prog_open_quote skips single quotes inside a
#     double-quoted span) so it no longer fails open.
#   - A `~`, `match(`, `sub(`, `gsub(`, or `split(` token (with the `-v`
#     ident also present) hiding inside an awk `"..."` string literal or a
#     `#` comment may produce a FALSE POSITIVE (the body is scanned
#     verbatim). This fails CLOSED (over-reports, never under-reports) and
#     is rare; the remedy is to pass the value via ENVIRON, which is
#     correct regardless. Suppressing it would require stripping
#     strings/comments, which mis-fires on `/.../` regex literals and
#     fails OPEN — a strictly worse trade — so it is deliberately not done.
#     No swept file hits this.
#   - Shell comment-only lines OUTSIDE a program body are skipped, so a
#     `# awk -v pat=...` documentation example (including this docstring)
#     is not mistaken for a live invocation.
assert_no_awk_dash_v_regex_pattern() {
    local description="$1"
    local file="$2"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        _contract_record "$description" "$file" "awk-dash-v-regex" "<file missing>"
        _contract_record_missing_auto "$file"
        return 0
    fi
    local output stderr_file stderr_output rc=0 line lineno ident
    if ! contract_assign_temp_file stderr_file "$description temporary stderr file must be creatable" "$file" "tempfile"; then
        return 0
    fi
    set +e
    output="$(__CONTRACT_AWK_DASHV_VNAME='(^|[^[:alnum:]_])-v[[:space:]]+([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*=' \
        awk '
        function reset_invocation() {
            delete vnames
            delete vname_line
            n_vnames = 0
            prog = ""
        }
        # NOTE: program bodies are accumulated VERBATIM — no awk `#` comment
        # or `"..."` string stripping. Stripping was tried and rejected:
        # blanking a `#`/`"` mis-fires when it sits inside a `/.../` regex
        # literal (e.g. `/^#/ { next } $0 ~ pat` or `gsub(/"/, "")  $0 ~ pat`),
        # which blanks the rest of that physical line and MISSES the real
        # `-v`-regex use after it — a fail-OPEN miss that defeats the whole
        # contract. Avoiding that mis-fire requires recognising regex literals
        # (the regex-vs-division ambiguity), i.e. a full awk lexer — exactly
        # the fragility this contract exists to stamp out. Accepted trade-off:
        # a `~` / `match(` / comma hiding inside a string or comment may yield
        # a fail-CLOSED false positive (rare; the remedy is ENVIRON, which is
        # correct for ANY value regardless) — see the out-of-scope note. The
        # safe direction (never fail open) is the design priority.
        # prog_open_quote: return the 1-based index of the program-opening
        # single quote in TEXT (the post-awk-token remainder), or 0 if none.
        # A `-v` value may be DOUBLE-quoted and contain an apostrophe (a
        # value like `it<apostrophe>s`); that apostrophe is NOT the program
        # open, so single quotes inside a double-quoted span are skipped
        # (honoring shell `\"`). Without this, `index(text, "\047")` landed
        # on the in-value apostrophe and desynced quote tracking, FAILING
        # OPEN (a real bad pattern slipped through). A SINGLE-quoted `-v`
        # value stays out of scope (documented below) — the repo
        # double-quotes its `-v` values.
        function prog_open_quote(text,    i, n, c, in_dq) {
            n = length(text)
            in_dq = 0
            i = 1
            while (i <= n) {
                c = substr(text, i, 1)
                if (in_dq) {
                    if (c == "\\") { i += 2; continue }
                    if (c == "\"") { in_dq = 0 }
                } else {
                    if (c == "\"") { in_dq = 1 }
                    else if (c == "\047") { return i }
                }
                i++
            }
            return 0
        }
        # call_arg_has_ident: for every call to FN( in PROG, parse balanced
        # parens, split top-level commas, and test whether the argument at
        # the EXACT 1-based index IDX matches the identifier regex. Only one
        # argument of each function is a regex operand, so we must test that
        # slot alone — testing "idx onward" would false-positive when the
        # identifier is the replacement/target/array slot:
        #   sub(/re/, REPL, TARGET)   — regex is arg 1 ONLY
        #   gsub(/re/, REPL, TARGET)  — regex is arg 1 ONLY
        #   match(STR, /re/, ARR)     — regex is arg 2 ONLY (ARR is the gawk
        #                               3-arg capture array, NOT a regex)
        #   split(STR, ARR, /re/, SEPS) — regex is arg 3 ONLY (SEPS is the
        #                               gawk 4-arg seps array, NOT a regex)
        function call_arg_has_ident(prog, fn, idx, re_word,    hay, callre, startpos, depth, i, c, argn, curarg, args) {
            hay = prog
            callre = "(^|[^A-Za-z0-9_])" fn "[[:space:]]*\\("
            while (match(hay, callre) > 0) {
                startpos = RSTART + RLENGTH
                depth = 1
                argn = 1
                curarg = ""
                i = startpos
                while (i <= length(hay) && depth > 0) {
                    c = substr(hay, i, 1)
                    if (c == "(") { depth++; curarg = curarg c }
                    else if (c == ")") { depth--; if (depth > 0) curarg = curarg c }
                    else if (c == "," && depth == 1) { args[argn] = curarg; argn++; curarg = "" }
                    else { curarg = curarg c }
                    i++
                }
                args[argn] = curarg
                # Test ONLY the regex-bearing slot. If this call has fewer
                # args than IDX (e.g. `sub(re, "x")` has no 3rd arg), the
                # slot is absent and this call cannot match at IDX.
                if (idx <= argn && args[idx] ~ re_word) { delete args; return 1 }
                delete args
                hay = substr(hay, startpos)
            }
            return 0
        }
        # regex_operand_region: given the program text AFTER a `~`/`!~`,
        # return just the regex operand. In awk, `~`/`!~` bind TIGHTER than
        # `&&`, `||`, and `?:`, and concatenation binds tighter than `~`, so
        # the operand is the first primary/concatenation only — it ends at
        # the first TOP-LEVEL (paren-depth 0) `&&`, `||`, `?`, `:`, `;`,
        # `{`, or `}`. Tracking paren depth keeps a `&&`/`||` inside a
        # parenthesised dynamic-regex group (`("a" x ")" )`) from cutting
        # early. A `)` seen at depth 0 closes an ENCLOSING group, so it also
        # ends the operand. Without this bound, the old "scan to the next
        # ;{}" logic over-scanned past `&&`/`||`/`?:` and false-flagged a
        # numeric/comparison use of the ident as a regex operand.
        function regex_operand_region(after,    i, n, c, c2, depth) {
            n = length(after)
            depth = 0
            i = 1
            while (i <= n) {
                c = substr(after, i, 1)
                if (c == "(") { depth++ }
                else if (c == ")") { if (depth == 0) break; depth-- }
                else if (depth == 0) {
                    if (c == ";" || c == "{" || c == "}" || c == "?" || c == ":") break
                    c2 = substr(after, i, 2)
                    if (c2 == "&&" || c2 == "||") break
                }
                i++
            }
            return substr(after, 1, i - 1)
        }
        # Does program body PROG use IDENT as a regex operand? PROG is the
        # verbatim program text (comments/strings are NOT stripped — see the
        # NOTE above), so a `~`/comma/paren inside a comment or string may
        # over-report (fail closed); that is the accepted trade vs. the
        # fail-open miss that stripping would cause on `/.../` literals.
        function ident_used_as_regex(prog, ident,    re_word, tmp, region) {
            re_word = "(^|[^A-Za-z0-9_])" ident "([^A-Za-z0-9_]|$)"
            # (1) RHS of ~ / !~ : the operand is the first concatenation
            #     after each (!)~, bounded by regex_operand_region. Newlines
            #     were folded to spaces during accumulation, so the operand
            #     is one contiguous region here.
            tmp = prog
            while (match(tmp, /[!]?~/) > 0) {
                region = regex_operand_region(substr(tmp, RSTART + RLENGTH))
                if (region ~ re_word) { return 1 }
                tmp = substr(tmp, RSTART + RLENGTH)
            }
            # (2) match(EXPR, IDENT...) — 2nd arg.
            if (call_arg_has_ident(prog, "match", 2, re_word)) return 1
            # (3) sub(IDENT...) / gsub(IDENT...) — 1st arg.
            if (call_arg_has_ident(prog, "sub", 1, re_word)) return 1
            if (call_arg_has_ident(prog, "gsub", 1, re_word)) return 1
            # (4) split(EXPR, arr, IDENT...) — 3rd arg.
            if (call_arg_has_ident(prog, "split", 3, re_word)) return 1
            return 0
        }
        function evaluate_invocation(    i) {
            for (i = 1; i <= n_vnames; i++) {
                if (ident_used_as_regex(prog, vnames[i])) {
                    printf "V%d:%s\n", vname_line[i], vnames[i]
                }
            }
        }
        # scan_remainder: scan TEXT (a physical line, or the tail of one
        # after a prior awk program closed) for awk invocations. Loops so a
        # SECOND awk piped on the same line is not dropped (m2). For each
        # awk token it captures the pre-quote flags and either: (a) opens a
        # single-line program and keeps scanning the tail, (b) opens a
        # multi-line program body (sets in_prog and returns), or (c) finds
        # no opening quote — meaning the flags continue on a following
        # backslash-continuation line — and enters the in_flags state
        # (sets in_flags and returns) so the next line(s) extend the flag
        # region (m3).
        function scan_remainder(text,    rest, qpos, flags, body_after, cpos) {
            while (match(text, awk_tok_re) > 0) {
                # Position just past the matched token (the trailing space
                # of the token is the last matched char; keep from there so
                # the awk command word itself is excluded from the flags).
                rest = substr(text, RSTART + RLENGTH - 1)
                awk_line = NR
                reset_invocation()
                qpos = prog_open_quote(rest)
                if (qpos == 0) {
                    # No program quote on this line. Either the flags
                    # (and program) continue on a backslash-continuation
                    # line, or the line is not actually an awk program
                    # invocation we can parse. If a continuation is in
                    # play, capture the flags so far and hand off to the
                    # in_flags accumulator.
                    if (text ~ /\\[[:space:]]*$/) {
                        flagbuf = rest
                        in_flags = 1
                        return
                    }
                    # No quote and no continuation: capture any -v on this
                    # line for completeness, but there is no program body
                    # to test, so nothing can be flagged. Stop scanning.
                    return
                }
                flags = substr(rest, 1, qpos - 1)
                capture_vnames(flags)
                if (n_vnames > 0) {
                    body_after = substr(rest, qpos + 1)
                    cpos = index(body_after, "\047")
                    if (cpos > 0) {
                        prog = substr(body_after, 1, cpos - 1)
                        evaluate_invocation()
                        reset_invocation()
                        # Continue scanning the tail after the closing
                        # quote for a further awk invocation on this line.
                        text = substr(body_after, cpos + 1)
                        continue
                    } else {
                        in_prog = 1
                        prog = body_after " "
                        return
                    }
                }
                # awk token with no -v flags: skip past its opening quote
                # to the body, then to its close, and keep scanning the
                # tail. We must not let an un-flagged single-quoted body
                # leak its contents into the next token scan.
                reset_invocation()
                body_after = substr(rest, qpos + 1)
                cpos = index(body_after, "\047")
                if (cpos > 0) {
                    text = substr(body_after, cpos + 1)
                    continue
                }
                # Un-flagged program body spans multiple lines; consume the
                # rest as a body we will not flag (no -v captured) until its
                # close. Track via in_prog with empty vnames so
                # evaluate_invocation is a no-op.
                in_prog = 1
                prog = body_after " "
                return
            }
        }
        # capture_vnames: extract every `-v IDENT=` from a flag-region
        # string and append the (deduped) identifiers to vnames[], all
        # attributed to the awk-token line (awk_line) — the actionable site
        # for an investigator. Shared by the same-line and the
        # backslash-continuation flag paths.
        function capture_vnames(flags,    tmpf, seg, id, j, seen_dup) {
            tmpf = flags
            while (match(tmpf, vname_re) > 0) {
                seg = substr(tmpf, RSTART, RLENGTH)
                if (match(seg, /[A-Za-z_][A-Za-z0-9_]*[[:space:]]*=$/) > 0) {
                    id = substr(seg, RSTART, RLENGTH)
                    sub(/[[:space:]]*=$/, "", id)
                    seen_dup = 0
                    for (j = 1; j <= n_vnames; j++) { if (vnames[j] == id) seen_dup = 1 }
                    if (!seen_dup) {
                        n_vnames++
                        vnames[n_vnames] = id
                        vname_line[n_vnames] = awk_line
                    }
                }
                tmpf = substr(tmpf, RSTART + RLENGTH)
            }
        }
        BEGIN {
            vname_re = ENVIRON["__CONTRACT_AWK_DASHV_VNAME"]
            # Broadened awk-command-word token. Matches a leading
            # boundary (start-of-line or a non-identifier char) so
            # `myawk`/`awkward` never trip, then `awk` itself OR the
            # gawk/mawk/nawk variants (gawk deterministically strips `-v`
            # backslash escapes regardless of which binary the `awk`
            # symlink points at, so the prefixed forms are the MOST
            # dangerous shape and must be caught) OR `busybox awk`, then a
            # trailing space separating the command word from its flags.
            awk_tok_re = "(^|[^A-Za-z0-9_])(awk|gawk|mawk|nawk|busybox[[:space:]]+awk)[[:space:]]"
            in_prog = 0
            in_flags = 0
            flagbuf = ""
            awk_line = 0
            reset_invocation()
        }
        { sub(/\r$/, ""); line = $0 }
        # While accumulating a multi-line program body, fold each line in
        # (newline → space) until the closing quote. On close, evaluate and
        # then continue scanning the REMAINDER of the physical line for a
        # further awk invocation (a second piped awk after the first
        # closes on the same line). Handled by falling through to the
        # scan loop below with `rest` set to the post-quote tail.
        in_prog == 1 {
            cpos = index(line, "\047")
            if (cpos == 0) { prog = prog line " "; next }
            prog = prog substr(line, 1, cpos - 1)
            evaluate_invocation()
            in_prog = 0
            reset_invocation()
            rest = substr(line, cpos + 1)
            scan_remainder(rest)
            next
        }
        # While accumulating a pre-quote flag region spread across
        # backslash-continuation lines (`awk \` then `-v pat=... \` then
        # `'\''...'\''`), keep appending until the opening program quote
        # appears. The scanner already joins continuations for the program
        # BODY; this extends the same joining to the flags that precede
        # the body so a `-v` on a continuation line is still captured (m3).
        in_flags == 1 {
            qpos = prog_open_quote(line)
            if (qpos > 0) {
                flagbuf = flagbuf " " substr(line, 1, qpos - 1)
            } else {
                flagbuf = flagbuf " " line
            }
            # A trailing backslash means the flag region continues again.
            if (qpos == 0 && line ~ /\\[[:space:]]*$/) {
                next
            }
            capture_vnames(flagbuf)
            in_flags = 0
            if (qpos == 0) {
                # No program quote yet and no continuation: malformed for
                # our purposes; abandon this invocation conservatively.
                reset_invocation()
                next
            }
            # Open the program body at the quote on THIS line.
            if (n_vnames > 0) {
                in_prog = 1
                body_after = substr(line, qpos + 1)
                cpos = index(body_after, "\047")
                if (cpos > 0) {
                    prog = substr(body_after, 1, cpos - 1)
                    evaluate_invocation()
                    in_prog = 0
                    reset_invocation()
                    scan_remainder(substr(body_after, cpos + 1))
                } else {
                    prog = body_after " "
                }
            } else {
                reset_invocation()
            }
            next
        }
        # Skip shell comment-only lines while OUTSIDE a program body so a
        # docstring illustrating the bad shape (e.g. a `# awk -v pat=...`
        # example in this very file) is never mistaken for a live awk
        # invocation. Comment lines cannot host an executable awk call.
        in_prog == 0 && line ~ /^[[:space:]]*#/ { next }
        { scan_remainder(line) }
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
        _contract_record "$description" "$file" "awk-error" \
            "awk-dash-v-regex scan (${diag})"
        return 0
    fi
    if [[ -z "$output" ]]; then
        return 0
    fi
    while IFS= read -r line; do
        # Each line is V<NR>:<ident>.
        local rest="${line#V}"
        lineno="${rest%%:*}"
        ident="${rest#*:}"
        _contract_record "$description" "$file" "awk-dash-v-regex" \
            "line ${lineno}: -v ${ident} is used as a regex operand; pass it via ENVIRON (gawk strips backslash escapes from -v)"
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
    if ! contract_assign_temp_file stderr_file "$description temporary stderr file must be creatable" "$file" "tempfile"; then
        return 2
    fi
    set +e
    grep -Eq -- "$pattern" <<< "$block" 2>"$stderr_file"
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

# assert_no_contract_helpers_in_command_substitution catches contract helper
# calls whose mutations would be lost because command substitutions, process
# substitutions, and explicit `( ... )` groups run in subshell contexts. It
# tracks nested depth lexically so an opener that does work on the same line
# (e.g. `out="$(cat <<EOF`) is still scanned after any heredoc body, and
# nested substitutions do not prematurely close the outer scan.
assert_no_contract_helpers_in_command_substitution() {
    local description="$1"
    local file="$2"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        _contract_record_missing_auto "$file"
        _contract_record "$description" "$file" "status" "missing"
        return 0
    fi

    local stderr_file output rc=0
    if ! contract_assign_temp_file stderr_file "$description temporary stderr file must be creatable" "$file" "tempfile"; then
        return 0
    fi
    output="$(awk '
        function strip_inline_comment(line,    out, i, c, prev, in_single, in_double) {
            out = ""
            in_single = 0
            in_double = 0
            prev = ""
            for (i = 1; i <= length(line); i++) {
                c = substr(line, i, 1)
                if (c == "'"'"'" && !in_double) {
                    in_single = !in_single
                } else if (c == "\"" && !in_single && prev != "\\") {
                    in_double = !in_double
                }
                if (c == "#" && !in_single && !in_double && (i == 1 || substr(line, i - 1, 1) ~ /[[:space:]]/)) {
                    break
                }
                out = out c
                prev = c
            }
            return out
        }
        function enqueue_heredoc(opener) {
            heredoc_tail++
            heredoc_strip_tabs_queue[heredoc_tail] = (substr(opener, 1, 3) == "<<-")
            sub(/^<<-?[[:space:]]*/, "", opener)
            heredoc_quoted_queue[heredoc_tail] = (opener ~ /["\047\\]/)
            gsub(/["\047\\]/, "", opener)
            heredoc_delim_queue[heredoc_tail] = opener
        }
        function activate_next_heredoc() {
            reset_heredoc_cmdsub_state()
            if (heredoc_head < heredoc_tail) {
                heredoc_head++
                heredoc_delim = heredoc_delim_queue[heredoc_head]
                heredoc_strip_tabs = heredoc_strip_tabs_queue[heredoc_head]
                heredoc_quoted = heredoc_quoted_queue[heredoc_head]
                delete heredoc_delim_queue[heredoc_head]
                delete heredoc_strip_tabs_queue[heredoc_head]
                delete heredoc_quoted_queue[heredoc_head]
                in_heredoc = 1
                return
            }
            in_heredoc = 0
            heredoc_delim = ""
            heredoc_strip_tabs = 0
            heredoc_quoted = 0
            heredoc_head = 0
            heredoc_tail = 0
        }
        function detect_heredoc_open(line,    rest, opener, original_tail) {
            original_tail = heredoc_tail
            rest = line
            while (match(rest, /<<-?[[:space:]]*[^[:space:];|&<>()]+/) != 0) {
                opener = substr(rest, RSTART, RLENGTH)
                enqueue_heredoc(opener)
                rest = substr(rest, RSTART + RLENGTH)
            }
            if (heredoc_tail > original_tail && in_heredoc == 0) {
                activate_next_heredoc()
            }
        }
        function closes_current_heredoc(line,    delim_line) {
            delim_line = line
            if (heredoc_strip_tabs == 1) {
                sub(/^	*/, "", delim_line)
            }
            if (delim_line == heredoc_delim) {
                activate_next_heredoc()
                return 1
            }
            return 0
        }
        function reset_inner_quote_state() {
            cmd_in_single = 0
            cmd_in_double = 0
            cmd_escaped = 0
            cmd_word = ""
            cmd_case_depth = 0
            in_arith = 0
            arith_depth = 0
        }
        function push_nested_scan(end_marker) {
            if (end_marker == "") {
                end_marker = ")"
            }
            if (cmdsub_depth == 0) {
                start = NR
            } else {
                quote_stack_single[cmdsub_depth] = cmd_in_single
                quote_stack_double[cmdsub_depth] = cmd_in_double
                quote_stack_escaped[cmdsub_depth] = cmd_escaped
                case_stack_depth[cmdsub_depth] = cmd_case_depth
                word_stack[cmdsub_depth] = cmd_word
            }
            cmdsub_depth++
            scan_end_stack[cmdsub_depth] = end_marker
            reset_inner_quote_state()
        }
        function pop_nested_scan() {
            delete scan_end_stack[cmdsub_depth]
            cmdsub_depth--
            if (cmdsub_depth == 0) {
                start = 0
                reset_inner_quote_state()
                return
            }
            cmd_in_single = quote_stack_single[cmdsub_depth]
            cmd_in_double = quote_stack_double[cmdsub_depth]
            cmd_escaped = quote_stack_escaped[cmdsub_depth]
            cmd_case_depth = case_stack_depth[cmdsub_depth]
            cmd_word = word_stack[cmdsub_depth]
            delete quote_stack_single[cmdsub_depth]
            delete quote_stack_double[cmdsub_depth]
            delete quote_stack_escaped[cmdsub_depth]
            delete case_stack_depth[cmdsub_depth]
            delete word_stack[cmdsub_depth]
            in_arith = 0
            arith_depth = 0
        }
        function clear_current_cmdsub_stack(    i) {
            for (i in scan_end_stack) delete scan_end_stack[i]
            for (i in quote_stack_single) delete quote_stack_single[i]
            for (i in quote_stack_double) delete quote_stack_double[i]
            for (i in quote_stack_escaped) delete quote_stack_escaped[i]
            for (i in case_stack_depth) delete case_stack_depth[i]
            for (i in word_stack) delete word_stack[i]
        }
        function clear_saved_outer_cmdsub_stack(    i) {
            for (i in outer_saved_scan_end_stack) delete outer_saved_scan_end_stack[i]
            for (i in outer_saved_quote_stack_single) delete outer_saved_quote_stack_single[i]
            for (i in outer_saved_quote_stack_double) delete outer_saved_quote_stack_double[i]
            for (i in outer_saved_quote_stack_escaped) delete outer_saved_quote_stack_escaped[i]
            for (i in outer_saved_case_stack_depth) delete outer_saved_case_stack_depth[i]
            for (i in outer_saved_word_stack) delete outer_saved_word_stack[i]
        }
        function clear_heredoc_cmdsub_stack(    i) {
            for (i in heredoc_scan_end_stack) delete heredoc_scan_end_stack[i]
            for (i in heredoc_scan_quote_stack_single) delete heredoc_scan_quote_stack_single[i]
            for (i in heredoc_scan_quote_stack_double) delete heredoc_scan_quote_stack_double[i]
            for (i in heredoc_scan_quote_stack_escaped) delete heredoc_scan_quote_stack_escaped[i]
            for (i in heredoc_scan_case_stack_depth) delete heredoc_scan_case_stack_depth[i]
            for (i in heredoc_scan_word_stack) delete heredoc_scan_word_stack[i]
        }
        function save_outer_cmdsub_state(    i) {
            outer_saved_cmdsub_depth = cmdsub_depth
            outer_saved_start = start
            outer_saved_cmd_in_single = cmd_in_single
            outer_saved_cmd_in_double = cmd_in_double
            outer_saved_cmd_escaped = cmd_escaped
            outer_saved_cmd_word = cmd_word
            outer_saved_cmd_case_depth = cmd_case_depth
            outer_saved_in_arith = in_arith
            outer_saved_arith_depth = arith_depth
            clear_saved_outer_cmdsub_stack()
            for (i in scan_end_stack) outer_saved_scan_end_stack[i] = scan_end_stack[i]
            for (i in quote_stack_single) outer_saved_quote_stack_single[i] = quote_stack_single[i]
            for (i in quote_stack_double) outer_saved_quote_stack_double[i] = quote_stack_double[i]
            for (i in quote_stack_escaped) outer_saved_quote_stack_escaped[i] = quote_stack_escaped[i]
            for (i in case_stack_depth) outer_saved_case_stack_depth[i] = case_stack_depth[i]
            for (i in word_stack) outer_saved_word_stack[i] = word_stack[i]
        }
        function restore_outer_cmdsub_state(    i) {
            cmdsub_depth = outer_saved_cmdsub_depth
            start = outer_saved_start
            cmd_in_single = outer_saved_cmd_in_single
            cmd_in_double = outer_saved_cmd_in_double
            cmd_escaped = outer_saved_cmd_escaped
            cmd_word = outer_saved_cmd_word
            cmd_case_depth = outer_saved_cmd_case_depth
            in_arith = outer_saved_in_arith
            arith_depth = outer_saved_arith_depth
            clear_current_cmdsub_stack()
            for (i in outer_saved_scan_end_stack) scan_end_stack[i] = outer_saved_scan_end_stack[i]
            for (i in outer_saved_quote_stack_single) quote_stack_single[i] = outer_saved_quote_stack_single[i]
            for (i in outer_saved_quote_stack_double) quote_stack_double[i] = outer_saved_quote_stack_double[i]
            for (i in outer_saved_quote_stack_escaped) quote_stack_escaped[i] = outer_saved_quote_stack_escaped[i]
            for (i in outer_saved_case_stack_depth) case_stack_depth[i] = outer_saved_case_stack_depth[i]
            for (i in outer_saved_word_stack) word_stack[i] = outer_saved_word_stack[i]
        }
        function load_heredoc_cmdsub_state(    i) {
            cmdsub_depth = heredoc_scan_cmdsub_depth
            start = heredoc_scan_start
            cmd_in_single = heredoc_scan_cmd_in_single
            cmd_in_double = heredoc_scan_cmd_in_double
            cmd_escaped = heredoc_scan_cmd_escaped
            cmd_word = heredoc_scan_cmd_word
            cmd_case_depth = heredoc_scan_cmd_case_depth
            in_arith = heredoc_scan_in_arith
            arith_depth = heredoc_scan_arith_depth
            clear_current_cmdsub_stack()
            for (i in heredoc_scan_end_stack) scan_end_stack[i] = heredoc_scan_end_stack[i]
            for (i in heredoc_scan_quote_stack_single) quote_stack_single[i] = heredoc_scan_quote_stack_single[i]
            for (i in heredoc_scan_quote_stack_double) quote_stack_double[i] = heredoc_scan_quote_stack_double[i]
            for (i in heredoc_scan_quote_stack_escaped) quote_stack_escaped[i] = heredoc_scan_quote_stack_escaped[i]
            for (i in heredoc_scan_case_stack_depth) case_stack_depth[i] = heredoc_scan_case_stack_depth[i]
            for (i in heredoc_scan_word_stack) word_stack[i] = heredoc_scan_word_stack[i]
        }
        function store_heredoc_cmdsub_state(    i) {
            heredoc_scan_cmdsub_depth = cmdsub_depth
            heredoc_scan_start = start
            heredoc_scan_cmd_in_single = cmd_in_single
            heredoc_scan_cmd_in_double = cmd_in_double
            heredoc_scan_cmd_escaped = cmd_escaped
            heredoc_scan_cmd_word = cmd_word
            heredoc_scan_cmd_case_depth = cmd_case_depth
            heredoc_scan_in_arith = in_arith
            heredoc_scan_arith_depth = arith_depth
            clear_heredoc_cmdsub_stack()
            for (i in scan_end_stack) heredoc_scan_end_stack[i] = scan_end_stack[i]
            for (i in quote_stack_single) heredoc_scan_quote_stack_single[i] = quote_stack_single[i]
            for (i in quote_stack_double) heredoc_scan_quote_stack_double[i] = quote_stack_double[i]
            for (i in quote_stack_escaped) heredoc_scan_quote_stack_escaped[i] = quote_stack_escaped[i]
            for (i in case_stack_depth) heredoc_scan_case_stack_depth[i] = case_stack_depth[i]
            for (i in word_stack) heredoc_scan_word_stack[i] = word_stack[i]
        }
        function reset_heredoc_cmdsub_state() {
            heredoc_scan_cmdsub_depth = 0
            heredoc_scan_start = 0
            heredoc_scan_cmd_in_single = 0
            heredoc_scan_cmd_in_double = 0
            heredoc_scan_cmd_escaped = 0
            heredoc_scan_cmd_word = ""
            heredoc_scan_cmd_case_depth = 0
            heredoc_scan_in_arith = 0
            heredoc_scan_arith_depth = 0
            clear_heredoc_cmdsub_stack()
        }
        function scan_heredoc_expansion_line(line, raw) {
            save_outer_cmdsub_state()
            load_heredoc_cmdsub_state()
            scan_cmdsub_line(line, raw, 1)
            store_heredoc_cmdsub_state()
            restore_outer_cmdsub_state()
        }
        function is_subshell_opener(prefix_sig, prefix_word) {
            return prefix_sig == "" || prefix_sig == ";" || prefix_sig == "|" || prefix_sig == "&" || prefix_sig == "!" || \
                prefix_sig == "{" || prefix_sig == "(" || \
                prefix_word == "if" || prefix_word == "elif" || prefix_word == "while" || prefix_word == "until" || \
                prefix_word == "then" || prefix_word == "else" || prefix_word == "do" || prefix_word == "time"
        }
        function reset_pipeline_state() {
            top_pipeline_active = 0
            top_helper_seen = 0
        }
        function is_failure_helper_call_tail(tail,    name, wrapper_pattern) {
            if (match(tail, helper_pattern) == 1) {
                return 1
            }
            for (name in contract_wrapper_names) {
                wrapper_pattern = "(^|[^[:alnum:]_])" name "([^[:alnum:]_]|$)"
                if (match(tail, wrapper_pattern) == 1) {
                    return 1
                }
            }
            return 0
        }
        function contains_base_failure_helper(line,    i) {
            for (i = 1; i <= length(line); i++) {
                if (match(substr(line, i), helper_pattern) == 1) {
                    return 1
                }
            }
            return 0
        }
        function contains_failure_helper(line,    i) {
            for (i = 1; i <= length(line); i++) {
                if (is_failure_helper_call_tail(substr(line, i))) {
                    return 1
                }
            }
            return 0
        }
        function propagate_contract_wrapper_names(    changed, name) {
            changed = 1
            while (changed == 1) {
                changed = 0
                for (name in pending_contract_wrapper_bodies) {
                    if (contains_failure_helper(pending_contract_wrapper_bodies[name])) {
                        contract_wrapper_names[name] = 1
                        delete pending_contract_wrapper_bodies[name]
                        changed = 1
                    }
                }
            }
        }
        function reset_wrapper_brace_quote_state() {
            wrapper_brace_in_single = 0
            wrapper_brace_in_double = 0
            wrapper_brace_escaped = 0
        }
        function brace_delta(line,    i, c, delta) {
            delta = 0
            for (i = 1; i <= length(line); i++) {
                c = substr(line, i, 1)
                if (wrapper_brace_escaped == 1) {
                    wrapper_brace_escaped = 0
                    continue
                }
                if (c == "\\" && !wrapper_brace_in_single) {
                    wrapper_brace_escaped = 1
                    continue
                }
                if (c == "\047" && !wrapper_brace_in_double) {
                    wrapper_brace_in_single = !wrapper_brace_in_single
                    continue
                }
                if (c == "\"" && !wrapper_brace_in_single) {
                    wrapper_brace_in_double = !wrapper_brace_in_double
                    continue
                }
                if (wrapper_brace_in_single || wrapper_brace_in_double) {
                    continue
                }
                if (c == "{") {
                    delta++
                } else if (c == "}") {
                    delta--
                }
            }
            return delta
        }
        function finish_contract_wrapper_definition() {
            if (wrapper_func_has_helper == 1 || contains_failure_helper(wrapper_func_body)) {
                contract_wrapper_names[wrapper_func_name] = 1
                propagate_contract_wrapper_names()
            } else if (wrapper_func_name != "") {
                pending_contract_wrapper_bodies[wrapper_func_name] = wrapper_func_body
            }
            wrapper_func_name = ""
            wrapper_func_depth = 0
            wrapper_func_has_helper = 0
            wrapper_pending_name = ""
            wrapper_func_body = ""
            reset_wrapper_brace_quote_state()
        }
        function extract_wrapper_function_name(def,    name) {
            name = def
            sub(/^[[:space:]]*function[[:space:]]+/, "", name)
            sub(/^[[:space:]]*/, "", name)
            sub(/[[:space:]]*\(\)[[:space:]]*(\{.*)?$/, "", name)
            sub(/[[:space:]]*\{.*$/, "", name)
            sub(/[[:space:]]+$/, "", name)
            return name
        }
        function start_contract_wrapper_definition(name, line) {
            wrapper_func_name = name
            reset_wrapper_brace_quote_state()
            wrapper_func_depth = brace_delta(line)
            wrapper_func_body = line
            wrapper_func_has_helper = contains_failure_helper(line)
            if (wrapper_func_depth <= 0) {
                finish_contract_wrapper_definition()
            }
        }
        function track_contract_wrapper_definition(line,    def, name) {
            if (wrapper_func_name != "") {
                wrapper_func_body = wrapper_func_body "\n" line
                if (contains_failure_helper(line)) {
                    wrapper_func_has_helper = 1
                }
                wrapper_func_depth += brace_delta(line)
                if (wrapper_func_depth <= 0) {
                    finish_contract_wrapper_definition()
                }
                return
            }
            if (wrapper_pending_name != "") {
                if (line ~ /^[[:space:]]*$/) {
                    return
                }
                if (match(line, /^[[:space:]]*\{/)) {
                    name = wrapper_pending_name
                    wrapper_pending_name = ""
                    start_contract_wrapper_definition(name, line)
                    return
                }
                wrapper_pending_name = ""
            }
            if (match(line, /^[[:space:]]*([[:alpha:]_][[:alnum:]_]*)[[:space:]]*\(\)[[:space:]]*\{/) != 0 ||                 match(line, /^[[:space:]]*function[[:space:]]+([[:alpha:]_][[:alnum:]_]*)[[:space:]]*(\(\))?[[:space:]]*\{/) != 0) {
                def = substr(line, RSTART, RLENGTH)
                start_contract_wrapper_definition(extract_wrapper_function_name(def), line)
                return
            }
            if (match(line, /^[[:space:]]*([[:alpha:]_][[:alnum:]_]*)[[:space:]]*\(\)[[:space:]]*$/) != 0 ||                 match(line, /^[[:space:]]*function[[:space:]]+([[:alpha:]_][[:alnum:]_]*)[[:space:]]*(\(\))?[[:space:]]*$/) != 0) {
                def = substr(line, RSTART, RLENGTH)
                wrapper_pending_name = extract_wrapper_function_name(def)
            }
        }
        function flush_cmd_word() {
            if (cmd_word == "case") {
                cmd_case_depth++
            } else if (cmd_word == "esac" && cmd_case_depth > 0) {
                cmd_case_depth--
            }
            cmd_word = ""
        }
        function remember_cmd_word(c) {
            if (c ~ /[[:alnum:]_]/) {
                cmd_word = cmd_word c
                return
            }
            if (cmd_word != "") {
                flush_cmd_word()
            }
        }
        function line_continues(line,    trimmed, i, slash_count) {
            trimmed = line
            sub(/[[:space:]]+$/, "", trimmed)
            slash_count = 0
            for (i = length(trimmed); i > 0 && substr(trimmed, i, 1) == "\\"; i--) {
                slash_count++
            }
            return slash_count % 2 == 1
        }
        function line_ends_with_pipeline_pipe(line,    trimmed, len) {
            trimmed = line
            sub(/[[:space:]]+$/, "", trimmed)
            len = length(trimmed)
            return len > 0 && substr(trimmed, len, 1) == "|" && substr(trimmed, len - 1, 2) != "||"
        }
        function process_top_word(word) {
            last_top_word = word
            if (word == "coproc") {
                coproc_pending = 1
            }
            if (word == "if" || word == "while" || word == "until" || word == "for" || word == "select" || word == "case") {
                compound_depth++
            } else if ((word == "fi" || word == "done" || word == "esac") && compound_depth > 0) {
                compound_depth--
                if (compound_depth == 0 && compound_helper_seen == 1) {
                    compound_pending_pipe = 1
                }
            }
        }
        function scan_cmdsub_line(line, raw, heredoc_mode,    i, c, two, three, tail, reported_line, line_sig, current_word, heredoc_escaped) {
            reported_line = 0
            line_sig = ""
            current_word = ""
            last_top_word = ""
            if (heredoc_mode != 1) {
                reset_pipeline_state()
                track_contract_wrapper_definition(line)
                if (continued_pipeline_active == 1) {
                    top_pipeline_active = 1
                }
                if (continued_helper_seen == 1) {
                    top_helper_seen = 1
                }
                continued_pipeline_active = 0
                continued_helper_seen = 0
            } else {
                heredoc_escaped = 0
            }
            for (i = 1; i <= length(line); i++) {
                c = substr(line, i, 1)
                if (cmdsub_depth == 0) {
                    if (heredoc_mode == 1) {
                        if (heredoc_escaped == 1) {
                            heredoc_escaped = 0
                            continue
                        }
                        if (c == "\\") {
                            heredoc_escaped = 1
                            continue
                        }
                        three = substr(line, i, 3)
                        if (three == "$((") {
                            i += 2
                            continue
                        }
                        two = substr(line, i, 2)
                        if (two == "$(") {
                            push_nested_scan(")")
                            i++
                            current_word = ""
                            continue
                        }
                        if (c == "`") {
                            push_nested_scan("`")
                            current_word = ""
                            continue
                        }
                        continue
                    }
                    if (outer_escaped == 1) {
                        outer_escaped = 0
                        continue
                    }
                    if (c == "\\" && !outer_in_single) {
                        outer_escaped = 1
                        continue
                    }
                    if (c == "\047" && !outer_in_double) {
                        outer_in_single = !outer_in_single
                        continue
                    }
                    if (c == "\"" && !outer_in_single) {
                        outer_in_double = !outer_in_double
                        continue
                    }
                    if (outer_in_single) {
                        continue
                    }
                    three = substr(line, i, 3)
                    if (three == "$((") {
                        i += 2
                        continue
                    }
                    two = substr(line, i, 2)
                    if (two == "$(") {
                        push_nested_scan(")")
                        i++
                        current_word = ""
                    }
                    if (c == "`") {
                        push_nested_scan("`")
                        current_word = ""
                        continue
                    }
                    if (two == "<(" || two == ">(") {
                        push_nested_scan(")")
                        i++
                        line_sig = "("
                        current_word = ""
                        continue
                    }
                    if (outer_in_double == 0 && c == "(" && is_subshell_opener(line_sig, (current_word != "" ? current_word : last_top_word))) {
                        push_nested_scan(")")
                        line_sig = "("
                        current_word = ""
                        continue
                    }
                    if (outer_in_double == 0 && c == "{" && (is_subshell_opener(line_sig, (current_word != "" ? current_word : last_top_word)) || coproc_pending == 1)) {
                        brace_group_depth++
                        line_sig = "{"
                        current_word = ""
                        continue
                    }
                    if (outer_in_double == 0 && c == "}" && brace_group_depth > 0) {
                        brace_group_depth--
                        if (brace_group_depth == 0 && brace_group_helper_seen == 1) {
                            brace_group_pending_pipe = 1
                        }
                        line_sig = "}"
                        current_word = ""
                        continue
                    }
                    if (brace_group_pending_pipe == 1 && c !~ /[[:space:]]/ && c != "|" && c != "&") {
                        brace_group_pending_pipe = 0
                        brace_group_helper_seen = 0
                    }
                    if (compound_pending_pipe == 1 && c !~ /[[:space:]]/ && c != "|" && c != "&") {
                        compound_pending_pipe = 0
                        compound_helper_seen = 0
                    }
                    if (outer_in_double == 0 && reported_line == 0) {
                        tail = substr(line, i)
                        if (is_failure_helper_call_tail(tail)) {
                            if (top_pipeline_active == 1 || coproc_pending == 1) {
                                printf "%d:%d:%s\n", NR, NR, raw
                                reported_line = 1
                            }
                            if (brace_group_depth > 0) {
                                brace_group_helper_seen = 1
                            }
                            if (compound_depth > 0) {
                                compound_helper_seen = 1
                            }
                            top_helper_seen = 1
                        }
                    }
                    if (outer_in_double == 0 && c == "&" && two != "&&" && substr(line, i - 1, 1) != "&" && substr(line, i - 1, 1) != ">" && substr(line, i + 1, 1) != ">") {
                        if ((top_helper_seen == 1 || brace_group_pending_pipe == 1 || compound_pending_pipe == 1) && reported_line == 0) {
                            printf "%d:%d:%s\n", NR, NR, raw
                            reported_line = 1
                        }
                        if (brace_group_depth == 0 && compound_depth == 0) {
                            reset_pipeline_state()
                            brace_group_pending_pipe = 0
                            brace_group_helper_seen = 0
                            compound_pending_pipe = 0
                            compound_helper_seen = 0
                        }
                        current_word = ""
                    } else if (outer_in_double == 0 && (c == ";" || c == "&")) {
                        if (brace_group_depth == 0 && compound_depth == 0) {
                            reset_pipeline_state()
                            brace_group_pending_pipe = 0
                            brace_group_helper_seen = 0
                            compound_pending_pipe = 0
                            compound_helper_seen = 0
                            coproc_pending = 0
                        }
                        current_word = ""
                    } else if (outer_in_double == 0 && c == "|" && two != "||" && substr(line, i - 1, 1) != "|") {
                        if ((top_helper_seen == 1 || brace_group_pending_pipe == 1 || compound_pending_pipe == 1) && reported_line == 0) {
                            printf "%d:%d:%s\n", NR, NR, raw
                            reported_line = 1
                        }
                        top_pipeline_active = 1
                        brace_group_pending_pipe = 0
                        brace_group_helper_seen = 0
                        compound_pending_pipe = 0
                        compound_helper_seen = 0
                        coproc_pending = 0
                        current_word = ""
                    } else if (outer_in_double == 0 && c ~ /[[:alnum:]_]/) {
                        current_word = current_word c
                    } else if (outer_in_double == 0 && c !~ /[[:space:]]/) {
                        if (current_word != "") {
                            process_top_word(current_word)
                        }
                        current_word = ""
                    } else if (outer_in_double == 0 && c ~ /[[:space:]]/) {
                        if (current_word != "") {
                            process_top_word(current_word)
                            current_word = ""
                        }
                    }
                    if (outer_in_double == 0 && c !~ /[[:space:]]/) {
                        line_sig = c
                    }
                    continue
                }
                if (in_arith == 1) {
                    if (cmd_escaped == 1) {
                        cmd_escaped = 0
                        continue
                    }
                    if (c == "\\") {
                        cmd_escaped = 1
                        continue
                    }
                    if (c == "(") {
                        arith_depth++
                    } else if (c == ")") {
                        arith_depth--
                        if (arith_depth <= 0) {
                            in_arith = 0
                            arith_depth = 0
                        }
                    }
                    continue
                }
                if (cmd_escaped == 1) {
                    cmd_escaped = 0
                    continue
                }
                if (c == "\\" && !cmd_in_single) {
                    cmd_escaped = 1
                    continue
                }
                if (c == "\047" && !cmd_in_double) {
                    cmd_in_single = !cmd_in_single
                    continue
                }
                if (c == "\"" && !cmd_in_single) {
                    cmd_in_double = !cmd_in_double
                    continue
                }
                if (cmd_in_single) {
                    continue
                }
                if (scan_end_stack[cmdsub_depth] == "`" && c == "`") {
                    pop_nested_scan()
                    continue
                }
                if (scan_end_stack[cmdsub_depth] != "`" && c == "`") {
                    push_nested_scan("`")
                    continue
                }
                if (cmd_in_double == 0 && reported_line == 0) {
                    tail = substr(line, i)
                    if (is_failure_helper_call_tail(tail)) {
                        printf "%d:%d:%s\n", start, NR, raw
                        reported_line = 1
                    }
                }
                remember_cmd_word(c)
                three = substr(line, i, 3)
                two = substr(line, i, 2)
                if (three == "$((") {
                    in_arith = 1
                    arith_depth = 2
                    i += 2
                    continue
                }
                if (two == "$(") {
                    push_nested_scan(")")
                    i++
                    continue
                }
                # Process substitutions nested inside a command substitution
                # also consume a closing `)`. Count them while inside a scan
                # so `>(...)` / `<(...)` cannot close the outer `$(` early.
                if (cmdsub_depth > 0 && (two == "<(" || two == ">(")) {
                    push_nested_scan(")")
                    i++
                    continue
                }
                if (cmdsub_depth > 0 && c == "(") {
                    push_nested_scan(")")
                    continue
                }
                if (scan_end_stack[cmdsub_depth] == "`") {
                    continue
                }
                if (c == ")" && cmdsub_depth > 0 && cmd_case_depth > 0) {
                    continue
                }
                if (c == ")" && cmdsub_depth > 0) {
                    pop_nested_scan()
                }
            }
            if (heredoc_mode != 1) {
                if (cmdsub_depth == 0 && outer_in_double == 0 && current_word != "") {
                    process_top_word(current_word)
                    current_word = ""
                }
                if ((line_continues(line) || line_ends_with_pipeline_pipe(line)) && top_pipeline_active == 1 && reported_line == 0) {
                    continued_pipeline_active = 1
                }
                if (line_continues(line) && top_helper_seen == 1 && reported_line == 0) {
                    continued_helper_seen = 1
                }
                if (reported_line == 1) {
                    continued_pipeline_active = 0
                    continued_helper_seen = 0
                    coproc_pending = 0
                }
                if (brace_group_depth == 0 && compound_depth == 0 && line_continues(line) == 0 && line_ends_with_pipeline_pipe(line) == 0) {
                    brace_group_pending_pipe = 0
                    brace_group_helper_seen = 0
                    compound_pending_pipe = 0
                    compound_helper_seen = 0
                    coproc_pending = 0
                }
            }
        }
        BEGIN {
            helper_pattern = "(^|[^[:alnum:]_])" \
                "(contract_init|contract_finish|contract_record_failure|contract_assert_file_exists|" \
                "contract_assign_temp_(file|dir)|contract_check_pattern_in_block|" \
                "assert_(pattern|fixed_string|absent_pattern|absent_fixed_string)_in_file|" \
                "assert_pattern_in_block|assert_guard_has_nonzero_exit|assert_line_followed_by_pattern|" \
                "assert_no_(consecutive_pipestatus_reads|path_clobbering|awk_dash_v_regex_pattern|contract_helpers_in_command_substitution|raw_mktemp_in_contract_script))" \
                "([^[:alnum:]_]|$)"
            in_heredoc = 0
            heredoc_delim = ""
            heredoc_strip_tabs = 0
            heredoc_quoted = 0
            heredoc_head = 0
            heredoc_tail = 0
            cmdsub_depth = 0
            start = 0
            outer_in_single = 0
            outer_in_double = 0
            outer_escaped = 0
            reset_inner_quote_state()
            reset_heredoc_cmdsub_state()
            in_arith = 0
            arith_depth = 0
            continued_pipeline_active = 0
            continued_helper_seen = 0
            brace_group_depth = 0
            brace_group_helper_seen = 0
            brace_group_pending_pipe = 0
            compound_depth = 0
            compound_helper_seen = 0
            compound_pending_pipe = 0
            coproc_pending = 0
            wrapper_func_name = ""
            wrapper_func_depth = 0
            wrapper_func_has_helper = 0
            reset_wrapper_brace_quote_state()
        }
        {
            raw = $0
            if (in_heredoc == 1) {
                if (closes_current_heredoc(raw)) {
                    next
                }
                if (heredoc_quoted == 0) {
                    scan_heredoc_expansion_line(raw, raw)
                }
                next
            }
            if (outer_in_single == 1 || outer_in_double == 1 || cmdsub_depth > 0 || wrapper_brace_in_single == 1 || wrapper_brace_in_double == 1) {
                line = raw
            } else {
                line = strip_inline_comment(raw)
            }
            scan_cmdsub_line(line, raw)
            detect_heredoc_open(line)
        }
    ' "$file" 2>"$stderr_file")" || rc=$?
    local stderr_output
    stderr_output="$(cat "$stderr_file")"
    rm -f "$stderr_file"
    if (( rc != 0 )); then
        local stderr_first_line="${stderr_output%%$'\n'*}"
        local diag="exit=${rc}"
        if [[ -n "$stderr_first_line" ]]; then
            diag="${diag} stderr=${stderr_first_line}"
        fi
        _contract_record "$description" "$file" "awk-error" "$diag"
        return 0
    fi
    if [[ -n "$output" ]]; then
        local first_line="${output%%$'\n'*}"
        _contract_record "$description" "$file" "contract-helper-subshell" "$first_line"
    fi
}

# assert_no_raw_mktemp_in_contract_script catches live raw `mktemp`
# allocations in scripts that source this contract library and initialize a
# contract suite. Those scripts should use contract_assign_temp_file/dir so
# low-TMPDIR or permission failures become structured contract diagnostics
# instead of abrupt `set -e` exits. Quoted heredoc bodies are fixture data;
# unquoted heredoc bodies are scanned only for command substitutions because
# bare words in the body are not executed by the enclosing script.
assert_no_raw_mktemp_in_contract_script() {
    local description="$1"
    local file="$2"
    if _contract_file_missing "$file"; then
        return 0
    fi
    if [[ ! -f "$file" ]]; then
        _contract_record_missing_auto "$file"
        _contract_record "$description" "$file" "status" "missing"
        return 0
    fi

    local stderr_file output rc=0
    if ! contract_assign_temp_file stderr_file "$description temporary stderr file must be creatable" "$file" "tempfile"; then
        return 0
    fi
    output="$(awk '
        function strip_inline_comment(line,    out, i, c, prev, in_single, in_double) {
            out = ""
            in_single = 0
            in_double = 0
            prev = ""
            for (i = 1; i <= length(line); i++) {
                c = substr(line, i, 1)
                if (c == "'"'"'" && !in_double) {
                    in_single = !in_single
                } else if (c == "\"" && !in_single && prev != "\\") {
                    in_double = !in_double
                }
                if (c == "#" && !in_single && !in_double && (i == 1 || substr(line, i - 1, 1) ~ /[[:space:]]/)) {
                    break
                }
                out = out c
                prev = c
            }
            return out
        }
        function enqueue_heredoc(opener) {
            heredoc_tail++
            heredoc_strip_tabs_queue[heredoc_tail] = (substr(opener, 1, 3) == "<<-")
            sub(/^<<-?[[:space:]]*/, "", opener)
            heredoc_quoted_queue[heredoc_tail] = (opener ~ /["\047\\]/)
            gsub(/["\047\\]/, "", opener)
            heredoc_delim_queue[heredoc_tail] = opener
        }
        function activate_next_heredoc() {
            reset_raw_scan_state()
            if (heredoc_head < heredoc_tail) {
                heredoc_head++
                heredoc_delim = heredoc_delim_queue[heredoc_head]
                heredoc_strip_tabs = heredoc_strip_tabs_queue[heredoc_head]
                heredoc_quoted = heredoc_quoted_queue[heredoc_head]
                delete heredoc_delim_queue[heredoc_head]
                delete heredoc_strip_tabs_queue[heredoc_head]
                delete heredoc_quoted_queue[heredoc_head]
                in_heredoc = 1
                return
            }
            in_heredoc = 0
            heredoc_delim = ""
            heredoc_strip_tabs = 0
            heredoc_quoted = 0
            heredoc_head = 0
            heredoc_tail = 0
        }
        function detect_heredoc_open(line,    rest, opener, original_tail) {
            original_tail = heredoc_tail
            rest = line
            while (match(rest, /<<-?[[:space:]]*[^[:space:];|&<>()]+/) != 0) {
                opener = substr(rest, RSTART, RLENGTH)
                enqueue_heredoc(opener)
                rest = substr(rest, RSTART + RLENGTH)
            }
            if (heredoc_tail > original_tail && in_heredoc == 0) {
                activate_next_heredoc()
            }
        }
        function closes_current_heredoc(line,    delim_line) {
            delim_line = line
            if (heredoc_strip_tabs == 1) {
                sub(/^	*/, "", delim_line)
            }
            if (delim_line == heredoc_delim) {
                activate_next_heredoc()
                return 1
            }
            return 0
        }
        function is_raw_mktemp_command_position(prefix_sig, prefix_word) {
            return prefix_sig == "" || prefix_sig == ";" || prefix_sig == "|" || prefix_sig == "&" || prefix_sig == "!" || \
                prefix_sig == "{" || prefix_sig == "(" || prefix_sig == ")" || \
                prefix_word == "if" || prefix_word == "elif" || prefix_word == "while" || prefix_word == "until" || \
                prefix_word == "then" || prefix_word == "else" || prefix_word == "do" || prefix_word == "time"
        }
        function reset_raw_command_state() {
            raw_line_sig = ""
            raw_current_word = ""
            raw_previous_word = ""
        }
        function process_raw_word(word) {
            if (word == "case") {
                raw_case_depth++
            } else if (word == "esac" && raw_case_depth > 0) {
                raw_case_depth--
            }
        }
        function remember_raw_command_word(c) {
            if (c ~ /[[:alnum:]_]/) {
                raw_current_word = raw_current_word c
                return
            }
            if (raw_current_word != "") {
                process_raw_word(raw_current_word)
                raw_previous_word = raw_current_word
                raw_current_word = ""
            }
            if (c == ";" || c == "|" || c == "&" || c == "!" || c == "(" || c == ")" || c == "{") {
                raw_line_sig = c
            } else if (c !~ /[[:space:]]/) {
                raw_line_sig = c
            }
        }
        function raw_tail_is_mktemp_command(tail) {
            return tail ~ /^([[:alpha:]_][[:alnum:]_]*=[^[:space:];|&()]+[[:space:]]+)*((command([[:space:]]+(--|-p))*|env([[:space:]]+(--|-i|-u[[:space:]]+[^[:space:];|&()]+|[[:alpha:]_][[:alnum:]_]*=[^[:space:];|&()]+))*)[[:space:]]+)?([^[:space:];|&()]+\/)?mktemp([[:space:]>;|&\)`]|$)/
        }
        function push_raw_cmdsub_scan(end_marker) {
            if (end_marker == "") {
                end_marker = ")"
            }
            if (raw_cmdsub_depth > 0) {
                raw_quote_single_stack[raw_cmdsub_depth] = raw_cmd_in_single
                raw_quote_double_stack[raw_cmdsub_depth] = raw_cmd_in_double
                raw_quote_escaped_stack[raw_cmdsub_depth] = raw_cmd_escaped
                raw_line_sig_stack[raw_cmdsub_depth] = raw_line_sig
                raw_current_word_stack[raw_cmdsub_depth] = raw_current_word
                raw_previous_word_stack[raw_cmdsub_depth] = raw_previous_word
                raw_case_depth_stack[raw_cmdsub_depth] = raw_case_depth
            }
            raw_cmdsub_depth++
            raw_end_stack[raw_cmdsub_depth] = end_marker
            raw_case_depth = 0
            raw_cmd_in_single = 0
            raw_cmd_in_double = 0
            raw_cmd_escaped = 0
            raw_case_depth = 0
            escaped_dollar = 0
            literal_paren_depth = 0
            reset_raw_command_state()
        }
        function pop_raw_cmdsub_scan() {
            delete raw_end_stack[raw_cmdsub_depth]
            raw_cmdsub_depth--
            if (raw_cmdsub_depth <= 0) {
                raw_cmdsub_depth = 0
                raw_cmd_in_single = 0
                raw_cmd_in_double = 0
                raw_cmd_escaped = 0
                raw_case_depth = 0
                reset_raw_command_state()
                return
            }
            raw_cmd_in_single = raw_quote_single_stack[raw_cmdsub_depth]
            raw_cmd_in_double = raw_quote_double_stack[raw_cmdsub_depth]
            raw_cmd_escaped = raw_quote_escaped_stack[raw_cmdsub_depth]
            raw_line_sig = raw_line_sig_stack[raw_cmdsub_depth]
            raw_current_word = raw_current_word_stack[raw_cmdsub_depth]
            raw_previous_word = raw_previous_word_stack[raw_cmdsub_depth]
            raw_case_depth = raw_case_depth_stack[raw_cmdsub_depth]
            delete raw_quote_single_stack[raw_cmdsub_depth]
            delete raw_quote_double_stack[raw_cmdsub_depth]
            delete raw_quote_escaped_stack[raw_cmdsub_depth]
            delete raw_line_sig_stack[raw_cmdsub_depth]
            delete raw_current_word_stack[raw_cmdsub_depth]
            delete raw_previous_word_stack[raw_cmdsub_depth]
            delete raw_case_depth_stack[raw_cmdsub_depth]
        }
        function reset_raw_scan_state() {
            raw_outer_in_single = 0
            raw_outer_in_double = 0
            raw_outer_escaped = 0
            raw_cmdsub_depth = 0
            raw_cmd_in_single = 0
            raw_cmd_in_double = 0
            raw_cmd_escaped = 0
            raw_case_depth = 0
            escaped_dollar = 0
            literal_paren_depth = 0
            reset_raw_command_state()
        }
        function has_raw_mktemp(line, scan_bare, heredoc_mode,    i, c, two, three, tail) {
            if (scan_bare == "") {
                scan_bare = 1
            }
            escaped_dollar = 0
            literal_paren_depth = 0
            if (raw_cmdsub_depth == 0) {
                raw_cmd_in_single = 0
                raw_cmd_in_double = 0
                raw_cmd_escaped = 0
                raw_case_depth = 0
                reset_raw_command_state()
            }
            for (i = 1; i <= length(line); i++) {
                c = substr(line, i, 1)
                tail = substr(line, i)
                two = substr(line, i, 2)
                three = substr(line, i, 3)
                if (literal_paren_depth > 0) {
                    if (c == "(") {
                        literal_paren_depth++
                    } else if (c == ")") {
                        literal_paren_depth--
                    }
                    continue
                }
                if (escaped_dollar == 1) {
                    escaped_dollar = 0
                    if (c == "(") {
                        literal_paren_depth = 1
                        continue
                    }
                }
                if (raw_cmdsub_depth == 0) {
                    if (raw_outer_escaped == 1) {
                        if (c == "$") {
                            escaped_dollar = 1
                        }
                        raw_outer_escaped = 0
                        continue
                    }
                    if (c == "\\" && (heredoc_mode == 1 || !raw_outer_in_single)) {
                        raw_outer_escaped = 1
                        continue
                    }
                    if (heredoc_mode != 1 && c == "\047" && !raw_outer_in_double) {
                        raw_outer_in_single = !raw_outer_in_single
                        continue
                    }
                    if (heredoc_mode != 1 && raw_outer_in_single) {
                        continue
                    }
                    if (c == "`") {
                        push_raw_cmdsub_scan("`")
                        continue
                    }
                    if (three == "$((") {
                        i += 2
                        continue
                    }
                    if (two == "$(") {
                        push_raw_cmdsub_scan(")")
                        i++
                        continue
                    }
                    if (heredoc_mode != 1 && c == "\"") {
                        raw_outer_in_double = !raw_outer_in_double
                        continue
                    }
                    if (scan_bare != 0 && !raw_outer_in_double && raw_current_word == "" && raw_tail_is_mktemp_command(tail) && is_raw_mktemp_command_position(raw_line_sig, raw_previous_word)) {
                        return 1
                    }
                    if (scan_bare != 0 && !raw_outer_in_double) {
                        remember_raw_command_word(c)
                    }
                    continue
                }
                if (raw_cmd_escaped == 1) {
                    if (c == "$") {
                        escaped_dollar = 1
                    }
                    raw_cmd_escaped = 0
                    continue
                }
                if (c == "\\" && !raw_cmd_in_single) {
                    raw_cmd_escaped = 1
                    continue
                }
                if (c == "\047" && !raw_cmd_in_double) {
                    raw_cmd_in_single = !raw_cmd_in_single
                    continue
                }
                if (c == "\"" && !raw_cmd_in_single) {
                    raw_cmd_in_double = !raw_cmd_in_double
                    continue
                }
                if (raw_cmd_in_single) {
                    continue
                }
                if (raw_end_stack[raw_cmdsub_depth] == "`" && c == "`") {
                    pop_raw_cmdsub_scan()
                    continue
                }
                if (raw_end_stack[raw_cmdsub_depth] != "`" && c == "`") {
                    push_raw_cmdsub_scan("`")
                    continue
                }
                if (three == "$((") {
                    i += 2
                    continue
                }
                if (two == "$(") {
                    push_raw_cmdsub_scan()
                    i++
                    continue
                }
                if (!raw_cmd_in_double && raw_current_word == "" && raw_tail_is_mktemp_command(tail) && is_raw_mktemp_command_position(raw_line_sig, raw_previous_word)) {
                    return 1
                }
                if (!raw_cmd_in_double) {
                    remember_raw_command_word(c)
                }
                if (!raw_cmd_in_double && c == "(") {
                    push_raw_cmdsub_scan(")")
                    continue
                }
                if (raw_end_stack[raw_cmdsub_depth] == "`") {
                    continue
                }
                if (!raw_cmd_in_double && c == ")" && raw_case_depth > 0) {
                    continue
                }
                if (!raw_cmd_in_double && c == ")") {
                    pop_raw_cmdsub_scan()
                }
            }
            return 0
        }
        BEGIN {
            sources_contract_lib = 0
            has_contract_init = 0
            in_heredoc = 0
            heredoc_delim = ""
            heredoc_strip_tabs = 0
            heredoc_quoted = 0
            heredoc_head = 0
            heredoc_tail = 0
            violation_count = 0
            reset_raw_scan_state()
        }
        {
            raw = $0
            if (in_heredoc == 1) {
                if (closes_current_heredoc(raw)) {
                    next
                }
                if (heredoc_quoted == 0 && has_raw_mktemp(raw, 0, 1)) {
                    violation_count++
                    violations[violation_count] = NR ":" raw
                }
                next
            }
            raw_preserve_line = (raw_outer_in_single == 1 || raw_outer_in_double == 1 || raw_cmdsub_depth > 0)
            if (raw_preserve_line) {
                line = raw
            } else {
                line = strip_inline_comment(raw)
                if (line ~ /(^|[[:space:];&|])(source|[.])[[:space:]].*contract-assertions\.sh/) {
                    sources_contract_lib = 1
                }
                if (line ~ /(^|[^[:alnum:]_])contract_init([^[:alnum:]_]|$)/) {
                    has_contract_init = 1
                }
                if (line ~ /contract-raw-mktemp-ok/) {
                    detect_heredoc_open(line)
                    next
                }
            }
            if (has_raw_mktemp(line, 1, 0)) {
                violation_count++
                violations[violation_count] = NR ":" raw
            }
            detect_heredoc_open(line)
        }
        END {
            if (sources_contract_lib == 0 || has_contract_init == 0) {
                exit 0
            }
            for (i = 1; i <= violation_count; i++) {
                print violations[i]
            }
        }
    ' "$file" 2>"$stderr_file")" || rc=$?
    local stderr_output
    stderr_output="$(cat "$stderr_file")"
    rm -f "$stderr_file"
    if (( rc != 0 )); then
        local stderr_first_line="${stderr_output%%$'\n'*}"
        local diag="exit=${rc}"
        if [[ -n "$stderr_first_line" ]]; then
            diag="${diag} stderr=${stderr_first_line}"
        fi
        _contract_record "$description" "$file" "awk-error" "$diag"
        return 0
    fi
    if [[ -n "$output" ]]; then
        local first_line="${output%%$'\n'*}"
        _contract_record "$description" "$file" "raw-mktemp" "$first_line"
    fi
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
