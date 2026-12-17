#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

MAKEFILE="$REPO_ROOT/Makefile"
CI_WORKFLOW="$REPO_ROOT/.github/workflows/ci.yml"
FORMAT_CHECK_SCRIPT="$REPO_ROOT/scripts/check-go-format.sh"
IMPORTS_CHECK_SCRIPT="$REPO_ROOT/scripts/check-go-imports.sh"

contract_init "go format scope guard"

contract_assert_file_exists "$MAKEFILE" "Makefile must exist for go format scope guard"
contract_assert_file_exists "$CI_WORKFLOW" "CI workflow must exist for go format scope guard"
contract_assert_file_exists "$FORMAT_CHECK_SCRIPT" "scripts/check-go-format.sh must exist for go format scope guard"
contract_assert_file_exists "$IMPORTS_CHECK_SCRIPT" "scripts/check-go-imports.sh must exist for go format scope guard"

assert_fixed_string_in_file "bash scripts/check-go-format.sh" \
    "Makefile must run scripts/check-go-format.sh for Go formatting checks" "$MAKEFILE"
assert_fixed_string_in_file "bash scripts/check-go-imports.sh" \
    "Makefile must run scripts/check-go-imports.sh for Go import checks" "$MAKEFILE"
assert_fixed_string_in_file "bash scripts/check-go-format.sh" \
    "CI workflow must run scripts/check-go-format.sh for Go formatting checks" "$CI_WORKFLOW"
assert_fixed_string_in_file "bash scripts/check-go-imports.sh" \
    "CI workflow must run scripts/check-go-imports.sh for Go import checks" "$CI_WORKFLOW"

assert_absent_pattern_in_file 'gofmt[[:space:]]+-l[[:space:]]+\.' \
    "root-wide gofmt scan (gofmt -l .) is forbidden in Makefile" "$MAKEFILE"
assert_absent_pattern_in_file 'gofmt[[:space:]]+-l[[:space:]]+\.' \
    "root-wide gofmt scan (gofmt -l .) is forbidden in CI workflow" "$CI_WORKFLOW"
assert_absent_pattern_in_file 'goimports[[:space:]]+-l[[:space:]]+\.' \
    "root-wide goimports scan (goimports -l .) is forbidden in Makefile" "$MAKEFILE"
assert_absent_pattern_in_file 'goimports[[:space:]]+-l[[:space:]]+\.' \
    "root-wide goimports scan (goimports -l .) is forbidden in CI workflow" "$CI_WORKFLOW"

assert_fixed_string_in_file "ls-files -z -- '*.go'" \
    "scripts/check-go-format.sh must enumerate tracked Go files with git ls-files -z" \
    "$FORMAT_CHECK_SCRIPT"
assert_fixed_string_in_file "xargs -0 gofmt -l" \
    "scripts/check-go-format.sh must run gofmt using null-delimited xargs" \
    "$FORMAT_CHECK_SCRIPT"
assert_fixed_string_in_file "ls-files -z -- '*.go'" \
    "scripts/check-go-imports.sh must enumerate tracked Go files with git ls-files -z" \
    "$IMPORTS_CHECK_SCRIPT"
assert_fixed_string_in_file "xargs -0 goimports -l" \
    "scripts/check-go-imports.sh must run goimports using null-delimited xargs" \
    "$IMPORTS_CHECK_SCRIPT"

contract_finish
