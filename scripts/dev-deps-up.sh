#!/usr/bin/env bash
# dev-deps-up.sh -- Bring up the dev dependency stack (supervisor sidecar).
# Operators may invoke this directly when they want the deps stack running
# without spawning the rest of `scripts/dev.sh`. `dev.sh` itself uses the
# in-script start_deps_stack helper rather than this wrapper, so the two
# entry points stay independent (a bug in the wrapper does not break dev.sh).
#
# Mirrors start_deps_stack's UID/GID-matching contract: exports RUNTIME_UID
# and RUNTIME_GID (host operator uid/gid), DOCKER_GID (host docker group
# gid), and LIT_LEDGER_REPO_ROOT (so compose bind paths resolve regardless
# of cwd)
# before invoking `docker compose`. See docker/docker-compose.dev-deps.yml
# for the rationale.
# Treats the bundled `lit-ledger-otel` collector from
# docker/docker-compose.yml as a hard prereq when bundled mode is on (the
# default; toggled off by `LIT_LEDGER_OTEL_BUNDLED=false`). Startup
# failures abort with a remediation hint, except for the narrow false-
# negative case where compose reports unhealthy but the container is
# running and the upstream `/tmp/ready` marker is present.
set -euo pipefail
REPO_ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/lib/dev-deps-runtime.sh
source "$REPO_ROOT/scripts/lib/dev-deps-runtime.sh"
export RUNTIME_UID="${RUNTIME_UID:-$(id -u)}"
export RUNTIME_GID="${RUNTIME_GID:-$(id -g)}"
# Resolve via the shared stat-first chain (socket owner → getent group
# docker → 999); see resolve_docker_gid in scripts/lib/dev-deps-runtime.sh.
# Stat-first because the compose file hard-mounts /var/run/docker.sock and a
# stale getent/999 gid on a host whose socket gid differs would re-introduce
# the supervisor EACCES crash-loop.
DOCKER_GID="$(resolve_docker_gid)"
export DOCKER_GID
OTEL_COMPOSE_FILE="$REPO_ROOT/docker/docker-compose.yml"
OTEL_SERVICE_NAME="lit-ledger-otel"
DEPS_COMPOSE_FILE="$REPO_ROOT/docker/docker-compose.dev-deps.yml"
SUPERVISOR_SERVICE_NAME="lit-ledger-supervisor-dev"
SUPERVISOR_SOCKET_PATH="$REPO_ROOT/.dev/run/supervisor.sock"

dev_running_in_container() {
  case "${LIT_LEDGER_DEV_DOCKER_TOPOLOGY:-}" in
    container) return 0 ;;
    native) return 1 ;;
    "") ;;
    *)
      echo "ERROR: LIT_LEDGER_DEV_DOCKER_TOPOLOGY must be 'native' or 'container' when set" >&2
      exit 1
      ;;
  esac
  if [ -f "/.dockerenv" ] || [ -f "/run/.containerenv" ]; then
    return 0
  fi
  if [ -r "/proc/1/cgroup" ] && grep -Eq '(docker|containerd|kubepods|libpod)' /proc/1/cgroup 2>/dev/null; then
    return 0
  fi
  return 1
}

dev_default_host_gateway() {
  local gateway=""
  if command -v ip >/dev/null 2>&1; then
    gateway="$(ip route show default 2>/dev/null | awk 'NR == 1 { print $3 }' || true)"
  fi
  if [ -n "$gateway" ]; then
    printf '%s\n' "$gateway"
    return 0
  fi
  printf 'host.docker.internal\n'
}

dev_host_bind_ip_for_endpoint() {
  local endpoint_host="$1"
  if command -v python3 >/dev/null 2>&1; then
    python3 -c "import ipaddress, sys; ipaddress.ip_address(sys.argv[1])" "$endpoint_host" >/dev/null 2>&1 || return 1
    printf '%s\n' "$endpoint_host"
    return 0
  fi
  case "$endpoint_host" in
    *[!0-9.]*)
      return 1
      ;;
    *)
      printf '%s\n' "$endpoint_host"
      ;;
  esac
}

