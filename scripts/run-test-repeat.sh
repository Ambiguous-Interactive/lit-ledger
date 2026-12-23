#!/usr/bin/env bash
# run-test-repeat.sh — run one Go test pattern many times in a single package.
#
# Backs the Test Repeat workflow_dispatch lane
# (.github/workflows/test-repeat.yml). Issue #7's bar for calling a flaky
# test fixed is that it passes `-count=200` on macos-latest, and no
# repeat-flag lane existed. The same lever works locally:
#
#   bash scripts/run-test-repeat.sh --run TestLocalUploadSessionScansWithClamAV \
#       --count 200 --timeout 45m -- ./internal/api
#
# The script is a thin, strictly quoting wrapper: it validates the flags,
# prints a header, and hands everything to `go test` verbatim. GOFLAGS is
# left untouched, so callers can inject build tags or vet settings through
# the environment without this script knowing about them.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

cd "$REPO_ROOT"

usage() {
    cat >&2 <<EOF
Usage: $0 --run <pattern> --count <N> [--timeout <duration>] [--] <package>

Runs: go test <package> -run <pattern> -count <N> [-timeout <duration>]

Options:
  --run <pattern>       Required. go test -run pattern.
  --count <N>           Required. Repeat count, integer >= 1 (issue #7 gate: 200).
  --timeout <duration>  Optional. go test -timeout value (e.g. 45m).
  --                    Optional separator; the next argument is the package.
  -h, --help            Show this help.

Arguments:
  <package>             Required. One Go package pattern (e.g. ./internal/api).

Environment:
  GOFLAGS is passed through to go untouched.
EOF
}

run_pattern=""
count=""
go_timeout=""
package=""

while [[ $# -gt 0 ]]; do
    case "$1" in
    --run)
        [[ $# -ge 2 ]] || {
            echo "--run needs a value" >&2
            usage
            exit 2
        }
        run_pattern="$2"
        shift 2
        ;;
    --count)
        [[ $# -ge 2 ]] || {
            echo "--count needs a value" >&2
            usage
            exit 2
        }
        count="$2"
        shift 2
        ;;
    --timeout)
        [[ $# -ge 2 ]] || {
            echo "--timeout needs a value" >&2
            usage
            exit 2
        }
        go_timeout="$2"
        shift 2
        ;;
    --)
        shift
        # A bare package earlier in the argument list must win: a second
        # package behind -- is a caller mistake worth rejecting, not a
        # silent overwrite of the first choice.
        if [[ -n "$package" ]]; then
            echo "a package was already given ($package); -- takes exactly one package argument" >&2
            usage
            exit 2
        fi
        if [[ $# -ne 1 ]]; then
            echo "-- takes exactly one package argument" >&2
            usage
            exit 2
        fi
        package="$1"
        break
        ;;
    -h | --help)
        usage
        exit 0
        ;;
    *)
        # The package may arrive bare or behind the -- separator, but only
        # once; a second positional is a caller mistake worth rejecting.
        if [[ -n "$package" ]]; then
            echo "unexpected extra argument: $1" >&2
            usage
            exit 2
        fi
        package="$1"
        shift
        ;;
    esac
done

if [[ -z "$run_pattern" ]]; then
    echo "missing required --run <pattern>" >&2
    usage
    exit 2
fi
if [[ -z "$count" ]]; then
    echo "missing required --count <N>" >&2
    usage
    exit 2
fi
if [[ ! "$count" =~ ^[0-9]+$ ]]; then
    echo "--count must be an integer >= 1, got: $count" >&2
    usage
    exit 2
fi
# Normalize and bound as a string before bash arithmetic: fixed-width bash
# integers silently wrap (a 20-digit count would convert to garbage), and a
# bare [[ "08" -lt 1 ]] would read 08 as an invalid octal literal. Strip the
# leading zeros, reject what remains empty or longer than 18 digits, then
# convert base 10 — go still owns the final range judgment.
count_original="$count"
count="${count#"${count%%[!0]*}"}"
if [[ -z "$count" ]]; then
    echo "--count must be an integer >= 1, got: $count_original" >&2
    usage
    exit 2
fi
if [[ ${#count} -gt 18 ]]; then
    echo "--count must be an integer >= 1 and <= 999999999999999999, got: $count_original" >&2
    usage
    exit 2
fi
count="$((10#$count))"
if [[ "$count" -lt 1 ]]; then
    echo "--count must be an integer >= 1, got: $count" >&2
    usage
    exit 2
fi
if [[ -z "$package" ]]; then
    echo "missing required <package> argument" >&2
    usage
    exit 2
fi

if ! command -v go >/dev/null 2>&1; then
    echo "FAIL: 'go' is required for the repeat run" >&2
    exit 2
fi

echo "test-repeat: package=${package} pattern=${run_pattern} count=${count}"

go_args=(go test "$package" -run "$run_pattern" -count "$count")
if [[ -n "$go_timeout" ]]; then
    go_args+=(-timeout "$go_timeout")
fi
echo "test-repeat: ${go_args[*]}"

go_rc=0
go_output="$(mktemp)"
trap 'rm -f "$go_output"' EXIT
# Capture before echoing so an empty selection can be judged: go exits 0
# with "[no tests to run]" when the -run pattern matches nothing, which
# must not read as 200 completed repetitions.
"${go_args[@]}" >"$go_output" 2>&1 || go_rc=$?
cat "$go_output"
if [[ "$go_rc" -ne 0 ]]; then
    echo "test-repeat: FAIL (go test exit ${go_rc})" >&2
elif grep -q "no tests to run" "$go_output"; then
    echo "test-repeat: FAIL (the -run pattern matched no tests; nothing repeated)" >&2
    go_rc=1
else
    echo "test-repeat: PASS (${count} repeats)"
fi
exit "$go_rc"
