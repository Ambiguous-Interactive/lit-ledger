#!/usr/bin/env bash
# =============================================================================
# lint-settings-registry-mirror.sh
#
# Guardrail enforcing the auto-generated TypeScript settings registry mirror
# at web/src/lib/settings-registry.ts is byte-equal to a fresh run of
# `cmd/generate-settings-registry`. The Go registry under internal/settings
# is the source of truth; the TS file is an artifact, not hand-edited.
#
# This is the "suspenders" half of a two-layer check. The "belt" is the
# generator's own snapshot test (cmd/generate-settings-registry/main_test.go),
# which catches drift in the generator itself. This shell lint catches
# drift in the COMMITTED file vs. the live registry — i.e., a backend dev
# adding a Setting without regenerating.
#
# Exits:
#   0 — mirror matches a fresh generation
#   1 — mirror is stale (or generator is broken); message instructs the
#       caller to run `make generate-settings-registry`.
#
# Run via:
#   make lint-settings-registry-mirror
#   bash scripts/lint-settings-registry-mirror.sh
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

MIRROR_PATH="$REPO_ROOT/web/src/lib/settings-registry.ts"

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
NC=$'\033[0m'

fail() {
    printf '%s[lint-settings-registry-mirror] %s%s\n' "$RED" "$1" "$NC" >&2
}
pass_note() {
    printf '%s[lint-settings-registry-mirror] %s%s\n' "$GREEN" "$1" "$NC" >&2
}

if [[ ! -f "$MIRROR_PATH" ]]; then
    fail "mirror file missing: $MIRROR_PATH"
    fail "regenerate via: make generate-settings-registry"
    exit 1
fi

# `go run` toolchain chatter ("go: downloading ...") goes to stderr on a
# fresh CI sandbox; capture stdout and stderr separately so we can ignore
# the latter. The generator itself only writes a diagnostic to stderr
# when -check fails — we surface that on failure, hide it on success.
#
# Order: install the trap BEFORE the second mktemp so a SIGINT between
# the two mktemps still triggers cleanup of the first temp file.
gen_stdout="$(mktemp)"
trap 'rm -f "$gen_stdout" "$gen_stderr"' EXIT
gen_stderr="$(mktemp)"

# Use the generator's own -check mode rather than diffing on the
# command line: the generator already knows how to compare bytes, and
# this avoids a `diff` dependency that some CI containers don't ship.
# We pass an explicit -output so the generator's default-path lookup
# (which is repo-relative) doesn't depend on the caller's cwd; we cd
# into REPO_ROOT before running.
if ( cd "$REPO_ROOT" && go run ./cmd/generate-settings-registry -output web/src/lib/settings-registry.ts -check ) >"$gen_stdout" 2>"$gen_stderr"; then
    pass_note "OK: $MIRROR_PATH is byte-equal to a fresh generation"
    exit 0
fi

fail "FAIL: $MIRROR_PATH is out of date"
if [[ -s "$gen_stderr" ]]; then
    cat "$gen_stderr" >&2
fi
if [[ -s "$gen_stdout" ]]; then
    # The generator writes nothing to stdout in -check mode, but if a
    # future change starts emitting a diff to stdout we still want it
    # surfaced for debugging.
    cat "$gen_stdout" >&2
fi
fail "Run \`make generate-settings-registry\` to refresh the mirror, then commit the result."
exit 1
