#!/usr/bin/env bash
# run-fuzz-smoke.sh — short-burst smoke run of every Go fuzz target in the repo.
#
# Why this exists:
#   `go test -fuzz=...` only runs one target at a time and only against one
#   package per invocation. We discover every `func Fuzz*` under internal/
#   and cmd/ dynamically, then loop, so a freshly-added fuzz target gets
#   smoke coverage in the next CI run with no workflow edit. Hard-coding
#   targets would defeat that property.
#
# Usage:
#   bash scripts/run-fuzz-smoke.sh                 # defaults to -fuzztime=10s
#   bash scripts/run-fuzz-smoke.sh -fuzztime=5s    # local quick pass
#   bash scripts/run-fuzz-smoke.sh -fuzztime=2s    # minimal smoke (unit-test)
#
# Behavior:
#   - Discovers every `func Fuzz<Name>` under internal/ and cmd/.
#   - For each, runs:
#         go test -tags fts5 -run='^$' -fuzz=^Fuzz<Name>$ -fuzztime=<dur> <pkg>
#     The `-run='^$'` skips the regular test functions so only the fuzz
#     engine drives execution.
#   - DOES NOT fail-fast: every target gets its budget so a single bad target
#     does not mask the others. Failures are aggregated, then reported at the
#     end with a non-zero exit.
#   - On failure, copies the failing seed corpus from
#     `<pkg>/testdata/fuzz/Fuzz<Name>/` into FUZZ_FAILURES_DIR (default:
#     ./fuzz-failures) for triage / artifact upload.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

cd "$REPO_ROOT"

FUZZTIME="-fuzztime=10s"
SEARCH_ROOTS=(internal cmd)
FAILURES_DIR="${FUZZ_FAILURES_DIR:-${REPO_ROOT}/fuzz-failures}"
readonly FAILURES_DIR

usage() {
    cat >&2 <<EOF
Usage: $0 [-fuzztime=<dur>] [-h|--help]

Discovers every Go fuzz target (func Fuzz*) under ${SEARCH_ROOTS[*]} and
runs each via 'go test -fuzz=...' with the requested per-target budget.

Options:
  -fuzztime=<dur>   Per-target fuzz budget. Default: 10s.
                    Accepts any duration go test accepts (e.g. 5s, 30s, 2m).
  -h, --help        Show this help.

Environment:
  FUZZ_FAILURES_DIR  Where to copy failing seed corpora (default: ./fuzz-failures).

Exit codes:
  0  every fuzz target completed without a crash
  1  at least one fuzz target reported failure (or no targets found)
  2  invocation error (bad flag, missing 'go', etc.)
EOF
}

while [[ $# -gt 0 ]]; do
    case "$1" in
    -fuzztime=*)
        FUZZTIME="$1"
        shift
        ;;
    -h | --help)
        usage
        exit 0
        ;;
    *)
        echo "unknown argument: $1" >&2
        usage
        exit 2
        ;;
    esac
done

if ! command -v go >/dev/null 2>&1; then
    echo "FAIL: 'go' is required for fuzz smoke" >&2
    exit 2
fi

echo "fuzz-smoke diagnostics: repo_root=${REPO_ROOT} fuzztime_flag=${FUZZTIME}"
go version
echo "fuzz-smoke discovery roots: ${SEARCH_ROOTS[*]}"

# Build a list of "<package-import-path>|<FuzzName>" entries.
# Discovery is grep-based on `^func Fuzz` so any newly added fuzz function
# gets picked up automatically — no allowlist to update.
mapfile -t fuzz_hits < <(
    for root in "${SEARCH_ROOTS[@]}"; do
        if [[ -d "${REPO_ROOT}/${root}" ]]; then
            grep -rn "^func Fuzz" --include="*.go" "${REPO_ROOT}/${root}" || true
        fi
    done
)

