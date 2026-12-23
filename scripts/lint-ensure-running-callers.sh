#!/usr/bin/env bash
# =============================================================================
# lint-ensure-running-callers.sh
#
# Forever-enforcement guard for the deps lifecycle invariant: at least
# one production-code call to deps.Manager.EnsureRunning MUST exist
# under internal/ or cmd/. The reconciler in internal/deps/reconciler.go
# is the canonical caller; cmd/server/main.go transitively invokes it
# via Reconciler.Start(ctx). If a future refactor deletes both, every
# auto-mode dependency stays in PhaseIdle forever and the dashboard's
# "supervisor reports X is not running" banner never resolves.
#
# Algorithm: greps every non-test .go file under internal/ and cmd/ for
# `.EnsureRunning(`. Zero matches => fail with a pointer to the skill
# file documenting the invariant.
#
# Exits:
#   0 — at least one production-code .EnsureRunning( call is present.
#   1 — no production-code .EnsureRunning( call exists; the deps
#       lifecycle path is broken. Pointer to the skill file in the
#       failure message.
#
# Run via:
#   make lint-ensure-running-callers
#   bash scripts/lint-ensure-running-callers.sh
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
NC=$'\033[0m'

fail() {
    printf '%s[lint-ensure-running-callers] %s%s\n' "$RED" "$1" "$NC" >&2
}
pass_note() {
    printf '%s[lint-ensure-running-callers] %s%s\n' "$GREEN" "$1" "$NC" >&2
}

cd "$REPO_ROOT"

# Match the spec verbatim: production-code (excluding _test.go) callers
# of .EnsureRunning under internal/ and cmd/. -l is "list files only"
# so a single match is all we need; the count of matching files goes
# into the success message for transparency.
matches="$(grep -rln --include='*.go' --exclude='*_test.go' '\.EnsureRunning(' internal/ cmd/ || true)"

if [[ -z "$matches" ]]; then
    fail "FAIL: no production-code caller of deps.Manager.EnsureRunning found"
    cat >&2 <<'EOF'

The deps lifecycle invariant requires at least one production-code call
to Manager.EnsureRunning. The canonical caller is the reconciler in
internal/deps/reconciler.go (driven by Reconciler.Start in cmd/server/main.go).

A regression that deletes both leaves every auto-mode dependency stuck
in PhaseIdle forever — Calibre, Ollama, etc. never start.

Remediation:
  - Restore the Reconciler.Start(ctx) goroutine in cmd/server/main.go.
  - Or, if the Reconciler was intentionally removed, document the new
    canonical caller and update this lint to point at it.

See:
  - .llm/skills/dependency-autohost/SKILL.md "Lifecycle invariant"
  - internal/api/router_deps_lifecycle_test.go::TestRouterServices_DepsReconcilerInvokesEnsure

EOF
    exit 1
fi

count=$(printf '%s\n' "$matches" | wc -l | tr -d '[:space:]')
pass_note "OK: found $count production-code file(s) calling .EnsureRunning"
exit 0
