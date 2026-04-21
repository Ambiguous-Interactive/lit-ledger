#!/usr/bin/env bash
set -euo pipefail

readonly DEFAULT_FD_SOFT_TARGET=4096
readonly DEFAULT_HEALTH_TIMEOUT_COLD_SEC=60
readonly DEFAULT_HEALTH_TIMEOUT_WARM_SEC=20
readonly DEFAULT_STARTUP_MODE="cold"

CHILD_PIDS=()
STARTUP_STATE="init"
STARTUP_PROFILE="cold"
HEALTH_TIMEOUT_SEC=""
LAST_STARTED_PID=""

set_state() {
  STARTUP_STATE="$1"
  echo "STATE: $STARTUP_STATE"
}

is_positive_int() {
  [[ "$1" =~ ^[0-9]+$ ]] && [ "$1" -gt 0 ]
}

require_positive_int() {
  local value="$1"
  local name="$2"
  if ! is_positive_int "$value"; then
    echo "ERROR: $name must be a positive integer (received: '$value')" >&2
    return 1
  fi
}

resolve_health_timeout() {
  local mode_raw="${ALEX_DEV_STARTUP_MODE:-$DEFAULT_STARTUP_MODE}"
  local mode
  mode="$(printf '%s' "$mode_raw" | tr '[:upper:]' '[:lower:]')"
  local cold_timeout="${ALEX_DEV_HEALTH_TIMEOUT_COLD_SEC:-$DEFAULT_HEALTH_TIMEOUT_COLD_SEC}"
  local warm_timeout="${ALEX_DEV_HEALTH_TIMEOUT_WARM_SEC:-$DEFAULT_HEALTH_TIMEOUT_WARM_SEC}"

  require_positive_int "$cold_timeout" "ALEX_DEV_HEALTH_TIMEOUT_COLD_SEC"
  require_positive_int "$warm_timeout" "ALEX_DEV_HEALTH_TIMEOUT_WARM_SEC"

  case "$mode" in
    cold)
      STARTUP_PROFILE="cold"
      HEALTH_TIMEOUT_SEC="$cold_timeout"
      ;;
    warm)
      STARTUP_PROFILE="warm"
      HEALTH_TIMEOUT_SEC="$warm_timeout"
      ;;
    *)
      echo "ERROR: ALEX_DEV_STARTUP_MODE must be 'cold' or 'warm' (received: '$mode_raw')" >&2
      return 1
      ;;
  esac
}

ensure_required_commands() {
  local backend_only="${1:?backend_only required}"
  local required=(go curl)
  if [ "$backend_only" = false ]; then
    required+=(npm)
  fi

  local cmd
  for cmd in "${required[@]}"; do
    if ! command -v "$cmd" >/dev/null 2>&1; then
      echo "ERROR: required command not found: $cmd" >&2
      return 1
    fi
  done
}

