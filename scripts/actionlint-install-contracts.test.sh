#!/usr/bin/env bash
set -euo pipefail

readonly MAKEFILE="Makefile"
readonly CHECK_WORKFLOWS_SCRIPT="scripts/check-workflows.sh"
readonly DEVCONTAINER_ON_CREATE=".devcontainer/on-create.sh"
readonly CI_WORKFLOW=".github/workflows/ci.yml"
readonly PINNED_ACTIONLINT_INSTALL='go install github\.com/rhysd/actionlint/cmd/actionlint@v1\.7\.12'

candidate_files=()

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assert_contains() {
    local file="$1"
    local pattern="$2"
    local message="$3"
    if ! grep -Eq "$pattern" "$file"; then
        fail "$message"
    fi
}

assert_not_contains() {
    local file="$1"
    local pattern="$2"
    local message="$3"
    if grep -Eq "$pattern" "$file"; then
        fail "$message"
    fi
}

assert_no_multiline_curl_pipe_shell() {
    local file="$1"
    if awk '
        { sub(/\r$/, "", $0) }
        prev_curl_cont && /\|[[:space:]]*(bash|sh)([[:space:]]|$)/ { found=1 }
        { prev_curl_cont = ($0 ~ /curl/ && $0 ~ /\\[[:space:]]*$/) }
        END { exit found ? 0 : 1 }
    ' "$file"; then
        fail "$file must not continue curl-to-shell installs on a following line"
    fi
}

candidate_files+=("$MAKEFILE" "$CHECK_WORKFLOWS_SCRIPT")

while IFS= read -r -d '' file; do
    if [[ "$file" == *.sh ]]; then
        candidate_files+=("$file")
    fi
done < <(git ls-files -z -- '.devcontainer')

while IFS= read -r -d '' file; do
    candidate_files+=("$file")
done < <(git ls-files -z -- ".github/workflows/*.yml")

for file in "${candidate_files[@]}"; do
    assert_not_contains "$file" 'download-actionlint\.bash' "$file must not use download-actionlint.bash installer script"
    assert_not_contains "$file" 'curl.*[|].*(bash|sh)' "$file must not pipe curl output to bash or sh"
    assert_not_contains "$file" 'curl.*(&&|;).*(bash|sh)' "$file must not chain curl downloads into shell execution"
    assert_no_multiline_curl_pipe_shell "$file"
done

for file in "$MAKEFILE" "$CHECK_WORKFLOWS_SCRIPT" "$DEVCONTAINER_ON_CREATE" "$CI_WORKFLOW"; do
    [[ -f "$file" ]] || fail "missing $file"
done

assert_contains "$MAKEFILE" "$PINNED_ACTIONLINT_INSTALL" "Makefile must provide pinned go install guidance for actionlint"
assert_contains "$CHECK_WORKFLOWS_SCRIPT" "$PINNED_ACTIONLINT_INSTALL" "workflow lint script must provide pinned go install guidance for actionlint"
assert_contains "$DEVCONTAINER_ON_CREATE" "$PINNED_ACTIONLINT_INSTALL" "devcontainer setup must install actionlint via pinned go install"
assert_contains "$CI_WORKFLOW" "$PINNED_ACTIONLINT_INSTALL" "CI workflow must install actionlint via pinned go install"

echo "actionlint install contracts passed"
