#!/usr/bin/env bash
set -euo pipefail

# Static check for the PowerShell array-unrolling bug class.
#
# Failure mode this guards against: PowerShell auto-unrolls a single-element
# collection returned by a function. A caller that does
#     $ids = Get-DescendantProcessIds -RootPid $p
#     if ($ids.Count -eq 0) { ... }
# works for 0 and 2+ descendants but throws
#     The property 'Count' cannot be found on this object.
# when there is exactly one descendant (because $ids is now an [int] scalar,
# not a [int[]] array) — the dev.ps1:553 failure on Windows ARM64.
#
# DESIGN DECISION (do not "add the other defense"):
# Only ONE defense is enforced — Rule A, the caller-wrap @( ). The
# alternative defense (comma-prefix the callee return: `return ,$x.ToArray()`)
# is individually safe, but combining BOTH at the same call/return pair
# DOUBLE-WRAPS the array: the comma-prefixed callee return is itself a
# 1-element wrapper around the real array, and the caller's @( ) wrap then
# treats THAT wrapper as a scalar and rewraps it. Result: `$x.Count == 1`
# even when the inner array is empty, breaking every `.Count -eq 0` early
# exit. The @( ) wrap at every call site is the load-bearing defense; the
# comma-prefix idiom in the callee, while individually safe, double-wraps
# when combined with @( ) at the caller — pick one.
#
# Pure-bash implementation (no pwsh required) so the test runs in the same
# `bash scripts/*.test.sh` lane the rest of the contract suite uses.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$REPO_ROOT"

