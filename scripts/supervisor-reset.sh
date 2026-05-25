#!/usr/bin/env bash
# =============================================================================
# supervisor-reset.sh
#
# Destructive recovery for the lit-ledger supervisor sidecar socket. Tears
# down the docker compose stack, drops the named supervisor-socket volume
# (which carries the socket-directory chown from a previous build), and
# brings the stack back up with a freshly chowned volume.
#
# Refuses to run unless CONFIRM=1 is set in the environment. Without
# CONFIRM=1 the script:
#   1. invokes scripts/supervisor-doctor.sh to print the current diagnosis,
#   2. prints the EXACT destructive command sequence it WOULD run,
#   3. emits a clearly marked "REFUSAL:" banner and exits 0.
#
# Exit 0 on refusal (rather than 1) is a deliberate UX choice: under
# `make supervisor-reset` (no CONFIRM) we DO NOT want make to wrap the
# refusal as `make: *** Error 1`. The refusal banner already tells the
# operator what happened; a non-zero status just adds visual noise.
# Real failures during the destructive path still exit non-zero.
#
# Run via:
#   make supervisor-reset                      # dry run, prints REFUSAL, exits 0
#   CONFIRM=1 make supervisor-reset            # destructive, exits 0 on success
#   CONFIRM=1 bash scripts/supervisor-reset.sh
# =============================================================================
set -u

readonly COMPOSE_FILE="docker/docker-compose.yml"
# Pin the compose project name on every invocation. The compose file pins
# `name: lit-ledger` at the top, but passing `-p lit-ledger` belt-and-braces
# protects against environments that ignore the file-level name (older
# compose versions, edge cases) so the volume prefix below stays stable.
readonly COMPOSE_PROJECT="lit-ledger"
readonly VOLUME_NAME="lit-ledger_supervisor-socket"
readonly MAIN_CONTAINER="lit-ledger"
readonly SOCKET_PATH="/run/lit-ledger/supervisor.sock"
readonly POLL_TIMEOUT_SEC=60
readonly POLL_INTERVAL_SEC=2

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

cd "${REPO_ROOT}" || exit 1

# Shared docker-gid resolver (socket owner → getent group docker → 999).
# shellcheck source=scripts/lib/dev-deps-runtime.sh
source "${SCRIPT_DIR}/lib/dev-deps-runtime.sh"

# Bake DOCKER_GID into the supervisor image build so the in-container `docker`
# group matches the host socket's owning gid. Without this, on any host where
# the socket gid is not 999 (the compose default) the non-root supervisor gets
# EACCES on /var/run/docker.sock and crash-loops — the exact failure this
# recovery tool exists to cure. Stat-first (socket owner), then getent group
# docker, then 999; an already-set DOCKER_GID is honored. This uses the
# launcher resolver; the compose integration test deliberately lets the live
# socket owner win over inherited DOCKER_GID to catch stale-shell regressions.
DOCKER_GID="$(resolve_docker_gid)"
export DOCKER_GID

# Tolerate environments without the docker compose plugin: legacy
# docker-compose binaries print "docker: 'compose' is not a docker command"
# on `docker compose version`. We surface that as a refusal rather than
# silently invoking a missing subcommand later.
require_compose() {
    if ! command -v docker >/dev/null 2>&1; then
        printf 'supervisor-reset: docker not found on PATH\n' >&2
        return 1
    fi
    if ! docker compose version >/dev/null 2>&1; then
        # shellcheck disable=SC2016 # backticks are literal markdown, not a subshell
        printf 'supervisor-reset: `docker compose` plugin not available\n' >&2
        printf '  install: https://docs.docker.com/compose/install/linux/\n' >&2
        return 1
    fi
    return 0
}

print_planned_commands() {
    cat <<EOF
Planned destructive commands (NOT run without CONFIRM=1):
  docker compose -p ${COMPOSE_PROJECT} -f ${COMPOSE_FILE} down --remove-orphans
  docker volume rm ${VOLUME_NAME}
  DOCKER_GID=${DOCKER_GID} docker compose -p ${COMPOSE_PROJECT} -f ${COMPOSE_FILE} up --build -d

After bringing the stack back up, this script polls up to ${POLL_TIMEOUT_SEC}s for:
  docker exec ${MAIN_CONTAINER} stat ${SOCKET_PATH}

It then re-runs scripts/supervisor-doctor.sh and verifies "DIAGNOSIS: ok".
EOF
}

