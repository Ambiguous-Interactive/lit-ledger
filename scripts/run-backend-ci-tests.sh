#!/usr/bin/env bash
set -euo pipefail

if [[ "$#" -ne 2 || ( "$1" != shard && "$1" != coverage ) || -z "$2" ]]; then
    printf 'Usage: bash scripts/run-backend-ci-tests.sh shard {1/1|1/2|2/2}\n       bash scripts/run-backend-ci-tests.sh coverage PROFILE\n' >&2
    exit 2
fi

mode=$1
shard=1/1
if [[ "$mode" == shard ]]; then
    shard=$2
    if ! command -v jq >/dev/null 2>&1; then
        echo "::error::jq is required to report backend shard test results" >&2
        exit 1
    fi
fi

# Windows uses no host C toolchain on this path. Race testing runs nightly.
export CGO_ENABLED=0
if [[ "$mode" == shard ]]; then
    echo "shell diagnostics: bash_version=${BASH_VERSION:-unknown}"
    echo "Backend test diagnostics: matrix.os=${BACKEND_TEST_MATRIX_OS:-local} race=disabled CGO_ENABLED=$CGO_ENABLED shuffle=on count=1"
else
    echo "Backend coverage diagnostics: race=disabled CGO_ENABLED=$CGO_ENABLED shuffle=on count=1"
fi
go env GOOS GOARCH CGO_ENABLED

if ! package_list="$(bash scripts/list-backend-packages.sh "$shard")"; then
    echo "::error::Failed to list backend Go packages for $mode" >&2
    exit 1
fi
packages=()
while IFS= read -r package; do
    package="${package%$'\r'}"
    [[ -z "$package" ]] && continue
    packages+=("$package")
done <<< "$package_list"
if [[ "${#packages[@]}" -eq 0 ]]; then
    echo "::error::No backend Go packages found for $mode" >&2
    exit 1
fi

if [[ "$mode" == coverage ]]; then
    echo "Coverage-testing ${#packages[@]} backend packages"
    # Coverage is Ubuntu-only and needs a longer per-package timeout.
    go test -timeout=20m -shuffle=on -count=1 -tags fts5 -coverprofile="$2" "${packages[@]}"
else
    echo "Testing ${#packages[@]} backend packages"
    echo "Backend packages under test (count=${#packages[@]}):"
    printf '%s\n' "${packages[@]}"

    events="$(mktemp "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/lit-ledger-go-test-events.XXXXXX")"
    trap 'rm -f -- "$events" || true' EXIT
    # Keep package timings on success and expose test output, including the
    # shuffle seed needed to reproduce an order-dependent failure, on error.
    status=0
    go test -json -timeout=10m -shuffle=on -count=1 -tags fts5 "${packages[@]}" > "$events" || status=$?
    if (( status != 0 )); then
        jq -jr 'select(.Output) | .Output' "$events" || true
        exit "$status"
    fi
    jq -rc 'select(.Test == null and (.Action == "pass" or .Action == "skip")) | {Package, Action, Elapsed}' "$events"

    echo 'Slowest passing top-level tests (elapsed seconds)'
    jq -nrc '
        reduce inputs as $event ([];
            if $event.Action == "pass" and ($event.Test | type == "string")
                and ($event.Test | contains("/") | not)
                and ($event.Elapsed | type == "number")
            then (. + [$event | {Package, Test, Elapsed}])
                | sort_by(-.Elapsed, .Package, .Test)[:10]
            else . end
        ) | .[]
    ' "$events"
fi