declare -a entries=()
declare -A seen=()
for hit in "${fuzz_hits[@]}"; do
    # Format: <abs-file-path>:<line>:func Fuzz<Name>(...)
    file="${hit%%:*}"
    rest="${hit#*:}"
    rest="${rest#*:}"           # strip line number
    name="${rest#func }"        # drop leading "func "
    name="${name%%(*}"          # drop arg list
    name="${name%% *}"          # drop trailing whitespace just in case
    if [[ -z "$name" || "$name" != Fuzz* ]]; then
        continue
    fi
    pkg_dir="$(dirname "$file")"
    pkg_path=""
    if pkg_path_resolved="$(cd "$pkg_dir" && go list . 2>/dev/null)"; then
        pkg_path="$pkg_path_resolved"
    fi
    if [[ -z "$pkg_path" ]]; then
        echo "WARN: could not resolve package for ${file}; skipping ${name}" >&2
        continue
    fi
    key="${pkg_path}|${name}"
    if [[ -n "${seen[$key]:-}" ]]; then
        continue
    fi
    seen[$key]=1
    entries+=("$key")
done

target_count="${#entries[@]}"
echo "fuzz-smoke discovered ${target_count} fuzz target(s)"

if [[ "$target_count" -eq 0 ]]; then
    echo "FAIL: no fuzz targets discovered under: ${SEARCH_ROOTS[*]}" >&2
    echo "Hint: ensure 'func Fuzz<Name>(f *testing.F)' definitions exist." >&2
    exit 1
fi

# Stable ordering for deterministic CI logs.
mapfile -t sorted < <(printf '%s\n' "${entries[@]}" | LC_ALL=C sort)

declare -a failures=()
declare -a successes=()

run_one_target() {
    local pkg="$1"
    local fuzz_name="$2"
    local pattern="^${fuzz_name}\$"

    echo "::group::fuzz ${pkg} ${fuzz_name} (${FUZZTIME})"
    local rc=0
    if ! go test -tags fts5 -run='^$' \
        -fuzz="${pattern}" "${FUZZTIME}" "${pkg}"; then
        rc=$?
    fi
    echo "::endgroup::"

    if [[ "$rc" -ne 0 ]]; then
        failures+=("${pkg}|${fuzz_name}")
        # Best-effort capture of the failing seed corpus for post-mortem.
        local pkg_dir
        pkg_dir="$(go list -f '{{.Dir}}' "$pkg" 2>/dev/null || true)"
        if [[ -n "$pkg_dir" && -d "${pkg_dir}/testdata/fuzz/${fuzz_name}" ]]; then
            mkdir -p "${FAILURES_DIR}/${fuzz_name}"
            cp -R "${pkg_dir}/testdata/fuzz/${fuzz_name}/." \
                "${FAILURES_DIR}/${fuzz_name}/" 2>/dev/null || true
            echo "fuzz-smoke: archived failing seeds for ${fuzz_name} -> ${FAILURES_DIR}/${fuzz_name}"
        fi
    else
        successes+=("${pkg}|${fuzz_name}")
    fi
}

for entry in "${sorted[@]}"; do
    pkg="${entry%%|*}"
    name="${entry##*|}"
    run_one_target "$pkg" "$name"
done

echo
echo "fuzz-smoke summary: total=${target_count} passed=${#successes[@]} failed=${#failures[@]}"
if [[ "${#successes[@]}" -gt 0 ]]; then
    echo "fuzz-smoke passed targets:"
    printf '  - %s\n' "${successes[@]}"
fi
if [[ "${#failures[@]}" -gt 0 ]]; then
    echo "fuzz-smoke failed targets:"
    printf '  - %s\n' "${failures[@]}"
    echo
    echo "FAIL: one or more fuzz targets reported a crash."
    echo "Failing seed corpora (if any) were copied to: ${FAILURES_DIR}"
    exit 1
fi

echo "PASS: every fuzz target completed without a crash."
exit 0
