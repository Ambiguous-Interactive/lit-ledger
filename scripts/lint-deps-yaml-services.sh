#!/usr/bin/env bash
# =============================================================================
# lint-deps-yaml-services.sh
#
# Forever-enforcement guard tying together two halves of the auto-host
# topology:
#   - Go side: every dep with mode=auto is a registered deps.Manager and
#     appears in internal/deps/contract_test.go's `expectedManagers` list.
#   - Docker side: every such dep MUST have a service entry in
#     docker/docker-compose.dependencies.yml so operators using the manual deploy path
#     and the supervisor's auto-host path converge on the same image,
#     volume layout, and labels.
#
# Phase 8 implementation:
#   The plan calls out that an AST walk to discover Manager registrations
#   is overkill for the current dep set (calibre, ollama). We hardcode
#   the expected list here and document the upgrade path. The failure
#   mode this guards against is "Phase 3.5 / Phase 8 drift" — a new
#   Manager landing without its docker counterpart, or someone deleting
#   a service from docker-compose.dependencies.yml without removing the Manager. A
#   hardcoded list catches both cases at this maturity tier.
#
#   A Phase 11 ergonomics improvement is captured in
#   .llm/skills/supervisor-rpc-contract/SKILL.md (TODO marker): swap the
#   hardcoded list for an AST walk of internal/deps/contract_test.go's
#   `expectedManagers` table, mirroring lint-settings-registry-mirror.sh's
#   approach. Until then this script's signal is good enough.
#
# The 'noop' fake (deps.NewNoopManager) is intentionally absent here:
#   it is a TestOnly fixture and does not ship a docker image.
#
# Exits:
#   0 — every expected dep has a service entry in docker/docker-compose.dependencies.yml.
#   1 — at least one expected dep is missing (with remediation message).
#
# Run via:
#   make lint-deps-yaml-services
#   bash scripts/lint-deps-yaml-services.sh
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

DEPS_FILE="$REPO_ROOT/docker/docker-compose.dependencies.yml"

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
NC=$'\033[0m'

fail() {
    printf '%s[lint-deps-yaml-services] %s%s\n' "$RED" "$1" "$NC" >&2
}
pass_note() {
    printf '%s[lint-deps-yaml-services] %s%s\n' "$GREEN" "$1" "$NC" >&2
}

# Hardcoded list of mode=auto deps. Keep sorted; see header comment for
# the Phase 11 upgrade path that swaps this for an AST walk.
EXPECTED=(calibre ollama)

if [[ ! -f "$DEPS_FILE" ]]; then
    fail "deps file missing: $DEPS_FILE"
    fail "every Manager-backed dep needs a service in this file"
    exit 1
fi

# Parse the services: block of docker-compose.dependencies.yml without invoking yq /
# python-yaml. We walk the file and collect identifiers that appear at
# 2-space indentation immediately after a top-level `services:` line.
in_services=0
declared=()
while IFS= read -r line || [[ -n "$line" ]]; do
    # Top-level section header (no indent, trailing colon).
    if [[ "$line" =~ ^[A-Za-z_][A-Za-z0-9_-]*:[[:space:]]*$ ]]; then
        section="${line%%:*}"
        if [[ "$section" == "services" ]]; then
            in_services=1
        else
            in_services=0
        fi
        continue
    fi

    if [[ $in_services -eq 0 ]]; then
        continue
    fi

    # Service entries are exactly 2-space-indented identifiers ending in :.
    # A 4-or-more-space indent indicates we are inside a nested mapping
    # (image:, environment:, volumes:) and must be skipped.
    if [[ "$line" =~ ^\ \ ([A-Za-z_][A-Za-z0-9_-]*):[[:space:]]*$ ]]; then
        declared+=("${BASH_REMATCH[1]}")
    fi
done <"$DEPS_FILE"

# Set membership helper: returns 0 if $1 is in the rest of args.
contains() {
    local needle="$1"
    shift
    local hay
    for hay in "$@"; do
        if [[ "$hay" == "$needle" ]]; then
            return 0
        fi
    done
    return 1
}

missing=()
for dep in "${EXPECTED[@]}"; do
    # `set +u` guard: declared may be empty on a malformed input file. We
    # already exited above if the file is missing; an empty services list
    # on a present file should still flag every expected dep.
    if [[ ${#declared[@]} -eq 0 ]] || ! contains "$dep" "${declared[@]}"; then
        missing+=("$dep")
    fi
done

if [[ ${#missing[@]} -gt 0 ]]; then
    fail "FAIL: docker/docker-compose.dependencies.yml is missing service(s): ${missing[*]}"
    cat >&2 <<EOF

Every dep registered with deps.Registry that supports mode=auto MUST have a
service entry in docker/docker-compose.dependencies.yml. Both the supervisor (Docker SDK
path) and the manual \`docker compose -f docker/docker-compose.dependencies.yml up\` path
read from the same labels and image tags; drift between them produces
"works on my machine" failures that surface only in production.

Remediation:
  1. Add a service block to docker/docker-compose.dependencies.yml for: ${missing[*]}
  2. Match the image tag to the supervisor's default in
     internal/supervisor/dockerspecs.go (defaultCalibreImage / defaultOllamaImage).
  3. Set container_name to lit-ledger-<dep>, attach to the lit-ledger-deps
     network, and apply labels managed-by=lit-ledger-supervisor and
     lit-ledger.dep=<dep>.

If you intentionally removed a Manager: also remove its row here AND from
internal/deps/contract_test.go's expectedManagers table, then update this
script's EXPECTED list.

EOF
    exit 1
fi

pass_note "OK: docker/docker-compose.dependencies.yml declares services for: ${EXPECTED[*]}"
exit 0
