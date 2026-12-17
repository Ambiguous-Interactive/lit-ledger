#!/usr/bin/env bash
set -euo pipefail

tool=${1:-}
report=${2:-}
case "$tool:$#" in
    vet:1|golangci-lint:1|staticcheck:1) ;;
    staticcheck:2) [[ -n "$report" ]] || { echo "Staticcheck report path is empty" >&2; exit 2; } ;;
    *)
        echo "Usage: bash scripts/run-backend-ci-check.sh {vet|golangci-lint|staticcheck [REPORT]}" >&2
        exit 2
        ;;
esac

if ! package_list="$(bash scripts/list-backend-packages.sh)"; then
    echo "::error::Failed to list backend Go packages for $tool" >&2
    exit 1
fi
packages=()
while IFS= read -r package; do
    package="${package%$'\r'}"
    [[ -z "$package" ]] && continue
    packages+=("$package")
done <<< "$package_list"
if [[ "${#packages[@]}" -eq 0 ]]; then
    echo "::error::No backend Go packages found for $tool" >&2
    exit 1
fi
echo "$tool diagnostics: package_count=${#packages[@]}"

case "$tool" in
    vet)
        exec go vet -tags fts5 "${packages[@]}"
        ;;
    golangci-lint)
        mkdir -p .cache/golangci-lint
        export GOLANGCI_LINT_CACHE="$PWD/.cache/golangci-lint"
        exec golangci-lint run --timeout=5m "${packages[@]}"
        ;;
esac

mkdir -p .cache/staticcheck
export XDG_CACHE_HOME="$PWD/.cache/staticcheck"
if [[ -z "$report" ]]; then
    exec staticcheck -tags fts5 "${packages[@]}"
fi

pipestatus=(0 0)
staticcheck -tags fts5 "${packages[@]}" 2>&1 | tee -- "$report" || pipestatus=("${PIPESTATUS[@]}")
staticcheck_rc=${pipestatus[0]}
tee_rc=${pipestatus[1]}
if (( tee_rc != 0 )); then
    echo "::error::staticcheck diagnostics capture failed (tee exit code ${tee_rc})" >&2
    exit "$tee_rc"
fi

if [[ ! -s "$report" ]]; then
    if (( staticcheck_rc == 0 )); then
        echo "staticcheck passed with no findings" > "$report"
    else
        echo "staticcheck failed without diagnostic output" > "$report"
    fi
fi

if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
    {
        echo "### Backend staticcheck diagnostics"
        echo ""
        echo "- package_count=${#packages[@]}"
        echo "- exit_code=${staticcheck_rc}"
        echo "- tee_exit_code=${tee_rc}"
        echo ""
        echo "<details><summary>Last 80 lines</summary>"
        echo ""
        echo '```text'
        tail -n 80 -- "$report"
        echo '```'
        echo "</details>"
    } >> "$GITHUB_STEP_SUMMARY"
fi

if (( staticcheck_rc != 0 )); then
    echo "::error::staticcheck failed (see $report)" >&2
    exit "$staticcheck_rc"
fi
