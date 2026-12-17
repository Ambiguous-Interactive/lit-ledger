#!/usr/bin/env bash
set -euo pipefail

# Contract test for the ASCII-only output policy of .githooks/pre-commit
# and .githooks/pre-push.
#
# Why: the Windows console default code page (CP1252) silently corrupts
# multi-byte UTF-8 glyphs in hook stdout/stderr, which manifests as
# mojibake in the developer's terminal even when the underlying hook
# logic is fine. The hooks were rewritten to emit 7-bit ASCII markers
# ([OK], [FAIL], -->, [!]) so that ANSI color rendering survives without
# requiring a UTF-8-aware code page. This test pins the policy.
#
# The test is purely static (LC_ALL=C grep + literal substring checks)
# and finishes in well under 100ms.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly PRE_COMMIT=".githooks/pre-commit"
readonly PRE_PUSH=".githooks/pre-push"

contract_init "hook output encoding contracts"

contract_assert_file_exists "$PRE_COMMIT" "pre-commit hook must exist"
contract_assert_file_exists "$PRE_PUSH" "pre-push hook must exist"

# Non-ASCII byte scan. Use python3 as a byte reader instead of grep -P:
# BSD grep does not support -P, and treating that tool error like "no
# matches" would fail open on macOS. Missing scanner tooling is therefore a
# contract failure, not a skip.
if ! command -v python3 >/dev/null 2>&1; then
    contract_record_failure \
        "hook output encoding contracts require python3 for portable byte scanning" \
        "scripts/hook-output-encoding-contracts.test.sh" \
        "tooling" \
        "python3"
    contract_finish
fi

for hook in "$PRE_COMMIT" "$PRE_PUSH"; do
    if [[ ! -f "$hook" ]]; then
        continue
    fi
    non_ascii_lines="$(python3 - "$hook" <<'PY'
import sys

path = sys.argv[1]
with open(path, "rb") as fh:
    for line_no, raw_line in enumerate(fh, 1):
        for column, byte in enumerate(raw_line, 1):
            if byte > 0x7F:
                print(f"{line_no}:{column}:0x{byte:02x}")
                sys.exit(0)
PY
)" || {
        contract_record_failure \
            "$hook ASCII byte scanner failed; do not treat scanner errors as a clean file" \
            "$hook" \
            "scanner-error" \
            "python3 byte scan"
        continue
    }
    if [[ -n "$non_ascii_lines" ]]; then
        first_line="${non_ascii_lines%%$'\n'*}"
        contract_record_failure \
            "$hook must contain only 7-bit ASCII bytes (Windows CP1252 mojibake risk)" \
            "$hook" \
            "non-ascii-byte" \
            "$first_line"
    fi
done

# ASCII status markers MUST be present so the hook still produces a
# readable status line on every platform.
for hook in "$PRE_COMMIT" "$PRE_PUSH"; do
    assert_fixed_string_in_file '[OK]' \
        "$hook must use the ASCII [OK] success marker" "$hook"
    assert_fixed_string_in_file '[FAIL]' \
        "$hook must use the ASCII [FAIL] failure marker" "$hook"
    assert_fixed_string_in_file '-->' \
        "$hook must use the ASCII --> info marker" "$hook"
    assert_fixed_string_in_file '[!]' \
        "$hook must use the ASCII [!] warning marker" "$hook"
done

# OLD unicode glyphs MUST be absent. assert_absent_fixed_string_in_file
# uses grep -F which respects LC_ALL; we hold the existing locale because
# these literals are multi-byte UTF-8 sequences that any UTF-8 locale
# will match correctly. (The hooks ship as pure ASCII so the comparison
# is byte-clean either way.)
for hook in "$PRE_COMMIT" "$PRE_PUSH"; do
    assert_absent_fixed_string_in_file $'\xe2\x9c\x93' \
        "$hook must not use the unicode check-mark glyph (was: U+2713)" "$hook"
    assert_absent_fixed_string_in_file $'\xe2\x9c\x97' \
        "$hook must not use the unicode ballot-x glyph (was: U+2717)" "$hook"
    assert_absent_fixed_string_in_file $'\xe2\x86\x92' \
        "$hook must not use the unicode rightwards-arrow glyph (was: U+2192)" "$hook"
    assert_absent_fixed_string_in_file $'\xe2\x9a\xa0' \
        "$hook must not use the unicode warning-sign glyph (was: U+26A0)" "$hook"
done

# NO_COLOR honoring. Both hooks must reference NO_COLOR explicitly and
# carry an `if [[ -n "${NO_COLOR:-}" ]]` block that suppresses ANSI when
# the env var is set. The literal substring check pairs with a regex that
# matches the canonical shell idiom for "is NO_COLOR set non-empty".
for hook in "$PRE_COMMIT" "$PRE_PUSH"; do
    assert_fixed_string_in_file 'NO_COLOR' \
        "$hook must reference NO_COLOR for ANSI suppression" "$hook"
    assert_pattern_in_file 'if[[:space:]]*\[\[[[:space:]]+-n[[:space:]]+"\$\{NO_COLOR:-\}"[[:space:]]*\]\]' \
        "$hook must guard color sequences with if [[ -n \"\${NO_COLOR:-}\" ]]" "$hook"
done

contract_finish
