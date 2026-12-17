#!/usr/bin/env bash
# =============================================================================
# supervisor-doctor.sh
#
# Diagnostic tool for the lit-ledger supervisor sidecar socket. Always safe;
# performs no destructive operations. Reports:
#
#   - The runtime group (default gid 1100) on the host, if present.
#   - The lit-ledger_supervisor-socket named docker volume metadata.
#   - The state of /run/lit-ledger/supervisor.sock as observed from BOTH the
#     lit-ledger main container and the lit-ledger-supervisor sidecar.
#   - When both stat probes succeed, an additional connect() probe via
#     `curl --unix-socket ... /health` from the main container, because a
#     stat-able socket is NOT proof of reachability — a stale gid on the
#     directory still allows stat (executable bit) but breaks dial
#     (write/connect bit). The connect probe nails this down.
#
# Emits a single parsed diagnosis line at the end, one of:
#
#   ok
#   volume gid mismatch
#   socket missing
#   supervisor process not running
#   lit-ledger container not running
#   inconclusive
#
# This script is diagnostic, not a gate: it exits 0 unconditionally. Use
# `set -u` (NOT `set -e`) so a single failed `docker exec` (which is normal
# when one of the containers is down) does not abort the report mid-run.
#
# Run via:
#   make supervisor-doctor
#   bash scripts/supervisor-doctor.sh
# =============================================================================
set -u

readonly RUNTIME_GID="${RUNTIME_GID:-1100}"
# Volume name = "<project>_<volume>". The compose file pins `name: lit-ledger`,
# so this prefix is stable across cwds; without that pin the project name
# would default to the directory basename and silently break this constant.
readonly VOLUME_NAME="lit-ledger_supervisor-socket"
readonly MAIN_CONTAINER="lit-ledger"
readonly SUPERVISOR_CONTAINER="lit-ledger-supervisor"
readonly SOCKET_PATH="/run/lit-ledger/supervisor.sock"

# Section helper — prints a banner then runs the supplied command, capturing
# stdout+stderr. We deliberately do NOT abort on failure; the diagnosis logic
# at the bottom of the script consumes the captured exit codes.
section() {
    printf -- '------ %s ------\n' "$1"
}

# Run a command, print its output, and return its exit code. We funnel
# `docker` calls through this so a missing daemon, a missing container, or a
# missing file each produce a visible line in the report rather than
# silently dropping out.
run_capture() {
    local label="$1"
    shift
    printf '$ %s\n' "$*"
    "$@" 2>&1
    local rc=$?
    printf '[%s exit=%d]\n' "$label" "$rc"
    return $rc
}

# -- Tool presence ----------------------------------------------------------
section "tool presence"
if ! command -v docker >/dev/null 2>&1; then
    printf 'docker: NOT FOUND on PATH\n'
    printf '\nDIAGNOSIS: inconclusive\n'
    exit 0
fi
printf 'docker: %s\n' "$(command -v docker)"

# -- Runtime group on host --------------------------------------------------
section "host runtime group (gid=${RUNTIME_GID})"
if command -v getent >/dev/null 2>&1; then
    getent_out="$(getent group "${RUNTIME_GID}" 2>&1)"
    getent_rc=$?
    if [[ ${getent_rc} -eq 0 ]]; then
        printf 'getent group %s: %s\n' "${RUNTIME_GID}" "${getent_out}"
    else
        printf 'getent group %s: not found on host (rc=%d). This is OK — the gid only needs to exist INSIDE the containers.\n' "${RUNTIME_GID}" "${getent_rc}"
    fi
else
    printf 'getent: not available; skipping host group probe\n'
fi

# -- Named volume -----------------------------------------------------------
section "docker volume ${VOLUME_NAME}"
volume_inspect_out="$(docker volume inspect "${VOLUME_NAME}" 2>&1)"
volume_inspect_rc=$?
printf '$ docker volume inspect %s\n' "${VOLUME_NAME}"
printf '%s\n' "${volume_inspect_out}"
printf '[volume-inspect exit=%d]\n' "${volume_inspect_rc}"