dev_host_repo_root() {
  if dev_running_in_container; then
    if [ -z "${LIT_LEDGER_DOCKER_HOST_REPO_ROOT:-}" ]; then
      echo "ERROR: container dev dependency startup requires LIT_LEDGER_DOCKER_HOST_REPO_ROOT" >&2
      echo "       The supervisor talks to the host Docker daemon, so compose bind sources must be host filesystem paths, not this container's $REPO_ROOT path." >&2
      echo "       Remediation: set LIT_LEDGER_DOCKER_HOST_REPO_ROOT to the host path that is mounted at $REPO_ROOT in this container." >&2
      return 1
    fi
    printf '%s\n' "$LIT_LEDGER_DOCKER_HOST_REPO_ROOT"
    return 0
  fi
  printf '%s\n' "$REPO_ROOT"
}

prepare_native_repo_backed_dev_paths() {
  if dev_running_in_container; then
    return 0
  fi

  mkdir -p \
    "$REPO_ROOT/.dev/run" \
    "$REPO_ROOT/data/calibre-config"
  if dev_dep_state_should_prepare_native_repo_ollama_bind_path "$REPO_ROOT"; then
    mkdir -p "$REPO_ROOT/.dev/state/ollama"
  fi
  if ! chmod 0775 "$REPO_ROOT/.dev/run"; then
    echo "WARN: unable to chmod 0775 $REPO_ROOT/.dev/run (continuing with existing permissions)" >&2
    echo "      Remediation: if ownership drifted, run: chown $(id -u):$(id -g) \"$REPO_ROOT/.dev/run\" && chmod 0775 \"$REPO_ROOT/.dev/run\"" >&2
  fi
}

is_positive_int() {
  [[ "$1" =~ ^[0-9]+$ ]] && [ "$1" -gt 0 ]
}

is_tcp_port() {
  is_positive_int "$1" && [ "$1" -le 65535 ]
}

require_tcp_port() {
  local value="$1"
  local name="$2"
  if ! is_tcp_port "$value"; then
    echo "ERROR: $name must be a TCP port between 1 and 65535 (received: '$value')" >&2
    return 1
  fi
}

find_free_port() {
  local start="${1:?start port required}"
  local host="${2:-127.0.0.1}"
  local port="$start"
  local attempts=0
  local loopback=false
  if [ "$host" = "127.0.0.1" ] || [ "$host" = "localhost" ]; then
    loopback=true
  fi

  while [ "$attempts" -lt 100 ]; do
    if [ "$port" -gt 65535 ]; then
      echo "ERROR: port search exceeded valid range (65535)" >&2
      return 1
    fi
    if [ "$loopback" = true ] && (echo >/dev/tcp/"$host"/"$port") 2>/dev/null; then
      port=$((port + 1))
      attempts=$((attempts + 1))
      continue
    fi

    if ! command -v python3 >/dev/null 2>&1; then
      if [ "$loopback" = false ]; then
        echo "ERROR: port probing for non-loopback host '$host' requires python3; refusing to guess when python3 is unavailable" >&2
        return 1
      fi
      echo "$port"
      return 0
    fi

    if [ "$loopback" = true ]; then
      if python3 -c "
import socket, sys
host = sys.argv[1]
port = int(sys.argv[2])
for family, socktype, proto, _, sockaddr in socket.getaddrinfo(host, port, type=socket.SOCK_STREAM):
    s = socket.socket(family, socktype, proto)
    try:
        s.bind(sockaddr)
        sys.exit(0)
    except OSError:
        pass
    finally:
        s.close()
sys.exit(1)
" "$host" "$port" 2>/dev/null; then
        echo "$port"
        return 0
      else
        port=$((port + 1))
        attempts=$((attempts + 1))
        continue
      fi
    fi
    if python3 -c "
import socket, sys
host = sys.argv[1]
port = int(sys.argv[2])
occupied = False
for family, socktype, proto, _, sockaddr in socket.getaddrinfo(host, port, type=socket.SOCK_STREAM):
    s = socket.socket(family, socktype, proto)
    s.settimeout(0.2)
    try:
        if s.connect_ex(sockaddr) == 0:
            occupied = True
            break
    except OSError:
        pass
    finally:
        s.close()
sys.exit(1 if occupied else 0)
" "$host" "$port" 2>/dev/null; then
      echo "$port"
      return 0
    else
      port=$((port + 1))
      attempts=$((attempts + 1))
      continue
    fi
  done

  echo "ERROR: could not find a free port after 100 attempts starting at $start" >&2
  return 1
}

