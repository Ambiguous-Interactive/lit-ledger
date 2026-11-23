#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly MAKEFILE="Makefile"
readonly CHECK_WORKFLOWS_SCRIPT="scripts/check-workflows.sh"
readonly CHECK_WORKFLOW_LINT_DEPS_SH="scripts/check-workflow-lint-deps.sh"
readonly CHECK_WORKFLOW_LINT_DEPS_PS1="scripts/check-workflow-lint-deps.ps1"
readonly DEVCONTAINER_ON_CREATE=".devcontainer/on-create.sh"
readonly CI_WORKFLOW=".github/workflows/ci.yml"
readonly PINNED_ACTIONLINT_INSTALL='go install github\.com/rhysd/actionlint/cmd/actionlint@v1\.7\.12'
readonly PINNED_YAMLLINT_VERSION='yamllint==1\.38\.0'

contract_init "actionlint install contracts"

contract_assert_file_exists "$MAKEFILE" "Makefile must exist"
contract_assert_file_exists "$CHECK_WORKFLOWS_SCRIPT" "check-workflows script must exist"
contract_assert_file_exists "$CHECK_WORKFLOW_LINT_DEPS_SH" "workflow lint dependency auto-recovery shell script must exist"
contract_assert_file_exists "$CHECK_WORKFLOW_LINT_DEPS_PS1" "workflow lint dependency auto-recovery PowerShell script must exist"
contract_assert_file_exists "$DEVCONTAINER_ON_CREATE" "devcontainer on-create script must exist"
contract_assert_file_exists "$CI_WORKFLOW" "ci workflow must exist"

candidate_files=("$MAKEFILE" "$CHECK_WORKFLOWS_SCRIPT" "$CHECK_WORKFLOW_LINT_DEPS_SH" "$CHECK_WORKFLOW_LINT_DEPS_PS1")

while IFS= read -r -d '' file; do
    if [[ "$file" == *.sh ]]; then
        candidate_files+=("$file")
    fi
done < <(git ls-files -z -- '.devcontainer')

while IFS= read -r -d '' file; do
    candidate_files+=("$file")
done < <(git ls-files -z -- ".github/workflows/*.yml" ".github/workflows/*.yaml")

for file in "${candidate_files[@]}"; do
    assert_absent_pattern_in_file 'download-actionlint\.bash' \
        "$file must not use download-actionlint.bash installer script" "$file"
    assert_absent_pattern_in_file 'curl.*[|].*(bash|sh)' \
        "$file must not pipe curl output to bash or sh" "$file"
    assert_absent_pattern_in_file 'curl.*(&&|;).*(bash|sh)' \
        "$file must not chain curl downloads into shell execution" "$file"

    # Multi-line curl-continuation-to-shell check; cannot be expressed as a
    # single grep pattern, so it runs as an inline guard and records a
    # structured failure via the public contract API on match.
    if [[ -f "$file" ]] && awk '
        { sub(/\r$/, "", $0) }
        prev_curl_cont && /\|[[:space:]]*(bash|sh)([[:space:]]|$)/ { found=1 }
        { prev_curl_cont = ($0 ~ /curl/ && $0 ~ /\\[[:space:]]*$/) }
        END { exit found ? 0 : 1 }
    ' "$file"; then
        contract_record_failure \
            "$file must not continue curl-to-shell installs on a following line" \
            "$file" \
            "pattern" \
            "(awk multi-line curl-continuation + | bash/sh check)"
    fi
done

assert_pattern_in_file "$PINNED_ACTIONLINT_INSTALL" \
    "Makefile must provide pinned go install guidance for actionlint" "$MAKEFILE"
assert_pattern_in_file "$PINNED_ACTIONLINT_INSTALL" \
    "workflow lint dependency shell script must provide pinned go install guidance for actionlint" "$CHECK_WORKFLOW_LINT_DEPS_SH"
assert_pattern_in_file "$PINNED_ACTIONLINT_INSTALL" \
    "workflow lint dependency PowerShell script must provide pinned go install guidance for actionlint" "$CHECK_WORKFLOW_LINT_DEPS_PS1"
assert_pattern_in_file "$PINNED_ACTIONLINT_INSTALL" \
    "devcontainer setup must install actionlint via pinned go install" "$DEVCONTAINER_ON_CREATE"
assert_pattern_in_file "$PINNED_ACTIONLINT_INSTALL" \
    "CI workflow must install actionlint via pinned go install" "$CI_WORKFLOW"

assert_pattern_in_file "$PINNED_YAMLLINT_VERSION" \
    "workflow lint dependency shell script must pin yamllint version" "$CHECK_WORKFLOW_LINT_DEPS_SH"
assert_pattern_in_file "$PINNED_YAMLLINT_VERSION" \
    "workflow lint dependency PowerShell script must pin yamllint version" "$CHECK_WORKFLOW_LINT_DEPS_PS1"
assert_pattern_in_file "$PINNED_YAMLLINT_VERSION" \
    "devcontainer setup must pin yamllint version" "$DEVCONTAINER_ON_CREATE"
assert_pattern_in_file "$PINNED_YAMLLINT_VERSION" \
    "CI workflow must pin yamllint version" "$CI_WORKFLOW"

contract_finish