# Best-effort: surface the host-side mountpoint inode so operators can spot a
# stale volume mounted by a previous build with a different chown.
if [[ ${volume_inspect_rc} -eq 0 ]]; then
    mountpoint="$(docker volume inspect -f '{{.Mountpoint}}' "${VOLUME_NAME}" 2>/dev/null)"
    if [[ -n "${mountpoint}" ]]; then
        printf 'mountpoint: %s\n' "${mountpoint}"
        if [[ -e "${mountpoint}" ]]; then
            inode="$(stat -c '%i' "${mountpoint}" 2>/dev/null || stat -f '%i' "${mountpoint}" 2>/dev/null || true)"
            owner="$(stat -c '%U:%G uid=%u gid=%g mode=%a' "${mountpoint}" 2>/dev/null || stat -f '%Su:%Sg uid=%u gid=%g mode=%Lp' "${mountpoint}" 2>/dev/null || true)"
            printf 'mountpoint inode: %s\n' "${inode:-unknown}"
            printf 'mountpoint owner: %s\n' "${owner:-unknown}"
        else
            printf 'mountpoint not present on host (containers may not have started yet)\n'
        fi
    fi
fi

# -- Container reachability -------------------------------------------------
# `docker container inspect` exits 0 only when the container exists AND we
# can read its state; rc=1 covers both "missing" and "not running" so we read
# the state field explicitly to disambiguate.
container_running() {
    local name="$1"
    local out rc
    out="$(docker container inspect -f '{{.State.Running}}' "${name}" 2>/dev/null)"
    rc=$?
    if [[ ${rc} -ne 0 ]]; then
        return 1
    fi
    [[ "${out}" == "true" ]]
}

main_running=0
sup_running=0
if container_running "${MAIN_CONTAINER}"; then
    main_running=1
fi
if container_running "${SUPERVISOR_CONTAINER}"; then
    sup_running=1
fi

section "container state"
printf '%s running: %s\n' "${MAIN_CONTAINER}" "$([[ ${main_running} -eq 1 ]] && echo yes || echo no)"
printf '%s running: %s\n' "${SUPERVISOR_CONTAINER}" "$([[ ${sup_running} -eq 1 ]] && echo yes || echo no)"

# -- Socket stat from each container ----------------------------------------
section "socket from ${MAIN_CONTAINER}"
main_stat_rc=2
if [[ ${main_running} -eq 1 ]]; then
    run_capture "main-stat" docker exec "${MAIN_CONTAINER}" stat "${SOCKET_PATH}"
    main_stat_rc=$?
else
    printf 'skipped: %s is not running\n' "${MAIN_CONTAINER}"
fi

section "socket from ${SUPERVISOR_CONTAINER}"
sup_stat_rc=2
if [[ ${sup_running} -eq 1 ]]; then
    run_capture "supervisor-stat" docker exec "${SUPERVISOR_CONTAINER}" stat "${SOCKET_PATH}"
    sup_stat_rc=$?
else
    printf 'skipped: %s is not running\n' "${SUPERVISOR_CONTAINER}"
fi

# -- Best-effort: supervisor process inside the sidecar ---------------------
section "supervisor process inside ${SUPERVISOR_CONTAINER}"
sup_proc_rc=2
if [[ ${sup_running} -eq 1 ]]; then
    # ps may be absent in the supervisor image; pidof / /proc fallback covers
    # both cases. We do not require any of these to succeed for the diagnosis.
    if docker exec "${SUPERVISOR_CONTAINER}" sh -c 'command -v pidof >/dev/null 2>&1' >/dev/null 2>&1; then
        run_capture "supervisor-pidof" docker exec "${SUPERVISOR_CONTAINER}" pidof lit-ledger-supervisor
        sup_proc_rc=$?
    else
        run_capture "supervisor-proc" docker exec "${SUPERVISOR_CONTAINER}" sh -c 'ls /proc 2>/dev/null | grep -E "^[0-9]+$" | head -5'
        sup_proc_rc=$?
    fi