format_url_host() {
  local host="${1:?host required}"
  case "$host" in
    \[*\]) printf '%s\n' "$host" ;;
    *:*) printf '[%s]\n' "$host" ;;
    *) printf '%s\n' "$host" ;;
  esac
}

select_free_port_env() {
  local env_name="${1:?env name required}"
  local default_port="${2:?default port required}"
  local label="${3:-$env_name}"
  local probe_host="${4:-127.0.0.1}"
  local existing_value="${!env_name:-}"

  require_tcp_port "$default_port" "$label default port" || return 1

  if [ -n "$existing_value" ]; then
    require_tcp_port "$existing_value" "$env_name" || return 1
    return 0
  fi

  local selected
  selected="$(find_free_port "$default_port" "$probe_host")" || return 1
  export "$env_name=$selected"
  if [ "$selected" != "$default_port" ]; then
    echo "[dev-deps-up.sh] $label default port $default_port is unavailable on $probe_host; using $selected" >&2
  fi
}

select_dev_dep_host_ports() {
  local probe_host="${SUPERVISOR_ENDPOINT_HOST:-127.0.0.1}"
  select_free_port_env SUPERVISOR_CALIBRE_HOST_PORT 8181 "Calibre" "$probe_host" || return 1
  select_free_port_env SUPERVISOR_OLLAMA_HOST_PORT 11434 "Ollama" "$probe_host" || return 1
}

prepare_native_repo_backed_dev_paths
HOST_REPO_ROOT="$(dev_host_repo_root)"
export LIT_LEDGER_REPO_ROOT="$HOST_REPO_ROOT"
export SUPERVISOR_CALIBRE_CONFIG_HOST_PATH="${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-$HOST_REPO_ROOT/data/calibre-config}"
export SUPERVISOR_OLLAMA_STORAGE_MODE="${SUPERVISOR_OLLAMA_STORAGE_MODE:-bind}"
export SUPERVISOR_OLLAMA_DATA_HOST_PATH="${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-$HOST_REPO_ROOT/.dev/state/ollama}"
export SUPERVISOR_ENDPOINT_MODE="${SUPERVISOR_ENDPOINT_MODE:-host}"
if dev_running_in_container; then
  endpoint_host="$(dev_default_host_gateway)"
  export SUPERVISOR_ENDPOINT_HOST="${SUPERVISOR_ENDPOINT_HOST:-$endpoint_host}"
  if [ -z "${SUPERVISOR_HOST_BIND_IP:-}" ]; then
    if ! bind_ip="$(dev_host_bind_ip_for_endpoint "$SUPERVISOR_ENDPOINT_HOST")"; then
      echo "ERROR: container dev dependency endpoint host '$SUPERVISOR_ENDPOINT_HOST' is not an IP literal, so dev-deps-up.sh cannot derive a safe Docker HostIP binding" >&2
      echo "       Remediation: set SUPERVISOR_HOST_BIND_IP to the Docker host-gateway IP reachable from this container." >&2
      exit 1
    fi
    export SUPERVISOR_HOST_BIND_IP="$bind_ip"
  fi
  if [ "$SUPERVISOR_HOST_BIND_IP" = "0.0.0.0" ]; then
    echo "WARN: container dev dependency ports are bound on all host interfaces because SUPERVISOR_HOST_BIND_IP=0.0.0.0 was set explicitly" >&2
    echo "      Remediation: set SUPERVISOR_HOST_BIND_IP to the Docker host-gateway IP to narrow exposure." >&2
  fi