ensure_fd_limit() {
  local os_name
  os_name="$(uname -s 2>/dev/null || echo unknown)"
  case "$os_name" in
    Linux|Darwin) ;;
    *)
      echo "Skipping FD preflight on unsupported OS: $os_name"
      return 0
      ;;
  esac

  local target="${ALEX_DEV_FD_SOFT_TARGET:-$DEFAULT_FD_SOFT_TARGET}"
  require_positive_int "$target" "ALEX_DEV_FD_SOFT_TARGET"

  local soft hard
  soft="$(ulimit -Sn 2>/dev/null || true)"
  hard="$(ulimit -Hn 2>/dev/null || true)"

  if [ -z "$soft" ] || [ -z "$hard" ]; then
    echo "ERROR: unable to read open-file limits via ulimit" >&2
    return 1
  fi

  if [ "$soft" = "unlimited" ]; then
    echo "FD preflight: soft limit already unlimited"
    return 0
  fi

  if ! is_positive_int "$soft"; then
    echo "ERROR: unsupported soft FD limit value from ulimit: '$soft'" >&2
    return 1
  fi

  if [ "$hard" != "unlimited" ] && ! is_positive_int "$hard"; then
    echo "ERROR: unsupported hard FD limit value from ulimit: '$hard'" >&2
    return 1
  fi

  if [ "$soft" -ge "$target" ]; then
    echo "FD preflight: soft limit $soft satisfies target $target"
    return 0
  fi

  local desired="$target"
  if [ "$hard" != "unlimited" ] && [ "$hard" -lt "$desired" ]; then
    desired="$hard"
  fi

  if [ "$desired" -gt "$soft" ]; then
    if ulimit -Sn "$desired" 2>/dev/null; then
      echo "FD preflight: raised soft limit from $soft to $desired"
      soft="$desired"
    else
      echo "FD preflight: unable to raise soft limit automatically (soft=$soft hard=$hard target=$target)" >&2
    fi
  fi

  soft="$(ulimit -Sn 2>/dev/null || true)"
  if [ "$soft" = "unlimited" ]; then
    echo "FD preflight: soft limit is unlimited after adjustment"
    return 0
  fi

  if ! is_positive_int "$soft"; then
    echo "ERROR: soft FD limit became unparsable after adjustment: '$soft'" >&2
    return 1
  fi

  if [ "$soft" -lt "$target" ]; then
    echo "ERROR: open-file soft limit ($soft) is below required target ($target)." >&2
    echo "Remediation:" >&2
    echo "  1) Current hard limit: $hard" >&2
    echo "  2) Try current shell: ulimit -n $target" >&2
    echo "  3) Linux (persistent): update /etc/security/limits.conf and ensure pam_limits is enabled" >&2
    echo "  4) macOS (persistent): use launchctl to raise maxfiles soft/hard limits" >&2
    echo "  5) Re-run this script after increasing limits" >&2
    return 1
  fi
}

find_free_port() {
  local start="${1:?start port required}"
  local port="$start"
  local attempts=0

  while [ "$attempts" -lt 100 ]; do
    if [ "$port" -gt 65535 ]; then
      echo "ERROR: port search exceeded valid range (65535)" >&2
      return 1
    fi
    if (echo >/dev/tcp/127.0.0.1/"$port") 2>/dev/null; then
      port=$((port + 1))
      attempts=$((attempts + 1))
      continue
    fi

    if command -v python3 >/dev/null 2>&1; then
      if python3 -c "
import socket, sys
s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
try:
    s.bind(('127.0.0.1', int(sys.argv[1])))
    s.close()
    sys.exit(0)
except OSError:
    s.close()
    sys.exit(1)
" "$port" 2>/dev/null; then
        echo "$port"
        return 0
      else
        port=$((port + 1))
        attempts=$((attempts + 1))
        continue
      fi
    fi

    echo "$port"
    return 0
  done

  echo "ERROR: could not find a free port after 100 attempts starting at $start" >&2
  return 1
}

wait_healthy() {
  local api_port="${1:?api_port required}"
  local backend_pid="${2:?backend_pid required}"
  local timeout_sec="${3:?timeout_sec required}"

  require_positive_int "$timeout_sec" "health timeout"

  if ! command -v curl >/dev/null 2>&1; then
    echo "ERROR: curl is required but not installed" >&2
    return 1
  fi

  local started_at=$SECONDS

  printf "Waiting for API server to be healthy"
  while true; do
    if ! kill -0 "$backend_pid" 2>/dev/null; then
      local backend_exit
      set +e
      wait "$backend_pid"
      backend_exit=$?
      set -e

      printf " FAILED\n" >&2
      echo "ERROR: backend process exited before becoming healthy (pid=$backend_pid, exit=$backend_exit, state=$STARTUP_STATE)" >&2
      return 1
    fi

    if curl -sf "http://localhost:${api_port}/api/health" >/dev/null 2>&1; then
      printf " ready!\n"
      return 0
    fi

    if [ $((SECONDS - started_at)) -ge "$timeout_sec" ]; then
      printf " TIMEOUT\n" >&2
      echo "ERROR: API server did not become healthy within ${timeout_sec}s (profile=$STARTUP_PROFILE, state=$STARTUP_STATE)" >&2
      return 1
    fi

    printf "."
    sleep 0.5
  done
}

print_clickable_url() {
  local url="${1:?url required}"
  printf '\e]8;;%s\e\\%s\e]8;;\e\\\n' "$url" "$url"
}