else
    printf 'skipped: %s is not running\n' "${SUPERVISOR_CONTAINER}"
fi

# -- Connect probe (only when both stats succeeded) -------------------------
# A successful stat proves the socket file exists and is searchable, but it
# does NOT prove the main container can connect() to it — a 0o770 directory
# whose group ownership drifted away from the main container's appuser
# group will still allow stat (the parent dir grants traverse via the world
# bit on /run, /run/lit-ledger has 0o770 group=runtime) but block the
# write needed to dial a stream socket.
#
# We use curl --unix-socket because it is the lightest portable HTTP-over-UNIX
# client available; the lit-ledger Dockerfile installs curl explicitly for
# this and the integration test. On any older image without curl the probe
# is treated as "inconclusive for connect" — we do NOT downgrade the
# diagnosis on that path, because absence of curl is not evidence of
# socket trouble.
section "connect probe via ${MAIN_CONTAINER}"
connect_rc=2 # 2 == not run / inconclusive
connect_skipped=0
if [[ ${main_running} -eq 1 && ${main_stat_rc} -eq 0 && ${sup_stat_rc} -eq 0 ]]; then
    if docker exec "${MAIN_CONTAINER}" sh -c 'command -v curl >/dev/null 2>&1' >/dev/null 2>&1; then
        run_capture "main-connect" docker exec "${MAIN_CONTAINER}" \
            curl --silent --show-error --fail --max-time 3 \
            --unix-socket "${SOCKET_PATH}" \
            http://supervisor/health
        connect_rc=$?
    else
        printf 'curl not present inside %s; skipping connect probe (install curl in docker/Dockerfile to enable)\n' "${MAIN_CONTAINER}"
        connect_skipped=1
    fi
else
    printf 'skipped: connect probe only runs when both stats succeed\n'
fi

# -- Diagnosis --------------------------------------------------------------
# Order matters: more specific symptoms first, "ok" last, "inconclusive"
# only when we genuinely could not classify. The grader at the call site
# (operators or automated scripts) parses the trailing line.
diagnosis="inconclusive"
if [[ ${main_running} -eq 0 ]]; then
    diagnosis="lit-ledger container not running"
elif [[ ${sup_running} -eq 0 ]]; then
    diagnosis="supervisor process not running"
elif [[ ${sup_stat_rc} -ne 0 ]]; then
    # Supervisor container is up but cannot see its own socket: most likely
    # the supervisor binary has not (yet) created /run/lit-ledger/supervisor.sock.
    diagnosis="socket missing"
elif [[ ${main_stat_rc} -ne 0 && ${sup_stat_rc} -eq 0 ]]; then
    # Supervisor sees the socket but main does not: classic gid drift, the
    # main container's appuser is not in the runtime group that owns the
    # 0o770 directory.
    diagnosis="volume gid mismatch"
elif [[ ${main_stat_rc} -eq 0 && ${sup_stat_rc} -eq 0 ]]; then
    # Stats agree. Now consult the connect probe: a stat-only "ok" with a
    # failed connect is also a gid mismatch (just one that allows traverse
    # but blocks dial). Treat the probe as authoritative when it ran.
    if [[ ${connect_skipped} -eq 1 ]]; then
        # No curl in the main image — fall back to the stat-only verdict
        # rather than fabricate a diagnosis we cannot support.
        diagnosis="ok"
    elif [[ ${connect_rc} -eq 0 ]]; then
        diagnosis="ok"
    else
        diagnosis="volume gid mismatch"
    fi
fi

# Suppress unused-variable lint: sup_proc_rc is reported above for operators
# but the diagnosis logic intentionally does not key off it.
: "${sup_proc_rc}"

printf '\nDIAGNOSIS: %s\n' "${diagnosis}"
exit 0