else
  export SUPERVISOR_HOST_BIND_IP="${SUPERVISOR_HOST_BIND_IP:-127.0.0.1}"
  export SUPERVISOR_ENDPOINT_HOST="${SUPERVISOR_ENDPOINT_HOST:-127.0.0.1}"
fi
select_dev_dep_host_ports
endpoint_url_host="$(format_url_host "$SUPERVISOR_ENDPOINT_HOST")"
export OLLAMA_URL="${OLLAMA_URL:-http://${endpoint_url_host}:${SUPERVISOR_OLLAMA_HOST_PORT:-11434}}"
echo "[dev-deps-up.sh] dev deps endpoints: calibre=https://${endpoint_url_host}:${SUPERVISOR_CALIBRE_HOST_PORT} ollama=${OLLAMA_URL}"

# Sourced helper exposes is_truthy_bool / is_falsy_bool with a
# truthy/falsy alias set kept in lockstep with the Go-side parser at
# internal/observability/otel.go::parseLitLedgerBool. Centralised so a
# wrapper-vs-runtime divergence (shell skips collector but Go defaults
# to true) cannot recur.
# shellcheck source=scripts/lib/otel-bundled-env.sh
source "$REPO_ROOT/scripts/lib/otel-bundled-env.sh"

emit_otel_startup_diagnostics() {
  echo "       --- otel container diagnostics ---" >&2
  echo "       compose ps:" >&2
  docker compose -f "$OTEL_COMPOSE_FILE" ps "$OTEL_SERVICE_NAME" >&2 2>&1 || true
  echo "       inspect status/health:" >&2
  docker inspect --format 'status={{.State.Status}} health={{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}} started={{.State.StartedAt}}' "$OTEL_SERVICE_NAME" >&2 2>&1 || true
  echo "       healthcheck log (last 6):" >&2
  docker inspect --format '{{if .State.Health}}{{range .State.Health.Log}}{{println .Start " exit=" .ExitCode " output=" .Output}}{{end}}{{else}}<no healthcheck data>{{end}}' "$OTEL_SERVICE_NAME" 2>&1 | tail -n 6 >&2 || true
  echo "       --- end otel container diagnostics ---" >&2
}

emit_supervisor_startup_diagnostics() {
  echo "       --- supervisor startup diagnostics ---" >&2
  echo "       compose ps:" >&2
  docker compose -f "$DEPS_COMPOSE_FILE" ps >&2 2>&1 || true
  echo "       last 50 init/supervisor log lines:" >&2
  docker compose -f "$DEPS_COMPOSE_FILE" logs --no-color --tail=50 lit-ledger-dep-state-init-dev "$SUPERVISOR_SERVICE_NAME" >&2 2>&1 || true
  echo "       --- end supervisor startup diagnostics ---" >&2
}

run_dev_deps_doctor() {
  local reason="${1:-unspecified}"
  local doctor_script="${LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT:-$REPO_ROOT/scripts/dev-deps-doctor.sh}"
  if [ ! -f "$doctor_script" ]; then
    echo "[dev-deps-up.sh] WARN: dev deps doctor script missing: $doctor_script" >&2
    return 0
  fi

  echo "[dev-deps-up.sh] dev deps doctor follows (reason=$reason)" >&2
  local had_errexit=0 rc=0
  if [[ $- == *e* ]]; then
    had_errexit=1
  fi
  set +e
  LIT_LEDGER_DEV_DEPS_DOCTOR_REASON="$reason" \
    LIT_LEDGER_DEV_DEP_STATE_AUTOHEAL_PATH="${DEV_DEP_STATE_PREFLIGHT_PATH:-}" \
    bash "$doctor_script" >&2
  rc=$?
  if [ "$had_errexit" -eq 1 ]; then
    set -e
  fi
  if [ "$rc" -ne 0 ]; then
    echo "[dev-deps-up.sh] WARN: dev deps doctor exited non-zero (exit=$rc)" >&2
  fi
  echo "[dev-deps-up.sh] end dev deps doctor" >&2
  return 0
}

