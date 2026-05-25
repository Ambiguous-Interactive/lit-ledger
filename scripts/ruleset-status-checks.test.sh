#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/ruleset-status-checks.sh
source "$SCRIPT_DIR/lib/ruleset-status-checks.sh"

PASS=0
FAIL=0

report() {
    local name="$1" result="$2"
    case "$result" in
        pass)
            echo "PASS: $name"
            PASS=$((PASS + 1))
            ;;
        fail)
            echo "FAIL: $name"
            FAIL=$((FAIL + 1))
            ;;
    esac
}

with_ruleset_json() {
    local body="$1"
    local path
    path="$(mktemp)"
    printf '%s\n' "$body" >"$path"
    printf '%s\n' "$path"
}

test_extracts_single_context() {
    local path out result="fail"
    path="$(with_ruleset_json '{"rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"CI Success"}]}}]}')"

    out="$(ruleset_required_check_contexts "$path")"
    if [[ "$out" == "CI Success" ]]; then
        result="pass"
    else
        echo "DEBUG(single context): got '$out'"
    fi

    rm -f "$path"
    report "extracts_single_context" "$result"
}

test_preserves_empty_context_lines() {
    local path out_file result="fail"
    path="$(with_ruleset_json '{"rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"CI Success"},{"context":""}]}}]}')"
    out_file="$(mktemp)"

    ruleset_required_check_contexts "$path" >"$out_file"
    if [[ "$(wc -l <"$out_file" | tr -d ' ')" == "2" ]]; then
        result="pass"
    else
        echo "DEBUG(empty context preservation):"
        sed -n l "$out_file"
    fi

    rm -f "$path" "$out_file"
    report "preserves_empty_context_lines" "$result"
}

test_missing_required_checks_array_fails() {
    local path err_file rc=0 result="fail"
    path="$(with_ruleset_json '{"rules":[{"type":"required_status_checks","parameters":{}}]}')"
    err_file="$(mktemp)"

    ruleset_required_check_contexts "$path" >/dev/null 2>"$err_file" || rc=$?
    if [[ "$rc" -ne 0 ]] \
        && grep -Fq ".parameters.required_status_checks" "$err_file"; then
        result="pass"
    else
        echo "DEBUG(missing array): rc=$rc err:"
        cat "$err_file"
    fi

    rm -f "$path" "$err_file"
    report "missing_required_checks_array_fails" "$result"
}

test_missing_context_fails() {
    local path err_file rc=0 result="fail"
    path="$(with_ruleset_json '{"rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{}]}}]}')"
    err_file="$(mktemp)"

    ruleset_required_check_contexts "$path" >/dev/null 2>"$err_file" || rc=$?
    if [[ "$rc" -ne 0 ]] \
        && grep -Fq "string .context" "$err_file"; then
        result="pass"
    else
        echo "DEBUG(missing context): rc=$rc err:"
        cat "$err_file"
    fi

    rm -f "$path" "$err_file"
    report "missing_context_fails" "$result"
}

test_malformed_json_fails() {
    local path err_file rc=0 result="fail"
    path="$(with_ruleset_json '{"rules": [')"
    err_file="$(mktemp)"

    ruleset_required_check_contexts "$path" >/dev/null 2>"$err_file" || rc=$?
    if [[ "$rc" -ne 0 ]] \
        && [[ -s "$err_file" ]]; then
        result="pass"
    else
        echo "DEBUG(malformed JSON): rc=$rc err:"
        cat "$err_file"
    fi

    rm -f "$path" "$err_file"
    report "malformed_json_fails" "$result"
}

echo "Running ruleset status-check parser tests..."
echo "============================================"

test_extracts_single_context
test_preserves_empty_context_lines
test_missing_required_checks_array_fails
test_missing_context_fails
test_malformed_json_fails

echo "============================================"
echo "Results: $PASS passed, $FAIL failed"

if [[ "$FAIL" -gt 0 ]]; then
    exit 1
fi
exit 0