if [[ "${CONFIRM:-0}" != "1" ]]; then
    printf 'supervisor-reset: dry-run mode (CONFIRM is not 1)\n\n'
    if [[ -x "${SCRIPT_DIR}/supervisor-doctor.sh" ]]; then
        bash "${SCRIPT_DIR}/supervisor-doctor.sh" || true
        printf '\n'
    else
        printf 'supervisor-doctor.sh not found at %s; skipping pre-reset diagnosis\n\n' "${SCRIPT_DIR}/supervisor-doctor.sh"
    fi
    print_planned_commands
    # Emit a parseable refusal banner. Exit 0 because make-as-driver should
    # treat "no CONFIRM" as a normal informational outcome, not a build
    # failure. Real failures inside the destructive path still exit non-zero.
    printf '\nREFUSAL: CONFIRM=1 not set; refusing to run destructive reset. Re-run with CONFIRM=1 to execute.\n' >&2
    exit 0
fi

if ! require_compose; then
    exit 1
fi

printf 'supervisor-reset: CONFIRM=1 set; proceeding with destructive reset\n'

printf '\n$ docker compose -p %s -f %s down --remove-orphans\n' "${COMPOSE_PROJECT}" "${COMPOSE_FILE}"
docker compose -p "${COMPOSE_PROJECT}" -f "${COMPOSE_FILE}" down --remove-orphans
down_rc=$?
if [[ ${down_rc} -ne 0 ]]; then
    printf 'supervisor-reset: docker compose down exit=%d (continuing — volume removal still attempted)\n' "${down_rc}" >&2
fi

printf '\n$ docker volume rm %s\n' "${VOLUME_NAME}"
docker volume rm "${VOLUME_NAME}"
rm_rc=$?
if [[ ${rm_rc} -ne 0 ]]; then
    # The volume may not exist — that is fine; the goal is "absent".
    printf 'supervisor-reset: docker volume rm exit=%d (likely already absent — continuing)\n' "${rm_rc}" >&2
fi

printf '\n$ DOCKER_GID=%s docker compose -p %s -f %s up --build -d\n' "${DOCKER_GID}" "${COMPOSE_PROJECT}" "${COMPOSE_FILE}"
docker compose -p "${COMPOSE_PROJECT}" -f "${COMPOSE_FILE}" up --build -d
up_rc=$?
if [[ ${up_rc} -ne 0 ]]; then
    printf 'supervisor-reset: docker compose up exit=%d — FAIL\n' "${up_rc}" >&2
    exit 1
fi

# Poll for the socket from inside the main container; the supervisor needs a
# few seconds to spin up, chown /run/lit-ledger, and bind the socket.
printf '\nWaiting up to %ds for %s on %s ...\n' "${POLL_TIMEOUT_SEC}" "${SOCKET_PATH}" "${MAIN_CONTAINER}"
deadline=$(( $(date +%s) + POLL_TIMEOUT_SEC ))
stat_pass=0
while :; do
    if docker exec "${MAIN_CONTAINER}" stat "${SOCKET_PATH}" >/dev/null 2>&1; then
        printf 'PASS: %s reachable from %s\n' "${SOCKET_PATH}" "${MAIN_CONTAINER}"
        stat_pass=1
        break
    fi
    now=$(date +%s)
    if [[ ${now} -ge ${deadline} ]]; then
        printf 'FAIL: %s never appeared on %s within %ds\n' "${SOCKET_PATH}" "${MAIN_CONTAINER}" "${POLL_TIMEOUT_SEC}" >&2
        printf 'Run scripts/supervisor-doctor.sh for a deeper post-mortem.\n' >&2
        exit 1
    fi
    sleep "${POLL_INTERVAL_SEC}"
done

if [[ ${stat_pass} -ne 1 ]]; then
    # Defensive: the loop above should have exited via one of the two paths.
    printf 'supervisor-reset: internal error — stat-poll loop exited without setting stat_pass\n' >&2
    exit 1
fi

# Final verification: stat-pass alone is not proof of reachability — a 0o770
# directory whose group ownership drifted will still allow stat but block
# connect. Re-run the doctor and require a clean "DIAGNOSIS: ok" line.
printf '\nFinal verification — re-running supervisor-doctor.sh\n'
if [[ ! -x "${SCRIPT_DIR}/supervisor-doctor.sh" && ! -r "${SCRIPT_DIR}/supervisor-doctor.sh" ]]; then
    printf 'supervisor-reset: supervisor-doctor.sh missing at %s; cannot run final verification\n' "${SCRIPT_DIR}/supervisor-doctor.sh" >&2
    exit 1
fi
doctor_out="$(bash "${SCRIPT_DIR}/supervisor-doctor.sh" 2>&1)"
printf '%s\n' "${doctor_out}"
diagnosis_line="$(printf '%s\n' "${doctor_out}" | grep -E '^DIAGNOSIS: ' | tail -1)"
if [[ "${diagnosis_line}" != "DIAGNOSIS: ok" ]]; then
    printf '\nFAIL: post-reset doctor reported %q (expected "DIAGNOSIS: ok")\n' "${diagnosis_line}" >&2
    exit 1
fi
printf '\nPASS: %s\n' "${diagnosis_line}"
exit 0
