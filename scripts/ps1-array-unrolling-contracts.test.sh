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

contract_init "PowerShell array-unrolling contracts"

# Collect user-defined function names per file. We restrict to the
# PowerShell PascalCase-with-hyphens convention (`Verb-Noun`) so the noisy
# helper namespace does not catch built-ins like `function:Get-Item`.
# Iterate every tracked .ps1, scanned via INDEX bytes to stay autocrlf-
# immune.
while IFS= read -r path; do
    [[ -z "$path" ]] && continue

    # Materialize the file's index bytes once, LF-normalized, into an
    # in-memory array. Avoids reading + writing the same tempfile in one
    # pipeline (SC2094) and keeps the per-line scan O(1) per index.
    mapfile -t lines < <(git show ":$path" 2>/dev/null || true)
    if (( ${#lines[@]} == 0 )); then
        continue
    fi

    # Build the user-defined function-name set from the in-memory lines.
    func_names=()
    for line in "${lines[@]}"; do
        if [[ "$line" =~ ^[[:space:]]*function[[:space:]]+([A-Z][A-Za-z0-9-]+) ]]; then
            func_names+=("${BASH_REMATCH[1]}")
        fi
    done
    # Dedupe.
    if (( ${#func_names[@]} > 0 )); then
        mapfile -t func_names < <(printf '%s\n' "${func_names[@]}" | sort -u)
    fi

    nl=${#lines[@]}

    if (( ${#func_names[@]} > 0 )); then
        # Join the names into an ERE alternation. Hyphens are safe in EREs.
        func_alt=$(IFS='|'; echo "${func_names[*]}")

        # Per-line scan for unrolling-vulnerable assignment sites.
        # Pattern: `$var = FuncName(...)` OR `$var = FuncName -Param` OR
        # `$var = FuncName` (no @( wrap, no leading $(... )).
        for ((i = 0; i < nl; i++)); do
            line_no=$((i + 1))
            line=${lines[$i]}

            # Strip line comments to avoid false matches inside `#`.
            stripped=${line%%#*}

            # Skip if line already wraps with @( ).
            if [[ "$stripped" == *'@('* ]]; then
                continue
            fi

            # Match `$var = FuncName ...` (no leading $( ).
            if [[ "$stripped" =~ ^[[:space:]]*\$([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*=[[:space:]]*($func_alt)([[:space:]]|\() ]]; then
                var="${BASH_REMATCH[1]}"
                fn="${BASH_REMATCH[2]}"

                # Look ahead up to 20 non-comment lines, stop at blank /
                # `function` keyword.
                hit=""
                for ((j = i + 1; j < nl && j < i + 21; j++)); do
                    forward=${lines[$j]}
                    forward_stripped=${forward%%#*}

                    # End-of-window markers.
                    if [[ -z "${forward_stripped//[[:space:]]/}" ]]; then
                        break
                    fi
                    if [[ "$forward_stripped" =~ ^[[:space:]]*function[[:space:]]+ ]]; then
                        break
                    fi

                    # Check for .Count / .Length / [N] access on $var.
                    if [[ "$forward_stripped" =~ \$${var}\.Count|\$${var}\.Length|\$${var}\[[0-9]+\] ]]; then
                        hit=$((j + 1))
                        break
                    fi
                done

                if [[ -n "$hit" ]]; then
                    contract_record_failure \
                        "PowerShell array-unrolling risk: \$$var = $fn(...) at $path:$line_no is consumed via .Count/.Length/[N] at $path:$hit without @( ) wrap; wrap with: \$$var = @($fn ...)" \
                        "$path" \
                        "array-unrolling" \
                        "line $line_no -> line $hit (var=\$$var fn=$fn)"
                fi
            fi
        done
    fi
done < <(git ls-files '*.ps1')

contract_finish