supervisor_socket_ready() {
  local socket_path="${1:?socket path required}"
  [ -S "$socket_path" ] || return 1
  if ! command -v curl >/dev/null 2>&1; then
    echo "ERROR: curl is required to verify supervisor readiness over $socket_path" >&2
    return 1
  fi
  curl --silent --show-error --fail --max-time 1 \
    --unix-socket "$socket_path" \
    http://supervisor/health >/dev/null 2>&1
}

assert_dev_deps_compose_host_path_envs() {
  local expected_calibre_host="$SUPERVISOR_CALIBRE_CONFIG_HOST_PATH"
  local expected_ollama_host="$SUPERVISOR_OLLAMA_DATA_HOST_PATH"
  local resolved_config drift_calibre_line="" drift_ollama_line=""
  local drift_calibre_value="" drift_ollama_value=""

  if resolved_config="$(docker compose -f "$DEPS_COMPOSE_FILE" config 2>/dev/null)"; then
    drift_calibre_line="$(printf '%s\n' "$resolved_config" \
      | grep -E '^[[:space:]-]*SUPERVISOR_CALIBRE_CONFIG_HOST_PATH[[:space:]]*[:=]' \
      | head -n1 || true)"
    drift_ollama_line="$(printf '%s\n' "$resolved_config" \
      | grep -E '^[[:space:]-]*SUPERVISOR_OLLAMA_DATA_HOST_PATH[[:space:]]*[:=]' \
      | head -n1 || true)"
    if [ -n "$drift_calibre_line" ]; then
      drift_calibre_value="${drift_calibre_line#*[:=]}"
      drift_calibre_value="${drift_calibre_value#"${drift_calibre_value%%[![:space:]]*}"}"
      drift_calibre_value="${drift_calibre_value%"${drift_calibre_value##*[![:space:]]}"}"
      drift_calibre_value="${drift_calibre_value%\"}"
      drift_calibre_value="${drift_calibre_value#\"}"
      drift_calibre_value="${drift_calibre_value%\'}"
      drift_calibre_value="${drift_calibre_value#\'}"
    fi
    if [ -n "$drift_ollama_line" ]; then
      drift_ollama_value="${drift_ollama_line#*[:=]}"
      drift_ollama_value="${drift_ollama_value#"${drift_ollama_value%%[![:space:]]*}"}"
      drift_ollama_value="${drift_ollama_value%"${drift_ollama_value##*[![:space:]]}"}"
      drift_ollama_value="${drift_ollama_value%\"}"
      drift_ollama_value="${drift_ollama_value#\"}"
      drift_ollama_value="${drift_ollama_value%\'}"
      drift_ollama_value="${drift_ollama_value#\'}"
    fi

    local drift_failed=0
    if [ -n "$drift_calibre_line" ] && [ -z "$drift_calibre_value" ]; then
      drift_failed=1
    fi
    if [ -n "$drift_ollama_line" ] && [ -z "$drift_ollama_value" ]; then
      drift_failed=1
    fi

    local unexpanded_marker
    unexpanded_marker="$(printf '%s%s' '$' '{')"
    if [ -n "$drift_calibre_value" ] && { [ "$drift_calibre_value" != "$expected_calibre_host" ] || [[ "$drift_calibre_value" == *"$unexpanded_marker"* ]]; }; then
      drift_failed=1
    fi
    if [ -n "$drift_ollama_value" ] && { [ "$drift_ollama_value" != "$expected_ollama_host" ] || [[ "$drift_ollama_value" == *"$unexpanded_marker"* ]]; }; then
      drift_failed=1
    fi
    if [ "$drift_failed" -eq 1 ]; then
      echo "ERROR: dev deps compose env drift detected before bring-up" >&2
      echo "       compose file: $DEPS_COMPOSE_FILE" >&2
      echo "       expected SUPERVISOR_CALIBRE_CONFIG_HOST_PATH=$expected_calibre_host" >&2
      echo "       expected SUPERVISOR_OLLAMA_DATA_HOST_PATH=$expected_ollama_host" >&2
      echo "       resolved env block:" >&2
      [ -n "$drift_calibre_line" ] && echo "         $drift_calibre_line" >&2
      [ -n "$drift_ollama_line" ] && echo "         $drift_ollama_line" >&2
      echo "       Remediation: ensure docker-compose.dev-deps.yml sets each var to" >&2
      echo "                    \${LIT_LEDGER_REPO_ROOT}/data/calibre-config and" >&2
      echo "                    \${LIT_LEDGER_REPO_ROOT}/.dev/state/ollama; do NOT use the" >&2
      echo "                    in-container /var/lib/lit-ledger/* paths (those are" >&2
      echo "                    the supervisor's own view, not host filesystem)." >&2
      return 1
    fi
  else
    echo "ERROR: docker compose config rendering failed; refusing to skip host-path drift check" >&2
    echo "       Remediation: fix docker compose config rendering before retrying startup." >&2
    return 1
  fi
  if [ -z "$drift_calibre_line" ] || [ -z "$drift_ollama_line" ]; then
    echo "ERROR: docker compose config did not surface the required SUPERVISOR_* host-path env lines" >&2
    echo "       Remediation: ensure docker-compose.dev-deps.yml renders SUPERVISOR_CALIBRE_CONFIG_HOST_PATH and SUPERVISOR_OLLAMA_DATA_HOST_PATH explicitly." >&2
    return 1
  fi
}

if ! is_falsy_bool "${LIT_LEDGER_OTEL_BUNDLED-}"; then
  if [ ! -f "$OTEL_COMPOSE_FILE" ]; then
    echo "[dev-deps-up.sh] ERROR: bundled OTEL compose file missing: $OTEL_COMPOSE_FILE" >&2
    echo "       Remediation: set LIT_LEDGER_OTEL_BUNDLED=false (or pass --no-otel to scripts/dev.sh) to skip bundled OTEL bring-up." >&2
    exit 1
  fi
  echo "[dev-deps-up.sh] ensuring bundled OTEL collector ($OTEL_SERVICE_NAME)"
  otel_wait_output_file="$(mktemp)"
  otel_rc=0
  set +e
  docker compose -f "$OTEL_COMPOSE_FILE" up -d --wait "$OTEL_SERVICE_NAME" >"$otel_wait_output_file" 2>&1
  otel_rc=$?
  set -e
  otel_wait_output="$(cat "$otel_wait_output_file")"
  rm -f "$otel_wait_output_file"
  if [ "$otel_rc" -ne 0 ]; then
    # docker compose --wait can report `unhealthy` even after the
    # grafana/otel-lgtm startup sequence has completed. Recover only when we
    # can prove the container is running and the upstream readiness marker
    # exists; otherwise stay fail-loud.
    otel_state="$(docker inspect --format '{{.State.Status}}' "$OTEL_SERVICE_NAME" 2>/dev/null || true)"
    otel_health="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$OTEL_SERVICE_NAME" 2>/dev/null || true)"
    if [ "$otel_state" = "running" ] \
      && [ "$otel_health" = "unhealthy" ] \
      && [[ "$otel_wait_output" == *"unhealthy"* ]] \
      && docker exec "$OTEL_SERVICE_NAME" test -f /tmp/ready >/dev/null 2>&1; then
      echo "[dev-deps-up.sh] WARN: bundled OTEL collector reported unhealthy (docker compose exited $otel_rc), but container is running and /tmp/ready exists; continuing" >&2
      if [[ -n "$otel_wait_output" ]]; then
        echo "       --- compose wait output (last 30 lines) ---" >&2
        printf '%s\n' "$otel_wait_output" | tail -n 30 >&2 || true
        echo "       --- end compose wait output ---" >&2
      fi
      emit_otel_startup_diagnostics
    else
    echo "[dev-deps-up.sh] ERROR: bundled OTEL collector failed to start (docker compose exited $otel_rc)" >&2
    echo "       compose file: $OTEL_COMPOSE_FILE" >&2
    echo "       service: $OTEL_SERVICE_NAME" >&2
    if [[ -n "$otel_wait_output" ]]; then
      echo "       --- compose wait output (last 30 lines) ---" >&2
      printf '%s\n' "$otel_wait_output" | tail -n 30 >&2 || true
      echo "       --- end compose wait output ---" >&2
    fi
    emit_otel_startup_diagnostics
    echo "       --- last 50 log lines ---" >&2
    docker compose -f "$OTEL_COMPOSE_FILE" logs --no-color --tail=50 "$OTEL_SERVICE_NAME" >&2 2>&1 || true
    echo "       --- end log lines ---" >&2
    echo "       Remediation: To disable bundled OTEL collector for this run, set LIT_LEDGER_OTEL_BUNDLED=false or pass --no-otel to scripts/dev.sh. To debug: docker compose -f $OTEL_COMPOSE_FILE logs $OTEL_SERVICE_NAME" >&2
    exit "$otel_rc"
    fi
  fi
else
  echo "[dev-deps-up.sh] LIT_LEDGER_OTEL_BUNDLED opt-out detected (=${LIT_LEDGER_OTEL_BUNDLED-}); skipping bundled OTEL bring-up"
fi

if ! remove_stale_managed_dev_dep_containers "dev-deps-up preflight"; then
  run_dev_deps_doctor "stale-managed-dep-cleanup-failed"
  exit 1
fi
if ! run_dev_dep_state_preflight "$REPO_ROOT" "${LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT:-$REPO_ROOT/scripts/dep-state-init.sh}"; then
  run_dev_deps_doctor "${DEV_DEP_STATE_PREFLIGHT_REASON:-dep-state-preflight-failed}"
  exit 1
fi
assert_dev_deps_compose_host_path_envs || exit 1

echo "[dev-deps-up.sh] starting dev deps stack (RUNTIME_UID=$RUNTIME_UID RUNTIME_GID=$RUNTIME_GID DOCKER_GID=$DOCKER_GID)"
# Mirror dev.sh: rebuild first so local stale images cannot retain old
# supervisor socket-dir chmod semantics.
set +e
docker compose -f "$DEPS_COMPOSE_FILE" up -d --wait --build
deps_rc=$?
set -e
if [ "$deps_rc" -ne 0 ]; then
  echo "[dev-deps-up.sh] ERROR: dev deps stack failed to start (docker compose exited $deps_rc)" >&2
  run_dev_deps_doctor "compose-up-failed"
  exit "$deps_rc"
fi
attempts=0
until supervisor_socket_ready "$SUPERVISOR_SOCKET_PATH" || [ "$attempts" -ge 30 ]; do
  sleep 1
  attempts=$((attempts + 1))
  if [ "$attempts" -ge 5 ]; then
    exited="$(docker compose -f "$DEPS_COMPOSE_FILE" ps --status=exited --quiet 2>/dev/null || true)"
    if [ -n "$exited" ]; then
      echo "[dev-deps-up.sh] ERROR: supervisor container exited before socket appeared (after ${attempts}s)" >&2
      emit_supervisor_startup_diagnostics
      run_dev_deps_doctor "supervisor-exited-before-socket"
      exit 1
    fi
  fi
done
if ! supervisor_socket_ready "$SUPERVISOR_SOCKET_PATH"; then
  echo "[dev-deps-up.sh] ERROR: supervisor socket did not become healthy at $SUPERVISOR_SOCKET_PATH within 30s" >&2
  emit_supervisor_startup_diagnostics
  run_dev_deps_doctor "supervisor-socket-timeout"
  exit 1
fi
exit 0