# shellcheck disable=SC2317,SC2329  # Invoked indirectly via trap in main.
cleanup() {
  local pid
  for pid in "${CHILD_PIDS[@]}"; do
    if kill -0 "$pid" 2>/dev/null; then
      # Attempt process group kill (works when setsid created a group); fall back to direct kill
      kill -- -"$pid" 2>/dev/null || kill "$pid" 2>/dev/null || true
    fi
  done
}

start_backend() {
  local api_port="${1:?api_port required}"

  # setsid creates a new process group so cleanup can kill go run's child processes
  if command -v setsid >/dev/null 2>&1; then
    setsid env PORT="$api_port" go run -tags fts5 ./cmd/server &
  else
    PORT="$api_port" go run -tags fts5 ./cmd/server &
  fi

  local backend_pid=$!
  CHILD_PIDS+=("$backend_pid")
  LAST_STARTED_PID="$backend_pid"
}

start_frontend() {
  local api_port="${1:?api_port required}"
  local vite_port="${2:?vite_port required}"

  if command -v setsid >/dev/null 2>&1; then
    setsid bash -c "cd web && ALEX_API_PORT=$api_port npm run dev -- --port $vite_port --strictPort false" &
  else
    (cd web && ALEX_API_PORT="$api_port" npm run dev -- --port "$vite_port" --strictPort false) &
  fi

  local frontend_pid=$!
  CHILD_PIDS+=("$frontend_pid")
  LAST_STARTED_PID="$frontend_pid"
}

monitor_children() {
  local backend_pid="${1:?backend_pid required}"
  local frontend_pid="${2:-}"

  while true; do
    if ! kill -0 "$backend_pid" 2>/dev/null; then
      local backend_exit
      set +e
      wait "$backend_pid"
      backend_exit=$?
      set -e
      echo "ERROR: backend process exited unexpectedly (pid=$backend_pid, exit=$backend_exit, state=$STARTUP_STATE)" >&2
      return 1
    fi

    if [ -n "$frontend_pid" ] && ! kill -0 "$frontend_pid" 2>/dev/null; then
      local frontend_exit
      set +e
      wait "$frontend_pid"
      frontend_exit=$?
      set -e
      echo "ERROR: frontend process exited unexpectedly (pid=$frontend_pid, exit=$frontend_exit, state=$STARTUP_STATE)" >&2
      return 1
    fi

    sleep 1
  done
}

main() {
  local backend_only=false

  while [ $# -gt 0 ]; do
    case "$1" in
      --backend-only) backend_only=true; shift ;;
      *) echo "Unknown option: $1" >&2; exit 1 ;;
    esac
  done

  trap cleanup EXIT INT TERM

  set_state "preflight"
  ensure_required_commands "$backend_only"
  ensure_fd_limit

  resolve_health_timeout
  local health_timeout="$HEALTH_TIMEOUT_SEC"
  echo "Startup timeout policy: profile=$STARTUP_PROFILE timeout=${health_timeout}s"

  set_state "select_ports"
  local api_port
  api_port=$(find_free_port 8080)
  echo "API port: $api_port"

  local vite_port=""
  if [ "$backend_only" = false ]; then
    vite_port=$(find_free_port 5173)
    echo "Vite port: $vite_port"
  fi

  set_state "start_backend"
  local backend_pid
  start_backend "$api_port"
  backend_pid="$LAST_STARTED_PID"

  set_state "wait_backend_healthy"
  wait_healthy "$api_port" "$backend_pid" "$health_timeout"

  local frontend_pid=""
  if [ "$backend_only" = false ]; then
    set_state "start_frontend"
    start_frontend "$api_port" "$vite_port"
    frontend_pid="$LAST_STARTED_PID"
  fi

  set_state "running"
  if [ "$backend_only" = true ]; then
    print_clickable_url "http://localhost:${api_port}"
  else
    print_clickable_url "http://localhost:${vite_port}"
  fi

  monitor_children "$backend_pid" "$frontend_pid"
}

if [[ "${BASH_SOURCE[0]}" == "${0}" ]]; then
  main "$@"
fi
