#!/usr/bin/env bash
# =============================================================================
# lint-postgres-contract-step-mirror.sh
#
# Guardrail enforcing the protected "Run Postgres migration-up and repository
# contracts" step's run-block body in .github/workflows/ci.yml is byte-equal to
# a fresh run of cmd/generate-postgres-contract-step. The Go test set in
# internal/db is the source of truth; the ci.yml regex is a derived artifact,
# never hand-edited (context.md Rule 54).
#
# This is the "suspenders" half of a two-layer check. The "belt" is the
# generator's own unit + round-trip tests
# (cmd/generate-postgres-contract-step/*_test.go). This shell lint catches drift
# in the COMMITTED ci.yml vs. the live db test set — i.e. a dev adding/removing
# a repository contract test without regenerating.
#
# Exits:
#   0 — ci.yml run body matches a fresh generation
#   1 — drift (or generator/Go unavailable); message instructs the caller to
#       run `make generate-postgres-contract-step`.
#
# Run via:
#   make lint-postgres-contract-step-mirror
#   bash scripts/lint-postgres-contract-step-mirror.sh
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

WORKFLOW_PATH="$REPO_ROOT/.github/workflows/ci.yml"

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
NC=$'\033[0m'

fail() {
    printf '%s[lint-postgres-contract-step-mirror] %s%s\n' "$RED" "$1" "$NC" >&2
}
pass_note() {
    printf '%s[lint-postgres-contract-step-mirror] %s%s\n' "$GREEN" "$1" "$NC" >&2
}

if ! command -v go >/dev/null 2>&1; then
    fail "go toolchain not found; the Postgres contract-step mirror lint requires Go"
    fail "install Go (matching go.mod's toolchain) and retry"
    exit 1
fi

if [[ ! -f "$WORKFLOW_PATH" ]]; then
    fail "workflow file missing: $WORKFLOW_PATH"
    exit 1
fi

# `go run` toolchain chatter ("go: downloading ...") goes to stderr on a fresh
# sandbox; capture stdout and stderr separately so we can ignore the former and
# surface the generator's diff on failure. Assign BOTH temp-file variables
# BEFORE registering the cleanup trap: under `set -u`, a trap that references a
# not-yet-assigned variable would abort with an "unbound variable" error if a
# failure occurred between trap registration and the second assignment, masking
# the real error.
gen_stdout="$(mktemp)"
gen_stderr="$(mktemp)"
trap 'rm -f "$gen_stdout" "$gen_stderr"' EXIT

# Use the generator's own -check mode (byte comparison + unified diff) rather
# than diffing on the command line; this avoids a diff dependency and keeps the
# comparison logic in one place. cd into REPO_ROOT so the generator's
# repo-relative defaults resolve regardless of the caller's cwd.
if ( cd "$REPO_ROOT" && go run ./cmd/generate-postgres-contract-step -check ) >"$gen_stdout" 2>"$gen_stderr"; then
    pass_note "OK: ci.yml Postgres contract step is byte-equal to a fresh generation"
    exit 0
fi

fail "FAIL: ci.yml Postgres contract step run body is out of date"
if [[ -s "$gen_stderr" ]]; then
    cat "$gen_stderr" >&2
fi
if [[ -s "$gen_stdout" ]]; then
    cat "$gen_stdout" >&2
fi
fail "Run \`make generate-postgres-contract-step\` to refresh ci.yml, then commit the result."
exit 1
