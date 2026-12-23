#!/usr/bin/env bash
# =============================================================================
# lint-no-docker-socket-in-main.sh
#
# Forever-enforcement guard for the Phase 4/8 supervisor topology:
#
#   The lit-ledger main image MUST NOT mount the Docker socket. Daemon
#   access lives ONLY in the lit-ledger-supervisor sidecar, which exposes
#   a narrow allow-listed RPC over a unix socket. If a future maintainer
#   adds /var/run/docker.sock to the lit-ledger service to "make it easier
#   to debug", the blast radius of an ADMIN_TOKEN leak grows from "a
#   handful of pre-baked compose templates" to "everything dockerd can do".
#
# This script greps docker/docker-compose.yml for the `lit-ledger:`
# service block and asserts the substring `/var/run/docker.sock` does not
# appear within that block's volumes (or anywhere inside the block).
#
# Algorithm — deliberately simple, no YAML parser dependency:
#   1. Read docker/docker-compose.yml line-by-line.
#   2. Track which top-level service we are currently inside via 2-space-
#      indent heuristics consistent with the project's compose style.
#   3. While inside the `lit-ledger` service block, fail the lint if any
#      line contains the literal substring `/var/run/docker.sock`.
#
# The supervisor service is allowed (and required) to mount the socket;
# this lint scopes the assertion to the lit-ledger service alone.
#
# Exits:
#   0 — lit-ledger service block is socket-free.
#   1 — at least one line inside the lit-ledger block references the
#       docker socket (with a clear remediation message).
#
# Run via:
#   make lint-no-docker-socket-in-main
#   bash scripts/lint-no-docker-socket-in-main.sh
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

COMPOSE_FILE="$REPO_ROOT/docker/docker-compose.yml"

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
NC=$'\033[0m'

fail() {
    printf '%s[lint-no-docker-socket-in-main] %s%s\n' "$RED" "$1" "$NC" >&2
}
pass_note() {
    printf '%s[lint-no-docker-socket-in-main] %s%s\n' "$GREEN" "$1" "$NC" >&2
}

if [[ ! -f "$COMPOSE_FILE" ]]; then
    fail "compose file missing: $COMPOSE_FILE"
    exit 1
fi

# State machine over the file:
#   - in_services:   true once we have seen a top-level `services:` line.
#   - current_svc:   name of the most recent 2-space-indent service header.
#   - target:        the service name we are guarding ("lit-ledger").
#
# A "service header" is a line that matches `^  <name>:$` exactly (two
# leading spaces, an identifier, a colon, end-of-line). A "top-level
# section" (services:, networks:, volumes:) is a line with no leading
# indentation and a trailing colon.
target="lit-ledger"
in_services=0
current_svc=""
violation_line=""
violation_lineno=0
lineno=0

# Read with -r so backslashes are preserved verbatim. IFS= preserves
# leading whitespace on each line.
while IFS= read -r line || [[ -n "$line" ]]; do
    lineno=$((lineno + 1))

    # Top-level section header? (no leading space, trailing colon).
    if [[ "$line" =~ ^[A-Za-z_][A-Za-z0-9_-]*:[[:space:]]*$ ]]; then
        section="${line%%:*}"
        if [[ "$section" == "services" ]]; then
            in_services=1
        else
            in_services=0
        fi
        current_svc=""
        continue
    fi

    # Skip lines outside the services: block entirely.
    if [[ $in_services -eq 0 ]]; then
        continue
    fi

    # Service header inside services: exactly 2-space indent, name, colon.
    if [[ "$line" =~ ^\ \ ([A-Za-z_][A-Za-z0-9_-]*):[[:space:]]*$ ]]; then
        current_svc="${BASH_REMATCH[1]}"
        continue
    fi

    # Inside the target service block: forbid docker.sock references.
    if [[ "$current_svc" == "$target" ]]; then
        if [[ "$line" == *"/var/run/docker.sock"* ]]; then
            violation_line="$line"
            violation_lineno=$lineno
            break
        fi
    fi
done <"$COMPOSE_FILE"

if [[ -n "$violation_line" ]]; then
    fail "FAIL: docker socket mounted on the 'lit-ledger' service"
    fail "  $COMPOSE_FILE:$violation_lineno: ${violation_line}"
    cat >&2 <<'EOF'

The lit-ledger main image MUST NOT mount /var/run/docker.sock.
Docker daemon access lives ONLY in the lit-ledger-supervisor sidecar,
which exposes a narrow allow-listed RPC over a unix socket. See:
  - .llm/skills/supervisor-rpc-contract/SKILL.md
  - docker/Dockerfile.supervisor

Remediation:
  1. Move the docker socket mount to the lit-ledger-supervisor service.
  2. If you genuinely need daemon access from the main image for a debug
     workflow, use `docker compose exec lit-ledger-supervisor ...` instead.

EOF
    exit 1
fi

pass_note "OK: 'lit-ledger' service does not mount /var/run/docker.sock"
exit 0