ps1_trim_var() {
    local -n _value_ref="$1"
    _value_ref="${_value_ref#"${_value_ref%%[![:space:]]*}"}"
    _value_ref="${_value_ref%"${_value_ref##*[![:space:]]}"}"
}

ps1_collect_function_ranges() {
    local -n _lines_ref="$1"
    local -n _code_ref="$2"
    local -n _names_ref="$3"
    local -n _starts_ref="$4"
    local -n _ends_ref="$5"
    local -n _depths_ref="$6"

    _names_ref=()
    _starts_ref=()
    _ends_ref=()
    _depths_ref=()

    local active_indices=()
    local active_depths=()
    local active_opened=()
    local brace_depth=0
    local nl=${#_lines_ref[@]}
    local i code code_without_open code_without_close name idx open_count close_count active_pos

    for ((i = 0; i < nl; i++)); do
        code=${_code_ref[$i]}

        if [[ "$code" =~ ^[[:space:]]*function[[:space:]]+([A-Z][A-Za-z0-9-]+)([[:space:]]|\(|\{|$) ]]; then
            name=${BASH_REMATCH[1]}
            idx=${#_names_ref[@]}
            _names_ref+=("$name")
            _starts_ref+=("$((i + 1))")
            _ends_ref+=("0")
            _depths_ref+=("$brace_depth")
            active_indices+=("$idx")
            active_depths+=("$brace_depth")
            active_opened+=("0")
        fi

        code_without_open=${code//\{/}
        code_without_close=${code//\}/}
        open_count=$((${#code} - ${#code_without_open}))
        close_count=$((${#code} - ${#code_without_close}))
        if (( open_count > 0 )); then
            for active_pos in "${!active_indices[@]}"; do
                if [[ "${active_opened[$active_pos]}" == "0" ]]; then
                    active_opened[active_pos]=1
                fi
            done
        fi

        brace_depth=$((brace_depth + open_count - close_count))
        if (( brace_depth < 0 )); then
            brace_depth=0
        fi

        for ((active_pos = ${#active_indices[@]} - 1; active_pos >= 0; active_pos--)); do
            if [[ "${active_opened[$active_pos]}" == "1" && $brace_depth -le ${active_depths[$active_pos]} ]]; then
                idx=${active_indices[$active_pos]}
                _ends_ref[idx]=$((i + 1))
                unset 'active_indices[active_pos]'
                unset 'active_depths[active_pos]'
                unset 'active_opened[active_pos]'
            fi
        done
        active_indices=("${active_indices[@]}")
        active_depths=("${active_depths[@]}")
        active_opened=("${active_opened[@]}")
    done

    for active_pos in "${!active_indices[@]}"; do
        idx=${active_indices[$active_pos]}
        _ends_ref[idx]=$nl
    done
}

ps1_line_inside_range() {
    local line_no="$1"
    local start="$2"
    local end="$3"

    [[ "$line_no" -ge "$start" && "$line_no" -le "$end" ]]
}

ps1_line_in_nested_function() {
    local line_no="$1"
    local owner_idx="$2"
    shift 2
    # shellcheck disable=SC2178 # namerefs intentionally alias array parameters.
    local -n _starts_ref="$1"
    # shellcheck disable=SC2178 # namerefs intentionally alias array parameters.
    local -n _ends_ref="$2"
    # shellcheck disable=SC2178 # namerefs intentionally alias array parameters.
    local -n _depths_ref="$3"

    local idx
    for idx in "${!_starts_ref[@]}"; do
        if [[ "$idx" == "$owner_idx" ]]; then
            continue
        fi
        if (( _depths_ref[idx] > _depths_ref[owner_idx] )) &&
            ps1_line_inside_range "$line_no" "${_starts_ref[$idx]}" "${_ends_ref[$idx]}"; then
            return 0
        fi
    done

    return 1
}

ps1_scope_end_for_line() {
    local line_no="$1"
    shift
    # shellcheck disable=SC2178 # namerefs intentionally alias array parameters.
    local -n _starts_ref="$1"
    # shellcheck disable=SC2178 # namerefs intentionally alias array parameters.
    local -n _ends_ref="$2"

    local idx
    local best_end=0
    for idx in "${!_starts_ref[@]}"; do
        if ps1_line_inside_range "$line_no" "${_starts_ref[$idx]}" "${_ends_ref[$idx]}"; then
            if (( best_end == 0 || _ends_ref[idx] < best_end )); then
                best_end=${_ends_ref[$idx]}
            fi
        fi
    done

    if (( best_end == 0 )); then
        best_end="$3"
    fi
    printf '%s\n' "$best_end"
}

ps1_expr_starts_with_collection_func() {
    local expr="$1"
    local collection_alt="$2"

    if [[ -n "$collection_alt" && "$expr" =~ ^[[:space:]]*\(?[[:space:]]*($collection_alt)([[:space:]]|\(|$) ]]; then
        printf '%s\n' "${BASH_REMATCH[1]}"
        return 0
    fi

    return 1
}

ps1_assignment_from_collection_func() {
    local statement="$1"
    local collection_alt="$2"

    [[ -n "$collection_alt" && "$statement" =~ ^[[:space:]]*\$([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*=[[:space:]]*($collection_alt)([[:space:]]|\(|$) ]]
}

ps1_assignment_wraps_collection_func() {
    local statement="$1"
    local collection_alt="$2"

    [[ -n "$collection_alt" && "$statement" =~ ^[[:space:]]*\$([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*=[[:space:]]*@\([[:space:]]*($collection_alt)([[:space:]]|\(|\)|$) ]]
}

# Collection-returning PowerShell helpers are detected from local collection
# shapes instead of from caller `.Length` usage. That keeps scalar helpers such
# as string readers free to use `.Length` while preserving the guardrail for
# array-returning call sites.
record_ps1_array_unrolling_violations() {
    local path="$1"
    shift

    local lines=("$@")
    local scan_lines=()
    local nl=${#lines[@]}
    if (( nl == 0 )); then
        return 0
    fi

    local i
    for ((i = 0; i < nl; i++)); do
        scan_lines+=("${lines[$i]%%#*}")
    done

    local func_names=()
    local func_start_lines=()
    local func_end_lines=()
    # shellcheck disable=SC2034 # populated through nameref and read by helpers.
    local func_depths=()

    ps1_collect_function_ranges lines scan_lines func_names func_start_lines func_end_lines func_depths
    if (( ${#func_names[@]} > 0 )); then
        :
    else
        return 0
    fi

    local collection_funcs=()
    local collection_evidence=()
    local changed=1
    local idx start end line_no stripped fn existing evidence_index evidence collection_alt
    local collection_vars=()
    local collection_var_evidence=()
    local statement trimmed expr matched_helper var

    # The unrolling bug only applies to functions that may emit collections.
    # Detect common local collection shapes first, then propagate that evidence
    # through wrappers that return an already-known collection helper.
    while (( changed )); do
        changed=0
        collection_alt=""
        if (( ${#collection_funcs[@]} > 0 )); then
            collection_alt=$(IFS='|'; echo "${collection_funcs[*]}")
        fi

        for idx in "${!func_names[@]}"; do
            fn=${func_names[$idx]}
            existing=0
            for evidence_index in "${!collection_funcs[@]}"; do
                if [[ "${collection_funcs[$evidence_index]}" == "$fn" ]]; then
                    existing=1
                    break
                fi
            done
            if (( existing )); then
                continue
            fi

            start=${func_start_lines[$idx]}
            end=${func_end_lines[$idx]}
            collection_vars=()
            collection_var_evidence=()
            for ((line_no = start; line_no <= end; line_no++)); do
                if ps1_line_in_nested_function "$line_no" "$idx" func_start_lines func_end_lines func_depths; then
                    continue
                fi

                stripped=${scan_lines[$((line_no - 1))]}
                evidence=""

                IFS=';' read -r -a statements <<<"$stripped"
                for statement in "${statements[@]}"; do
                    trimmed=$statement
                    ps1_trim_var trimmed
                    if ps1_assignment_wraps_collection_func "$trimmed" "$collection_alt"; then
                        collection_vars+=("${BASH_REMATCH[1]}")
                        collection_var_evidence+=("$path:$line_no wraps collection helper ${BASH_REMATCH[2]}")
                    elif [[ "$trimmed" =~ ^\$([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*=[[:space:]]*@\( ]]; then
                        collection_vars+=("${BASH_REMATCH[1]}")
                        collection_var_evidence+=("$path:$line_no assigns array subexpression")
                    elif [[ "$trimmed" =~ ^\[[^]]*\[[[:space:]]*\][^]]*\][[:space:]]*\$([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*= ]]; then
                        collection_vars+=("${BASH_REMATCH[1]}")
                        collection_var_evidence+=("$path:$line_no assigns typed array variable")
                    elif [[ "$trimmed" =~ ^\$([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*=[[:space:]]*\[System\.Collections\. ]]; then
                        collection_vars+=("${BASH_REMATCH[1]}")
                        collection_var_evidence+=("$path:$line_no assigns System.Collections value")
                    elif ps1_assignment_from_collection_func "$trimmed" "$collection_alt"; then
                        collection_vars+=("${BASH_REMATCH[1]}")
                        collection_var_evidence+=("$path:$line_no assigns collection helper ${BASH_REMATCH[2]}")
                    fi
                done

                if [[ "$stripped" =~ ^[[:space:]]*return[[:space:]]+(.+) ]]; then
                    expr=${BASH_REMATCH[1]}
                else
                    expr=$stripped
                    if [[ "$expr" =~ ^[[:space:]]*\$[A-Za-z_][A-Za-z0-9_]*[[:space:]]*= ]] ||
                        [[ "$expr" =~ ^[[:space:]]*\[[^]]*\[[[:space:]]*\][^]]*\][[:space:]]*\$[A-Za-z_][A-Za-z0-9_]*[[:space:]]*= ]]; then
                        expr=""
                    fi
                fi

                ps1_trim_var expr
                if [[ -z "$expr" ]]; then
                    continue
                fi

                if [[ "$expr" =~ \.ToArray[[:space:]]*\( ]]; then
                    evidence="$path:$line_no returns .ToArray()"
                elif [[ "$expr" =~ ^@\([[:space:]]* ]]; then
                    evidence="$path:$line_no returns array subexpression"
                elif [[ "$expr" =~ ^\[[^]]*\[[[:space:]]*\][^]]*\] ]]; then
                    evidence="$path:$line_no returns typed array expression"
                elif matched_helper=$(ps1_expr_starts_with_collection_func "$expr" "$collection_alt"); then
                    evidence="$path:$line_no returns collection helper $matched_helper"
                else
                    for evidence_index in "${!collection_vars[@]}"; do
                        var=${collection_vars[$evidence_index]}
                        if [[ "$expr" =~ ^\$${var}([[:space:]]|$|\)|\||\[) ]]; then
                            evidence="$path:$line_no returns collection variable \$$var (${collection_var_evidence[$evidence_index]})"
                            break
                        fi
                    done
                fi

                if [[ -n "$evidence" ]]; then
                    collection_funcs+=("$fn")
                    collection_evidence+=("$evidence")
                    changed=1
                    break
                fi
            done
        done
    done

    if (( ${#collection_funcs[@]} == 0 )); then
        return 0
    fi

    # Join the names into an ERE alternation. Hyphens are safe in EREs.
    collection_alt=$(IFS='|'; echo "${collection_funcs[*]}")

    # Per-line scan for unrolling-vulnerable assignment sites.
    # Pattern: `$var = FuncName(...)` OR `$var = FuncName -Param` OR
    # `$var = FuncName` (no @( wrap, no leading $(... )).
    local hit forward_stripped access scope_end
    for ((i = 0; i < nl; i++)); do
        line_no=$((i + 1))
        stripped=${scan_lines[$i]}

        IFS=';' read -r -a statements <<<"$stripped"
        for statement in "${statements[@]}"; do
            trimmed=$statement
            ps1_trim_var trimmed

            if ps1_assignment_wraps_collection_func "$trimmed" "$collection_alt"; then
                continue
            fi

            # Match `$var = CollectionFunc ...` (no leading $( ).
            if ! ps1_assignment_from_collection_func "$trimmed" "$collection_alt"; then
                continue
            fi

            var="${BASH_REMATCH[1]}"
            fn="${BASH_REMATCH[2]}"
            scope_end=$(ps1_scope_end_for_line "$line_no" func_start_lines func_end_lines "$nl")

            # Look ahead up to 20 non-comment lines, stop at blank /
            # `function` keyword.
            hit=""
            access=""
            for ((j = i + 1; j < nl && j < i + 21 && j + 1 <= scope_end; j++)); do
                forward_stripped=${scan_lines[$j]}

                # End-of-window markers.
                if [[ -z "${forward_stripped//[[:space:]]/}" ]]; then
                    break
                fi
                if [[ "$forward_stripped" =~ ^[[:space:]]*function[[:space:]]+ ]]; then
                    break
                fi

                # Check for .Count / .Length / [N] access on $var. `.Length`
                # is still relevant for collection-returning helpers, but
                # scalar-returning helpers are filtered out before this point.
                if [[ "$forward_stripped" =~ \$${var}\.Count ]]; then
                    access=".Count"
                elif [[ "$forward_stripped" =~ \$${var}\.Length ]]; then
                    access=".Length"
                elif [[ "$forward_stripped" =~ \$${var}\[[0-9]+\] ]]; then
                    access="[N]"
                fi

                if [[ -n "$access" ]]; then
                    hit=$((j + 1))
                    break
                fi
            done

            if [[ -z "$hit" ]]; then
                continue
            fi

            evidence="collection evidence unavailable"
            for evidence_index in "${!collection_funcs[@]}"; do
                if [[ "${collection_funcs[$evidence_index]}" == "$fn" ]]; then
                    evidence=${collection_evidence[$evidence_index]}
                    break
                fi
            done

            contract_record_failure \
                "PowerShell array-unrolling risk: \$$var = $fn(...) at $path:$line_no is consumed via $access at $path:$hit without @( ) wrap; $fn is collection-returning ($evidence); wrap with: \$$var = @($fn ...)" \
                "$path" \
                "array-unrolling" \
                "line $line_no -> line $hit (var=\$$var fn=$fn access=$access evidence=$evidence)"
        done
    done
}

write_ps1_array_unrolling_selftest_fixture() {
    local name="$1"
    local path="$2"

    case "$name" in
        flags_toarray_count)
            cat >"$path" <<'EOF'
function Get-Ids {
    $ids = [System.Collections.Generic.List[int]]::new()
    return $ids.ToArray()
}

$ids = Get-Ids
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        flags_delegated_toarray_length)
            cat >"$path" <<'EOF'
function Get-InnerIds {
    $ids = [System.Collections.Generic.List[int]]::new()
    return $ids.ToArray()
}

function Get-OuterIds {
    return Get-InnerIds
}

$ids = Get-OuterIds
if ($ids.Length -eq 0) {
    return
}
EOF
            ;;
        flags_index_access)
            cat >"$path" <<'EOF'
function Get-Ids {
    $ids = [System.Collections.Generic.List[int]]::new()
    return $ids.ToArray()
}

$ids = Get-Ids
$first = $ids[0]
EOF
            ;;
        flags_parameterized_function)
            cat >"$path" <<'EOF'
function Get-Ids([int]$RootPid) {
    $ids = [System.Collections.Generic.List[int]]::new()
    return $ids.ToArray()
}

$ids = Get-Ids -RootPid 123
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        flags_return_array_variable)
            cat >"$path" <<'EOF'
function Get-Ids {
    $ids = @()
    $ids += 42
    return $ids
}

$ids = Get-Ids
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        flags_implicit_array_subexpression)
            cat >"$path" <<'EOF'
function Get-Ids {
    @(1, 2, 3)
}

$ids = Get-Ids
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        flags_variable_assigned_from_wrapped_helper)
            cat >"$path" <<'EOF'
function Get-InnerIds {
    return @(1, 2, 3)
}

function Get-OuterIds {
    $ids = @(Get-InnerIds)
    return $ids
}

$ids = Get-OuterIds
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        flags_typed_array_return)
            cat >"$path" <<'EOF'
function Get-Ids {
    return [int[]]@(1, 2, 3)
}

$ids = Get-Ids
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        flags_typed_array_variable)
            cat >"$path" <<'EOF'
function Get-Ids {
    [int[]]$ids = @(1, 2, 3)
    return $ids
}

$ids = Get-Ids
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        flags_array_argument_not_exempt)
            cat >"$path" <<'EOF'
function Get-Ids {
    $ids = [System.Collections.Generic.List[int]]::new()
    return $ids.ToArray()
}

$ids = Get-Ids -Values @(1, 2, 3)
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        flags_same_line_unrelated_array_not_exempt)
            cat >"$path" <<'EOF'
function Get-Ids {
    $ids = [System.Collections.Generic.List[int]]::new()
    return $ids.ToArray()
}

$other = @(); $ids = Get-Ids
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        allows_scalar_string_length)
            cat >"$path" <<'EOF'
function Read-Value {
    return [string]'abc'
}

$value = Read-Value
if ($value.Length -eq 0) {
    return
}
EOF
            ;;
        allows_scalar_string_variable_length)
            cat >"$path" <<'EOF'
function Read-Value {
    $value = [string]'abc'
    return $value
}

$value = Read-Value
if ($value.Length -eq 0) {
    return
}
EOF
            ;;
        allows_caller_wrapped_collection)
            cat >"$path" <<'EOF'
function Get-Ids {
    $ids = [System.Collections.Generic.List[int]]::new()
    return $ids.ToArray()
}

$ids = @(Get-Ids)
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        allows_wrapped_collection_with_array_argument)
            cat >"$path" <<'EOF'
function Get-Ids {
    $ids = [System.Collections.Generic.List[int]]::new()
    return $ids.ToArray()
}

$ids = @(Get-Ids -Values @(1, 2, 3))
if ($ids.Count -eq 0) {
    return
}
EOF
            ;;
        allows_nested_collection_does_not_classify_parent)
            cat >"$path" <<'EOF'
function Read-OuterValue {
    function Get-InnerIds {
        $ids = [System.Collections.Generic.List[int]]::new()
        return $ids.ToArray()
    }

    return [string]'abc'
}

$value = Read-OuterValue
if ($value.Length -eq 0) {
    return
}
EOF
            ;;
        allows_nested_function_does_not_inherit_parent_collection)
            cat >"$path" <<'EOF'
function Get-OuterIds {
    function Read-InnerValue {
        return [string]'abc'
    }

    $ids = [System.Collections.Generic.List[int]]::new()
    return $ids.ToArray()
}

$value = Read-InnerValue
if ($value.Length -eq 0) {
    return
}
EOF
            ;;
        *)
            echo "unknown PowerShell array-unrolling self-test fixture: $name" >&2
            return 1
            ;;
    esac
}

run_ps1_array_unrolling_scanner_selftests() {
    local tmpdir
    if ! contract_assign_temp_dir \
        tmpdir \
        "PowerShell array-unrolling scanner self-test temp dir must be creatable" \
        "$0" \
        "tempdir"; then
        contract_finish
    fi

    local cases=(
        "flags_toarray_count:1:.Count"
        "flags_delegated_toarray_length:1:returns collection helper Get-InnerIds"
        "flags_index_access:1:access=[N]"
        "flags_parameterized_function:1:line 6 -> line 7"
        "flags_return_array_variable:1:returns collection variable"
        "flags_implicit_array_subexpression:1:returns array subexpression"
        "flags_variable_assigned_from_wrapped_helper:1:returns collection variable"
        "flags_typed_array_return:1:returns typed array expression"
        "flags_typed_array_variable:1:assigns typed array variable"
        "flags_array_argument_not_exempt:1:line 6 -> line 7"
        "flags_same_line_unrelated_array_not_exempt:1:line 6 -> line 7"
        "allows_scalar_string_length:0:"
        "allows_scalar_string_variable_length:0:"
        "allows_caller_wrapped_collection:0:"
        "allows_wrapped_collection_with_array_argument:0:"
        "allows_nested_collection_does_not_classify_parent:0:"
        "allows_nested_function_does_not_inherit_parent_collection:0:"
    )
    local failures=()
    local spec name expected needle path actual joined_failures
    local fixture_lines=()

    for spec in "${cases[@]}"; do
        IFS=':' read -r name expected needle <<<"$spec"
        path="$tmpdir/$name.ps1"
        write_ps1_array_unrolling_selftest_fixture "$name" "$path"

        contract_init "PowerShell array-unrolling scanner self-test: $name"
        mapfile -t fixture_lines <"$path"
        record_ps1_array_unrolling_violations "$path" "${fixture_lines[@]}"
        actual=${#CONTRACT_FAILURES[@]}
        joined_failures="${CONTRACT_FAILURES[*]:-}"

        if [[ "$actual" != "$expected" ]]; then
            failures+=("- $name expected $expected violation(s), got $actual
    failures: ${joined_failures:-<none>}")
            continue
        fi
        if (( expected > 0 )) && [[ "$joined_failures" != *"$needle"* ]]; then
            failures+=("- $name expected diagnostic to include '$needle'
    failures: ${joined_failures:-<none>}")
        fi
    done

    rm -rf "$tmpdir"

    if (( ${#failures[@]} > 0 )); then
        {
            echo "Violations for PowerShell array-unrolling scanner self-tests (${#failures[@]}):"
            local failure
            for failure in "${failures[@]}"; do
                echo "$failure"
            done
            echo "FAIL: PowerShell array-unrolling scanner self-tests (${#failures[@]} violations)"
        } >&2
        exit 1
    fi

    echo "PASS: PowerShell array-unrolling scanner self-tests (${#cases[@]} cases)"
}

run_ps1_array_unrolling_scanner_selftests
contract_init "PowerShell array-unrolling contracts"

# Iterate every tracked .ps1, scanned via INDEX bytes to stay autocrlf-immune.
while IFS= read -r path; do
    [[ -z "$path" ]] && continue

    # Materialize the file's index bytes once, LF-normalized, into an
    # in-memory array. Avoids reading + writing the same tempfile in one
    # pipeline (SC2094) and keeps the per-line scan O(1) per index.
    mapfile -t lines < <(git show ":$path" 2>/dev/null || true)
    record_ps1_array_unrolling_violations "$path" "${lines[@]}"
done < <(git ls-files '*.ps1')

contract_finish
