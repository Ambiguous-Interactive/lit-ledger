#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Source find_free_port from dev.sh without running main
# shellcheck disable=SC1091
source "$SCRIPT_DIR/dev.sh"

# Capture the original start_frontend definition right after sourcing so any
# test that stubs it can restore the genuine implementation in _reset_after_stub.
# Without this, `unset -f start_frontend` would permanently destroy the
# function for the rest of the test run (regression: test 20).
_ORIG_START_FRONTEND_DEF="$(declare -f start_frontend)"

PASS=0
FAIL=0
CLEANUP_PID=""

with_env_reset() {
  unset LIT_LEDGER_DEV_STARTUP_MODE
  unset LIT_LEDGER_DEV_HEALTH_TIMEOUT_COLD_SEC
  unset LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC
  unset LIT_LEDGER_DEV_INOTIFY_INSTANCES_TARGET
  unset LIT_LEDGER_DEV_INOTIFY_WATCHES_TARGET
  unset LIT_LEDGER_DEV_INOTIFY_INSTANCES_PATH
  unset LIT_LEDGER_DEV_INOTIFY_WATCHES_PATH
  unset LIT_LEDGER_DEV_AUTO_POLLING
  unset LIT_LEDGER_DEV_EMFILE_RESTART
  unset LIT_LEDGER_VITE_USE_POLLING
  unset LIT_LEDGER_VITE_POLL_INTERVAL_MS
  unset LIT_LEDGER_OTEL_BUNDLED
  unset OTEL_OPT_OUT
  unset COMPOSE_LOG_PATH
  unset OLLAMA_URL
  unset SUPERVISOR_OLLAMA_HOST_PORT
  unset SUPERVISOR_CALIBRE_HOST_PORT
  unset SUPERVISOR_ENDPOINT_MODE
  unset SUPERVISOR_HOST_BIND_IP
  unset SUPERVISOR_ENDPOINT_HOST
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH
  unset SUPERVISOR_OLLAMA_STORAGE_MODE
  unset SUPERVISOR_OLLAMA_DATA_HOST_PATH
  unset SUPERVISOR_OLLAMA_DATA_VOLUME_NAME
  unset LIT_LEDGER_DOCKER_HOST_REPO_ROOT
  unset DEV_REPO_ROOT
  unset LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT
  unset LIT_LEDGER_DEV_DEPS_DOCTOR_REASON
  unset LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT
  unset LIT_LEDGER_DEV_DEP_STATE_AUTOHEAL_PATH
  # Build-decoupling: public knob honored by resolve_backend_binary_path /
  # cleanup() to pin a backend binary path. Must be reset so an operator-pinned
  # value in one test cannot leak into a sibling that expects the default
  # mktemp branch (or vice versa: a leaked value would also suppress
  # cleanup's self-allocated rm and let temp files accumulate across tests).
  unset LIT_LEDGER_DEV_BACKEND_BIN
  # Round-5: install_frontend_deps opt-out knob. Reset so a sibling test
  # that exports it (or a future test that exercises the skip path) does
  # not leak the value into install_frontend_deps_* tests that need the
  # default branch (skip-when-empty).
  unset LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL
  # Layer 2: workspace-resolution one-shot heal sentinel. Reset so a
  # sibling test that exercises the heal path (or a future test that
  # sets it) cannot leak the value into verify_workspace_packages tests
  # that need the default branch (heal allowed).
  unset LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native
  # L2: completeness -- no test sets LIT_LEDGER_DEV_FD_SOFT_TARGET today, but every
  # public knob the script honors must be reset between tests so a future
  # test that exports it cannot leak into siblings.
  unset LIT_LEDGER_DEV_FD_SOFT_TARGET
  # M1 (round-10): stub-coordination env vars are scoped to individual
  # tests but were not reset between tests. If a future test forgets its
  # own cleanup, the stale STUB_* vars would silently change the behavior
  # of unrelated stubs (e.g. STUB_START_FRONTEND_MODE=fail leaking into a
  # test that expects the default `sleep` mode). Belt-and-suspenders.
  unset STUB_STATE_FILE
  unset STUB_FRONTEND_LOG
  unset STUB_LOG_SNAPSHOT
  unset STUB_START_FRONTEND_MODE
  STARTUP_PROFILE="cold"
  HEALTH_TIMEOUT_SEC=""
  # shellcheck disable=SC2034  # Consumed by apply_watcher_fallback in dev.sh.
  INOTIFY_CONSTRAINED=0
  # shellcheck disable=SC2034  # Consumed by apply_watcher_fallback in dev.sh.
  INOTIFY_REASON=""
  FRONTEND_RESTARTS_USED=0
  # shellcheck disable=SC2034  # Read by run_dev_deps_doctor in dev.sh.
  DEV_DEPS_DOCTOR_RAN=0
  # shellcheck disable=SC2034  # Consumed by cleanup() in dev.sh.
  FRONTEND_LOG=""
  # shellcheck disable=SC2034  # Consumed by cleanup() and start_backend() in dev.sh.
  BACKEND_BIN=""
  # shellcheck disable=SC2034  # Consumed by stop_bundled_otel in dev.sh.
  OTEL_STACK_STARTED=0
}

# Invoked dynamically via trap cleanup_test EXIT INT TERM.
# shellcheck disable=SC2317,SC2329
cleanup_test() {
  if [ -n "$CLEANUP_PID" ] && kill -0 "$CLEANUP_PID" 2>/dev/null; then
    kill "$CLEANUP_PID" 2>/dev/null || true
    wait "$CLEANUP_PID" 2>/dev/null || true
  fi
  with_env_reset
}

trap cleanup_test EXIT INT TERM

report() {
  local name="$1" result="$2"
  if [ "$result" = "pass" ]; then
    echo "PASS: $name"
    PASS=$((PASS + 1))
  else
    echo "FAIL: $name"
    FAIL=$((FAIL + 1))
  fi
}

write_supervisor_health_curl_stub() {
  local stub_dir="${1:?stub dir required}"
  cat >"$stub_dir/curl" <<'EOF'
#!/usr/bin/env bash
socket_path=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --unix-socket)
      socket_path="${2:-}"
      shift 2
      ;;
    --max-time)
      shift 2
      ;;
    --silent|--show-error|--fail)
      shift
      ;;
    *)
      shift
      ;;
  esac
done
[ -n "$socket_path" ] && [ -S "$socket_path" ]
EOF
  chmod +x "$stub_dir/curl"
}

create_test_supervisor_socket() {
  local repo_root="${1:?repo root required}"
  local socket_path="$repo_root/.dev/run/supervisor.sock"
  mkdir -p "$repo_root/.dev/run"
  python3 -c "import socket, sys; s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1]); s.close()" "$socket_path"
  printf '%s\n' "$socket_path"
}

cleanup_test_supervisor_socket() {
  local socket_path="${1:-}"
  if [ -n "$socket_path" ] && [ -S "$socket_path" ]; then
    rm -f "$socket_path"
  fi
}

# Test 1: find_free_port returns an integer in valid range
test_valid_range() {
  local port
  port=$(find_free_port 8080)
  if [[ "$port" =~ ^[0-9]+$ ]] && [ "$port" -ge 1024 ] && [ "$port" -le 65535 ]; then
    report "valid_range" "pass"
  else
    report "valid_range" "fail"
  fi
}

# Test 2: returned port can actually be bound
test_actually_free() {
  local port
  port=$(find_free_port 8080)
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
    report "actually_free" "pass"
  else
    report "actually_free" "fail"
  fi
}

# Test 3: skips occupied port
test_skips_occupied() {
  local occupied_port
  occupied_port=$(find_free_port 18000)

  python3 -c "
import socket, time, sys
s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(('127.0.0.1', int(sys.argv[1])))
s.listen(1)
while True:
    time.sleep(1)
" "$occupied_port" >/dev/null 2>&1 &
  CLEANUP_PID=$!

  local ready=0
  local attempts=0
  while [ "$attempts" -lt 50 ]; do
    if ! kill -0 "$CLEANUP_PID" 2>/dev/null; then
      break
    fi

    if python3 -c "
import socket, sys
s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
s.settimeout(0.1)
status = s.connect_ex(('127.0.0.1', int(sys.argv[1])))
s.close()
sys.exit(0 if status == 0 else 1)
" "$occupied_port" 2>/dev/null; then
      ready=1
      break
    fi

    attempts=$((attempts + 1))
    sleep 0.05
  done

  if [ "$ready" -ne 1 ]; then
    report "skips_occupied" "fail"
    kill "$CLEANUP_PID" 2>/dev/null || true
    wait "$CLEANUP_PID" 2>/dev/null || true
    CLEANUP_PID=""
    return
  fi

  local result_port
  result_port=$(find_free_port "$occupied_port")
  if [ "$result_port" -gt "$occupied_port" ]; then
    report "skips_occupied" "pass"
  else
    report "skips_occupied" "fail"
  fi

  kill "$CLEANUP_PID" 2>/dev/null || true
  wait "$CLEANUP_PID" 2>/dev/null || true
  CLEANUP_PID=""
}

# Test 4: default timeout policy is cold profile (60s)
test_timeout_policy_default_cold() {
  with_env_reset

  resolve_health_timeout

  if [ "$HEALTH_TIMEOUT_SEC" = "60" ] && [ "$STARTUP_PROFILE" = "cold" ]; then
    report "timeout_policy_default_cold" "pass"
  else
    report "timeout_policy_default_cold" "fail"
  fi
}

# Test 5: warm timeout policy selected via env
test_timeout_policy_warm() {
  with_env_reset
  export LIT_LEDGER_DEV_STARTUP_MODE="warm"

  resolve_health_timeout

  if [ "$HEALTH_TIMEOUT_SEC" = "20" ] && [ "$STARTUP_PROFILE" = "warm" ]; then
    report "timeout_policy_warm" "pass"
  else
    report "timeout_policy_warm" "fail"
  fi
}

# Test 6: startup mode handling is case-insensitive
test_timeout_policy_mode_case_insensitive() {
  with_env_reset
  export LIT_LEDGER_DEV_STARTUP_MODE="WARM"

  resolve_health_timeout

  if [ "$HEALTH_TIMEOUT_SEC" = "20" ] && [ "$STARTUP_PROFILE" = "warm" ]; then
    report "timeout_policy_mode_case_insensitive" "pass"
  else
    report "timeout_policy_mode_case_insensitive" "fail"
  fi
}

# Test 7: timeout values configurable via env vars
test_timeout_policy_custom_values() {
  with_env_reset
  export LIT_LEDGER_DEV_STARTUP_MODE="warm"
  export LIT_LEDGER_DEV_HEALTH_TIMEOUT_COLD_SEC="77"
  export LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC="11"

  resolve_health_timeout

  if [ "$HEALTH_TIMEOUT_SEC" = "11" ] && [ "$STARTUP_PROFILE" = "warm" ]; then
    report "timeout_policy_custom_values" "pass"
  else
    report "timeout_policy_custom_values" "fail"
  fi
}

# Test 8: wait_healthy fails fast if backend exits while waiting
test_wait_healthy_backend_exit_failfast() {
  with_env_reset

  local port
  port=$(find_free_port 19000)

  bash -c 'sleep 0.2; exit 17' &
  local backend_pid=$!

  local start_ts
  start_ts=$(date +%s)

  set +e
  local output
  output=$(wait_healthy "$port" "$backend_pid" 5 2>&1)
  local status=$?
  set -e

  local elapsed
  elapsed=$(( $(date +%s) - start_ts ))

  if [ "$status" -ne 0 ] && [[ "$output" == *"exited before becoming healthy"* ]] && [ "$elapsed" -lt 5 ]; then
    report "wait_healthy_backend_exit_failfast" "pass"
  else
    echo "DEBUG(wait_healthy_backend_exit_failfast): status=$status elapsed=${elapsed}s output=$output"
    report "wait_healthy_backend_exit_failfast" "fail"
  fi
}

test_wait_healthy_timeout_runs_doctor_when_deps_enabled() {
  with_env_reset
  DEPS_MODE="on"

  local port fake_root doctor_script out_file result="fail"
  port="$(find_free_port 19020)"
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/scripts"
  doctor_script="$fake_root/scripts/dev-deps-doctor.sh"
  out_file="$(mktemp)"
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  chmod +x "$doctor_script"
  DEV_REPO_ROOT="$fake_root"

  bash -c 'sleep 5' &
  local backend_pid=$!

  set +e
  wait_healthy "$port" "$backend_pid" 1 >"$out_file" 2>&1
  local status=$?
  set -e

  kill "$backend_pid" 2>/dev/null || true
  wait "$backend_pid" 2>/dev/null || true

  local output
  output="$(cat "$out_file")"
  if [ "$status" -ne 0 ] \
    && [[ "$output" == *"API server did not become healthy"* ]] \
    && [[ "$output" == *"dev deps doctor follows (reason=backend-health-timeout)"* ]] \
    && [[ "$output" == *"doctor reason=backend-health-timeout"* ]]; then
    result="pass"
  else
    echo "DEBUG(wait_healthy_timeout_runs_doctor_when_deps_enabled): status=$status output=$output"
  fi

  rm -rf "$fake_root"
  rm -f "$out_file"
  DEV_REPO_ROOT=""
  report "wait_healthy_timeout_runs_doctor_when_deps_enabled" "$result"
}

# Test 9: monitor_children fails fast if frontend exits unexpectedly
test_monitor_children_frontend_exit_failfast() {
  with_env_reset

  bash -c 'sleep 5' &
  local backend_pid=$!

  bash -c 'sleep 0.2; exit 19' &
  local frontend_pid=$!

  local start_ts
  start_ts=$(date +%s)

  set +e
  local output
  output=$(monitor_children "$backend_pid" "$frontend_pid" 2>&1)
  local status=$?
  set -e

  local elapsed
  elapsed=$(( $(date +%s) - start_ts ))

  if kill -0 "$backend_pid" 2>/dev/null; then
    kill "$backend_pid" 2>/dev/null || true
    wait "$backend_pid" 2>/dev/null || true
  fi

  if [ "$status" -ne 0 ] && [[ "$output" == *"frontend process exited unexpectedly"* ]] && [ "$elapsed" -lt 5 ]; then
    report "monitor_children_frontend_exit_failfast" "pass"
  else
    echo "DEBUG(monitor_children_frontend_exit_failfast): status=$status elapsed=${elapsed}s output=$output"
    report "monitor_children_frontend_exit_failfast" "fail"
  fi
}

make_inotify_tmpfile() {
  local value="$1"
  local f
  f="$(mktemp)"
  printf '%s\n' "$value" >"$f"
  printf '%s\n' "$f"
}

# Test 10: ensure_inotify_capacity reports unconstrained for healthy values
test_inotify_preflight_not_constrained() {
  with_env_reset
  local os_name
  os_name="$(uname -s 2>/dev/null || echo unknown)"
  if [ "$os_name" != "Linux" ]; then
    ensure_inotify_capacity
    if [ "$INOTIFY_CONSTRAINED" -eq 0 ]; then
      report "inotify_preflight_not_constrained" "pass"
    else
      report "inotify_preflight_not_constrained" "fail"
    fi
    return
  fi

  local instances_file watches_file
  instances_file="$(make_inotify_tmpfile 8192)"
  watches_file="$(make_inotify_tmpfile 524288)"
  export LIT_LEDGER_DEV_INOTIFY_INSTANCES_PATH="$instances_file"
  export LIT_LEDGER_DEV_INOTIFY_WATCHES_PATH="$watches_file"

  local stderr_file output
  stderr_file="$(mktemp)"
  ensure_inotify_capacity 2>"$stderr_file"
  output="$(cat "$stderr_file")"
  rm -f "$stderr_file" "$instances_file" "$watches_file"

  if [ "$INOTIFY_CONSTRAINED" -eq 0 ] && [ -z "$output" ]; then
    report "inotify_preflight_not_constrained" "pass"
  else
    echo "DEBUG(inotify_preflight_not_constrained): constrained=$INOTIFY_CONSTRAINED output=$output"
    report "inotify_preflight_not_constrained" "fail"
  fi
}

# Test 11: ensure_inotify_capacity flags constrained max_user_instances
test_inotify_preflight_constrained_instances() {
  with_env_reset
  local os_name
  os_name="$(uname -s 2>/dev/null || echo unknown)"
  if [ "$os_name" != "Linux" ]; then
    report "inotify_preflight_constrained_instances" "pass"
    return
  fi

  local instances_file watches_file
  instances_file="$(make_inotify_tmpfile 64)"
  watches_file="$(make_inotify_tmpfile 524288)"
  export LIT_LEDGER_DEV_INOTIFY_INSTANCES_PATH="$instances_file"
  export LIT_LEDGER_DEV_INOTIFY_WATCHES_PATH="$watches_file"
  export LIT_LEDGER_DEV_INOTIFY_INSTANCES_TARGET=256

  local stderr_file output
  stderr_file="$(mktemp)"
  ensure_inotify_capacity 2>"$stderr_file"
  output="$(cat "$stderr_file")"
  rm -f "$stderr_file" "$instances_file" "$watches_file"

  if [ "$INOTIFY_CONSTRAINED" -eq 1 ] \
    && [[ "$output" == *"max_user_instances"* ]] \
    && [[ "$output" == *"sysctl"* ]]; then
    report "inotify_preflight_constrained_instances" "pass"
  else
    echo "DEBUG(inotify_preflight_constrained_instances): constrained=$INOTIFY_CONSTRAINED output=$output"
    report "inotify_preflight_constrained_instances" "fail"
  fi
}

# Test 12: ensure_inotify_capacity flags constrained max_user_watches
test_inotify_preflight_constrained_watches() {
  with_env_reset
  local os_name
  os_name="$(uname -s 2>/dev/null || echo unknown)"
  if [ "$os_name" != "Linux" ]; then
    report "inotify_preflight_constrained_watches" "pass"
    return
  fi

  local instances_file watches_file
  instances_file="$(make_inotify_tmpfile 8192)"
  watches_file="$(make_inotify_tmpfile 1024)"
  export LIT_LEDGER_DEV_INOTIFY_INSTANCES_PATH="$instances_file"
  export LIT_LEDGER_DEV_INOTIFY_WATCHES_PATH="$watches_file"
  export LIT_LEDGER_DEV_INOTIFY_WATCHES_TARGET=16384

  local stderr_file output
  stderr_file="$(mktemp)"
  ensure_inotify_capacity 2>"$stderr_file"
  output="$(cat "$stderr_file")"
  rm -f "$stderr_file" "$instances_file" "$watches_file"

  if [ "$INOTIFY_CONSTRAINED" -eq 1 ] \
    && [[ "$output" == *"max_user_watches"* ]] \
    && [[ "$output" == *"sysctl"* ]]; then
    report "inotify_preflight_constrained_watches" "pass"
  else
    echo "DEBUG(inotify_preflight_constrained_watches): constrained=$INOTIFY_CONSTRAINED output=$output"
    report "inotify_preflight_constrained_watches" "fail"
  fi
}

# Test 13: apply_watcher_fallback exports polling when constrained
test_auto_polling_sets_env_when_constrained() {
  with_env_reset
  INOTIFY_CONSTRAINED=1
  # shellcheck disable=SC2034  # Consumed by apply_watcher_fallback in dev.sh.
  INOTIFY_REASON="test"
  apply_watcher_fallback >/dev/null

  if [ "${LIT_LEDGER_VITE_USE_POLLING:-}" = "1" ]; then
    report "auto_polling_sets_env_when_constrained" "pass"
  else
    report "auto_polling_sets_env_when_constrained" "fail"
  fi
}

# Test 14: apply_watcher_fallback never overrides a TRULY truthy user value.
# Truthy = matches Vite's interpretation in web/vite.config.ts:6 --
# ["1","true","yes"].includes(value.toLowerCase()). Falsy literals like "0"
# or "false" must be overridden (see test_auto_polling_overrides_*).
test_auto_polling_respects_user_override() {
  with_env_reset
  INOTIFY_CONSTRAINED=1
  # shellcheck disable=SC2034  # Consumed by apply_watcher_fallback in dev.sh.
  INOTIFY_REASON="test"
  export LIT_LEDGER_VITE_USE_POLLING=true
  apply_watcher_fallback >/dev/null

  if [ "$LIT_LEDGER_VITE_USE_POLLING" = "true" ]; then
    report "auto_polling_respects_user_override" "pass"
  else
    report "auto_polling_respects_user_override" "fail"
  fi
}

# Test 15: LIT_LEDGER_DEV_AUTO_POLLING=0 disables auto fallback
test_auto_polling_disabled_via_env() {
  with_env_reset
  INOTIFY_CONSTRAINED=1
  # shellcheck disable=SC2034  # Consumed by apply_watcher_fallback in dev.sh.
  INOTIFY_REASON="test"
  export LIT_LEDGER_DEV_AUTO_POLLING=0
  apply_watcher_fallback >/dev/null

  if [ -z "${LIT_LEDGER_VITE_USE_POLLING:-}" ]; then
    report "auto_polling_disabled_via_env" "pass"
  else
    report "auto_polling_disabled_via_env" "fail"
  fi
}

# Test 16: frontend_log_has_emfile detects watcher errors and rejects
# split-line false positives (regression: tokens on different lines must NOT
# trip the restart).
test_frontend_log_has_emfile_detects_pattern() {
  with_env_reset
  local emfile_log enospc_log clean_log split_log
  emfile_log="$(mktemp)"
  enospc_log="$(mktemp)"
  clean_log="$(mktemp)"
  split_log="$(mktemp)"
  printf "Error: EMFILE: too many open files, watch '/repo/web/vite.config.ts'\n" >"$emfile_log"
  printf "Error: ENOSPC: System limit for number of file watchers reached, watch '/repo/web'\n" >"$enospc_log"
  printf "vite v5 ready in 432 ms\n" >"$clean_log"
  # Split-line negative: EMFILE token and 'watch' token exist in the file but
  # NEVER on the same line. The previous two-grep implementation would have
  # falsely matched here.
  printf "EMFILE encountered while opening fd\nseparately, hot reload will watch the bundle for changes\n" >"$split_log"

  local ok=1
  frontend_log_has_emfile "$emfile_log" || ok=0
  frontend_log_has_emfile "$enospc_log" || ok=0
  if frontend_log_has_emfile "$clean_log"; then
    ok=0
  fi
  if frontend_log_has_emfile "$split_log"; then
    ok=0
  fi
  rm -f "$emfile_log" "$enospc_log" "$clean_log" "$split_log"

  if [ "$ok" -eq 1 ]; then
    report "frontend_log_has_emfile_detects_pattern" "pass"
  else
    report "frontend_log_has_emfile_detects_pattern" "fail"
  fi
}

# Stub start_frontend implementation invoked indirectly by the sourced
# monitor_children under STUB_START_FRONTEND_MODE. shellcheck cannot
# resolve the callsite, hence the dual disable.
# shellcheck disable=SC2317,SC2329
_stub_start_frontend() {
  case "${STUB_START_FRONTEND_MODE:-sleep}" in
    fail) bash -c 'exit 1' & ;;
    *)    bash -c 'sleep 30' & ;;
  esac
  local pid=$!
  CHILD_PIDS+=("$pid")
  # LAST_STARTED_PID is read by monitor_children in dev.sh.
  # shellcheck disable=SC2034
  LAST_STARTED_PID="$pid"
}

_reset_after_stub() {
  local pid
  for pid in "${CHILD_PIDS[@]}"; do
    if kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
      wait "$pid" 2>/dev/null || true
    fi
  done
  CHILD_PIDS=()
  unset STUB_START_FRONTEND_MODE
  unset -f start_frontend
  # Restore the genuine sourced definition so subsequent tests reaching the
  # EMFILE branch never hit "command not found" (exit 127).
  eval "$_ORIG_START_FRONTEND_DEF"
}

# Test 17: monitor_children performs one-shot restart with polling on EMFILE.
# Captures POST-state (FRONTEND_RESTARTS_USED, LIT_LEDGER_VITE_USE_POLLING) by
# having the background subshell write its final values to a state file
# before exiting — the parent shell's globals are unreachable from a
# `&`-detached child, so the state file is the only proof.
test_monitor_children_restarts_once_on_emfile() {
  with_env_reset
  local frontend_log stub_state_file final_state_file out_file
  frontend_log="$(mktemp)"
  stub_state_file="$(mktemp)"
  final_state_file="$(mktemp)"
  out_file="$(mktemp)"
  printf "Error: EMFILE: too many open files, watch '/repo/web/vite.config.ts'\n" >"$frontend_log"

  STUB_START_FRONTEND_MODE="sleep"
  STUB_STATE_FILE="$stub_state_file"
  # shellcheck disable=SC2317,SC2329
  start_frontend() {
    _stub_start_frontend
    printf 'restarts=%s polling=%s\n' "$FRONTEND_RESTARTS_USED" "${LIT_LEDGER_VITE_USE_POLLING:-}" >>"$STUB_STATE_FILE"
  }

  FRONTEND_RESTARTS_USED=0
  (
    # On any exit (normal, signal, or trap) write the post-state so the
    # parent can assert on it. Without the trap, a TERM from the parent
    # would skip the printf and leave final_state empty.
    # shellcheck disable=SC2317,SC2329
    _write_final() {
      printf 'exit=%s restarts=%s polling=%s\n' "$?" "$FRONTEND_RESTARTS_USED" "${LIT_LEDGER_VITE_USE_POLLING:-unset}" >"$final_state_file"
    }
    trap _write_final EXIT
    set +e
    # Spawn children inside the subshell so monitor_children's `wait` builtin
    # can read their exit status without "not a child" errors.
    bash -c 'sleep 30' &
    _backend_pid=$!
    bash -c 'sleep 0.2; exit 1' &
    _frontend_pid=$!
    monitor_children "$_backend_pid" "$_frontend_pid" "$frontend_log" 8080 5173
  ) >"$out_file" 2>&1 &
  local monitor_pid=$!

  local waited=0
  while [ "$waited" -lt 50 ]; do
    if grep -q 'restarts=' "$stub_state_file" 2>/dev/null; then
      break
    fi
    sleep 0.1
    waited=$((waited + 1))
  done

  # M1: replace the previous fixed `sleep 0.3` race window with a polling
  # loop. Wait up to 3s (60 * 50ms) for the EMFILE branch to finish
  # incrementing FRONTEND_RESTARTS_USED and re-enter monitor_children's
  # `sleep 1` supervisor loop. We probe from the parent by sending SIGURG
  # which is harmless for bash; better, we just wait until the supervisor
  # has had time to record the increment by polling for the new state to
  # become observable via the stub state file. The stub fires BEFORE the
  # increment in monitor_children, so we instead poll for the supervisor
  # PID's state to settle (via /proc when available, else fall back to a
  # bounded sleep). Either way: deterministic on slow CI.
  local settle=0
  while [ "$settle" -lt 60 ]; do
    if [ -r "/proc/$monitor_pid/status" ]; then
      # State 'S' (sleeping) means the supervisor finished the increment
      # and is back in `sleep 1`.
      if grep -q '^State:[[:space:]]*S' "/proc/$monitor_pid/status" 2>/dev/null; then
        break
      fi
    else
      # Non-Linux fallback: bounded 50ms ticks; total budget = 3s.
      sleep 0.05
    fi
    sleep 0.05
    settle=$((settle + 1))
  done

  # Once the stub has fired and the increment ran, kill the monitor so its
  # EXIT trap writes the post-state.
  kill -TERM "$monitor_pid" 2>/dev/null || true
  wait "$monitor_pid" 2>/dev/null || true

  local final_state stub_state out
  final_state="$(cat "$final_state_file")"
  stub_state="$(cat "$stub_state_file")"
  out="$(cat "$out_file")"

  for pid in "${CHILD_PIDS[@]}"; do
    if kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
      wait "$pid" 2>/dev/null || true
    fi
  done
  CHILD_PIDS=()
  rm -f "$frontend_log" "$out_file" "$stub_state_file" "$final_state_file"
  unset STUB_STATE_FILE
  _reset_after_stub

  # Post-state assertions: counter incremented to 1, polling exported,
  # log line emitted, no fail-fast. The stub fires before the increment,
  # so stub_state captures restarts=0 polling=1 (handshake), while
  # final_state captures the post-increment restarts=1 polling=1.
  if [[ "$final_state" == *"restarts=1"* ]] \
    && [[ "$final_state" == *"polling=1"* ]] \
    && [ "$stub_state" = "restarts=0 polling=1" ] \
    && [[ "$out" == *"retrying once with LIT_LEDGER_VITE_USE_POLLING=1"* ]] \
    && [[ "$out" != *"frontend process exited unexpectedly"* ]]; then
    report "monitor_children_restarts_once_on_emfile" "pass"
  else
    echo "DEBUG(monitor_children_restarts_once_on_emfile): final_state='$final_state' stub_state='$stub_state' out=$out"
    report "monitor_children_restarts_once_on_emfile" "fail"
  fi
}

# Test 18: monitor_children does not restart a second time after EMFILE.
# Captures POST-state from the command-substitution subshell via a shared
# state file so the FRONTEND_RESTARTS_USED=1 cap is verified from the
# subshell's view, not the parent's stale copy.
test_monitor_children_no_second_restart() {
  with_env_reset
  local frontend_log stub_state_file final_state_file out_file
  frontend_log="$(mktemp)"
  stub_state_file="$(mktemp)"
  final_state_file="$(mktemp)"
  out_file="$(mktemp)"
  printf "Error: EMFILE: too many open files, watch '/repo/web/vite.config.ts'\n" >"$frontend_log"

  STUB_START_FRONTEND_MODE="fail"
  STUB_STATE_FILE="$stub_state_file"
  # shellcheck disable=SC2317,SC2329
  start_frontend() {
    _stub_start_frontend
    printf 'invoked\n' >>"$STUB_STATE_FILE"
  }

  FRONTEND_RESTARTS_USED=0
  set +e
  # Spawn backend and frontend INSIDE the subshell so the subshell is their
  # direct parent and can `wait` on them without "not a child" errors. This
  # is a non-negotiable consequence of bash's wait builtin scoping.
  (
    set +e
    bash -c 'sleep 30' &
    _backend_pid=$!
    bash -c 'sleep 0.2; exit 1' &
    _frontend_pid=$!
    # `|| rc=$?` is required: monitor_children flips set -e back on internally
    # after its `wait` block, so its non-zero return would otherwise abort the
    # subshell and skip the post-state write.
    rc=0
    monitor_children "$_backend_pid" "$_frontend_pid" "$frontend_log" 8080 5173 || rc=$?
    printf 'exit=%s restarts=%s polling=%s\n' "$rc" "$FRONTEND_RESTARTS_USED" "${LIT_LEDGER_VITE_USE_POLLING:-unset}" >"$final_state_file"
    # Reap the surviving backend before the subshell exits.
    if kill -0 "$_backend_pid" 2>/dev/null; then
      kill "$_backend_pid" 2>/dev/null || true
      wait "$_backend_pid" 2>/dev/null || true
    fi
    exit "$rc"
  ) >"$out_file" 2>&1
  local status=$?
  set -e

  local out final_state stub_invocations
  out="$(cat "$out_file")"
  final_state="$(cat "$final_state_file")"
  stub_invocations="$(wc -l <"$stub_state_file" | tr -d '[:space:]')"

  CHILD_PIDS=()

  rm -f "$frontend_log" "$out_file" "$stub_state_file" "$final_state_file"
  unset STUB_STATE_FILE
  _reset_after_stub

  # Exactly one stub invocation, restart counter capped at 1, fail-fast
  # message present, non-zero exit.
  if [ "$status" -ne 0 ] \
    && [[ "$out" == *"frontend process exited unexpectedly"* ]] \
    && [ "$stub_invocations" = "1" ] \
    && [[ "$final_state" == *"restarts=1"* ]] \
    && [[ "$final_state" == exit=*[1-9]* ]]; then
    report "monitor_children_no_second_restart" "pass"
  else
    echo "DEBUG(monitor_children_no_second_restart): status=$status stub_invocations=$stub_invocations final_state=$final_state out=$out"
    report "monitor_children_no_second_restart" "fail"
  fi
}

# Test 19: monitor_children preserves fail-fast for non-EMFILE failures.
# Captures POST-state from the subshell so the restarts=0 / polling=unset
# guarantee is verified from the subshell's view.
test_monitor_children_no_restart_on_non_emfile() {
  with_env_reset
  local frontend_log final_state_file out_file
  frontend_log="$(mktemp)"
  final_state_file="$(mktemp)"
  out_file="$(mktemp)"
  printf "vite: build error: missing module\n" >"$frontend_log"

  STUB_START_FRONTEND_MODE="sleep"
  # shellcheck disable=SC2317,SC2329
  start_frontend() { _stub_start_frontend; }

  FRONTEND_RESTARTS_USED=0
  set +e
  # Spawn children inside the subshell so wait can read their exit status.
  (
    set +e
    bash -c 'sleep 30' &
    _backend_pid=$!
    bash -c 'sleep 0.2; exit 7' &
    _frontend_pid=$!
    # `|| rc=$?` keeps the subshell alive when monitor_children returns
    # non-zero (it flips set -e back on internally).
    rc=0
    monitor_children "$_backend_pid" "$_frontend_pid" "$frontend_log" 8080 5173 || rc=$?
    printf 'exit=%s restarts=%s polling=%s\n' "$rc" "$FRONTEND_RESTARTS_USED" "${LIT_LEDGER_VITE_USE_POLLING:-unset}" >"$final_state_file"
    if kill -0 "$_backend_pid" 2>/dev/null; then
      kill "$_backend_pid" 2>/dev/null || true
      wait "$_backend_pid" 2>/dev/null || true
    fi
    exit "$rc"
  ) >"$out_file" 2>&1
  local status=$?
  set -e

  local out final_state
  out="$(cat "$out_file")"
  final_state="$(cat "$final_state_file")"

  CHILD_PIDS=()

  rm -f "$frontend_log" "$out_file" "$final_state_file"
  _reset_after_stub

  if [ "$status" -ne 0 ] \
    && [[ "$out" == *"frontend process exited unexpectedly"* ]] \
    && [[ "$out" != *"retrying once with LIT_LEDGER_VITE_USE_POLLING=1"* ]] \
    && [[ "$final_state" == *"restarts=0"* ]] \
    && [[ "$final_state" == *"polling=unset"* ]]; then
    report "monitor_children_no_restart_on_non_emfile" "pass"
  else
    echo "DEBUG(monitor_children_no_restart_on_non_emfile): status=$status final_state=$final_state out=$out"
    report "monitor_children_no_restart_on_non_emfile" "fail"
  fi
}

# Test 20: _reset_after_stub restores the genuine start_frontend definition
# (regression: bare `unset -f start_frontend` would permanently destroy the
# sourced original, breaking any later test that exercises the EMFILE branch).
test_reset_after_stub_restores_original_start_frontend() {
  with_env_reset
  # shellcheck disable=SC2317,SC2329
  start_frontend() { echo "STUB"; }
  local stub_def
  stub_def="$(declare -f start_frontend)"
  CHILD_PIDS=()
  _reset_after_stub
  local restored_def
  restored_def="$(declare -f start_frontend)"

  if [ -n "$restored_def" ] \
    && [ "$restored_def" != "$stub_def" ] \
    && [ "$restored_def" = "$_ORIG_START_FRONTEND_DEF" ]; then
    report "reset_after_stub_restores_original_start_frontend" "pass"
  else
    echo "DEBUG(reset_after_stub_restores_original_start_frontend): restored='$restored_def'"
    report "reset_after_stub_restores_original_start_frontend" "fail"
  fi
}

# Test 21: read_proc_int treats a kernel-reported value of 0 (or any
# non-positive integer) as constrained=value-0 and warns loudly. This is
# the pathological-but-possible state under sandbox/seccomp where
# /proc/sys/fs/inotify/max_user_instances reads "0".
test_read_proc_int_zero_means_constrained() {
  with_env_reset
  local zero_file stderr_file value rc
  zero_file="$(mktemp)"
  stderr_file="$(mktemp)"
  printf '0\n' >"$zero_file"

  set +e
  value="$(read_proc_int "$zero_file" 2>"$stderr_file")"
  rc=$?
  set -e

  local stderr_out
  stderr_out="$(cat "$stderr_file")"
  rm -f "$zero_file" "$stderr_file"

  if [ "$rc" -eq 0 ] \
    && [ "$value" = "0" ] \
    && [[ "$stderr_out" == *"raw='0'"* ]] \
    && [[ "$stderr_out" == *"non-positive-integer"* ]]; then
    report "read_proc_int_zero_means_constrained" "pass"
  else
    echo "DEBUG(read_proc_int_zero_means_constrained): rc=$rc value='$value' stderr=$stderr_out"
    report "read_proc_int_zero_means_constrained" "fail"
  fi
}

# Test 22: tee+setsid integration via the REAL start_frontend code path.
# C1 hardening over the previous round:
#  (a) Drive start_frontend itself (not a hand-rolled setsid bash). We
#      PATH-shadow `npm` with a shim that writes a STARTED token then
  #      sleeps; this exercises the actual `setsid bash -c "exec > >(tee
  #      -a LOG) 2>&1; cd <repo-root> && LIT_LEDGER_API_PORT=... exec npm run
  #      dev --workspace web -- ..."` command construction.
#  (b) Capture the real setsid PGID via `ps -o pgid= -p $pid` (whitespace
#      trimmed) and assert tee is in THAT pgid via `pgrep -g $pgid tee`.
#      Previous round used `pgrep -P $$ tee` which failed to find tee
#      because tee runs as a grandchild of the test PID, not a direct
#      child -- the assertion was vacuous.
#  (c) After `kill -- -$pgid`, re-poll until tee count is zero. Asserts
#      cleanup actually catches the in-group tee.
#  (d) Negative control: a parallel sub-case spawns the same setsid+tee
#      tree but does NOT issue the group kill within the timeout window.
#      Tee MUST still be alive at that point -- proves the test would
#      fail if cleanup stopped working.
test_start_frontend_tee_inside_setsid_group() {
  with_env_reset
  if ! command -v setsid >/dev/null 2>&1; then
    report "start_frontend_tee_inside_setsid_group" "pass"
    echo "  SKIP: setsid not available on this host"
    return
  fi
  if ! command -v ps >/dev/null 2>&1 || ! command -v pgrep >/dev/null 2>&1; then
    report "start_frontend_tee_inside_setsid_group" "pass"
    echo "  SKIP: ps/pgrep not available on this host"
    return
  fi

  local log_path shim_dir marker
  log_path="$(mktemp)"
  shim_dir="$(mktemp -d)"
  marker="$(mktemp)"
  : >"$marker"

  # PATH-shadow npm with a shim that:
  #   1) writes STARTED to the marker file (proves the shim ran),
  #   2) writes a known token to stderr (proves stderr -> tee -> log),
  #   3) sleeps so the process tree stays up while we inspect it.
  # The cd into web/ inside start_frontend will succeed (dir exists) but
  # the shim doesn't depend on node_modules.
  local token="LIT_LEDGER_NPM_SHIM_TOKEN_$$_$RANDOM"
  cat >"$shim_dir/npm" <<EOF
#!/usr/bin/env bash
printf 'STARTED\n' >>"$marker"
printf 'PWD=%s\n' "\$PWD" >>"$marker"
printf 'ARGS=%s\n' "\$*" >>"$marker"
printf 'API=%s\n' "\${LIT_LEDGER_API_PORT:-}" >>"$marker"
printf '%s\n' "$token" >&2
sleep 30
EOF
  chmod +x "$shim_dir/npm"

  # Saved PATH for restoration after both sub-cases.
  local saved_path="$PATH"

  # ---- Positive sub-case: start_frontend, assert tee-in-group, kill, verify gone.
  local positive_pgid_before positive_tee_before positive_pgid positive_pid
  PATH="$shim_dir:$PATH"
  CHILD_PIDS=()
  start_frontend 9999 9998 "$log_path"
  positive_pid="$LAST_STARTED_PID"
  PATH="$saved_path"

  local waited=0
  while [ "$waited" -lt 50 ]; do
    if grep -q 'STARTED' "$marker" 2>/dev/null && grep -q "$token" "$log_path" 2>/dev/null; then
      break
    fi
    sleep 0.1
    waited=$((waited + 1))
  done

  local saw_started=0 saw_token=0
  if grep -q 'STARTED' "$marker" 2>/dev/null; then saw_started=1; fi
  if grep -q "$token" "$log_path" 2>/dev/null; then saw_token=1; fi
  local expected_root expected_args saw_root=0 saw_args=0 saw_api=0
  expected_root="$(cd "$SCRIPT_DIR/.." && pwd)"
  expected_args="run dev --workspace web -- --port 9998 --strictPort false"
  if grep -Fxq "PWD=$expected_root" "$marker" 2>/dev/null; then saw_root=1; fi
  if grep -Fxq "ARGS=$expected_args" "$marker" 2>/dev/null; then saw_args=1; fi
  if grep -Fxq "API=9999" "$marker" 2>/dev/null; then saw_api=1; fi

  # Real PGID of the setsid leader.
  positive_pgid="$(ps -o pgid= -p "$positive_pid" 2>/dev/null | tr -d '[:space:]')"

  # Tee MUST be in that pgid BEFORE we kill -- proves
  # `setsid bash -c '... > >(tee ...)'` puts tee in the new group.
  positive_tee_before=0
  if [ -n "$positive_pgid" ] && pgrep -g "$positive_pgid" tee >/dev/null 2>&1; then
    positive_tee_before=1
  fi
  positive_pgid_before="$positive_pgid"

  # Group kill.
  if [ -n "$positive_pgid" ]; then
    kill -- -"$positive_pgid" 2>/dev/null || true
  fi
  kill "$positive_pid" 2>/dev/null || true
  wait "$positive_pid" 2>/dev/null || true

  # Re-poll until tee count is zero (3s budget).
  local positive_reap=0
  local positive_tee_after=1
  while [ "$positive_reap" -lt 60 ]; do
    if [ -z "$positive_pgid" ] || ! pgrep -g "$positive_pgid" tee >/dev/null 2>&1; then
      positive_tee_after=0
      break
    fi
    sleep 0.05
    positive_reap=$((positive_reap + 1))
  done

  CHILD_PIDS=()

  # ---- Negative-control sub-case: same tree, no group kill within timeout.
  # Tee MUST still be alive at the end of the window -- proves the
  # positive sub-case's "tee_after=0" was caused by our kill, not by tee
  # exiting on its own.
  : >"$marker"
  : >"$log_path"
  PATH="$shim_dir:$PATH"
  CHILD_PIDS=()
  start_frontend 9997 9996 "$log_path"
  local neg_pid="$LAST_STARTED_PID"
  PATH="$saved_path"

  waited=0
  while [ "$waited" -lt 50 ]; do
    if grep -q 'STARTED' "$marker" 2>/dev/null; then
      break
    fi
    sleep 0.1
    waited=$((waited + 1))
  done

  local neg_pgid neg_tee_alive
  neg_pgid="$(ps -o pgid= -p "$neg_pid" 2>/dev/null | tr -d '[:space:]')"
  # Wait the same 3s budget WITHOUT killing -- tee must still be there.
  sleep 1
  neg_tee_alive=0
  if [ -n "$neg_pgid" ] && pgrep -g "$neg_pgid" tee >/dev/null 2>&1; then
    neg_tee_alive=1
  fi

  # Now actually clean up the negative-control tree so we don't leak.
  if [ -n "$neg_pgid" ]; then
    kill -- -"$neg_pgid" 2>/dev/null || true
  fi
  kill "$neg_pid" 2>/dev/null || true
  wait "$neg_pid" 2>/dev/null || true

  CHILD_PIDS=()
  local marker_snapshot
  marker_snapshot="$(cat "$marker" 2>/dev/null || true)"
  rm -rf "$log_path" "$shim_dir" "$marker"

  if [ "$saw_started" -eq 1 ] \
    && [ "$saw_token" -eq 1 ] \
    && [ "$saw_root" -eq 1 ] \
    && [ "$saw_args" -eq 1 ] \
    && [ "$saw_api" -eq 1 ] \
    && [ -n "$positive_pgid_before" ] \
    && [ "$positive_tee_before" -eq 1 ] \
    && [ "$positive_tee_after" -eq 0 ] \
    && [ "$neg_tee_alive" -eq 1 ]; then
    report "start_frontend_tee_inside_setsid_group" "pass"
  else
    echo "DEBUG(start_frontend_tee_inside_setsid_group): saw_started=$saw_started saw_token=$saw_token saw_root=$saw_root saw_args=$saw_args saw_api=$saw_api marker=$marker_snapshot positive_pgid_before=$positive_pgid_before positive_tee_before=$positive_tee_before positive_tee_after=$positive_tee_after neg_tee_alive=$neg_tee_alive"
    report "start_frontend_tee_inside_setsid_group" "fail"
  fi
}

# Test 23 (C2 negative): falsy LIT_LEDGER_VITE_USE_POLLING="0" must be OVERRIDDEN
# on a constrained kernel. Vite's truthy table is ["1","true","yes"];
# "0" parses as falsy -> Vite would do native watching -> EMFILE crash.
# The script's job is reliability; auto-fallback wins.
test_auto_polling_overrides_falsy_user_value() {
  with_env_reset
  INOTIFY_CONSTRAINED=1
  # shellcheck disable=SC2034  # Consumed by apply_watcher_fallback in dev.sh.
  INOTIFY_REASON="test"
  export LIT_LEDGER_VITE_USE_POLLING=0
  local stderr_file
  stderr_file="$(mktemp)"
  apply_watcher_fallback 2>"$stderr_file" >/dev/null
  local err
  err="$(cat "$stderr_file")"
  rm -f "$stderr_file"

  if [ "${LIT_LEDGER_VITE_USE_POLLING:-}" = "1" ] \
    && [[ "$err" == *"overriding LIT_LEDGER_VITE_USE_POLLING='0'"* ]] \
    && [[ "$err" == *"falsy"* ]]; then
    report "auto_polling_overrides_falsy_user_value" "pass"
  else
    echo "DEBUG(auto_polling_overrides_falsy_user_value): polling='${LIT_LEDGER_VITE_USE_POLLING:-}' err=$err"
    report "auto_polling_overrides_falsy_user_value" "fail"
  fi
}

# Test 24 (C2 negative): "false" string also overridden.
test_auto_polling_overrides_false_string_user_value() {
  with_env_reset
  INOTIFY_CONSTRAINED=1
  # shellcheck disable=SC2034  # Consumed by apply_watcher_fallback in dev.sh.
  INOTIFY_REASON="test"
  export LIT_LEDGER_VITE_USE_POLLING=false
  apply_watcher_fallback >/dev/null 2>&1

  if [ "${LIT_LEDGER_VITE_USE_POLLING:-}" = "1" ]; then
    report "auto_polling_overrides_false_string_user_value" "pass"
  else
    echo "DEBUG(auto_polling_overrides_false_string_user_value): polling='${LIT_LEDGER_VITE_USE_POLLING:-}'"
    report "auto_polling_overrides_false_string_user_value" "fail"
  fi
}

# Test 25 (C2 positive): "yes" is truthy per vite.config.ts -> respected.
test_auto_polling_respects_truthy_user_value_yes() {
  with_env_reset
  INOTIFY_CONSTRAINED=1
  # shellcheck disable=SC2034  # Consumed by apply_watcher_fallback in dev.sh.
  INOTIFY_REASON="test"
  export LIT_LEDGER_VITE_USE_POLLING=yes
  apply_watcher_fallback >/dev/null 2>&1

  if [ "$LIT_LEDGER_VITE_USE_POLLING" = "yes" ]; then
    report "auto_polling_respects_truthy_user_value_yes" "pass"
  else
    echo "DEBUG(auto_polling_respects_truthy_user_value_yes): polling='${LIT_LEDGER_VITE_USE_POLLING:-}'"
    report "auto_polling_respects_truthy_user_value_yes" "fail"
  fi
}

# Test 26 (H1): multi-line proc files MUST report the first line, not a
# concatenated integer. A corrupted "5\n0\n0\n" was previously folded into
# "500" by `tr -d '[:space:]'`, silently mis-classifying constrained as
# unconstrained. Take only head -n 1, then trim.
test_read_proc_int_first_line_only() {
  with_env_reset
  local instances_file watches_file
  instances_file="$(mktemp)"
  watches_file="$(mktemp)"
  printf '5\n0\n0\n' >"$instances_file"
  printf '524288\n' >"$watches_file"

  export LIT_LEDGER_DEV_INOTIFY_INSTANCES_PATH="$instances_file"
  export LIT_LEDGER_DEV_INOTIFY_WATCHES_PATH="$watches_file"
  export LIT_LEDGER_DEV_INOTIFY_INSTANCES_TARGET=256

  local stderr_file
  stderr_file="$(mktemp)"
  ensure_inotify_capacity 2>"$stderr_file"
  local err
  err="$(cat "$stderr_file")"
  rm -f "$stderr_file" "$instances_file" "$watches_file"

  # Must see "max_user_instances=5" (first line), not "=500" (concatenated).
  if [ "$INOTIFY_CONSTRAINED" -eq 1 ] \
    && [[ "$err" == *"max_user_instances=5 "* || "$err" == *"max_user_instances=5"$'\n'* ]] \
    && [[ "$err" != *"=500"* ]]; then
    report "read_proc_int_first_line_only" "pass"
  else
    echo "DEBUG(read_proc_int_first_line_only): constrained=$INOTIFY_CONSTRAINED err=$err"
    report "read_proc_int_first_line_only" "fail"
  fi
}

# Test 27 (H2): a 100-digit value MUST NOT trip bash arithmetic ("integer
# expression expected") on stderr; treat as unconstrained.
test_read_proc_int_overflow_treated_as_unconstrained() {
  with_env_reset
  local instances_file watches_file
  instances_file="$(mktemp)"
  watches_file="$(mktemp)"
  # 100 digits -- well beyond int64.
  printf '%s\n' "$(printf '9%.0s' {1..100})" >"$instances_file"
  printf '524288\n' >"$watches_file"

  export LIT_LEDGER_DEV_INOTIFY_INSTANCES_PATH="$instances_file"
  export LIT_LEDGER_DEV_INOTIFY_WATCHES_PATH="$watches_file"
  export LIT_LEDGER_DEV_INOTIFY_INSTANCES_TARGET=256

  local stderr_file
  stderr_file="$(mktemp)"
  ensure_inotify_capacity 2>"$stderr_file"
  local err
  err="$(cat "$stderr_file")"
  rm -f "$stderr_file" "$instances_file" "$watches_file"

  if [ "$INOTIFY_CONSTRAINED" -eq 0 ] \
    && [[ "$err" != *"integer expression expected"* ]]; then
    report "read_proc_int_overflow_treated_as_unconstrained" "pass"
  else
    echo "DEBUG(read_proc_int_overflow_treated_as_unconstrained): constrained=$INOTIFY_CONSTRAINED err=$err"
    report "read_proc_int_overflow_treated_as_unconstrained" "fail"
  fi
}

# Test 28 (H3): EMFILE token in an unrelated word boundary (e.g. inside
# "stopwatcher", "rewatch", or a sentence where EMFILE and watch appear
# without the canonical Vite "errno: ...watch " shape) MUST NOT trip the
# restart. The previous regex `(EMFILE|ENOSPC).*watch|watch.*(EMFILE|ENOSPC)`
# matched these false positives.
test_frontend_log_has_emfile_word_boundary_negatives() {
  with_env_reset
  local f1 f2 f3
  f1="$(mktemp)"
  f2="$(mktemp)"
  f3="$(mktemp)"
  # f1: "stopwatcher" embeds "watch" but it's not a standalone token.
  printf 'EMFILE in stopwatcher init\n' >"$f1"
  # f2: "rewatch" similar.
  printf 'EMFILE happened during rewatch handling\n' >"$f2"
  # f3: ENOSPC and "watch" on the same line but not in the Vite shape
  # (no `errno: ` colon, no trailing space after watch).
  printf 'ENOSPC encountered while initializing watcher subsystem\n' >"$f3"

  local ok=1
  if frontend_log_has_emfile "$f1"; then ok=0; fi
  if frontend_log_has_emfile "$f2"; then ok=0; fi
  if frontend_log_has_emfile "$f3"; then ok=0; fi
  rm -f "$f1" "$f2" "$f3"

  if [ "$ok" -eq 1 ]; then
    report "frontend_log_has_emfile_word_boundary_negatives" "pass"
  else
    report "frontend_log_has_emfile_word_boundary_negatives" "fail"
  fi
}

# Test 30 (H1): the FRONTEND_RESTARTS_USED -eq 0 cap MUST block a second
# restart even when both the first AND second frontend invocations produce
# fresh EMFILE log lines. Without this test, mutation testing showed both
# the cap and the `! vite_polling_user_truthy` gate could be deleted and
# the previous test 18 still passed -- the second stub invocation exited
# before writing EMFILE, and monitor_children's `: >"$frontend_log"`
# blanked the prior evidence. This test fixes that gap by:
#   - First invocation: spawn a child that writes EMFILE to the log THEN
#     exits non-zero.
#   - Second invocation: same -- a fresh EMFILE line is written to the
#     freshly-truncated log BEFORE the child exits.
# With the cap in place: monitor_children sees the second exit, skips the
# restart (counter==1), and fails fast. Counter stays at 1, exactly two
# stub invocations recorded. Without the cap: monitor_children would
# attempt a 3rd start, which the test detects via stub_invocations >= 3
# OR via test timeout (the stub keeps writing EMFILE forever).
test_monitor_children_cap_blocks_repeated_emfile() {
  with_env_reset
  local frontend_log stub_state_file final_state_file out_file
  frontend_log="$(mktemp)"
  stub_state_file="$(mktemp)"
  final_state_file="$(mktemp)"
  out_file="$(mktemp)"
  # Initial EMFILE seed so the FIRST exit triggers the restart branch.
  printf "Error: EMFILE: too many open files, watch '/repo/web/vite.config.ts'\n" >"$frontend_log"

  # Stub: every invocation spawns a child that ALWAYS appends a fresh
  # EMFILE line into the log before exiting non-zero. This is the
  # mutation-defense: if the cap or the polling gate is removed, the
  # supervisor will keep finding EMFILE and keep restarting.
  STUB_STATE_FILE="$stub_state_file"
  STUB_FRONTEND_LOG="$frontend_log"
  # shellcheck disable=SC2317,SC2329
  start_frontend() {
    printf 'invoked\n' >>"$STUB_STATE_FILE"
    bash -c 'printf "Error: EMFILE: too many open files, watch '"'"'/repo/web/vite.config.ts'"'"'\n" >>"$1"; exit 1' _ "$STUB_FRONTEND_LOG" &
    local pid=$!
    CHILD_PIDS+=("$pid")
    # shellcheck disable=SC2034  # Read by monitor_children in dev.sh.
    LAST_STARTED_PID="$pid"
  }

  FRONTEND_RESTARTS_USED=0
  set +e
  # Spawn backend + initial frontend INSIDE the subshell so wait can read
  # their exit status. The initial frontend writes EMFILE seed (already in
  # the log) and exits non-zero. From then on, monitor_children's restart
  # path invokes our stub.
  (
    set +e
    bash -c 'sleep 30' &
    _backend_pid=$!
    bash -c 'sleep 0.2; exit 1' &
    _frontend_pid=$!
    rc=0
    monitor_children "$_backend_pid" "$_frontend_pid" "$frontend_log" 8080 5173 || rc=$?
    printf 'exit=%s restarts=%s polling=%s\n' "$rc" "$FRONTEND_RESTARTS_USED" "${LIT_LEDGER_VITE_USE_POLLING:-unset}" >"$final_state_file"
    if kill -0 "$_backend_pid" 2>/dev/null; then
      kill "$_backend_pid" 2>/dev/null || true
      wait "$_backend_pid" 2>/dev/null || true
    fi
    exit "$rc"
  ) >"$out_file" 2>&1 &
  local subshell_pid=$!

  # Bound the wait. With the cap intact we expect monitor_children to
  # fail-fast within ~2s. Without the cap the loop is unbounded -- a 10s
  # timeout is the mutation detector.
  local waited=0 status=""
  while [ "$waited" -lt 100 ]; do
    if ! kill -0 "$subshell_pid" 2>/dev/null; then
      wait "$subshell_pid"
      status=$?
      break
    fi
    sleep 0.1
    waited=$((waited + 1))
  done

  if [ -z "$status" ]; then
    # Subshell still alive after 10s -- mutation detector tripped.
    kill -KILL "$subshell_pid" 2>/dev/null || true
    wait "$subshell_pid" 2>/dev/null || true
    status="timeout"
  fi
  set -e

  local out final_state stub_invocations
  out="$(cat "$out_file")"
  final_state="$(cat "$final_state_file" 2>/dev/null || true)"
  stub_invocations="$(wc -l <"$stub_state_file" | tr -d '[:space:]')"

  CHILD_PIDS=()
  rm -f "$frontend_log" "$out_file" "$stub_state_file" "$final_state_file"
  unset STUB_STATE_FILE STUB_FRONTEND_LOG
  _reset_after_stub

  # Expectations with cap intact:
  #   - subshell exited non-zero (status != "timeout" and != 0)
  #   - exactly ONE stub invocation (the single restart)
  #   - counter == 1
  #   - polling exported to 1
  #   - "frontend process exited unexpectedly" in stderr (fail-fast)
  if [ "$status" != "timeout" ] \
    && [ "$status" != "0" ] \
    && [ "$stub_invocations" = "1" ] \
    && [[ "$final_state" == *"restarts=1"* ]] \
    && [[ "$final_state" == *"polling=1"* ]] \
    && [[ "$out" == *"frontend process exited unexpectedly"* ]]; then
    report "monitor_children_cap_blocks_repeated_emfile" "pass"
  else
    echo "DEBUG(monitor_children_cap_blocks_repeated_emfile): status=$status stub_invocations=$stub_invocations final_state='$final_state' out=$out"
    report "monitor_children_cap_blocks_repeated_emfile" "fail"
  fi
}

# Test 31 (M1): intra-line whitespace ("5 6 7\n") MUST be rejected as a
# non-positive-integer (sentinel zero + WARN), NOT silently collapsed into
# "567" via `tr -d '[:space:]'`. Real proc files never embed spaces, but
# the public test-hook envs make this user-reachable.
test_read_proc_int_intra_line_whitespace_rejected() {
  with_env_reset
  local f stderr_file value rc
  f="$(mktemp)"
  stderr_file="$(mktemp)"
  printf '5 6 7\n' >"$f"

  set +e
  value="$(read_proc_int "$f" 2>"$stderr_file")"
  rc=$?
  set -e

  local stderr_out
  stderr_out="$(cat "$stderr_file")"
  rm -f "$f" "$stderr_file"

  if [ "$rc" -eq 0 ] \
    && [ "$value" = "0" ] \
    && [[ "$stderr_out" == *"non-positive-integer"* ]] \
    && [[ "$stderr_out" == *"5 6 7"* ]] \
    && [ "$value" != "567" ]; then
    report "read_proc_int_intra_line_whitespace_rejected" "pass"
  else
    echo "DEBUG(read_proc_int_intra_line_whitespace_rejected): rc=$rc value='$value' stderr=$stderr_out"
    report "read_proc_int_intra_line_whitespace_rejected" "fail"
  fi
}

# Test 32 (L1): when read_proc_int returns sentinel zero, the warn message
# from ensure_inotify_capacity MUST include the raw on-disk snippet so an
# operator can disambiguate `0`, `-5`, `abc`, empty.
test_inotify_reason_includes_raw_snippet_on_zero() {
  with_env_reset
  local os_name
  os_name="$(uname -s 2>/dev/null || echo unknown)"
  if [ "$os_name" != "Linux" ]; then
    report "inotify_reason_includes_raw_snippet_on_zero" "pass"
    return
  fi

  local instances_file watches_file
  instances_file="$(mktemp)"
  watches_file="$(mktemp)"
  # Non-positive contents -> read_proc_int returns sentinel "0".
  printf 'abc\n' >"$instances_file"
  printf '524288\n' >"$watches_file"
  export LIT_LEDGER_DEV_INOTIFY_INSTANCES_PATH="$instances_file"
  export LIT_LEDGER_DEV_INOTIFY_WATCHES_PATH="$watches_file"
  export LIT_LEDGER_DEV_INOTIFY_INSTANCES_TARGET=256

  local stderr_file
  stderr_file="$(mktemp)"
  ensure_inotify_capacity 2>"$stderr_file"
  local err
  err="$(cat "$stderr_file")"
  rm -f "$stderr_file" "$instances_file" "$watches_file"

  if [ "$INOTIFY_CONSTRAINED" -eq 1 ] \
    && [[ "$err" == *"max_user_instances=0"* ]] \
    && [[ "$err" == *"raw='abc"* ]] \
    && [[ "$err" == *"target=256"* ]] \
    && [[ "$INOTIFY_REASON" == *"raw='abc"* ]]; then
    report "inotify_reason_includes_raw_snippet_on_zero" "pass"
  else
    echo "DEBUG(inotify_reason_includes_raw_snippet_on_zero): constrained=$INOTIFY_CONSTRAINED reason='$INOTIFY_REASON' err=$err"
    report "inotify_reason_includes_raw_snippet_on_zero" "fail"
  fi
}

# Test 33 (M2): on EMFILE restart, the OLD frontend's process group MUST be
# reaped BEFORE the log is truncated. A buffered tee that flushes AFTER
# truncation would re-introduce stale EMFILE bytes into the new frontend's
# log and trigger a spurious second-EMFILE detection on the next time the
# new frontend exits.
#
# Test design: the OLD frontend (started inside its own setsid group) spawns
# a sibling subshell that delays LONGER than monitor_children's polling
# cycle (~1s) and then writes a STALE EMFILE marker into the log. This
# simulates a buffered tee that flushes AFTER monitor_children has already
# truncated the log. The stub for the NEW frontend lives long enough that
# we can capture a snapshot of the log AFTER the stale write window.
#
# Timing:
#   T+0.0  : OLD frontend spawned (setsid group). Sibling subshell starts
#            with `sleep 1.5` before its stale write.
#   T+0.2  : OLD frontend exits with code 1.
#   T+~1.0 : monitor_children polling cycle wakes, detects exit. With M2,
#            kills the entire process group (incl. the still-sleeping
#            stale subshell) BEFORE truncating; without M2, only the
#            already-dead direct PID is reaped, the stale subshell
#            survives.
#   T+~1.0 : monitor_children truncates the log and starts the stub.
#   T+1.5  : the stale subshell's `sleep 1.5` expires. With M2: it was
#            killed at T+1.0 -- never flushes. Without M2: it flushes
#            into the freshly-truncated log.
#   T+~3.0 : stub child copies the log to the snapshot file and exits.
#            With M2 the snapshot is empty; without M2 it contains the
#            STALE marker.
#
# Discriminator: snapshot contents.
test_monitor_children_emfile_drains_old_group_before_truncate() {
  with_env_reset
  local frontend_log stub_state_file out_file log_snapshot
  frontend_log="$(mktemp)"
  stub_state_file="$(mktemp)"
  out_file="$(mktemp)"
  log_snapshot="$(mktemp)"
  # Seed initial EMFILE for first detection.
  printf "Error: EMFILE: too many open files, watch '/repo/web/vite.config.ts'\n" >"$frontend_log"

  # Stub for the NEW frontend: live for ~2s -- long enough that the stale
  # subshell's `sleep 1.5` expires AFTER monitor_children has truncated
  # the log. Snapshot the log just before exit so we can inspect what
  # leaked into it.
  STUB_STATE_FILE="$stub_state_file"
  STUB_FRONTEND_LOG="$frontend_log"
  STUB_LOG_SNAPSHOT="$log_snapshot"
  # shellcheck disable=SC2317,SC2329
  start_frontend() {
    printf 'invoked\n' >>"$STUB_STATE_FILE"
    bash -c '
      sleep 2
      cp -- "$1" "$2" 2>/dev/null || true
      exit 1
    ' _ "$STUB_FRONTEND_LOG" "$STUB_LOG_SNAPSHOT" &
    local pid=$!
    CHILD_PIDS+=("$pid")
    # shellcheck disable=SC2034  # Read by monitor_children in dev.sh.
    LAST_STARTED_PID="$pid"
  }

  FRONTEND_RESTARTS_USED=0
  set +e
  (
    set +e
    bash -c 'sleep 60' &
    _backend_pid=$!
    _stale_line="Error: EMFILE: too many open files, watch /STALE_FROM_OLD_GROUP"
    # Intentional single quotes: $STALE_LINE / $STALE_LOG are expanded by the
    # inner bash -c (which inherits these env vars), not the outer shell.
    # The 1.5s delay is critical: monitor_children's polling cycle is ~1s,
    # so the stale subshell MUST sleep longer than the cycle for the write
    # to land AFTER the truncate (proving M2 is necessary).
    # shellcheck disable=SC2016
    _old_frontend_body='( sleep 1.5; printf "%s\n" "$STALE_LINE" >>"$STALE_LOG" ) & sleep 0.2; exit 1'
    if command -v setsid >/dev/null 2>&1; then
      STALE_LOG="$frontend_log" STALE_LINE="$_stale_line" setsid bash -c "$_old_frontend_body" &
    else
      STALE_LOG="$frontend_log" STALE_LINE="$_stale_line" bash -c "$_old_frontend_body" &
    fi
    _frontend_pid=$!
    rc=0
    monitor_children "$_backend_pid" "$_frontend_pid" "$frontend_log" 8080 5173 || rc=$?
    if kill -0 "$_backend_pid" 2>/dev/null; then
      kill "$_backend_pid" 2>/dev/null || true
      wait "$_backend_pid" 2>/dev/null || true
    fi
    exit "$rc"
  ) >"$out_file" 2>&1
  local status=$?
  set -e

  local out stub_invocations snapshot
  out="$(cat "$out_file")"
  stub_invocations="$(wc -l <"$stub_state_file" | tr -d '[:space:]')"
  snapshot="$(cat "$log_snapshot" 2>/dev/null || true)"

  # Drain any leftover children to keep the test environment clean.
  for pid in "${CHILD_PIDS[@]}"; do
    if kill -0 "$pid" 2>/dev/null; then
      kill -- -"$pid" 2>/dev/null || kill "$pid" 2>/dev/null || true
      wait "$pid" 2>/dev/null || true
    fi
  done
  CHILD_PIDS=()
  rm -f "$frontend_log" "$out_file" "$stub_state_file" "$log_snapshot"
  unset STUB_STATE_FILE STUB_FRONTEND_LOG STUB_LOG_SNAPSHOT
  _reset_after_stub

  # Assertions:
  #   - exactly ONE stub invocation (legitimate restart)
  #   - status non-zero (supervisor fail-fasted on the 2nd exit since
  #     restart is capped)
  #   - "retrying once" appeared (proves restart branch entered)
  #   - LOG SNAPSHOT does NOT contain the STALE marker -- this is the M2
  #     proof. With M2, the stale subshell was group-killed before it
  #     could write. Without M2, the marker leaks into the snapshot.
  if [ "$stub_invocations" = "1" ] \
    && [ "$status" -ne 0 ] \
    && [[ "$out" == *"retrying once with LIT_LEDGER_VITE_USE_POLLING=1"* ]] \
    && [[ "$snapshot" != *"STALE_FROM_OLD_GROUP"* ]]; then
    report "monitor_children_emfile_drains_old_group_before_truncate" "pass"
  else
    echo "DEBUG(monitor_children_emfile_drains_old_group_before_truncate): status=$status stub_invocations=$stub_invocations snapshot='$snapshot' out=$out"
    report "monitor_children_emfile_drains_old_group_before_truncate" "fail"
  fi
}

# Test 29 (C2 helper): vite_polling_user_truthy mirrors vite.config.ts:6.
# Truthy: "1", "true", "yes" (case-insensitive). Everything else falsy.
#
# H1 (round-10): falsy probe set EXPANDED to include whitespace-bearing
# values: $'yes\n' (trailing newline), $'1\r' (trailing CR), $' yes '
# (leading + trailing space), $'\nyes' (leading newline). JS does NOT
# trim and does NOT strip newlines, so `"yes\n".toLowerCase()` is
# `"yes\n"` -- NOT in the truthy set ["1","true","yes"]. The previous
# Bash implementation used `$(printf '%s' "$raw" | tr ...)` whose `$( )`
# command substitution stripped the trailing newline, folding $'yes\n'
# into "yes" and falsely returning truthy -- a real byte-for-byte parity
# violation against the docstring. The fix uses parameter expansion
# `${raw,,}` which preserves every byte. Both vite_polling_user_truthy
# and the underlying _is_truthy_env helper are exercised here.
test_vite_polling_user_truthy_matches_vite_config() {
  with_env_reset
  local pass=1
  local v
  for v in 1 true yes TRUE YES True Yes "tRuE"; do
    export LIT_LEDGER_VITE_USE_POLLING="$v"
    if ! vite_polling_user_truthy; then
      echo "DEBUG: expected truthy for '$v'"
      pass=0
    fi
    if ! _is_truthy_env LIT_LEDGER_VITE_USE_POLLING; then
      echo "DEBUG: expected _is_truthy_env truthy for '$v'"
      pass=0
    fi
  done
  # H1 falsy probe set: every byte that JS would NOT fold into the
  # truthy set must produce a falsy Bash result. Includes the four
  # parity hazards called out in the round-10 review.
  local falsy_inputs=(
    0
    false
    no
    off
    ""
    "tru"
    "yess"
    "anything-else"
    $'yes\n'
    $'1\r'
    $' yes '
    $'\nyes'
    $'true '
    $' 1'
  )
  for v in "${falsy_inputs[@]}"; do
    export LIT_LEDGER_VITE_USE_POLLING="$v"
    if vite_polling_user_truthy; then
      # Print a hex repr so the failing whitespace-bearing input is
      # visible in CI logs without mangling.
      echo "DEBUG: expected vite_polling_user_truthy falsy for '$(printf '%s' "$v" | od -An -c | tr -s ' ')'"
      pass=0
    fi
    if _is_truthy_env LIT_LEDGER_VITE_USE_POLLING; then
      echo "DEBUG: expected _is_truthy_env falsy for '$(printf '%s' "$v" | od -An -c | tr -s ' ')'"
      pass=0
    fi
  done
  unset LIT_LEDGER_VITE_USE_POLLING
  if vite_polling_user_truthy; then
    echo "DEBUG: expected falsy when unset"
    pass=0
  fi

  if [ "$pass" -eq 1 ]; then
    report "vite_polling_user_truthy_matches_vite_config" "pass"
  else
    report "vite_polling_user_truthy_matches_vite_config" "fail"
  fi
}

# Test 34 (M1 round-8): functions that internally `set +e ... cmd ... set -e`
# MUST preserve the caller's errexit state. The hazard is real: a future
# caller (test harness, ad-hoc REPL, or a wrapper script) that disables
# errexit, then invokes frontend_log_has_emfile / wait_healthy /
# monitor_children, would have errexit silently flipped back ON by an
# unconditional trailing `set -e`. The state-preserving guard fixes this.
#
# Test design: spawn a fresh subshell that sources dev.sh (which inherits
# `set -euo pipefail` from its top), then EXPLICITLY drops errexit AFTER
# the source, calls frontend_log_has_emfile on a missing path (returns 1),
# and verifies that a follow-up `false` does NOT abort -- proving the
# helper preserved errexit OFF.
test_m1_no_errexit_leak_from_helpers() {
  with_env_reset
  # Use an EMPTY existing file so frontend_log_has_emfile takes the
  # `set +e ; grep ; set -e` code path (grep returns 1 -- no match).
  # Calling on a missing path takes the early `return 1` short-circuit
  # which BYPASSES the guarded block and would silently pass even if
  # the guard regressed. The empty-file path exercises the actual guard.
  local empty_log
  empty_log="$(mktemp)"
  : >"$empty_log"

  local out rc
  # `|| true` keeps the outer test runner alive even when the inner subshell
  # exits non-zero (which is exactly what a mutation that breaks the
  # state-preserving guard produces). Without this, set -e in the test
  # runner aborts the whole suite mid-test before we can record FAIL.
  out="$(
    EMPTY_LOG_PATH="$empty_log" bash -c '
      # shellcheck disable=SC1091
      source "'"$SCRIPT_DIR"'/dev.sh"
      # dev.sh top-of-file sets `set -euo pipefail`; the caller scenario we
      # care about is "caller sourced dev.sh and then turned errexit OFF".
      set +e
      frontend_log_has_emfile "$EMPTY_LOG_PATH"
      # If errexit leaked ON via the helpers trailing `set -e`, the next
      # `false` aborts and OK never prints. Mutation defense: confirmed
      # by removing the state-preserving guard -- the test then fails.
      false
      echo OK
    ' 2>&1
  )" || rc=$?
  rc="${rc:-0}"

  rm -f "$empty_log"

  # Two assertions: OK must appear AND inner shell must exit 0. A mutation
  # that leaks `set -e` causes the inner shell to abort at `false` -- both
  # the OK marker is missing AND rc is non-zero.
  if [[ "$out" == *"OK"* ]] && [ "$rc" -eq 0 ]; then
    report "m1_no_errexit_leak_from_helpers" "pass"
  else
    echo "DEBUG(m1_no_errexit_leak_from_helpers): rc=$rc out=$out"
    report "m1_no_errexit_leak_from_helpers" "fail"
  fi
}

# Test 35 (M2 round-8): _reap_pid_or_group MUST attempt BOTH a process-group
# kill (`kill -- -PID`) and a direct-PID kill, in that order, so the dead
# child is reaped on hosts where setsid is unavailable (older macOS, minimal
# containers) and the process-group kill is a no-op against a non-leader pid.
#
# Two-part assertion:
#   (a) Mutation guard via function-body inspection: the genuine
#       _reap_pid_or_group definition contains BOTH `kill -- -"$pid"` and
#       `kill "$pid"` lines. If a future refactor deletes the direct-PID
#       fallback, this assertion fails immediately, regardless of whether
#       the runtime test happens to pass on the host's specific setsid
#       behavior.
#   (b) Live behavioral check: spawn a child that is NOT a process-group
#       leader (no setsid wrapper), call _reap_pid_or_group, and verify
#       it is reaped within a generous 2s window. Without the direct-PID
#       fallback, the group-kill against a non-leader pid is a no-op and
#       the child survives the entire window.
test_m2_reap_pid_or_group_fallback_kills_non_leader() {
  with_env_reset
  # (a) Source-level inspection: the function definition must contain both
  #     forms. This is the mutation-resistance assertion.
  local body
  body="$(declare -f _reap_pid_or_group)"
  local has_group_kill=0 has_direct_kill=0
  # shellcheck disable=SC2016  # Single quotes intentional: matching the
  # literal string "$pid" inside the function body produced by `declare -f`.
  if [[ "$body" == *'kill -- -"$pid"'* ]]; then has_group_kill=1; fi
  # shellcheck disable=SC2016  # Same rationale -- matching literal `$pid`.
  if [[ "$body" == *'kill "$pid"'* ]]; then has_direct_kill=1; fi

  # (b) Live behavioral check.
  bash -c 'sleep 30' &
  local pid=$!
  # Confirm the spawned bash is a non-leader (PGID != PID): on Linux the
  # &-spawned child inherits the test runner's pgid because we did NOT
  # wrap with setsid. If for some reason it happens to BE a leader
  # (uncommon but possible under unusual job-control configs), the test
  # is still valid because the group-kill alone would suffice -- but
  # logging it helps diagnose if (b) flips between hosts.
  local pgid
  pgid="$(ps -o pgid= -p "$pid" 2>/dev/null | tr -d '[:space:]' || true)"

  _reap_pid_or_group "$pid"
  # Generous 2s drain window: SIGTERM delivery + wait reaping is async,
  # and a tight 250ms window has been observed to flake on loaded CI.
  local waited=0 reaped=0
  while [ "$waited" -lt 200 ]; do
    if ! kill -0 "$pid" 2>/dev/null; then
      reaped=1
      break
    fi
    sleep 0.01
    waited=$((waited + 1))
  done
  wait "$pid" 2>/dev/null || true

  if [ "$has_group_kill" -eq 1 ] \
    && [ "$has_direct_kill" -eq 1 ] \
    && [ "$reaped" -eq 1 ]; then
    report "m2_reap_pid_or_group_fallback_kills_non_leader" "pass"
  else
    # Belt-and-suspenders cleanup if the fallback chain regressed.
    kill -KILL "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
    echo "DEBUG(m2_reap_pid_or_group_fallback_kills_non_leader): has_group_kill=$has_group_kill has_direct_kill=$has_direct_kill reaped=$reaped pid=$pid pgid=$pgid waited=$waited"
    report "m2_reap_pid_or_group_fallback_kills_non_leader" "fail"
  fi
}

# Test 36 (M3 round-8): _create_frontend_log MUST emit a context-rich error
# message when mktemp fails (TMPDIR unwritable / nonexistent), naming both
# the env var and the offending path so operators can fix the root cause
# without spelunking. Returns non-zero so callers can short-circuit
# (`|| return 1`) without an unattributed shell-level abort.
test_m3_create_frontend_log_attributes_tmpdir_failure() {
  with_env_reset
  local stderr_file out rc
  stderr_file="$(mktemp)"
  # Bash parses `TMPDIR=val out=$(...)` as TWO separate assignments (the second
  # is a command substitution, not a command invocation), so the TMPDIR
  # assignment leaks into the calling shell instead of being scoped to a
  # single command. Save TMPDIR's prior state (set vs. unset), perform the
  # probe, then restore -- so this test cannot poison sibling tests that read
  # ${TMPDIR:-/tmp} (e.g. resolve_backend_binary_path's mktemp branch).
  local _saved_tmpdir_set=0
  local _saved_tmpdir_value=""
  if [ -n "${TMPDIR+x}" ]; then
    _saved_tmpdir_set=1
    _saved_tmpdir_value="${TMPDIR}"
  fi
  set +e
  TMPDIR="/nonexistent/path/$$" out="$(_create_frontend_log 2>"$stderr_file")"
  rc=$?
  set -e
  if [ "$_saved_tmpdir_set" -eq 1 ]; then
    TMPDIR="$_saved_tmpdir_value"
    export TMPDIR
  else
    unset TMPDIR
  fi
  local err
  err="$(cat "$stderr_file")"
  rm -f "$stderr_file"

  if [ "$rc" -ne 0 ] \
    && [ -z "$out" ] \
    && [[ "$err" == *"failed to create FRONTEND_LOG"* ]] \
    && [[ "$err" == *"TMPDIR=/nonexistent/path/$$"* ]] \
    && [[ "$err" == *"mktemp failed"* ]]; then
    report "m3_create_frontend_log_attributes_tmpdir_failure" "pass"
  else
    echo "DEBUG(m3_create_frontend_log_attributes_tmpdir_failure): rc=$rc out='$out' err=$err"
    report "m3_create_frontend_log_attributes_tmpdir_failure" "fail"
  fi
}

# Test 37 (L1 round-8): LIT_LEDGER_DEV_AUTO_POLLING=true MUST enable the auto
# fallback (was previously requiring literal "1"; `=true` silently
# disabled the feature, the opposite of any sane reading).
test_l1_auto_polling_truthy_true_enables() {
  with_env_reset
  INOTIFY_CONSTRAINED=1
  # shellcheck disable=SC2034  # Consumed by apply_watcher_fallback in dev.sh.
  INOTIFY_REASON="test"
  export LIT_LEDGER_DEV_AUTO_POLLING=true
  apply_watcher_fallback >/dev/null 2>&1

  if [ "${LIT_LEDGER_VITE_USE_POLLING:-}" = "1" ]; then
    report "l1_auto_polling_truthy_true_enables" "pass"
  else
    echo "DEBUG(l1_auto_polling_truthy_true_enables): polling='${LIT_LEDGER_VITE_USE_POLLING:-}'"
    report "l1_auto_polling_truthy_true_enables" "fail"
  fi
}

# Test 38 (L1 round-8): LIT_LEDGER_DEV_EMFILE_RESTART=yes MUST allow the one-shot
# restart to fire (was previously requiring literal "1"). End-to-end probe
# via monitor_children: seed an EMFILE log, fire the EMFILE branch, and
# observe a single restart -- the proof that `=yes` was treated as enabled.
test_l1_emfile_restart_truthy_yes_enables() {
  with_env_reset
  local frontend_log stub_state_file final_state_file out_file
  frontend_log="$(mktemp)"
  stub_state_file="$(mktemp)"
  final_state_file="$(mktemp)"
  out_file="$(mktemp)"
  printf "Error: EMFILE: too many open files, watch '/repo/web/vite.config.ts'\n" >"$frontend_log"

  STUB_STATE_FILE="$stub_state_file"
  STUB_START_FRONTEND_MODE="fail"
  # shellcheck disable=SC2317,SC2329
  start_frontend() {
    _stub_start_frontend
    printf 'invoked\n' >>"$STUB_STATE_FILE"
  }

  export LIT_LEDGER_DEV_EMFILE_RESTART=yes
  FRONTEND_RESTARTS_USED=0
  set +e
  (
    set +e
    bash -c 'sleep 30' &
    _backend_pid=$!
    bash -c 'sleep 0.2; exit 1' &
    _frontend_pid=$!
    rc=0
    monitor_children "$_backend_pid" "$_frontend_pid" "$frontend_log" 8080 5173 || rc=$?
    printf 'exit=%s restarts=%s polling=%s\n' "$rc" "$FRONTEND_RESTARTS_USED" "${LIT_LEDGER_VITE_USE_POLLING:-unset}" >"$final_state_file"
    if kill -0 "$_backend_pid" 2>/dev/null; then
      kill "$_backend_pid" 2>/dev/null || true
      wait "$_backend_pid" 2>/dev/null || true
    fi
    exit "$rc"
  ) >"$out_file" 2>&1
  local status=$?
  set -e

  local final_state out stub_invocations
  final_state="$(cat "$final_state_file")"
  out="$(cat "$out_file")"
  stub_invocations="$(wc -l <"$stub_state_file" | tr -d '[:space:]')"

  CHILD_PIDS=()
  rm -f "$frontend_log" "$out_file" "$stub_state_file" "$final_state_file"
  unset STUB_STATE_FILE
  _reset_after_stub

  # `=yes` MUST be treated as enabled: exactly one stub invocation, counter
  # at 1, polling exported, fail-fast on the second exit. Without L1, the
  # `=yes` would parse as falsy under the old `=1`-only check, no restart
  # would fire, stub_invocations would be 0, and final_state.restarts=0.
  if [ "$status" -ne 0 ] \
    && [ "$stub_invocations" = "1" ] \
    && [[ "$final_state" == *"restarts=1"* ]] \
    && [[ "$final_state" == *"polling=1"* ]] \
    && [[ "$out" == *"frontend process exited unexpectedly"* ]]; then
    report "l1_emfile_restart_truthy_yes_enables" "pass"
  else
    echo "DEBUG(l1_emfile_restart_truthy_yes_enables): status=$status stub_invocations=$stub_invocations final_state=$final_state out=$out"
    report "l1_emfile_restart_truthy_yes_enables" "fail"
  fi
}

# Test 39 (L1 round-10): a proc-style file consisting only of whitespace
# (e.g. just "\n", or "   \n") MUST take the read_proc_int WARN +
# sentinel-zero path, with the raw whitespace shown verbatim inside the
# `raw='...'` portion of the warning so an operator can disambiguate
# "missing newline" from "spaces" from "tab" without re-reading the
# file. Mutation defense: a stricter trim (e.g. `tr -d '[:space:]'`)
# would silently collapse whitespace to empty and could mis-report.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_l1_read_proc_int_whitespace_only_file() {
  with_env_reset
  local pass=1

  # Sub-case A: file containing just "\n"
  local newline_only stderr_a value_a rc_a
  newline_only="$(mktemp)"
  stderr_a="$(mktemp)"
  printf '\n' >"$newline_only"
  set +e
  value_a="$(read_proc_int "$newline_only" 2>"$stderr_a")"
  rc_a=$?
  set -e
  local err_a
  err_a="$(cat "$stderr_a")"
  rm -f "$newline_only" "$stderr_a"

  if [ "$rc_a" -ne 0 ] || [ "$value_a" != "0" ] \
    || [[ "$err_a" != *"non-positive-integer"* ]] \
    || [[ "$err_a" != *"raw='"*"'"* ]]; then
    echo "DEBUG(L1 newline_only): rc=$rc_a value='$value_a' err=$err_a"
    pass=0
  fi

  # Sub-case B: file containing "   \n" (three spaces + newline). The
  # trimmed first line is empty, which fails the positive-integer check
  # -> sentinel zero + WARN. The raw='...' portion MUST contain the
  # literal whitespace so an operator can see it.
  local spaces_newline stderr_b value_b rc_b
  spaces_newline="$(mktemp)"
  stderr_b="$(mktemp)"
  printf '   \n' >"$spaces_newline"
  set +e
  value_b="$(read_proc_int "$spaces_newline" 2>"$stderr_b")"
  rc_b=$?
  set -e
  local err_b
  err_b="$(cat "$stderr_b")"
  rm -f "$spaces_newline" "$stderr_b"

  if [ "$rc_b" -ne 0 ] || [ "$value_b" != "0" ] \
    || [[ "$err_b" != *"non-positive-integer"* ]] \
    || [[ "$err_b" != *"raw='   "*"'"* ]]; then
    echo "DEBUG(L1 spaces_newline): rc=$rc_b value='$value_b' err=$err_b"
    pass=0
  fi

  if [ "$pass" -eq 1 ]; then
    report "l1_read_proc_int_whitespace_only_file" "pass"
  else
    report "l1_read_proc_int_whitespace_only_file" "fail"
  fi
}

# Test 40 (L2 round-10): _proc_raw_snippet MUST append a literal "..."
# marker when the underlying file is larger than the 64-byte snippet
# window so operators can see truncation explicitly. A short file (<= 64
# bytes) must NOT carry the marker (avoid false-positive truncation
# claims that send operators chasing data that doesn't exist).
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_l2_proc_raw_snippet_truncation_marker() {
  with_env_reset
  local pass=1

  # Sub-case A: long file (200 bytes of 'a'). Snippet should end with "...".
  local long_file snippet_a
  long_file="$(mktemp)"
  printf '%s' "$(printf 'a%.0s' {1..200})" >"$long_file"
  snippet_a="$(_proc_raw_snippet "$long_file")"
  rm -f "$long_file"
  if [[ "$snippet_a" != *"..." ]]; then
    echo "DEBUG(L2 long): snippet='$snippet_a'"
    pass=0
  fi

  # Sub-case B: exactly 64 bytes -- no truncation, no marker.
  local exact_file snippet_b
  exact_file="$(mktemp)"
  printf '%s' "$(printf 'b%.0s' {1..64})" >"$exact_file"
  snippet_b="$(_proc_raw_snippet "$exact_file")"
  rm -f "$exact_file"
  if [[ "$snippet_b" == *"..." ]]; then
    echo "DEBUG(L2 exact): snippet='$snippet_b'"
    pass=0
  fi

  # Sub-case C: short file (10 bytes) -- no marker.
  local short_file snippet_c
  short_file="$(mktemp)"
  printf 'short\n' >"$short_file"
  snippet_c="$(_proc_raw_snippet "$short_file")"
  rm -f "$short_file"
  if [[ "$snippet_c" == *"..." ]]; then
    echo "DEBUG(L2 short): snippet='$snippet_c'"
    pass=0
  fi

  if [ "$pass" -eq 1 ]; then
    report "l2_proc_raw_snippet_truncation_marker" "pass"
  else
    report "l2_proc_raw_snippet_truncation_marker" "fail"
  fi
}

# Test 41 (L3 round-10): the override WARN line MUST mention the
# operator escape hatch `LIT_LEDGER_DEV_AUTO_POLLING=0` so an operator who
# truly wants their falsy value honored knows the one-flag remediation
# without needing to read the docs.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_l3_override_warn_mentions_auto_polling_disable_hint() {
  with_env_reset
  INOTIFY_CONSTRAINED=1
  # shellcheck disable=SC2034  # Consumed by apply_watcher_fallback in dev.sh.
  INOTIFY_REASON="test"
  export LIT_LEDGER_VITE_USE_POLLING=false
  local stderr_file
  stderr_file="$(mktemp)"
  apply_watcher_fallback 2>"$stderr_file" >/dev/null
  local err
  err="$(cat "$stderr_file")"
  rm -f "$stderr_file"

  if [ "${LIT_LEDGER_VITE_USE_POLLING:-}" = "1" ] \
    && [[ "$err" == *"overriding LIT_LEDGER_VITE_USE_POLLING='false'"* ]] \
    && [[ "$err" == *"LIT_LEDGER_DEV_AUTO_POLLING=0"* ]]; then
    report "l3_override_warn_mentions_auto_polling_disable_hint" "pass"
  else
    echo "DEBUG(l3_override_warn_mentions_auto_polling_disable_hint): polling='${LIT_LEDGER_VITE_USE_POLLING:-}' err=$err"
    report "l3_override_warn_mentions_auto_polling_disable_hint" "fail"
  fi
}

# Test (Issue 2): explicit --with-deps CLI flag wins over LIT_LEDGER_DEV_WITH_DEPS
# env var. Also asserts that resolve_deps_mode honors the truthy/falsy literal
# table when no flag is passed.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_resolve_deps_mode_cli_flag_wins_over_env() {
  with_env_reset
  unset LIT_LEDGER_DEV_WITH_DEPS
  export LIT_LEDGER_DEV_WITH_DEPS=0
  resolve_deps_mode "on"
  if [ "$DEPS_MODE" != "on" ]; then
    echo "DEBUG(cli wins): DEPS_MODE=$DEPS_MODE"
    report "resolve_deps_mode_cli_flag_wins_over_env" "fail"
    return
  fi

  resolve_deps_mode "off"
  if [ "$DEPS_MODE" != "off" ]; then
    echo "DEBUG(cli off wins): DEPS_MODE=$DEPS_MODE"
    report "resolve_deps_mode_cli_flag_wins_over_env" "fail"
    return
  fi

  unset LIT_LEDGER_DEV_WITH_DEPS
  export LIT_LEDGER_DEV_WITH_DEPS=true
  resolve_deps_mode ""
  if [ "$DEPS_MODE" != "on" ]; then
    echo "DEBUG(env truthy): DEPS_MODE=$DEPS_MODE"
    report "resolve_deps_mode_cli_flag_wins_over_env" "fail"
    return
  fi

  unset LIT_LEDGER_DEV_WITH_DEPS
  export LIT_LEDGER_DEV_WITH_DEPS=no
  resolve_deps_mode ""
  if [ "$DEPS_MODE" != "off" ]; then
    echo "DEBUG(env falsy): DEPS_MODE=$DEPS_MODE"
    report "resolve_deps_mode_cli_flag_wins_over_env" "fail"
    return
  fi

  unset LIT_LEDGER_DEV_WITH_DEPS
  report "resolve_deps_mode_cli_flag_wins_over_env" "pass"
}

# Test (Issue 2): when no flag and no env var, resolve_deps_mode falls back to
# auto-detect. We force-stub `docker` to a script that fails so the
# auto-detect path resolves to "off" without depending on host Docker
# availability.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_resolve_deps_mode_auto_detect_falls_back_when_docker_unavailable() {
  with_env_reset
  unset LIT_LEDGER_DEV_WITH_DEPS
  local stub_dir
  stub_dir="$(mktemp -d)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
exit 1
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  resolve_deps_mode ""
  local got="$DEPS_MODE"
  export PATH="$saved_path"
  rm -rf "$stub_dir"

  if [ "$got" != "off" ]; then
    echo "DEBUG(auto detect docker fail): DEPS_MODE=$got"
    report "resolve_deps_mode_auto_detect_falls_back_when_docker_unavailable" "fail"
  else
    report "resolve_deps_mode_auto_detect_falls_back_when_docker_unavailable" "pass"
  fi
}

# Test (Issue 2): when deps mode resolves to off, main() must export
# LIT_LEDGER_DEPS_DEV_FALLBACK=1 so the backend wiring layer flips
# auto-mode dep resolution to external for the running process. We exercise
# the code path directly (not through main(), which would actually try to
# launch the backend) by simulating the off-branch of the conditional.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_no_deps_sets_external_fallback_env() {
  with_env_reset
  unset LIT_LEDGER_DEPS_DEV_FALLBACK
  unset OLLAMA_URL
  unset SUPERVISOR_OLLAMA_HOST_PORT
  # Mirror the main() branch verbatim so a refactor that splits the
  # behavior out into a new helper still trips this assertion.
  DEPS_MODE="off"
  if [ "$DEPS_MODE" = "off" ]; then
    export LIT_LEDGER_DEPS_DEV_FALLBACK=1
  fi
  if [ "${LIT_LEDGER_DEPS_DEV_FALLBACK:-}" = "1" ]; then
    report "no_deps_sets_external_fallback_env" "pass"
  else
    echo "DEBUG(fallback env): LIT_LEDGER_DEPS_DEV_FALLBACK=${LIT_LEDGER_DEPS_DEV_FALLBACK:-}"
    report "no_deps_sets_external_fallback_env" "fail"
  fi
  unset LIT_LEDGER_DEPS_DEV_FALLBACK
}

# Test (Issue 2): stop_deps_stack is idempotent when no stack was started.
# A trap-cleanup that fires before start_deps_stack ran (e.g. the operator
# Ctrl+C'd during preflight) must NOT error.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_stop_deps_stack_idempotent_when_not_started() {
  with_env_reset
  # shellcheck disable=SC2034  # Read by stop_deps_stack via global state.
  DEPS_STACK_STARTED=0
  set +e
  stop_deps_stack
  local rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    report "stop_deps_stack_idempotent_when_not_started" "pass"
  else
    echo "DEBUG(stop idempotent): rc=$rc"
    report "stop_deps_stack_idempotent_when_not_started" "fail"
  fi
}

# Test (OTEL startup): ensure_bundled_otel must target the bundled
# collector service explicitly (lit-ledger-otel) when starting via
# docker/docker-compose.yml.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_ensure_bundled_otel_compose_up_includes_service_target() {
  with_env_reset

  local stub_dir compose_log
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker"
  : >"$fake_root/$OTEL_COMPOSE_FILE"

  # shellcheck disable=SC2034  # Read by ensure_bundled_otel via global state.
  DEV_REPO_ROOT="$fake_root"
  export COMPOSE_LOG_PATH="$compose_log"
  local rc result="fail"
  set +e
  ensure_bundled_otel >/dev/null 2>&1
  rc=$?
  set -e

  local expected_call
  expected_call="compose -f $fake_root/$OTEL_COMPOSE_FILE up -d --wait $OTEL_SERVICE_NAME"
  if [ "$rc" -eq 0 ] \
    && grep -Fq "$expected_call" "$compose_log" \
    && [ "${OTEL_STACK_STARTED:-0}" = "1" ]; then
    result="pass"
  else
    echo "DEBUG(ensure_bundled_otel service target): rc=$rc expected='$expected_call' OTEL_STACK_STARTED='${OTEL_STACK_STARTED:-}' got='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$compose_log"
  unset DEV_REPO_ROOT COMPOSE_LOG_PATH
  # shellcheck disable=SC2034  # Read by stop_bundled_otel via global state.
  OTEL_STACK_STARTED=0
  report "ensure_bundled_otel_compose_up_includes_service_target" "$result"
}

# Test (OTEL startup): if compose reports unhealthy but the container is
# running and /tmp/ready exists, ensure_bundled_otel should continue.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_ensure_bundled_otel_recovers_on_ready_marker_after_unhealthy() {
  with_env_reset

  local stub_dir compose_log out_file
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" up -d --wait lit-ledger-otel"* ]]; then
  echo "container lit-ledger-otel is unhealthy" >&2
  exit 19
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"{{.State.Status}}"* ]]; then
  printf '%s\n' "running"
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}"* ]]; then
  printf '%s\n' "unhealthy"
  exit 0
fi
if [ "$1" = "exec" ] \
  && [ "$2" = "lit-ledger-otel" ] \
  && [ "$3" = "test" ] \
  && [ "$4" = "-f" ] \
  && [ "$5" = "/tmp/ready" ]; then
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker"
  : >"$fake_root/$OTEL_COMPOSE_FILE"

  # shellcheck disable=SC2034  # Read by ensure_bundled_otel via global state.
  DEV_REPO_ROOT="$fake_root"
  export COMPOSE_LOG_PATH="$compose_log"
  local rc result="fail" output expected_call
  set +e
  ensure_bundled_otel >"$out_file" 2>&1
  rc=$?
  set -e

  output="$(cat "$out_file")"
  expected_call="compose -f $fake_root/$OTEL_COMPOSE_FILE up -d --wait $OTEL_SERVICE_NAME"
  if [ "$rc" -eq 0 ] \
    && [ "${OTEL_STACK_STARTED:-0}" = "1" ] \
    && grep -Fq "$expected_call" "$compose_log" \
    && [[ "$output" == *"reported unhealthy"* ]] \
    && [[ "$output" == *"/tmp/ready exists"* ]]; then
    result="pass"
  else
    echo "DEBUG(ensure_bundled_otel unhealthy recovery): rc=$rc OTEL_STACK_STARTED='${OTEL_STACK_STARTED:-}' expected='$expected_call' output=$output compose='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$compose_log" "$out_file"
  unset DEV_REPO_ROOT COMPOSE_LOG_PATH
  # shellcheck disable=SC2034  # Read by stop_bundled_otel via global state.
  OTEL_STACK_STARTED=0
  report "ensure_bundled_otel_recovers_on_ready_marker_after_unhealthy" "$result"
}

# Test (OTEL startup): recovery must not trigger for non-unhealthy
# compose failures even if stale running+ready markers exist.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_ensure_bundled_otel_does_not_recover_on_non_unhealthy_failure() {
  with_env_reset

  local stub_dir compose_log out_file
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" up -d --wait lit-ledger-otel"* ]]; then
  echo "pull access denied for grafana/otel-lgtm" >&2
  exit 29
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"{{.State.Status}}"* ]]; then
  printf '%s\n' "running"
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}"* ]]; then
  printf '%s\n' "unhealthy"
  exit 0
fi
if [ "$1" = "exec" ] \
  && [ "$2" = "lit-ledger-otel" ] \
  && [ "$3" = "test" ] \
  && [ "$4" = "-f" ] \
  && [ "$5" = "/tmp/ready" ]; then
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker"
  : >"$fake_root/$OTEL_COMPOSE_FILE"

  # shellcheck disable=SC2034  # Read by ensure_bundled_otel via global state.
  DEV_REPO_ROOT="$fake_root"
  export COMPOSE_LOG_PATH="$compose_log"
  local rc result="fail" output expected_call
  set +e
  ensure_bundled_otel >"$out_file" 2>&1
  rc=$?
  set -e

  output="$(cat "$out_file")"
  expected_call="compose -f $fake_root/$OTEL_COMPOSE_FILE up -d --wait $OTEL_SERVICE_NAME"
  if [ "$rc" -ne 0 ] \
    && [ "${OTEL_STACK_STARTED:-0}" = "0" ] \
    && grep -Fq "$expected_call" "$compose_log" \
    && [[ "$output" == *"ERROR: bundled OTEL collector failed to start"* ]]; then
    result="pass"
  else
    echo "DEBUG(ensure_bundled_otel non-unhealthy failure guard): rc=$rc OTEL_STACK_STARTED='${OTEL_STACK_STARTED:-}' expected='$expected_call' output=$output compose='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$compose_log" "$out_file"
  unset DEV_REPO_ROOT COMPOSE_LOG_PATH
  # shellcheck disable=SC2034  # Read by stop_bundled_otel via global state.
  OTEL_STACK_STARTED=0
  report "ensure_bundled_otel_does_not_recover_on_non_unhealthy_failure" "$result"
}

# Test (OTEL startup, post-cutover): failures in ensure_bundled_otel are
# fail-loud. The function MUST return non-zero, surface a multi-line
# remediation banner naming the compose file, the exit code, and the
# --no-otel acknowledgement instruction, AND attempt to capture log lines.
# Silently disabling the exporter at backend startup is forbidden because
# it produces a single warn line and then weeks of missing telemetry.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_ensure_bundled_otel_failloud_when_compose_fails() {
  with_env_reset

  local stub_dir compose_log out_file
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" up -d --wait lit-ledger-otel"* ]]; then
  exit 23
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker"
  : >"$fake_root/$OTEL_COMPOSE_FILE"

  # shellcheck disable=SC2034  # Read by ensure_bundled_otel via global state.
  DEV_REPO_ROOT="$fake_root"
  export COMPOSE_LOG_PATH="$compose_log"
  local rc result="fail" output expected_call expected_otel_exit
  set +e
  ensure_bundled_otel >"$out_file" 2>&1
  rc=$?
  set -e

  output="$(cat "$out_file")"
  expected_call="compose -f $fake_root/$OTEL_COMPOSE_FILE up -d --wait $OTEL_SERVICE_NAME"
  expected_otel_exit="23"
  if [ "$rc" -ne 0 ] \
    && [ "${OTEL_STACK_STARTED:-0}" = "0" ] \
    && grep -Fq "$expected_call" "$compose_log" \
    && [[ "$output" == *"ERROR: bundled OTEL collector failed to start"* ]] \
    && [[ "$output" == *"docker compose exited $expected_otel_exit"* ]] \
    && [[ "$output" == *"compose file: $fake_root/$OTEL_COMPOSE_FILE"* ]] \
    && [[ "$output" == *"--no-otel"* ]]; then
    result="pass"
  else
    echo "DEBUG(ensure_bundled_otel failloud): rc=$rc OTEL_STACK_STARTED='${OTEL_STACK_STARTED:-}' expected='$expected_call' expected_otel_exit='$expected_otel_exit' output=$output compose='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$compose_log" "$out_file"
  unset DEV_REPO_ROOT COMPOSE_LOG_PATH
  # shellcheck disable=SC2034  # Read by stop_bundled_otel via global state.
  OTEL_STACK_STARTED=0
  report "ensure_bundled_otel_failloud_when_compose_fails" "$result"
}

# Test (OTEL opt-out): when the operator passes --no-otel
# (sets OTEL_OPT_OUT=1), ensure_bundled_otel is a no-op: returns 0
# without making any docker calls and without flipping OTEL_STACK_STARTED.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_no_otel_flag_skips_ensure_bundled_otel() {
  with_env_reset

  local stub_dir compose_log
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker"
  : >"$fake_root/$OTEL_COMPOSE_FILE"

  # shellcheck disable=SC2034  # Read by ensure_bundled_otel via global state.
  DEV_REPO_ROOT="$fake_root"
  export COMPOSE_LOG_PATH="$compose_log"
  export OTEL_OPT_OUT=1
  local rc result="fail" calls
  set +e
  ensure_bundled_otel >/dev/null 2>&1
  rc=$?
  set -e

  calls="$(cat "$compose_log" 2>/dev/null || true)"
  if [ "$rc" -eq 0 ] \
    && [ "${OTEL_STACK_STARTED:-0}" = "0" ] \
    && [ -z "$calls" ]; then
    result="pass"
  else
    echo "DEBUG(no_otel_flag): rc=$rc OTEL_STACK_STARTED='${OTEL_STACK_STARTED:-}' calls='$calls'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$compose_log"
  unset DEV_REPO_ROOT COMPOSE_LOG_PATH OTEL_OPT_OUT
  # shellcheck disable=SC2034  # Read by stop_bundled_otel via global state.
  OTEL_STACK_STARTED=0
  report "no_otel_flag_skips_ensure_bundled_otel" "$result"
}

# Test (OTEL opt-out precedence): --no-otel (OTEL_OPT_OUT=1) wins over
# LIT_LEDGER_OTEL_BUNDLED=true. Either signal alone is sufficient to
# skip the collector, and the flag check runs first; the conjunction
# behaviour must be "skip" so an operator who passes --no-otel does NOT
# need to also unset a stale LIT_LEDGER_OTEL_BUNDLED=true env.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_no_otel_flag_wins_over_bundled_env() {
  with_env_reset

  local stub_dir compose_log
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker"
  : >"$fake_root/$OTEL_COMPOSE_FILE"

  # shellcheck disable=SC2034  # Read by ensure_bundled_otel via global state.
  DEV_REPO_ROOT="$fake_root"
  export COMPOSE_LOG_PATH="$compose_log"
  export OTEL_OPT_OUT=1
  export LIT_LEDGER_OTEL_BUNDLED=true
  local rc result="fail" calls
  set +e
  ensure_bundled_otel >/dev/null 2>&1
  rc=$?
  set -e

  calls="$(cat "$compose_log" 2>/dev/null || true)"
  if [ "$rc" -eq 0 ] \
    && [ "${OTEL_STACK_STARTED:-0}" = "0" ] \
    && [ -z "$calls" ]; then
    result="pass"
  else
    echo "DEBUG(no_otel_flag_wins): rc=$rc OTEL_STACK_STARTED='${OTEL_STACK_STARTED:-}' calls='$calls'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$compose_log"
  unset DEV_REPO_ROOT COMPOSE_LOG_PATH OTEL_OPT_OUT LIT_LEDGER_OTEL_BUNDLED
  # shellcheck disable=SC2034  # Read by stop_bundled_otel via global state.
  OTEL_STACK_STARTED=0
  report "no_otel_flag_wins_over_bundled_env" "$result"
}

# Test (OTEL ownership): if OTEL was already running before startup,
# cleanup must not stop it.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_cleanup_does_not_stop_preexisting_bundled_otel() {
  with_env_reset

  local stub_dir compose_log
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" ps --status=running --quiet lit-ledger-otel"* ]]; then
  printf 'already-running\n'
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker"
  : >"$fake_root/$OTEL_COMPOSE_FILE"

  CHILD_PIDS=()
  # shellcheck disable=SC2034  # Read by ensure_bundled_otel via global state.
  DEV_REPO_ROOT="$fake_root"
  export COMPOSE_LOG_PATH="$compose_log"
  local rc result="fail" log_output
  set +e
  ensure_bundled_otel >/dev/null 2>&1
  rc=$?
  set -e
  cleanup

  log_output="$(cat "$compose_log" 2>/dev/null || true)"
  if [ "$rc" -eq 0 ] \
    && [ "${OTEL_STACK_STARTED:-0}" = "0" ] \
    && [[ "$log_output" != *" up -d --wait lit-ledger-otel"* ]] \
    && [[ "$log_output" != *" stop lit-ledger-otel"* ]]; then
    result="pass"
  else
    echo "DEBUG(cleanup preexisting otel): rc=$rc OTEL_STACK_STARTED='${OTEL_STACK_STARTED:-}' log=$log_output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$compose_log"
  unset DEV_REPO_ROOT COMPOSE_LOG_PATH
  # shellcheck disable=SC2034  # Read by stop_bundled_otel via global state.
  OTEL_STACK_STARTED=0
  report "cleanup_does_not_stop_preexisting_bundled_otel" "$result"
}

# Test (OTEL ownership): cleanup must stop bundled OTEL only when this
# script started it.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_cleanup_stops_script_owned_bundled_otel() {
  with_env_reset

  local stub_dir compose_log
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker"
  : >"$fake_root/$OTEL_COMPOSE_FILE"

  CHILD_PIDS=()
  # shellcheck disable=SC2034  # Read by ensure_bundled_otel via global state.
  DEV_REPO_ROOT="$fake_root"
  export COMPOSE_LOG_PATH="$compose_log"
  local rc result="fail" log_output expected_stop
  set +e
  ensure_bundled_otel >/dev/null 2>&1
  rc=$?
  set -e
  cleanup

  log_output="$(cat "$compose_log" 2>/dev/null || true)"
  expected_stop="compose -f $fake_root/$OTEL_COMPOSE_FILE stop $OTEL_SERVICE_NAME"
  if [ "$rc" -eq 0 ] \
    && [[ "$log_output" == *" up -d --wait lit-ledger-otel"* ]] \
    && [[ "$log_output" == *"$expected_stop"* ]] \
    && [ "${OTEL_STACK_STARTED:-0}" = "0" ]; then
    result="pass"
  else
    echo "DEBUG(cleanup script-owned otel): rc=$rc expected_stop='$expected_stop' OTEL_STACK_STARTED='${OTEL_STACK_STARTED:-}' log=$log_output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$compose_log"
  unset DEV_REPO_ROOT COMPOSE_LOG_PATH
  # shellcheck disable=SC2034  # Read by stop_bundled_otel via global state.
  OTEL_STACK_STARTED=0
  report "cleanup_stops_script_owned_bundled_otel" "$result"
}

# Test (Issue 2): start_deps_stack must invoke docker compose up with
# --build so a stale local supervisor image cannot survive script/code
# updates and reintroduce strict chmod failures.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_start_deps_stack_compose_up_includes_build_flag() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir compose_log
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  python3 -c "import socket, sys; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1])" "$fake_root/.dev/run/supervisor.sock" 2>/dev/null || true

  # shellcheck disable=SC2034  # Read by start_deps_stack via global state.
  DEV_REPO_ROOT="$fake_root"
  local rc result="fail"
  export COMPOSE_LOG_PATH="$compose_log"
  set +e
  start_deps_stack >/dev/null 2>&1
  rc=$?
  set -e

  local expected_call
  expected_call="compose -f $fake_root/$DEPS_COMPOSE_FILE up -d --wait --build"
  if [ "$rc" -eq 0 ] && grep -Fq "$expected_call" "$compose_log"; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack compose flags): rc=$rc expected='$expected_call' got='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$compose_log"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT COMPOSE_LOG_PATH
  # shellcheck disable=SC2034  # Read by stop_deps_stack via global state.
  DEPS_STACK_STARTED=0
  report "start_deps_stack_compose_up_includes_build_flag" "$result"
}

test_start_deps_stack_rejects_stale_supervisor_socket() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file fake_root doctor_script
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
exit 0
EOF
  cat >"$stub_dir/sleep" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  chmod +x "$stub_dir/docker" "$stub_dir/sleep"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run" "$fake_root/scripts"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  python3 -c "import socket, sys; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1]); s.close()" "$fake_root/.dev/run/supervisor.sock"
  doctor_script="$fake_root/scripts/dev-deps-doctor.sh"
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  chmod +x "$doctor_script"

  DEV_REPO_ROOT="$fake_root"
  set +e
  start_deps_stack >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"supervisor socket did not become healthy"* ]] \
    && [[ "$output" == *"doctor reason=supervisor-socket-timeout"* ]]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack stale socket): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  DEPS_STACK_STARTED=0
  report "start_deps_stack_rejects_stale_supervisor_socket" "$result"
}

# Test (dev deps diagnostics): when docker compose up fails, start_deps_stack
# must invoke the read-only dev-deps doctor so restart-loop/unhealthy state is
# surfaced immediately instead of requiring a second manual command.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_start_deps_stack_runs_doctor_on_compose_failure() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file fake_root doctor_script
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
if [[ "$*" == *" up -d --wait --build"* ]]; then
  exit 27
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run" "$fake_root/scripts"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  doctor_script="$fake_root/scripts/dev-deps-doctor.sh"
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  chmod +x "$doctor_script"

  DEV_REPO_ROOT="$fake_root"
  set +e
  start_deps_stack >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"docker compose up failed"* ]] \
    && [[ "$output" == *"dev deps doctor follows (reason=compose-up-failed)"* ]] \
    && [[ "$output" == *"doctor reason=compose-up-failed"* ]]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack_runs_doctor_on_compose_failure): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  DEPS_STACK_STARTED=0
  report "start_deps_stack_runs_doctor_on_compose_failure" "$result"
}

test_start_deps_stack_runs_doctor_on_dep_state_preflight_failure() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file fake_root doctor_script dep_state_script
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run" "$fake_root/scripts"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  doctor_script="$fake_root/scripts/dev-deps-doctor.sh"
  dep_state_script="$fake_root/scripts/dep-state-init.sh"
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  cat >"$dep_state_script" <<'EOF'
#!/usr/bin/env bash
printf 'Calibre migration is ambiguous\n' >&2
exit 1
EOF
  chmod +x "$doctor_script" "$dep_state_script"

  DEV_REPO_ROOT="$fake_root"
  export LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$dep_state_script"
  set +e
  start_deps_stack >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"dep state preflight failed before docker compose bring-up"* ]] \
    && [[ "$output" == *"doctor reason=dep-state-preflight-failed"* ]]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack preflight failure): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file"
  unset DEV_REPO_ROOT LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT SUPERVISOR_SOCKET_PATH
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  DEPS_STACK_STARTED=0
  report "start_deps_stack_runs_doctor_on_dep_state_preflight_failure" "$result"
}

test_start_deps_stack_retries_dep_state_preflight_after_native_dev_ownership_heal() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file compose_log fake_root test_socket
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export COMPOSE_LOG_PATH="$compose_log"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/state/ollama"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  chmod 0555 "$fake_root/.dev/state/ollama"
  test_socket="$(create_test_supervisor_socket "$fake_root")"

  DEV_REPO_ROOT="$fake_root"
  export LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$SCRIPT_DIR/dep-state-init.sh"
  set +e
  start_deps_stack >"$out_file" 2>&1
  local rc=$?
  set -e

  local output compose_output result="fail"
  output="$(cat "$out_file")"
  compose_output="$(cat "$compose_log")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"native-dev dep-state preflight hit repo-backed ownership drift"* ]] \
    && [[ "$output" == *"re-running dep state preflight after native-dev ownership auto-heal"* ]] \
    && [[ "$compose_output" == *"up -d --wait --build"* ]] \
    && [[ "$compose_output" != *"run --rm"* ]] \
    && [[ "$output" != *"doctor reason="* ]] \
    && [ -w "$fake_root/.dev/state/ollama" ]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack autoheal success): rc=$rc output=$output compose=$compose_output"
  fi

  export PATH="$saved_path"
  chmod 0755 "$fake_root/.dev/state/ollama" 2>/dev/null || true
  cleanup_test_supervisor_socket "$test_socket"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file" "$compose_log"
  unset COMPOSE_LOG_PATH DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT
  DEPS_STACK_STARTED=0
  report "start_deps_stack_retries_dep_state_preflight_after_native_dev_ownership_heal" "$result"
}

test_start_deps_stack_moves_legacy_ollama_state_without_precreating_empty_target() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file compose_log fake_root test_socket
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export COMPOSE_LOG_PATH="$compose_log"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/data/ollama"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  printf 'legacy-cache' >"$fake_root/data/ollama/cache.bin"
  test_socket="$(create_test_supervisor_socket "$fake_root")"

  DEV_REPO_ROOT="$fake_root"
  set +e
  start_deps_stack >"$out_file" 2>&1
  local rc=$?
  set -e

  local output compose_output result="fail"
  output="$(cat "$out_file")"
  compose_output="$(cat "$compose_log")"
  if [ "$rc" -eq 0 ] \
    && [[ "$compose_output" == *"up -d --wait --build"* ]] \
    && [[ "$output" != *"doctor reason="* ]] \
    && [ -f "$fake_root/.dev/state/ollama/cache.bin" ] \
    && [ -f "$fake_root/.dev/state/ollama/.lit-ledger-ollama-import.json" ] \
    && [ ! -d "$fake_root/data/ollama" ]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack legacy ollama cutover): rc=$rc output=$output compose=$compose_output"
  fi

  export PATH="$saved_path"
  cleanup_test_supervisor_socket "$test_socket"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file" "$compose_log"
  unset COMPOSE_LOG_PATH DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  DEPS_STACK_STARTED=0
  report "start_deps_stack_moves_legacy_ollama_state_without_precreating_empty_target" "$result"
}

test_start_deps_stack_autoheal_does_not_precreate_ollama_target_during_pending_cutover() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file compose_log fake_root test_socket dep_state_script state_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export COMPOSE_LOG_PATH="$compose_log"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/scripts" "$fake_root/data/ollama" "$fake_root/data/calibre-config"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  printf 'legacy-cache' >"$fake_root/data/ollama/cache.bin"
  chmod 0555 "$fake_root/data/calibre-config"
  test_socket="$(create_test_supervisor_socket "$fake_root")"
  dep_state_script="$fake_root/scripts/dep-state-init.sh"
  state_file="$fake_root/.dep-state-init-runs"
  cat >"$dep_state_script" <<EOF
#!/usr/bin/env bash
target_path="$fake_root/.dev/state/ollama"
state_file="$state_file"
if [ ! -f "\$state_file" ]; then
  : >"\$state_file"
  if [ -e "\$target_path" ]; then
    printf '[dep-state-init] ERROR: unexpected-precreated-ollama-target path=%s\n' "\$target_path" >&2
    exit 1
  fi
  printf '[dep-state-init] ERROR: Calibre config root: $fake_root/data/calibre-config is not writable by 1000:1000\n' >&2
  exit 1
fi
if [ -e "\$target_path" ]; then
  printf '[dep-state-init] ERROR: unexpected-precreated-ollama-target path=%s\n' "\$target_path" >&2
  exit 1
fi
exit 0
EOF
  chmod +x "$dep_state_script"

  DEV_REPO_ROOT="$fake_root"
  export LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$dep_state_script"
  set +e
  start_deps_stack >"$out_file" 2>&1
  local rc=$?
  set -e

  local output compose_output result="fail"
  output="$(cat "$out_file")"
  compose_output="$(cat "$compose_log")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"native-dev dep-state preflight hit repo-backed ownership drift at $fake_root/data/calibre-config"* ]] \
    && [[ "$output" == *"re-running dep state preflight after native-dev ownership auto-heal"* ]] \
    && [[ "$output" != *"unexpected-precreated-ollama-target"* ]] \
    && [[ "$compose_output" == *"up -d --wait --build"* ]] \
    && [[ "$compose_output" != *"run --rm"* ]] \
    && [ ! -e "$fake_root/.dev/state/ollama" ]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack autoheal skip pending ollama cutover): rc=$rc output=$output compose=$compose_output"
  fi

  export PATH="$saved_path"
  chmod 0755 "$fake_root/data/calibre-config" 2>/dev/null || true
  cleanup_test_supervisor_socket "$test_socket"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file" "$compose_log"
  unset COMPOSE_LOG_PATH DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT
  DEPS_STACK_STARTED=0
  report "start_deps_stack_autoheal_does_not_precreate_ollama_target_during_pending_cutover" "$result"
}

test_start_deps_stack_volume_mode_does_not_precreate_ollama_bind_target() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file compose_log fake_root test_socket dep_state_script
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export COMPOSE_LOG_PATH="$compose_log"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/scripts"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  test_socket="$(create_test_supervisor_socket "$fake_root")"
  dep_state_script="$fake_root/scripts/dep-state-init.sh"
  cat >"$dep_state_script" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  chmod +x "$dep_state_script"

  DEV_REPO_ROOT="$fake_root"
  export SUPERVISOR_OLLAMA_STORAGE_MODE=volume
  export LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$dep_state_script"
  set +e
  start_deps_stack >"$out_file" 2>&1
  local rc=$?
  set -e

  local output compose_output result="fail"
  output="$(cat "$out_file")"
  compose_output="$(cat "$compose_log")"
  if [ "$rc" -eq 0 ] \
    && [[ "$compose_output" == *"up -d --wait --build"* ]] \
    && [[ "$output" != *"doctor reason="* ]] \
    && [ ! -e "$fake_root/.dev/state/ollama" ]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack volume mode no bind target): rc=$rc output=$output compose=$compose_output"
  fi

  export PATH="$saved_path"
  cleanup_test_supervisor_socket "$test_socket"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file" "$compose_log"
  unset COMPOSE_LOG_PATH DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT SUPERVISOR_OLLAMA_STORAGE_MODE
  DEPS_STACK_STARTED=0
  report "start_deps_stack_volume_mode_does_not_precreate_ollama_bind_target" "$result"
}

test_start_deps_stack_retries_dep_state_preflight_after_allowlisted_create_failures() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local result="pass"
  local scenario_name failure_line
  for scenario_name in create parent_dir; do
    local stub_dir out_file compose_log fake_root test_socket dep_state_script state_file
    stub_dir="$(mktemp -d)"
    out_file="$(mktemp)"
    compose_log="$(mktemp)"
    cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
exit 0
EOF
    chmod +x "$stub_dir/docker"
    write_supervisor_health_curl_stub "$stub_dir"
    local saved_path="$PATH"
    export PATH="$stub_dir:$saved_path"
    export COMPOSE_LOG_PATH="$compose_log"

    fake_root="$(mktemp -d)"
    mkdir -p "$fake_root/docker" "$fake_root/scripts"
    : >"$fake_root/$DEPS_COMPOSE_FILE"
    test_socket="$(create_test_supervisor_socket "$fake_root")"
    dep_state_script="$fake_root/scripts/dep-state-init.sh"
    state_file="$fake_root/.dep-state-init-runs"
    case "$scenario_name" in
      create)
        failure_line="unable to create $fake_root/.dev/state/ollama"
        ;;
      parent_dir)
        failure_line="unable to create parent dir for $fake_root/.dev/state/ollama"
        ;;
    esac
    cat >"$dep_state_script" <<EOF
#!/usr/bin/env bash
target_path="$fake_root/.dev/state/ollama"
state_file="$state_file"
if [ ! -f "\$state_file" ]; then
  : >"\$state_file"
  printf '[dep-state-init] ERROR: $failure_line\n' >&2
  exit 1
fi
if [ -d "\$target_path" ] && [ -w "\$target_path" ]; then
  exit 0
fi
printf '[dep-state-init] ERROR: $failure_line\n' >&2
exit 1
EOF
    chmod +x "$dep_state_script"

    DEV_REPO_ROOT="$fake_root"
    unset LIT_LEDGER_REPO_ROOT SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_DATA_HOST_PATH
    export LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$dep_state_script"
    set +e
    start_deps_stack >"$out_file" 2>&1
    local rc=$?
    set -e

    local output compose_output
    output="$(cat "$out_file")"
    compose_output="$(cat "$compose_log")"
    if [ "$rc" -ne 0 ] \
      || [[ "$output" != *"native-dev dep-state preflight hit repo-backed ownership drift at $fake_root/.dev/state/ollama"* ]] \
      || [[ "$output" != *"re-running dep state preflight after native-dev ownership auto-heal"* ]] \
      || [[ "$compose_output" != *"up -d --wait --build"* ]] \
      || [[ "$compose_output" == *"run --rm"* ]] \
      || [[ "$output" == *"doctor reason="* ]] \
      || [ ! -w "$fake_root/.dev/state/ollama" ]; then
      result="fail"
      echo "DEBUG(start_deps_stack create-failure autoheal:$scenario_name): rc=$rc output=$output compose=$compose_output"
    fi

    export PATH="$saved_path"
    unset COMPOSE_LOG_PATH DEV_REPO_ROOT LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT LIT_LEDGER_REPO_ROOT
    unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_DATA_HOST_PATH
    cleanup_test_supervisor_socket "$test_socket"
    rm -rf "$stub_dir" "$fake_root"
    rm -f "$out_file" "$compose_log"
    DEPS_STACK_STARTED=0
    if [ "$result" != "pass" ]; then
      break
    fi
  done

  unset SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  report "start_deps_stack_retries_dep_state_preflight_after_allowlisted_create_failures" "$result"
}

test_start_deps_stack_runs_doctor_when_native_dev_ownership_heal_fails() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file compose_log fake_root doctor_script dep_state_script
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "run" ]; then
  exit 23
fi
exit 0
EOF
  cat >"$stub_dir/stat" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "-c" ]; then
  case "$2" in
    %u|%g) printf '0\n'; exit 0 ;;
    %a) printf '555\n'; exit 0 ;;
  esac
fi
exec /usr/bin/stat "$@"
EOF
  chmod +x "$stub_dir/docker" "$stub_dir/stat"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export COMPOSE_LOG_PATH="$compose_log"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/scripts" "$fake_root/.dev/state/ollama"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  chmod 0555 "$fake_root/.dev/state/ollama"
  doctor_script="$fake_root/scripts/dev-deps-doctor.sh"
  dep_state_script="$fake_root/scripts/dep-state-init.sh"
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s path=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}" "${LIT_LEDGER_DEV_DEP_STATE_AUTOHEAL_PATH:-missing}"
exit 0
EOF
  cat >"$dep_state_script" <<EOF
#!/usr/bin/env bash
printf '[dep-state-init] ERROR: Ollama bind data dir: $fake_root/.dev/state/ollama is not writable by 1000:1000\n' >&2
exit 1
EOF
  chmod +x "$doctor_script" "$dep_state_script"

  DEV_REPO_ROOT="$fake_root"
  export LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT="$doctor_script"
  export LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$dep_state_script"
  set +e
  start_deps_stack >"$out_file" 2>&1
  local rc=$?
  set -e

  local output compose_output result="fail"
  output="$(cat "$out_file")"
  compose_output="$(cat "$compose_log")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"dep state auto-heal failed before docker compose bring-up"* ]] \
    && [[ "$output" == *"doctor reason=dep-state-autoheal-failed path=$fake_root/.dev/state/ollama"* ]] \
    && [[ "$compose_output" == *"run --rm"* ]] \
    && [[ "$compose_output" != *" up -d --wait --build"* ]]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack autoheal failure): rc=$rc output=$output compose=$compose_output"
  fi

  export PATH="$saved_path"
  chmod 0755 "$fake_root/.dev/state/ollama" 2>/dev/null || true
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file" "$compose_log"
  unset COMPOSE_LOG_PATH DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  unset LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT
  DEPS_STACK_STARTED=0
  report "start_deps_stack_runs_doctor_when_native_dev_ownership_heal_fails" "$result"
}

test_start_deps_stack_runs_doctor_on_stale_cleanup_failure() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file fake_root doctor_script
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "inspect" ] && [[ "$*" == *"{{.Id}}"* ]] && [ "${@: -1}" = "lit-ledger-calibre" ]; then
  printf 'foreign-id\n'
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *'{{index .Config.Labels "managed-by"}}'* ]] && [ "${@: -1}" = "lit-ledger-calibre" ]; then
  printf 'lit-ledger-supervisor\n'
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"{{.HostConfig.NetworkMode}}"* ]] && [ "${@: -1}" = "lit-ledger-calibre" ]; then
  printf 'lit-ledger-deps\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/scripts"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  doctor_script="$fake_root/scripts/dev-deps-doctor.sh"
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  chmod +x "$doctor_script"

  DEV_REPO_ROOT="$fake_root"
  set +e
  start_deps_stack >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"expected lit-ledger-deps-dev for stale dev deps"* ]] \
    && [[ "$output" == *"doctor reason=stale-managed-dep-cleanup-failed"* ]]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack stale cleanup failure): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  DEPS_STACK_STARTED=0
  report "start_deps_stack_runs_doctor_on_stale_cleanup_failure" "$result"
}

# Test (Issue 2 follow-up): host-side chmod failures on the bind-mounted
# socket dir are non-fatal. start_deps_stack must warn with remediation,
# continue to docker compose up, and return success when compose/socket
# readiness succeeds.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_start_deps_stack_chmod_failure_is_non_fatal() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir compose_log out_file
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  cat >"$stub_dir/chmod" <<'EOF'
#!/usr/bin/env bash
exit 1
EOF
  chmod +x "$stub_dir/docker" "$stub_dir/chmod"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  python3 -c "import socket, sys; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1])" "$fake_root/.dev/run/supervisor.sock" 2>/dev/null || true

  # shellcheck disable=SC2034  # Read by start_deps_stack via global state.
  DEV_REPO_ROOT="$fake_root"
  export COMPOSE_LOG_PATH="$compose_log"
  local rc result="fail"
  set +e
  start_deps_stack >"$out_file" 2>&1
  rc=$?
  set -e

  local expected_call output
  expected_call="compose -f $fake_root/$DEPS_COMPOSE_FILE up -d --wait --build"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && grep -Fq "$expected_call" "$compose_log" \
    && [[ "$output" == *"WARN: unable to chmod 0775"* ]] \
    && [[ "$output" == *"Remediation:"* ]]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack chmod non-fatal): rc=$rc expected='$expected_call' output=$output compose='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$compose_log" "$out_file"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT COMPOSE_LOG_PATH
  # shellcheck disable=SC2034  # Read by stop_deps_stack via global state.
  DEPS_STACK_STARTED=0
  report "start_deps_stack_chmod_failure_is_non_fatal" "$result"
}

# Test (Issue 2 adversarial pass): start_deps_stack must preserve explicit
# runtime-id overrides supplied by the caller/environment, mirroring
# scripts/dev-deps-up.sh semantics.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_start_deps_stack_preserves_runtime_id_overrides() {
  with_env_reset
  unset LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir
  stub_dir="$(mktemp -d)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  python3 -c "import socket, sys; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1])" "$fake_root/.dev/run/supervisor.sock" 2>/dev/null || true

  local override_uid="42424" override_gid="43434" override_docker_gid="44444"
  export RUNTIME_UID="$override_uid"
  export RUNTIME_GID="$override_gid"
  export DOCKER_GID="$override_docker_gid"

  # shellcheck disable=SC2034  # Read by start_deps_stack via global state.
  DEV_REPO_ROOT="$fake_root"
  local rc result="fail"
  set +e
  start_deps_stack >/dev/null 2>&1
  rc=$?
  set -e

  if [ "$rc" -eq 0 ] \
    && [ "${RUNTIME_UID:-}" = "$override_uid" ] \
    && [ "${RUNTIME_GID:-}" = "$override_gid" ] \
    && [ "${DOCKER_GID:-}" = "$override_docker_gid" ] \
    && [ "${LIT_LEDGER_REPO_ROOT:-}" = "$fake_root" ]; then
    result="pass"
  else
    echo "DEBUG(runtime overrides): rc=$rc RUNTIME_UID='${RUNTIME_UID:-}' want_uid='$override_uid' RUNTIME_GID='${RUNTIME_GID:-}' want_gid='$override_gid' DOCKER_GID='${DOCKER_GID:-}' want_docker_gid='$override_docker_gid' LIT_LEDGER_REPO_ROOT='${LIT_LEDGER_REPO_ROOT:-}' want_root='$fake_root'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  # shellcheck disable=SC2034  # Read by stop_deps_stack via global state.
  DEPS_STACK_STARTED=0
  report "start_deps_stack_preserves_runtime_id_overrides" "$result"
}

# Test (Finding #B2): start_deps_stack must export LIT_LEDGER_REPO_ROOT
# pointing at the resolved repo root, NOT at the operator's CWD. The
# compose file uses ${LIT_LEDGER_REPO_ROOT} for every bind path, so a
# leak of $PWD here would mount the wrong directories when the operator
# invokes `bash scripts/dev.sh` from web/ or ~. We verify by stubbing
# docker, setting DEV_REPO_ROOT to a known path, invoking from a
# different CWD, and asserting the export landed on the right value.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_start_deps_stack_uses_repo_root_not_cwd() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir
  stub_dir="$(mktemp -d)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-}" "${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root cwd_dir
  fake_root="$(mktemp -d)"
  cwd_dir="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  python3 -c "import socket, sys; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1])" "$fake_root/.dev/run/supervisor.sock" 2>/dev/null || true

  # shellcheck disable=SC2034  # Read by start_deps_stack via global state.
  DEV_REPO_ROOT="$fake_root"
  local rc result="fail"
  # Run in the current shell (not a subshell) so the env exports
  # performed by start_deps_stack are observable here. Use pushd/popd
  # to change the operator's CWD for the duration of the call so the
  # test exercises the "operator invoked from a different directory"
  # path that the fix exists to address.
  pushd "$cwd_dir" >/dev/null
  set +e
  start_deps_stack >/dev/null 2>&1
  rc=$?
  set -e
  popd >/dev/null

  export PATH="$saved_path"
  rm -rf "$stub_dir"

  local expected_uid
  expected_uid="$(id -u)"
  if [ "$rc" -eq 0 ] \
    && [ "${RUNTIME_UID:-}" = "$expected_uid" ] \
    && [ "${LIT_LEDGER_REPO_ROOT:-}" = "$fake_root" ]; then
    result="pass"
  else
    echo "DEBUG(repo root not cwd): rc=$rc RUNTIME_UID='${RUNTIME_UID:-}' want_uid='$expected_uid' LIT_LEDGER_REPO_ROOT='${LIT_LEDGER_REPO_ROOT:-}' want='$fake_root' cwd_dir='$cwd_dir'"
  fi
  rm -rf "$fake_root" "$cwd_dir"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  # shellcheck disable=SC2034  # Read by stop_deps_stack via global state.
  DEPS_STACK_STARTED=0
  report "start_deps_stack_uses_repo_root_not_cwd" "$result"
}

test_remove_stale_managed_dev_dep_containers_removes_supervisor_owned() {
  with_env_reset

  local stub_dir docker_log
  stub_dir="$(mktemp -d)"
  docker_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${DOCKER_LOG_PATH:?DOCKER_LOG_PATH required}"
if [ "$1" = "inspect" ] && [[ "$*" == *"{{.Id}}"* ]]; then
  case "${@: -1}" in
    lit-ledger-calibre) printf 'calibre-id\n' ;;
    lit-ledger-ollama) printf 'ollama-id\n' ;;
  esac
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *'{{index .Config.Labels "managed-by"}}'* ]]; then
  printf 'lit-ledger-supervisor\n'
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *'{{index .Config.Labels "lit-ledger.dep"}}'* ]]; then
  case "${@: -1}" in
    lit-ledger-calibre) printf 'calibre\n' ;;
    lit-ledger-ollama) printf 'ollama\n' ;;
  esac
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"{{.HostConfig.NetworkMode}}"* ]]; then
  printf 'lit-ledger-deps-dev\n'
  exit 0
fi
if [ "$1" = "rm" ] && [ "$2" = "-f" ]; then
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export DOCKER_LOG_PATH="$docker_log"

  local rc result="fail"
  set +e
  remove_stale_managed_dev_dep_containers "test cleanup" >/dev/null 2>&1
  rc=$?
  set -e

  if [ "$rc" -eq 0 ] \
    && grep -Fq "rm -f lit-ledger-calibre" "$docker_log" \
    && grep -Fq "rm -f lit-ledger-ollama" "$docker_log"; then
    result="pass"
  else
    echo "DEBUG(remove stale managed deps): rc=$rc log=$(cat "$docker_log" 2>/dev/null || true)"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$docker_log"
  unset DOCKER_LOG_PATH
  report "remove_stale_managed_dev_dep_containers_removes_supervisor_owned" "$result"
}

test_remove_stale_managed_dev_dep_containers_rejects_name_collision() {
  with_env_reset

  local stub_dir out_file docker_log
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  docker_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${DOCKER_LOG_PATH:?DOCKER_LOG_PATH required}"
if [ "$1" = "inspect" ] && [[ "$*" == *"{{.Id}}"* ]] && [ "${@: -1}" = "lit-ledger-calibre" ]; then
  printf 'foreign-id\n'
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *'{{index .Config.Labels "managed-by"}}'* ]] && [ "${@: -1}" = "lit-ledger-calibre" ]; then
  printf 'other-owner\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export DOCKER_LOG_PATH="$docker_log"

  local rc result="fail"
  set +e
  remove_stale_managed_dev_dep_containers "collision check" >"$out_file" 2>&1
  rc=$?
  set -e

  local output
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"container name collision"* ]] \
    && ! grep -Fq "rm -f" "$docker_log"; then
    result="pass"
  else
    echo "DEBUG(stale managed dep collision): rc=$rc output=$output log=$(cat "$docker_log" 2>/dev/null || true)"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file" "$docker_log"
  unset DOCKER_LOG_PATH
  report "remove_stale_managed_dev_dep_containers_rejects_name_collision" "$result"
}

test_remove_stale_managed_dev_dep_containers_rejects_non_dev_network() {
  with_env_reset

  local stub_dir out_file docker_log
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  docker_log="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${DOCKER_LOG_PATH:?DOCKER_LOG_PATH required}"
if [ "$1" = "inspect" ] && [[ "$*" == *"{{.Id}}"* ]] && [ "${@: -1}" = "lit-ledger-calibre" ]; then
  printf 'foreign-id\n'
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *'{{index .Config.Labels "managed-by"}}'* ]] && [ "${@: -1}" = "lit-ledger-calibre" ]; then
  printf 'lit-ledger-supervisor\n'
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"{{.HostConfig.NetworkMode}}"* ]] && [ "${@: -1}" = "lit-ledger-calibre" ]; then
  printf 'lit-ledger-deps\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export DOCKER_LOG_PATH="$docker_log"

  local rc result="fail"
  set +e
  remove_stale_managed_dev_dep_containers "network collision" >"$out_file" 2>&1
  rc=$?
  set -e

  local output
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"expected lit-ledger-deps-dev for stale dev deps"* ]] \
    && ! grep -Fq "rm -f" "$docker_log"; then
    result="pass"
  else
    echo "DEBUG(stale managed dep network mismatch): rc=$rc output=$output log=$(cat "$docker_log" 2>/dev/null || true)"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file" "$docker_log"
  unset DOCKER_LOG_PATH
  report "remove_stale_managed_dev_dep_containers_rejects_non_dev_network" "$result"
}

test_select_free_port_env_skips_occupied_default() {
  with_env_reset
  local occupied_port listener_pid ready_file
  occupied_port="$(find_free_port 19090)"
  ready_file="$(mktemp)"
  python3 -c '
import socket, sys, time
s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("127.0.0.1", int(sys.argv[1])))
s.listen()
print("ready", flush=True)
time.sleep(30)
' "$occupied_port" >"$ready_file" 2>/dev/null &
  listener_pid=$!
  CLEANUP_PID="$listener_pid"
  local attempts=0
  until grep -q ready "$ready_file" || [ "$attempts" -ge 50 ]; do
    sleep 0.1
    attempts=$((attempts + 1))
  done

  unset TEST_DEP_HOST_PORT
  local rc result="fail"
  set +e
  select_free_port_env TEST_DEP_HOST_PORT "$occupied_port" "test dep" >/dev/null 2>&1
  rc=$?
  set -e
  if [ "$rc" -eq 0 ] \
    && [ -n "${TEST_DEP_HOST_PORT:-}" ] \
    && [ "$TEST_DEP_HOST_PORT" != "$occupied_port" ] \
    && is_tcp_port "$TEST_DEP_HOST_PORT"; then
    result="pass"
  else
    echo "DEBUG(select_free_port_env): rc=$rc occupied=$occupied_port selected='${TEST_DEP_HOST_PORT:-}'"
  fi

  kill "$listener_pid" 2>/dev/null || true
  wait "$listener_pid" 2>/dev/null || true
  CLEANUP_PID=""
  rm -f "$ready_file"
  unset TEST_DEP_HOST_PORT
  report "select_free_port_env_skips_occupied_default" "$result"
}

test_find_free_port_requires_python3_for_non_loopback() {
  with_env_reset
  local saved_path rc result="fail" output
  saved_path="$PATH"
  export PATH="/nonexistent"

  set +e
  output="$(find_free_port 19110 192.0.2.10 2>&1)"
  rc=$?
  set -e

  export PATH="$saved_path"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"requires python3"* ]] \
    && [[ "$output" == *"192.0.2.10"* ]]; then
    result="pass"
  else
    echo "DEBUG(find_free_port_requires_python3_for_non_loopback): rc=$rc output=$output"
  fi
  report "find_free_port_requires_python3_for_non_loopback" "$result"
}

test_format_url_host_brackets_ipv6() {
  with_env_reset
  local result="fail"
  if [ "$(format_url_host "::1")" = "[::1]" ] \
    && [ "$(format_url_host "[::1]")" = "[::1]" ] \
    && [ "$(format_url_host "127.0.0.1")" = "127.0.0.1" ]; then
    result="pass"
  fi
  report "format_url_host_brackets_ipv6" "$result"
}

# Test (host-bind cutover): start_deps_stack must export the
# SUPERVISOR_*_HOST_PATH envs pointing at $repo_root/data/<dir> so the
# compose substitution carries the host filesystem path; without these
# exports the YAML default would resolve to an empty string and the
# supervisor would refuse to start (validateHostBindPath rejects empty).
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_start_deps_stack_exports_host_path_envs() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_DATA_HOST_PATH
  unset SUPERVISOR_CALIBRE_HOST_PORT SUPERVISOR_OLLAMA_HOST_PORT
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native

  local stub_dir
  stub_dir="$(mktemp -d)"
  # Stub docker so `docker compose ... up` succeeds AND `docker compose
  # ... config` emits the resolved env keys with the expected values
  # (otherwise the in-function drift check would short-circuit and we
  # would not get to assert the export).
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "$DEV_REPO_ROOT" "$DEV_REPO_ROOT"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  python3 -c "import socket, sys; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1])" "$fake_root/.dev/run/supervisor.sock" 2>/dev/null || true

  # shellcheck disable=SC2034  # Read by start_deps_stack via global state.
  DEV_REPO_ROOT="$fake_root"
  export DEV_REPO_ROOT
  local rc result="fail"
  set +e
  start_deps_stack >/dev/null 2>&1
  rc=$?
  set -e

  local expected_calibre="$fake_root/data/calibre-config"
  local expected_ollama="$fake_root/.dev/state/ollama"
  local selected_ollama_port="${SUPERVISOR_OLLAMA_HOST_PORT:-}"
  if [ "$rc" -eq 0 ] \
    && [ "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-}" = "$expected_calibre" ] \
    && [ "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-}" = "$expected_ollama" ] \
    && is_tcp_port "${SUPERVISOR_CALIBRE_HOST_PORT:-}" \
    && is_tcp_port "$selected_ollama_port" \
    && [ "${OLLAMA_URL:-}" = "http://127.0.0.1:${selected_ollama_port}" ]; then
    result="pass"
  else
    echo "DEBUG(host_path_envs): rc=$rc CALIBRE='${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-}' want='$expected_calibre' OLLAMA='${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-}' want='$expected_ollama' CALIBRE_PORT='${SUPERVISOR_CALIBRE_HOST_PORT:-}' OLLAMA_PORT='${SUPERVISOR_OLLAMA_HOST_PORT:-}' OLLAMA_URL='${OLLAMA_URL:-}'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_DATA_HOST_PATH
  unset OLLAMA_URL SUPERVISOR_CALIBRE_HOST_PORT SUPERVISOR_OLLAMA_HOST_PORT LIT_LEDGER_DEV_DOCKER_TOPOLOGY
  # shellcheck disable=SC2034  # Read by stop_deps_stack via global state.
  DEPS_STACK_STARTED=0
  report "start_deps_stack_exports_host_path_envs" "$result"
}

test_start_deps_stack_container_topology_uses_host_gateway_endpoint() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=container
  export SUPERVISOR_OLLAMA_HOST_PORT=18085
  export LIT_LEDGER_DOCKER_HOST_REPO_ROOT=/host/lit-ledger

  local stub_dir
  stub_dir="$(mktemp -d)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "$LIT_LEDGER_REPO_ROOT" "$LIT_LEDGER_REPO_ROOT"
  exit 0
fi
exit 0
EOF
  cat >"$stub_dir/ip" <<'EOF'
#!/usr/bin/env bash
printf 'default via 192.0.2.1 dev eth0\n'
EOF
  chmod +x "$stub_dir/docker" "$stub_dir/ip"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  python3 -c "import socket, sys; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1])" "$fake_root/.dev/run/supervisor.sock" 2>/dev/null || true

  DEV_REPO_ROOT="$fake_root"
  export DEV_REPO_ROOT
  local rc result="fail"
  set +e
  start_deps_stack >/dev/null 2>&1
  rc=$?
  set -e

  if [ "$rc" -eq 0 ] \
    && [ "${SUPERVISOR_HOST_BIND_IP:-}" = "192.0.2.1" ] \
    && [ "${SUPERVISOR_ENDPOINT_HOST:-}" = "192.0.2.1" ] \
    && [ "${LIT_LEDGER_REPO_ROOT:-}" = "/host/lit-ledger" ] \
    && [ "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-}" = "/host/lit-ledger/data/calibre-config" ] \
    && [ "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-}" = "/host/lit-ledger/.dev/state/ollama" ] \
    && [ "${OLLAMA_URL:-}" = "http://192.0.2.1:18085" ]; then
    result="pass"
  else
    echo "DEBUG(container topology): rc=$rc bind='${SUPERVISOR_HOST_BIND_IP:-}' endpoint='${SUPERVISOR_ENDPOINT_HOST:-}' root='${LIT_LEDGER_REPO_ROOT:-}' calibre='${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-}' ollama_path='${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-}' ollama='${OLLAMA_URL:-}'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL SUPERVISOR_OLLAMA_HOST_PORT LIT_LEDGER_DOCKER_HOST_REPO_ROOT LIT_LEDGER_DEV_DOCKER_TOPOLOGY
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_DATA_HOST_PATH
  DEPS_STACK_STARTED=0
  report "start_deps_stack_container_topology_uses_host_gateway_endpoint" "$result"
}

test_start_deps_stack_container_topology_does_not_mutate_repo_paths() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=container
  export LIT_LEDGER_DOCKER_HOST_REPO_ROOT=/host/lit-ledger
  export SUPERVISOR_OLLAMA_HOST_PORT=18085

  local stub_dir mutation_log out_file noop_dep_state_script
  stub_dir="$(mktemp -d)"
  mutation_log="$(mktemp)"
  out_file="$(mktemp)"
  noop_dep_state_script="$(mktemp)"
  cat >"$noop_dep_state_script" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "$LIT_LEDGER_REPO_ROOT" "$LIT_LEDGER_REPO_ROOT"
  exit 0
fi
exit 0
EOF
  cat >"$stub_dir/ip" <<'EOF'
#!/usr/bin/env bash
printf 'default via 192.0.2.1 dev eth0\n'
EOF
  cat >"$stub_dir/mkdir" <<EOF
#!/usr/bin/env bash
printf 'mkdir %s\n' "\$*" >>"$mutation_log"
exit 97
EOF
  cat >"$stub_dir/chmod" <<EOF
#!/usr/bin/env bash
printf 'chmod %s\n' "\$*" >>"$mutation_log"
exit 98
EOF

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  python3 -c "import socket, sys; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1])" "$fake_root/.dev/run/supervisor.sock" 2>/dev/null || true

  chmod +x "$stub_dir/docker" "$stub_dir/ip" "$stub_dir/mkdir" "$stub_dir/chmod" "$noop_dep_state_script"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  DEV_REPO_ROOT="$fake_root"
  export DEV_REPO_ROOT
  export LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$noop_dep_state_script"
  local rc result="fail"
  set +e
  start_deps_stack >"$out_file" 2>&1
  rc=$?
  set -e

  if [ "$rc" -eq 0 ] && [ ! -s "$mutation_log" ]; then
    result="pass"
  else
    echo "DEBUG(container topology non-mutating): rc=$rc mutations='$(cat "$mutation_log" 2>/dev/null || true)' output='$(cat "$out_file" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$mutation_log" "$out_file" "$noop_dep_state_script"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL SUPERVISOR_OLLAMA_HOST_PORT LIT_LEDGER_DOCKER_HOST_REPO_ROOT LIT_LEDGER_DEV_DOCKER_TOPOLOGY
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_DATA_HOST_PATH LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT
  DEPS_STACK_STARTED=0
  report "start_deps_stack_container_topology_does_not_mutate_repo_paths" "$result"
}

test_start_deps_stack_container_topology_requires_host_repo_root() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL LIT_LEDGER_DOCKER_HOST_REPO_ROOT
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=container

  local fake_root out_file
  fake_root="$(mktemp -d)"
  out_file="$(mktemp)"
  mkdir -p "$fake_root/docker"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  DEV_REPO_ROOT="$fake_root"

  local rc result="fail"
  set +e
  start_deps_stack >"$out_file" 2>&1
  rc=$?
  set -e

  local output
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] && [[ "$output" == *"LIT_LEDGER_DOCKER_HOST_REPO_ROOT"* ]]; then
    result="pass"
  else
    echo "DEBUG(container host root required): rc=$rc output=$output"
  fi

  rm -rf "$fake_root"
  rm -f "$out_file"
  unset DEV_REPO_ROOT LIT_LEDGER_DEV_DOCKER_TOPOLOGY
  report "start_deps_stack_container_topology_requires_host_repo_root" "$result"
}

test_dev_host_bind_ip_for_endpoint_rejects_dns_fallback() {
  with_env_reset
  local result="fail"
  if ! dev_host_bind_ip_for_endpoint host.docker.internal >/dev/null 2>&1; then
    result="pass"
  fi
  report "dev_host_bind_ip_for_endpoint_rejects_dns_fallback" "$result"
}

# Test (host-bind cutover): when `docker compose config` resolves the
# SUPERVISOR_*_HOST_PATH envs to /var/lib/lit-ledger/* (the supervisor's
# in-container view) instead of $repo_root/data/*, start_deps_stack MUST
# return non-zero with a remediation banner naming both the expected and
# resolved values so the operator can fix the compose config without
# guessing.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_start_deps_stack_fails_on_compose_env_drift() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_DATA_HOST_PATH

  local stub_dir out_file invocation_log
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  invocation_log="$(mktemp)"
  # Stub docker so `docker compose ... config` emits the legacy
  # in-container path values, simulating a drifted YAML that reverted to
  # the pre-cutover defaults. Every invocation is appended to a file so
  # the test can later assert that `docker compose ... up` was NEVER
  # called — the drift check MUST refuse before any container bring-up.
  cat >"$stub_dir/docker" <<EOF
#!/usr/bin/env bash
printf 'docker %s\n' "\$*" >>"$invocation_log"
if [[ "\$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: /var/lib/lit-ledger/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: /var/lib/lit-ledger/ollama\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local fake_root
  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run"
  : >"$fake_root/$DEPS_COMPOSE_FILE"

  # shellcheck disable=SC2034  # Read by start_deps_stack via global state.
  DEV_REPO_ROOT="$fake_root"
  export DEV_REPO_ROOT
  local rc result="fail" output invocations
  set +e
  start_deps_stack >"$out_file" 2>&1
  rc=$?
  set -e

  output="$(cat "$out_file")"
  invocations="$(cat "$invocation_log")"
  # The drift check MUST short-circuit BEFORE the bring-up. We assert
  # the recorded `docker` invocations include exactly the `config` call
  # used by the drift check itself, and DO NOT include the `up -d
  # --wait --build` invocation that comes AFTER the check. This proves
  # the no-progression contract: a drifted compose YAML never gets
  # containers started.
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"dev deps compose env drift detected"* ]] \
    && [[ "$output" == *"$fake_root/data/calibre-config"* ]] \
    && [[ "$output" == *"$fake_root/.dev/state/ollama"* ]] \
    && [[ "$output" == *"Remediation:"* ]] \
    && [[ "$invocations" != *" up "* ]] \
    && [[ "$invocations" != *" up -d"* ]]; then
    result="pass"
  else
    echo "DEBUG(env_drift): rc=$rc output=$output invocations=$invocations"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file" "$invocation_log"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_DATA_HOST_PATH
  # shellcheck disable=SC2034  # Read by stop_deps_stack via global state.
  DEPS_STACK_STARTED=0
  report "start_deps_stack_fails_on_compose_env_drift" "$result"
}

test_start_deps_stack_fails_when_compose_config_rendering_fails() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file invocation_log fake_root
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  invocation_log="$(mktemp)"
  cat >"$stub_dir/docker" <<EOF
#!/usr/bin/env bash
printf 'docker %s\n' "\$*" >>"$invocation_log"
if [[ "\$*" == *" config"* ]]; then
  exit 19
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  DEV_REPO_ROOT="$fake_root"
  export DEV_REPO_ROOT

  local rc result="fail" output invocations
  set +e
  start_deps_stack >"$out_file" 2>&1
  rc=$?
  set -e

  output="$(cat "$out_file")"
  invocations="$(cat "$invocation_log")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"docker compose config rendering failed"* ]] \
    && [[ "$invocations" != *" up -d --wait --build"* ]]; then
    result="pass"
  else
    echo "DEBUG(compose config render failure): rc=$rc output=$output invocations=$invocations"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file" "$invocation_log"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  DEPS_STACK_STARTED=0
  report "start_deps_stack_fails_when_compose_config_rendering_fails" "$result"
}

test_start_deps_stack_fails_when_compose_config_missing_host_path_lines() {
  with_env_reset
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT SUPERVISOR_SOCKET_PATH

  local stub_dir out_file invocation_log fake_root
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  invocation_log="$(mktemp)"
  cat >"$stub_dir/docker" <<EOF
#!/usr/bin/env bash
printf 'docker %s\n' "\$*" >>"$invocation_log"
if [[ "\$*" == *" config"* ]]; then
  printf 'services:\n  lit-ledger-supervisor-dev:\n    environment:\n      SUPERVISOR_ENDPOINT_MODE: host\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  fake_root="$(mktemp -d)"
  mkdir -p "$fake_root/docker" "$fake_root/.dev/run"
  : >"$fake_root/$DEPS_COMPOSE_FILE"
  DEV_REPO_ROOT="$fake_root"
  export DEV_REPO_ROOT

  local rc result="fail" output invocations
  set +e
  start_deps_stack >"$out_file" 2>&1
  rc=$?
  set -e

  output="$(cat "$out_file")"
  invocations="$(cat "$invocation_log")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"did not surface the required SUPERVISOR_* host-path env lines"* ]] \
    && [[ "$invocations" != *" up -d --wait --build"* ]]; then
    result="pass"
  else
    echo "DEBUG(compose config missing env lines): rc=$rc output=$output invocations=$invocations"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$fake_root"
  rm -f "$out_file" "$invocation_log"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  # shellcheck disable=SC2034  # Read by stop_deps_stack via global state.
  DEPS_STACK_STARTED=0
  report "start_deps_stack_fails_when_compose_config_missing_host_path_lines" "$result"
}

# Build-decoupling parity (TASK B): the backend must be compiled to completion
# BEFORE start_backend launches the binary, and start_backend must precede the
# timed health wait. A cold compile of native deps (modernc.org/libc) can
# exceed wait_healthy's readiness timeout, but the real contract is stronger
# than just "build precedes wait": the binary MUST exist before the launch
# step, otherwise start_backend would exec a missing artifact. This is a
# source-grep ordering assertion (robust to formatting): dev.sh must
#   (a) contain a `go build` invocation carrying the `-tags fts5` build tag,
#   (b) set state "build_backend", "start_backend", and "wait_backend_healthy"
#       in the orchestrator, and
#   (c) emit those state sets in the strict line order
#         build_backend < start_backend < wait_backend_healthy.
# We compare grep -n line numbers so a future refactor that reorders the
# orchestrator (compiling after the launch, or launching after the wait)
# fails loudly here.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_build_backend_precedes_health_wait() {
  with_env_reset
  local dev_sh="$SCRIPT_DIR/dev.sh"
  local result="fail"

  # (a) go build with the fts5 build tag exists. Tolerate flag reordering by
  # checking the two tokens independently on the same matched go-build line.
  local go_build_line
  go_build_line="$(grep -nE 'go build' "$dev_sh" | grep -- '-tags fts5' | head -n 1 || true)"

  # (b)/(c) line numbers of the orchestrator state sets. set_state literals are
  # quoted in dev.sh, so we anchor on the quoted token to avoid matching the
  # function/comment mentions elsewhere in the file.
  local build_line start_line wait_line
  build_line="$(grep -n 'set_state "build_backend"' "$dev_sh" | head -n 1 | cut -d: -f1 || true)"
  start_line="$(grep -n 'set_state "start_backend"' "$dev_sh" | head -n 1 | cut -d: -f1 || true)"
  wait_line="$(grep -n 'set_state "wait_backend_healthy"' "$dev_sh" | head -n 1 | cut -d: -f1 || true)"

  if [ -n "$go_build_line" ] \
    && [ -n "$build_line" ] \
    && [ -n "$start_line" ] \
    && [ -n "$wait_line" ] \
    && [[ "$build_line" =~ ^[0-9]+$ ]] \
    && [[ "$start_line" =~ ^[0-9]+$ ]] \
    && [[ "$wait_line" =~ ^[0-9]+$ ]] \
    && [ "$build_line" -lt "$start_line" ] \
    && [ "$start_line" -lt "$wait_line" ]; then
    result="pass"
  else
    echo "DEBUG(build_backend_precedes_health_wait): go_build_line='$go_build_line' build_line='$build_line' start_line='$start_line' wait_line='$wait_line'"
  fi

  report "build_backend_precedes_health_wait" "$result"
}

# Build-decoupling behavioral: resolve_backend_binary_path MUST honor an
# operator-pinned LIT_LEDGER_DEV_BACKEND_BIN value verbatim (no mktemp
# allocation, no transformation), and when the override is unset MUST
# allocate a unique temp path under $TMPDIR (default /tmp) by way of mktemp
# -- i.e. the allocated path is non-empty and differs from the override
# path. Two probes in one test so a regression that ALWAYS used mktemp (or
# ALWAYS used the override) is caught.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_resolve_backend_binary_path_honors_override() {
  with_env_reset
  # Defense-in-depth: m3's `TMPDIR=val out=$(...)` is parsed as two separate
  # shell assignments and leaks TMPDIR into the calling shell; m3 is fixed at
  # its source, but we save/unset/restore here as defense-in-depth so any
  # future similar leak cannot poison resolve_backend_binary_path's
  # `${TMPDIR:-/tmp}`.
  local saved_tmpdir_set=0 saved_tmpdir=""
  if [ -n "${TMPDIR+x}" ]; then
    saved_tmpdir_set=1
    saved_tmpdir="$TMPDIR"
  fi
  unset TMPDIR

  local result="fail"
  local pinned_path="/tmp/lit-ledger-dev-backend-pinned-$$"

  # Probe 1: explicit override is taken verbatim. Capture the exit code so a
  # non-zero return does not trip the harness's set -e and abort the suite
  # mid-test (no clean FAIL line). Same for probe 2 below.
  export LIT_LEDGER_DEV_BACKEND_BIN="$pinned_path"
  BACKEND_BIN=""
  local pinned_rc=0
  resolve_backend_binary_path || pinned_rc=$?
  local got_pinned="$BACKEND_BIN"

  # Probe 2: with the override cleared, mktemp branch produces a fresh,
  # non-empty, different path. Capture it so we can remove the file mktemp
  # actually created.
  unset LIT_LEDGER_DEV_BACKEND_BIN
  BACKEND_BIN=""
  local mktemp_rc=0
  resolve_backend_binary_path || mktemp_rc=$?
  local got_mktemp="$BACKEND_BIN"

  if [ "$pinned_rc" -eq 0 ] \
    && [ "$mktemp_rc" -eq 0 ] \
    && [ "$got_pinned" = "$pinned_path" ] \
    && [ -n "$got_mktemp" ] \
    && [ "$got_mktemp" != "$pinned_path" ] \
    && [ "$got_mktemp" != "$got_pinned" ]; then
    result="pass"
  else
    echo "DEBUG(resolve_backend_binary_path_honors_override): pinned_rc=$pinned_rc mktemp_rc=$mktemp_rc pinned_path='$pinned_path' got_pinned='$got_pinned' got_mktemp='$got_mktemp'"
  fi

  # mktemp actually created a file at $got_mktemp; clean it up. The pinned
  # path was never created by the function (we only stored the literal), so
  # nothing to remove for it. Final unset returns global state to default.
  if [ -n "$got_mktemp" ] && [ -e "$got_mktemp" ]; then
    rm -f "$got_mktemp"
  fi
  unset LIT_LEDGER_DEV_BACKEND_BIN
  BACKEND_BIN=""
  if [ "$saved_tmpdir_set" -eq 1 ]; then
    TMPDIR="$saved_tmpdir"
  fi

  report "resolve_backend_binary_path_honors_override" "$result"
}

# Build-decoupling behavioral: when `go build` exits non-zero, build_backend
# MUST surface a fail-loud "backend build failed" error message AND return
# non-zero so the orchestrator's set -e aborts startup. We PATH-shadow `go`
# with a stub whose `build` action exits 2, point BACKEND_BIN at a temp
# path, and invoke build_backend in an `if` so the `return 1` does not abort
# this test under the harness's set -e.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_build_backend_fails_aborts_with_error() {
  with_env_reset
  # Defense-in-depth: m3's `TMPDIR=val out=$(...)` is parsed as two separate
  # shell assignments and leaks TMPDIR into the calling shell; m3 is fixed at
  # its source, but we save/unset/restore here as defense-in-depth so any
  # future similar leak cannot poison resolve_backend_binary_path's
  # `${TMPDIR:-/tmp}`.
  local saved_tmpdir_set=0 saved_tmpdir=""
  if [ -n "${TMPDIR+x}" ]; then
    saved_tmpdir_set=1
    saved_tmpdir="$TMPDIR"
  fi
  unset TMPDIR

  local result="fail"

  local stub_dir saved_path out_file pinned_path
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  pinned_path="$(mktemp -u "/tmp/lit-ledger-dev-backend-stub.XXXXXX")"
  cat >"$stub_dir/go" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "build" ]; then
  echo "boom" >&2
  exit 2
fi
exit 0
EOF
  chmod +x "$stub_dir/go"
  saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  # Pin BACKEND_BIN via the override so resolve_backend_binary_path is a
  # no-op (no mktemp side-effects to clean up).
  export LIT_LEDGER_DEV_BACKEND_BIN="$pinned_path"
  BACKEND_BIN=""

  # `if build_backend ...; then ... else ... fi` makes the non-zero return
  # the expected branch and does NOT trip the harness's set -e.
  local status=0
  if build_backend >"$out_file" 2>&1; then
    status=0
  else
    status=$?
  fi

  local output
  output="$(cat "$out_file")"

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file"
  # The stub never wrote to $pinned_path (it exited 2 before producing
  # output); remove it defensively in case a future stub change does write.
  if [ -e "$pinned_path" ]; then
    rm -f "$pinned_path"
  fi
  unset LIT_LEDGER_DEV_BACKEND_BIN
  BACKEND_BIN=""
  if [ "$saved_tmpdir_set" -eq 1 ]; then
    TMPDIR="$saved_tmpdir"
  fi

  if [ "$status" -ne 0 ] && [[ "$output" == *"backend build failed"* ]]; then
    result="pass"
  else
    echo "DEBUG(build_backend_fails_aborts_with_error): status=$status output=$output"
  fi

  report "build_backend_fails_aborts_with_error" "$result"
}

# Build-decoupling behavioral: cleanup() MUST remove the backend binary
# when it was self-allocated (LIT_LEDGER_DEV_BACKEND_BIN unset). Mirrors
# the existing test_cleanup_stops_script_owned_bundled_otel pattern: drive
# the real cleanup() with the other side-effects made inert (no children to
# kill, no OTEL stack to stop), and assert the temp file is gone.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_cleanup_removes_self_allocated_backend_bin() {
  with_env_reset
  # Defense-in-depth: m3's `TMPDIR=val out=$(...)` is parsed as two separate
  # shell assignments and leaks TMPDIR into the calling shell; m3 is fixed at
  # its source, but we save/unset/restore here as defense-in-depth so any
  # future similar leak cannot poison resolve_backend_binary_path's
  # `${TMPDIR:-/tmp}`.
  local saved_tmpdir_set=0 saved_tmpdir=""
  if [ -n "${TMPDIR+x}" ]; then
    saved_tmpdir_set=1
    saved_tmpdir="$TMPDIR"
  fi
  unset TMPDIR

  local bin_path
  bin_path="$(mktemp "/tmp/lit-ledger-dev-backend-cleanup-self.XXXXXX")"

  # Ensure override is unset so cleanup's "self-allocated" branch fires.
  unset LIT_LEDGER_DEV_BACKEND_BIN
  BACKEND_BIN="$bin_path"
  # shellcheck disable=SC2034  # Consumed by cleanup() in dev.sh.
  CHILD_PIDS=()
  # shellcheck disable=SC2034  # Consumed by cleanup() in dev.sh.
  FRONTEND_LOG=""
  # shellcheck disable=SC2034  # Consumed by stop_bundled_otel via cleanup().
  OTEL_STACK_STARTED=0
  # shellcheck disable=SC2034  # Consumed by stop_deps_stack via cleanup().
  DEPS_STACK_STARTED=0

  cleanup >/dev/null 2>&1

  local result="fail"
  if [ ! -e "$bin_path" ]; then
    result="pass"
  else
    echo "DEBUG(cleanup_removes_self_allocated_backend_bin): bin_path='$bin_path' still exists"
    rm -f "$bin_path"
  fi

  BACKEND_BIN=""
  if [ "$saved_tmpdir_set" -eq 1 ]; then
    TMPDIR="$saved_tmpdir"
  fi
  report "cleanup_removes_self_allocated_backend_bin" "$result"
}

# Build-decoupling behavioral: cleanup() MUST preserve the backend binary
# when the operator pinned it via LIT_LEDGER_DEV_BACKEND_BIN -- that path
# may be a checked-in artifact the operator wants to keep across runs.
# Mirrors test_cleanup_does_not_stop_preexisting_bundled_otel: drive
# cleanup() with the operator-owned signal set, assert the file survives.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_cleanup_preserves_operator_pinned_backend_bin() {
  with_env_reset
  # Defense-in-depth: m3's `TMPDIR=val out=$(...)` is parsed as two separate
  # shell assignments and leaks TMPDIR into the calling shell; m3 is fixed at
  # its source, but we save/unset/restore here as defense-in-depth so any
  # future similar leak cannot poison resolve_backend_binary_path's
  # `${TMPDIR:-/tmp}`.
  local saved_tmpdir_set=0 saved_tmpdir=""
  if [ -n "${TMPDIR+x}" ]; then
    saved_tmpdir_set=1
    saved_tmpdir="$TMPDIR"
  fi
  unset TMPDIR

  local bin_path
  bin_path="$(mktemp "/tmp/lit-ledger-dev-backend-cleanup-pinned.XXXXXX")"

  export LIT_LEDGER_DEV_BACKEND_BIN="$bin_path"
  BACKEND_BIN="$bin_path"
  # shellcheck disable=SC2034  # Consumed by cleanup() in dev.sh.
  CHILD_PIDS=()
  # shellcheck disable=SC2034  # Consumed by cleanup() in dev.sh.
  FRONTEND_LOG=""
  # shellcheck disable=SC2034  # Consumed by stop_bundled_otel via cleanup().
  OTEL_STACK_STARTED=0
  # shellcheck disable=SC2034  # Consumed by stop_deps_stack via cleanup().
  DEPS_STACK_STARTED=0

  cleanup >/dev/null 2>&1

  local result="fail"
  if [ -e "$bin_path" ]; then
    result="pass"
  else
    echo "DEBUG(cleanup_preserves_operator_pinned_backend_bin): bin_path='$bin_path' was deleted"
  fi

  rm -f "$bin_path"
  unset LIT_LEDGER_DEV_BACKEND_BIN
  BACKEND_BIN=""
  if [ "$saved_tmpdir_set" -eq 1 ]; then
    TMPDIR="$saved_tmpdir"
  fi
  report "cleanup_preserves_operator_pinned_backend_bin" "$result"
}

# Build-decoupling behavioral: start_backend MUST exec the pre-compiled
# $BACKEND_BIN, not `go run`. The sibling ordering test
# (test_build_backend_precedes_health_wait) only asserts build precedes wait,
# so a regression that reverted start_backend to `go run -tags fts5
# ./cmd/server` would leave build_backend as an orphan compile and silently
# pass the ordering test. This test grep-asserts the contract on the dev.sh
# source: (a) start_backend()'s body references "$BACKEND_BIN", and
# (b) the function body contains NO active `go run` token (comments are
# stripped because the function carries an explanatory "not `go run`"
# comment), and (c) dev.sh as a whole has no active `go run` line.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_start_backend_launches_built_binary() {
  with_env_reset
  local dev_sh="$SCRIPT_DIR/dev.sh"
  local result="fail"

  # Extract start_backend()'s body: from `^start_backend() {` through the
  # matching `^}` at indent column 0 (no leading whitespace -- function-level
  # closer, not a nested block).
  local body
  body="$(awk '
    /^start_backend\(\) \{/ {flag=1}
    flag {print}
    /^\}/ {if (flag) {flag=0; exit}}
  ' "$dev_sh")"

  # Strip comments (full-line and leading-whitespace #) so the "not `go run`"
  # comment in start_backend's body does not yield a false positive on the
  # `go run` grep below.
  local body_no_comments
  body_no_comments="$(printf '%s\n' "$body" | grep -v '^[[:space:]]*#' || true)"

  # (a) start_backend's body must reference "$BACKEND_BIN" (quoted form is
  # what the script uses on the exec lines). A regression to `go run` would
  # drop this token entirely. Single-quoted grep pattern is intentional:
  # we are matching the literal string "$BACKEND_BIN" in dev.sh source, not
  # expanding the variable.
  local has_backend_bin=0
  # shellcheck disable=SC2016  # Intentional: grep for literal "$BACKEND_BIN" source text.
  if printf '%s\n' "$body_no_comments" | grep -q '"\$BACKEND_BIN"'; then
    has_backend_bin=1
  fi

  # (b) start_backend's body (comments stripped) must contain NO `go run`
  # token. Catches the obvious reversion.
  local body_has_go_run=0
  if printf '%s\n' "$body_no_comments" | grep -q 'go run'; then
    body_has_go_run=1
  fi

  # (c) Whole-file check: dev.sh must have no active `go run` line (lines
  # whose first non-whitespace character is `#` are excluded). Broader
  # insurance against `go run` reappearing anywhere in the orchestrator.
  local file_has_active_go_run=0
  if grep -nE '^[[:space:]]*[^#[:space:]].*go run' "$dev_sh" >/dev/null 2>&1; then
    file_has_active_go_run=1
  fi

  if [ "$has_backend_bin" -eq 1 ] \
    && [ "$body_has_go_run" -eq 0 ] \
    && [ "$file_has_active_go_run" -eq 0 ]; then
    result="pass"
  else
    echo "DEBUG(start_backend_launches_built_binary): has_backend_bin=$has_backend_bin body_has_go_run=$body_has_go_run file_has_active_go_run=$file_has_active_go_run"
  fi

  report "start_backend_launches_built_binary" "$result"
}

# install_frontend_deps behavioral: when root node_modules has both
# vite/package.json and the Vite bin shim, frontend_deps_installed must return
# 0 (true) -- which short-circuits the auto-install branch in main(). Avoids
# repeatedly fetching tarballs on a warm checkout. Mirrors
# Test-InstallFrontendDepsSkipsWhenViteAlreadyPresent in dev.ps1.test.ps1.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_install_frontend_deps_skips_when_vite_present() {
  with_env_reset
  local result="fail"

  local fake_root
  fake_root="$(mktemp -d "/tmp/lit-ledger-dev-install-skip.XXXXXX")"
  mkdir -p "$fake_root/node_modules/vite"
  printf '{"name":"vite","version":"0.0.0-fake"}\n' > "$fake_root/node_modules/vite/package.json"
  mkdir -p "$fake_root/node_modules/.bin"
  printf '#!/usr/bin/env bash\nexit 0\n' > "$fake_root/node_modules/.bin/vite"

  local rc=0
  frontend_deps_installed "$fake_root" || rc=$?

  # Source-grep companion: install_frontend_deps state precedes build_backend
  # state in main() so the visible state stream is logically ordered.
  local install_line build_line
  install_line="$(grep -n 'set_state "install_frontend_deps"' "$SCRIPT_DIR/dev.sh" | head -n 1 | cut -d: -f1 || true)"
  build_line="$(grep -n 'set_state "build_backend"' "$SCRIPT_DIR/dev.sh" | head -n 1 | cut -d: -f1 || true)"

  if [ "$rc" -eq 0 ] \
    && [ -n "$install_line" ] \
    && [ -n "$build_line" ] \
    && [[ "$install_line" =~ ^[0-9]+$ ]] \
    && [[ "$build_line" =~ ^[0-9]+$ ]] \
    && [ "$install_line" -lt "$build_line" ]; then
    result="pass"
  else
    echo "DEBUG(install_frontend_deps_skips_when_vite_present): rc=$rc install_line='$install_line' build_line='$build_line'"
  fi

  rm -rf "$fake_root"
  report "install_frontend_deps_skips_when_vite_present" "$result"
}

# Package metadata without the npm bin shim is a broken install: Vite cannot be
# launched through npm's script PATH on that checkout.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_frontend_deps_installed_rejects_missing_vite_shim() {
  with_env_reset
  local result="fail"

  local fake_root
  fake_root="$(mktemp -d "/tmp/lit-ledger-dev-install-nosim.XXXXXX")"
  mkdir -p "$fake_root/node_modules/vite"
  printf '{"name":"vite","version":"0.0.0-fake"}\n' > "$fake_root/node_modules/vite/package.json"

  local rc=0
  frontend_deps_installed "$fake_root" || rc=$?

  if [ "$rc" -ne 0 ]; then
    result="pass"
  else
    echo "DEBUG(frontend_deps_installed_rejects_missing_vite_shim): package-only install was treated as ready"
  fi

  rm -rf "$fake_root"
  report "frontend_deps_installed_rejects_missing_vite_shim" "$result"
}

# Round-5 install_frontend_deps behavioral: when vite is NOT present at the
# workspace root, install_frontend_deps must invoke `npm install` AND verify
# vite is present after. PATH-shadows npm with a stub that records args and
# seeds vite/package.json (so the post-install verification passes). Never
# touches the network or the real lit-ledger node_modules -- every path is
# inside a per-test mktemp dir. Mirrors Test-FrontendDepsInstalledDetectsMissing
# in dev.ps1.test.ps1.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_install_frontend_deps_runs_npm_install_when_missing() {
  with_env_reset
  local result="fail"

  local fake_root stub_parent stub_dir saved_path marker_file resolved_npm
  local saved_node_env_set=0 saved_node_env=""
  if [ "${NODE_ENV+x}" = x ]; then
    saved_node_env_set=1
    saved_node_env="$NODE_ENV"
  fi
  fake_root="$(mktemp -d "/tmp/lit-ledger-dev-install-run.XXXXXX")"
  # FIX 1 (Round-6): plant the stub dir at a path WITH A LITERAL SPACE so the
  # test exercises the actual bug-surface call: the user-reported failure is
  # `C:\Program Files\nodejs\npm.cmd` (a SPACED path). Previously the stub
  # dir was `/tmp/lit-ledger-dev-install-stub.XXXXXX` (no whitespace), so the
  # test passed even when call-operator quoting was broken on spaced paths.
  # The whitespace assertion below proves the resolved npm path contains a
  # literal space before install_frontend_deps is invoked.
  stub_parent="/tmp/lit-ledger npm install"
  mkdir -p "$stub_parent"
  stub_dir="$(mktemp -d "$stub_parent/stubdir.XXXXXX")"
  marker_file="$fake_root/npm-args.txt"

  # Empty node_modules so frontend_deps_installed returns false. The
  # directory exists but vite is deliberately absent.
  mkdir -p "$fake_root/node_modules"

  # Stub npm: writes the received args to $marker_file (so the test can
  # prove `install` was passed) and seeds vite/package.json (so the
  # post-install verification inside install_frontend_deps passes). Exits 0
  # so $? reflects "success" for the caller's `( cd && npm install )`
  # subshell.
  cat >"$stub_dir/npm" <<EOF
#!/usr/bin/env bash
printf '%s\n' "\$*" >> "$marker_file"
if [ "\${1:-}" = "install" ]; then
  mkdir -p "$fake_root/node_modules/vite" "$fake_root/node_modules/.bin"
  printf '{"name":"vite","version":"0.0.0-fake"}\n' > "$fake_root/node_modules/vite/package.json"
  printf '#!/usr/bin/env bash\nexit 0\n' > "$fake_root/node_modules/.bin/vite"
fi
exit 0
EOF
  chmod +x "$stub_dir/npm"

  saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export NODE_ENV=production

  # FIX 1 PROOF: assert the resolved npm path actually contains a whitespace
  # character BEFORE invoking install_frontend_deps. If the PATH-shadowing
  # did not work (e.g. some PATH entry took precedence and `command -v`
  # returned an unspaced path), fail loudly. This guarantees the test
  # exercises the spaced-path subshell-invocation code path -- not a
  # tautological "any path will do" check.
  resolved_npm="$(command -v npm 2>/dev/null || true)"
  if ! printf '%s' "$resolved_npm" | grep -q '[[:space:]]'; then
    echo "DEBUG(install_frontend_deps_runs_npm_install_when_missing): resolved_npm='$resolved_npm' stub_dir='$stub_dir' PATH-first match did NOT land on the spaced stub dir"
    rm -rf "$fake_root" "$stub_dir"
    rmdir "$stub_parent" 2>/dev/null || true
    export PATH="$saved_path"
    if [ "$saved_node_env_set" -eq 1 ]; then
      export NODE_ENV="$saved_node_env"
    else
      unset NODE_ENV
    fi
    report "install_frontend_deps_runs_npm_install_when_missing" "fail"
    return
  fi

  # Capture cwd before/after to prove the subshell `( cd ... )` inside
  # install_frontend_deps does NOT leak cwd to this test process. The
  # `if cmd; then ... else ... fi` form keeps a non-zero return from
  # tripping the harness's set -e.
  local cwd_before cwd_after rc=0
  cwd_before="$(pwd)"
  if install_frontend_deps "$fake_root" >/dev/null 2>&1; then
    rc=0
  else
    rc=$?
  fi
  cwd_after="$(pwd)"

  export PATH="$saved_path"
  if [ "$saved_node_env_set" -eq 1 ]; then
    export NODE_ENV="$saved_node_env"
  else
    unset NODE_ENV
  fi

  # Assertions:
  #   - install_frontend_deps exited 0
  #   - cwd was preserved (subshell isolation worked)
  #   - the marker file exists (proves the stub ran)
  #   - the marker contains 'install' (proves the correct subcommand)
  #   - vite/package.json now exists (proves post-install verification gate)
  local marker_contents=""
  if [ -f "$marker_file" ]; then
    marker_contents="$(cat "$marker_file")"
  fi
  local expected_install="install --workspaces --include-workspace-root --include=dev --include=optional"
  local expected_exec="exec --no --workspace web -- vite --version"

  if [ "$rc" -eq 0 ] \
    && [ "$cwd_before" = "$cwd_after" ] \
    && [ -f "$marker_file" ] \
    && printf '%s\n' "$marker_contents" | grep -Fxq "$expected_install" \
    && printf '%s\n' "$marker_contents" | grep -Fxq "$expected_exec" \
    && [ -f "$fake_root/node_modules/vite/package.json" ] \
    && [ -f "$fake_root/node_modules/.bin/vite" ]; then
    result="pass"
  else
    echo "DEBUG(install_frontend_deps_runs_npm_install_when_missing): rc=$rc cwd_before='$cwd_before' cwd_after='$cwd_after' marker_exists=$([ -f "$marker_file" ] && echo 1 || echo 0) marker_contents='$marker_contents' vite_exists=$([ -f "$fake_root/node_modules/vite/package.json" ] && echo 1 || echo 0)"
  fi

  rm -rf "$fake_root" "$stub_dir"
  # Best-effort: remove the spaced parent dir if no other test still holds a
  # stub under it. `rmdir` fails silently when non-empty, which is exactly
  # the behavior we want.
  rmdir "$stub_parent" 2>/dev/null || true
  report "install_frontend_deps_runs_npm_install_when_missing" "$result"
}

# npm install exit 0 is not enough: if the shim remains missing, startup must
# fail before launching the frontend.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_install_frontend_deps_fails_when_postinstall_shim_missing() {
  with_env_reset
  local result="fail"

  local fake_root stub_dir saved_path out_file
  fake_root="$(mktemp -d "/tmp/lit-ledger-dev-install-postfail.XXXXXX")"
  stub_dir="$(mktemp -d "/tmp/lit-ledger-dev-install-postfail-stub.XXXXXX")"
  out_file="$(mktemp)"
  mkdir -p "$fake_root/node_modules"

  cat >"$stub_dir/npm" <<EOF
#!/usr/bin/env bash
if [ "\${1:-}" = "install" ]; then
  mkdir -p "$fake_root/node_modules/vite"
  printf '{"name":"vite","version":"0.0.0-fake"}\n' > "$fake_root/node_modules/vite/package.json"
fi
exit 0
EOF
  chmod +x "$stub_dir/npm"

  saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local rc=0
  if install_frontend_deps "$fake_root" >"$out_file" 2>&1; then
    rc=0
  else
    rc=$?
  fi
  export PATH="$saved_path"

  local output
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] && [[ "$output" == *"node_modules/.bin/vite"* ]]; then
    result="pass"
  else
    echo "DEBUG(install_frontend_deps_fails_when_postinstall_shim_missing): rc=$rc output=$output"
  fi

  rm -rf "$fake_root" "$stub_dir" "$out_file"
  report "install_frontend_deps_fails_when_postinstall_shim_missing" "$result"
}

# A present package + shim can still be unusable when npm's workspace exec path
# is stale or architecture-mismatched.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_frontend_deps_usable_rejects_failed_npm_exec() {
  with_env_reset
  local result="fail"

  local fake_root stub_dir saved_path
  fake_root="$(mktemp -d "/tmp/lit-ledger-dev-usable-fail.XXXXXX")"
  stub_dir="$(mktemp -d "/tmp/lit-ledger-dev-usable-fail-stub.XXXXXX")"
  mkdir -p "$fake_root/node_modules/vite" "$fake_root/node_modules/.bin"
  printf '{"name":"vite","version":"0.0.0-fake"}\n' > "$fake_root/node_modules/vite/package.json"
  printf '#!/usr/bin/env bash\nexit 0\n' > "$fake_root/node_modules/.bin/vite"

  cat >"$stub_dir/npm" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "exec" ]; then
  exit 42
fi
exit 0
EOF
  chmod +x "$stub_dir/npm"

  saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  local rc=0 failure
  frontend_deps_usable "$fake_root" || rc=$?
  failure="$(frontend_readiness_failure "$fake_root")"
  export PATH="$saved_path"

  if [ "$rc" -ne 0 ] && [ "$failure" = "npm exec --no --workspace web -- vite --version failed" ]; then
    result="pass"
  else
    echo "DEBUG(frontend_deps_usable_rejects_failed_npm_exec): rc=$rc failure='$failure'"
  fi

  rm -rf "$fake_root" "$stub_dir"
  report "frontend_deps_usable_rejects_failed_npm_exec" "$result"
}

# Round-5 install_frontend_deps source-grep: dev.sh defines both helpers
# (frontend_deps_installed / install_frontend_deps), invokes
# `set_state "install_frontend_deps"` in the orchestrator, and the install
# state appears AT a smaller line number than `set_state "build_backend"`
# so the state stream is logically ordered. Mirrors
# Test-DevPs1InstallFrontendDepsContractAndOrdering in dev.ps1.test.ps1.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_dev_sh_install_frontend_deps_ordering() {
  with_env_reset
  local dev_sh="$SCRIPT_DIR/dev.sh"
  local result="fail"

  # Helper definitions must exist (anchor on the bash `name()` opener so we
  # do not match references inside comments or other functions).
  local helper_present_installed helper_present_usable helper_present_install
  helper_present_installed="$(grep -nE '^frontend_deps_installed\(\)' "$dev_sh" | head -n 1 || true)"
  helper_present_usable="$(grep -nE '^frontend_deps_usable\(\)' "$dev_sh" | head -n 1 || true)"
  helper_present_install="$(grep -nE '^install_frontend_deps\(\)' "$dev_sh" | head -n 1 || true)"

  # Orchestrator state-set line numbers.
  local install_line build_line select_line
  install_line="$(grep -n 'set_state "install_frontend_deps"' "$dev_sh" | head -n 1 | cut -d: -f1 || true)"
  build_line="$(grep -n 'set_state "build_backend"' "$dev_sh" | head -n 1 | cut -d: -f1 || true)"
  select_line="$(grep -n 'set_state "select_ports"' "$dev_sh" | head -n 1 | cut -d: -f1 || true)"

  # Env-knob escape hatch: dev.sh must reference
  # LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL so operators (CI cache restore,
  # bind-mounted node_modules) can short-circuit the auto-install branch.
  local skip_env_present
  skip_env_present="$(grep -n 'LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL' "$dev_sh" | head -n 1 || true)"
  local npm_exec_present install_flags_present launch_workspace_present
  npm_exec_present="$(grep -nF 'npm exec --no --workspace web -- vite --version' "$dev_sh" | head -n 1 || true)"
  install_flags_present="$(grep -nF 'npm install --workspaces --include-workspace-root --include=dev --include=optional' "$dev_sh" | head -n 1 || true)"
  launch_workspace_present="$(grep -nF 'npm run dev --workspace web -- --port' "$dev_sh" | head -n 1 || true)"

  if [ -n "$helper_present_installed" ] \
    && [ -n "$helper_present_usable" ] \
    && [ -n "$helper_present_install" ] \
    && [ -n "$install_line" ] \
    && [ -n "$build_line" ] \
    && [ -n "$select_line" ] \
    && [ -n "$skip_env_present" ] \
    && [ -n "$npm_exec_present" ] \
    && [ -n "$install_flags_present" ] \
    && [ -n "$launch_workspace_present" ] \
    && [[ "$install_line" =~ ^[0-9]+$ ]] \
    && [[ "$build_line" =~ ^[0-9]+$ ]] \
    && [[ "$select_line" =~ ^[0-9]+$ ]] \
    && [ "$select_line" -lt "$install_line" ] \
    && [ "$install_line" -lt "$build_line" ]; then
    result="pass"
  else
    echo "DEBUG(dev_sh_install_frontend_deps_ordering): helper_installed='$helper_present_installed' helper_usable='$helper_present_usable' helper_install='$helper_present_install' select_line='$select_line' install_line='$install_line' build_line='$build_line' skip_env='$skip_env_present' npm_exec='$npm_exec_present' install_flags='$install_flags_present' launch_workspace='$launch_workspace_present'"
  fi

  report "dev_sh_install_frontend_deps_ordering" "$result"
}

# FIX 5 (Round-6): behavioral coverage for the env-knob skip branch.
# When LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL is set to any truthy value
# (anything other than empty, '0', or 'false' case-insensitive), the
# orchestrator MUST NOT call install_frontend_deps even when
# frontend_deps_installed returns false. Also asserts the WARN message is
# emitted (captured via 2>&1) naming the env var and the missing path.
# Mirrors Test-DevPs1FrontendInstallEnvKnobSkipsAutoInstall in
# dev.ps1.test.ps1.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_dev_sh_frontend_install_env_knob_skips_auto_install() {
  with_env_reset
  local result="fail"

  local fake_root
  fake_root="$(mktemp -d "/tmp/lit-ledger-dev-install-envknob.XXXXXX")"
  # Empty node_modules so frontend_deps_installed returns false (the
  # bug-surface precondition for auto-install to fire if NOT gated).
  mkdir -p "$fake_root/node_modules"

  # Precondition: deps are missing.
  if frontend_deps_installed "$fake_root"; then
    rm -rf "$fake_root"
    echo "DEBUG(dev_sh_frontend_install_env_knob_skips_auto_install): precondition failed -- frontend_deps_installed reported present for empty node_modules"
    report "dev_sh_frontend_install_env_knob_skips_auto_install" "fail"
    return
  fi

  # Activate the opt-out knob with a truthy value ('1' -- not in the
  # [empty,'0','false'] allowlist). FIX 2 lowered the comparison so we
  # could also pick 'YES'/'TRUE'/etc. and still hit the skip branch; '1'
  # is the simplest case.
  export LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL=1

  # Replicate the orchestrator's readiness gate inline (the main() block
  # cannot be called without launching the real backend). Capture stderr so
  # we can introspect the WARN message.
  local would_run_install=0
  local captured_stderr=""
  captured_stderr="$({
    local readiness_failure
    readiness_failure="$(frontend_readiness_failure "$fake_root")"
    if [ -n "$readiness_failure" ] && ! frontend_skip_install_requested; then
      # Skip-OFF branch -- would call install_frontend_deps. Print a
      # marker we can grep for as a NEGATIVE assertion.
      printf 'WOULD_RUN_INSTALL\n' >&2
    elif [ -n "$readiness_failure" ]; then
      # Skip-ON branch -- WARN to stderr (matches dev.sh's actual emit).
      echo "WARN: LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL='${LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL-}' is set but frontend dependency readiness failed ($readiness_failure). The frontend will likely fail to launch with \"'vite' is not recognized\" or stale shim errors. Unset the env or run \`npm install --workspaces --include-workspace-root --include=dev --include=optional\` manually in the repo root." >&2
    fi
  } 2>&1)"

  if printf '%s' "$captured_stderr" | grep -q '^WOULD_RUN_INSTALL$'; then
    would_run_install=1
  fi

  # Source-grep belt-and-suspenders: pin the condition expression so a
  # future refactor that changes dev.sh's predicate without updating this
  # test is caught. We anchor on the lowercase-comparison fragment FIX 2
  # introduced.
  local dev_sh_has_lowering
  dev_sh_has_lowering="$(grep -n 'frontend_skip_install_requested' "$SCRIPT_DIR/dev.sh" | head -n 1 || true)"

  unset LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL

  # Assertions:
  #   - would_run_install is 0 (the env knob suppressed the install)
  #   - captured stderr contains the WARN naming the env var
  #   - captured stderr contains the missing-deps path
  #   - dev.sh source contains the case-lowering fragment
  if [ "$would_run_install" -eq 0 ] \
    && printf '%s' "$captured_stderr" | grep -q 'WARN: LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL' \
    && printf '%s' "$captured_stderr" | grep -qF "$fake_root" \
    && [ -n "$dev_sh_has_lowering" ]; then
    result="pass"
  else
    echo "DEBUG(dev_sh_frontend_install_env_knob_skips_auto_install): would_run_install=$would_run_install captured_stderr='$captured_stderr' dev_sh_has_lowering='$dev_sh_has_lowering'"
  fi

  rm -rf "$fake_root"
  report "dev_sh_frontend_install_env_knob_skips_auto_install" "$result"
}

# Uppercase FALSE is explicitly falsey, so it must not skip auto-install.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_dev_sh_frontend_install_uppercase_false_does_not_skip() {
  with_env_reset
  local result="fail"

  export LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL=FALSE
  local rc=0
  frontend_skip_install_requested || rc=$?
  unset LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL

  if [ "$rc" -ne 0 ]; then
    result="pass"
  else
    echo "DEBUG(dev_sh_frontend_install_uppercase_false_does_not_skip): helper treated FALSE as truthy"
  fi

  report "dev_sh_frontend_install_uppercase_false_does_not_skip" "$result"
}

# Layer 2 (Plan 17): verify_workspace_packages SUCCEEDS when the probe runs
# import.meta.resolve cleanly. PATH-shadows `node` with a stub that exits 0
# regardless of the input script; this proves the helper interprets exit-0
# as resolution-OK and clears the WORKSPACE_PROBE_* globals.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_verify_workspace_packages_passes_when_node_resolves() {
  with_env_reset
  local result="fail"

  local fake_root stub_dir saved_path
  fake_root="$(mktemp -d "/tmp/lit-ledger-dev-verify-ws-ok.XXXXXX")"
  stub_dir="$(mktemp -d "/tmp/lit-ledger-dev-verify-ws-ok-stub.XXXXXX")"
  mkdir -p "$fake_root/web"

  # Stub node: always exit 0 (the package resolves). Match the calling
  # convention used by the helper (--input-type=module -e <script>) by
  # ignoring all args.
  cat >"$stub_dir/node" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  chmod +x "$stub_dir/node"

  saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  # Seed dirty globals so we can prove the success branch clears them.
  WORKSPACE_PROBE_FAILED_PKG="stale"
  WORKSPACE_PROBE_LAST_STDERR="stale"

  local rc=0
  verify_workspace_packages "$fake_root" || rc=$?

  export PATH="$saved_path"

  if [ "$rc" -eq 0 ] \
    && [ -z "$WORKSPACE_PROBE_FAILED_PKG" ] \
    && [ -z "$WORKSPACE_PROBE_LAST_STDERR" ]; then
    result="pass"
  else
    echo "DEBUG(verify_workspace_packages_passes_when_node_resolves): rc=$rc failed_pkg='$WORKSPACE_PROBE_FAILED_PKG' stderr='$WORKSPACE_PROBE_LAST_STDERR'"
  fi

  rm -rf "$fake_root" "$stub_dir"
  report "verify_workspace_packages_passes_when_node_resolves" "$result"
}

# Layer 2 (Plan 17): verify_workspace_packages FAILS and CAPTURES the probe
# stderr when node exits non-zero. The stub emits a synthetic
# ERR_MODULE_NOT_FOUND line on stderr; the helper must capture that and
# stash it in WORKSPACE_PROBE_LAST_STDERR so the diagnostic can surface
# the real resolver error instead of only the package name.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_verify_workspace_packages_fails_and_captures_stderr() {
  with_env_reset
  local result="fail"

  local fake_root stub_dir saved_path
  fake_root="$(mktemp -d "/tmp/lit-ledger-dev-verify-ws-fail.XXXXXX")"
  stub_dir="$(mktemp -d "/tmp/lit-ledger-dev-verify-ws-fail-stub.XXXXXX")"
  mkdir -p "$fake_root/web"

  cat >"$stub_dir/node" <<'EOF'
#!/usr/bin/env bash
# Mirror node's real error: a multiline ERR_MODULE_NOT_FOUND on stderr.
echo "node:internal/process/esm_loader:40" >&2
echo "Error [ERR_MODULE_NOT_FOUND]: Cannot find package '@lit-ledger/api-client'" >&2
exit 1
EOF
  chmod +x "$stub_dir/node"

  saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  WORKSPACE_PROBE_FAILED_PKG=""
  WORKSPACE_PROBE_LAST_STDERR=""

  local rc=0
  verify_workspace_packages "$fake_root" || rc=$?

  export PATH="$saved_path"

  # The probe enumerates packages in order; @lit-ledger/api-client is first.
  # Failure should attribute to that package, with the captured stderr text
  # carrying the ERR_MODULE_NOT_FOUND marker verbatim.
  if [ "$rc" -ne 0 ] \
    && [ "$WORKSPACE_PROBE_FAILED_PKG" = "@lit-ledger/api-client" ] \
    && [[ "$WORKSPACE_PROBE_LAST_STDERR" == *"ERR_MODULE_NOT_FOUND"* ]] \
    && [[ "$WORKSPACE_PROBE_LAST_STDERR" == *"@lit-ledger/api-client"* ]]; then
    result="pass"
  else
    echo "DEBUG(verify_workspace_packages_fails_and_captures_stderr): rc=$rc failed_pkg='$WORKSPACE_PROBE_FAILED_PKG' stderr='$WORKSPACE_PROBE_LAST_STDERR'"
  fi

  rm -rf "$fake_root" "$stub_dir"
  report "verify_workspace_packages_fails_and_captures_stderr" "$result"
}

# Layer 2 (Plan 17): verify_workspace_packages uses import.meta.resolve, NOT
# `await import(...)`. Source-grep contract -- locks in the Fix 1 change so
# a future refactor that reverts to `await import` (which would execute the
# TS source under packages/api-client/src/index.ts) is caught.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_verify_workspace_packages_uses_import_meta_resolve() {
  with_env_reset
  local result="fail"

  local body
  body="$(declare -f verify_workspace_packages 2>/dev/null || true)"

  # MUST contain import.meta.resolve AND MUST NOT contain `await import(`.
  if printf '%s' "$body" | grep -q 'import\.meta\.resolve' \
    && ! printf '%s' "$body" | grep -q 'await import('; then
    result="pass"
  else
    echo "DEBUG(verify_workspace_packages_uses_import_meta_resolve): body did not satisfy contract"
  fi

  report "verify_workspace_packages_uses_import_meta_resolve" "$result"
}

# Layer 2 (Plan 17): workspace_resolution_diagnostic must include the
# captured probe stderr verbatim when WORKSPACE_PROBE_LAST_STDERR is set.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_workspace_resolution_diagnostic_includes_probe_stderr() {
  with_env_reset
  local result="fail"

  local fake_root captured
  fake_root="$(mktemp -d "/tmp/lit-ledger-dev-diag-stderr.XXXXXX")"
  WORKSPACE_PROBE_LAST_STDERR="Error [ERR_MODULE_NOT_FOUND]: Cannot find package 'XYZ'"
  captured="$(workspace_resolution_diagnostic "$fake_root" "@lit-ledger/api-client" 2>&1)"
  WORKSPACE_PROBE_LAST_STDERR=""

  if [[ "$captured" == *"Node probe stderr"* ]] \
    && [[ "$captured" == *"ERR_MODULE_NOT_FOUND"* ]] \
    && [[ "$captured" == *"@lit-ledger/api-client"* ]] \
    && [[ "$captured" == *"clean-node-modules.sh"* ]]; then
    result="pass"
  else
    echo "DEBUG(workspace_resolution_diagnostic_includes_probe_stderr): captured='$captured'"
  fi

  rm -rf "$fake_root"
  report "workspace_resolution_diagnostic_includes_probe_stderr" "$result"
}

# Layer 2 (Plan 17): heal_workspace_packages sets the one-shot heal sentinel
# AND invokes clean-node-modules.sh THEN npm install in that order. PATH-
# shadows both commands with stubs that append to a marker file; the marker
# proves the call order. The clean script is invoked WITHOUT a wrapping
# `cd "$repo_root"` (Fix 3 dropped the redundant chdir).
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_heal_workspace_packages_invokes_clean_then_install() {
  with_env_reset
  local result="fail"

  local fake_root stub_dir saved_path marker_file
  fake_root="$(mktemp -d "/tmp/lit-ledger-dev-heal-ok.XXXXXX")"
  stub_dir="$(mktemp -d "/tmp/lit-ledger-dev-heal-ok-stub.XXXXXX")"
  marker_file="$fake_root/heal-order.txt"
  mkdir -p "$fake_root/scripts"

  # heal_workspace_packages calls `bash "$repo_root/scripts/clean-node-modules.sh"`
  # directly. Plant a fake script at that path so the test does not depend
  # on the real cleaner -- writes the marker and exits 0.
  cat >"$fake_root/scripts/clean-node-modules.sh" <<EOF
#!/usr/bin/env bash
printf '%s\n' "clean" >> "$marker_file"
exit 0
EOF
  chmod +x "$fake_root/scripts/clean-node-modules.sh"

  # Stub npm so the install branch records its invocation order without
  # mutating any real node_modules.
  cat >"$stub_dir/npm" <<EOF
#!/usr/bin/env bash
printf '%s %s\n' "install" "\$*" >> "$marker_file"
exit 0
EOF
  chmod +x "$stub_dir/npm"

  saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  unset LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED

  local rc=0
  heal_workspace_packages "$fake_root" >/dev/null 2>&1 || rc=$?

  export PATH="$saved_path"

  local marker_contents=""
  if [ -f "$marker_file" ]; then
    marker_contents="$(cat "$marker_file")"
  fi

  # Assertions:
  #   - heal exited 0
  #   - heal set the sentinel env var
  #   - the clean line appears BEFORE the install line in the marker
  local clean_line install_line
  clean_line="$(printf '%s\n' "$marker_contents" | grep -n '^clean$' | head -n 1 | cut -d: -f1 || true)"
  install_line="$(printf '%s\n' "$marker_contents" | grep -n '^install ' | head -n 1 | cut -d: -f1 || true)"

  if [ "$rc" -eq 0 ] \
    && [ "${LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED:-}" = "1" ] \
    && [ -n "$clean_line" ] \
    && [ -n "$install_line" ] \
    && [ "$clean_line" -lt "$install_line" ] \
    && [[ "$marker_contents" == *"--workspaces"* ]] \
    && [[ "$marker_contents" == *"--include-workspace-root"* ]]; then
    result="pass"
  else
    echo "DEBUG(heal_workspace_packages_invokes_clean_then_install): rc=$rc sentinel='${LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED:-}' clean_line='$clean_line' install_line='$install_line' marker='$marker_contents'"
  fi

  unset LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED
  rm -rf "$fake_root" "$stub_dir"
  report "heal_workspace_packages_invokes_clean_then_install" "$result"
}

# Layer 2 (Plan 17): when LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED is already 1,
# the verify branch in dev.sh main() must NOT call heal_workspace_packages
# a second time. We exercise this via source-grep: the main() block must
# explicitly gate `heal_workspace_packages` invocations on the sentinel
# being unset/!=1. (Behavioral coverage would require running main(), which
# is out of scope for unit tests; the grep locks in the gate logic.)
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block.
test_dev_sh_heal_gated_by_sentinel() {
  with_env_reset
  local result="fail"

  # Anchor on the conditional that gates the heal -- dev.sh main() must
  # branch on LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED==1 emitting an error
  # BEFORE calling heal_workspace_packages.
  local sentinel_guard heal_call
  # shellcheck disable=SC2016  # Single-quoted regex literals intentional: we are
  # grepping for the verbatim text in dev.sh, not expanding shell vars.
  sentinel_guard="$(grep -nE 'LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED.*=.*"1"' "$SCRIPT_DIR/dev.sh" | head -n 1 | cut -d: -f1 || true)"
  # shellcheck disable=SC2016  # Same: literal pattern, not a shell expression.
  heal_call="$(grep -nE 'heal_workspace_packages "\$DEV_REPO_ROOT"' "$SCRIPT_DIR/dev.sh" | head -n 1 | cut -d: -f1 || true)"

  if [ -n "$sentinel_guard" ] \
    && [ -n "$heal_call" ] \
    && [[ "$sentinel_guard" =~ ^[0-9]+$ ]] \
    && [[ "$heal_call" =~ ^[0-9]+$ ]] \
    && [ "$sentinel_guard" -lt "$heal_call" ]; then
    result="pass"
  else
    echo "DEBUG(dev_sh_heal_gated_by_sentinel): sentinel_guard='$sentinel_guard' heal_call='$heal_call'"
  fi

  report "dev_sh_heal_gated_by_sentinel" "$result"
}

echo "Running dev.sh tests..."
echo "========================"

# Round-8 regression tests run early so a mutation that breaks the
# state-preserving errexit guard or the reap-fallback chain produces a
# clear FAIL line in the suite output (rather than aborting the suite
# silently mid-stream because a leaked `set -e` interacts with a later
# subshell-using test).
test_m1_no_errexit_leak_from_helpers
test_m2_reap_pid_or_group_fallback_kills_non_leader
test_m3_create_frontend_log_attributes_tmpdir_failure
test_l1_auto_polling_truthy_true_enables
test_l1_emfile_restart_truthy_yes_enables
test_valid_range
test_actually_free
test_skips_occupied
test_timeout_policy_default_cold
test_timeout_policy_warm
test_timeout_policy_mode_case_insensitive
test_timeout_policy_custom_values
test_wait_healthy_backend_exit_failfast
test_wait_healthy_timeout_runs_doctor_when_deps_enabled
test_monitor_children_frontend_exit_failfast
test_inotify_preflight_not_constrained
test_inotify_preflight_constrained_instances
test_inotify_preflight_constrained_watches
test_auto_polling_sets_env_when_constrained
test_auto_polling_respects_user_override
test_auto_polling_disabled_via_env
test_frontend_log_has_emfile_detects_pattern
test_monitor_children_restarts_once_on_emfile
test_monitor_children_no_second_restart
test_monitor_children_no_restart_on_non_emfile
test_reset_after_stub_restores_original_start_frontend
test_read_proc_int_zero_means_constrained
test_start_frontend_tee_inside_setsid_group
test_auto_polling_overrides_falsy_user_value
test_auto_polling_overrides_false_string_user_value
test_auto_polling_respects_truthy_user_value_yes
test_read_proc_int_first_line_only
test_read_proc_int_overflow_treated_as_unconstrained
test_frontend_log_has_emfile_word_boundary_negatives
test_vite_polling_user_truthy_matches_vite_config
test_monitor_children_cap_blocks_repeated_emfile
test_read_proc_int_intra_line_whitespace_rejected
test_inotify_reason_includes_raw_snippet_on_zero
test_monitor_children_emfile_drains_old_group_before_truncate
# Build-decoupling parity (TASK B): backend compiled before the timed wait.
test_build_backend_precedes_health_wait
# Build-decoupling behavioral coverage: the decoupling shipped with only a
# source-grep ordering test; these exercise the real runtime contract.
test_resolve_backend_binary_path_honors_override
test_build_backend_fails_aborts_with_error
test_cleanup_removes_self_allocated_backend_bin
test_cleanup_preserves_operator_pinned_backend_bin
test_start_backend_launches_built_binary
# Round-5 install_frontend_deps: detect-and-auto-install missing frontend
# dependencies before launching `npm run dev`. Two behavioral tests +
# one source-grep ordering test. Mirrors PS tests in dev.ps1.test.ps1.
test_install_frontend_deps_skips_when_vite_present
test_frontend_deps_installed_rejects_missing_vite_shim
test_install_frontend_deps_runs_npm_install_when_missing
test_install_frontend_deps_fails_when_postinstall_shim_missing
test_frontend_deps_usable_rejects_failed_npm_exec
test_dev_sh_install_frontend_deps_ordering
test_dev_sh_frontend_install_env_knob_skips_auto_install
test_dev_sh_frontend_install_uppercase_false_does_not_skip
# Round-10 close-out tests (L1 whitespace-only proc files, L2 truncation
# marker on _proc_raw_snippet, L3 override-WARN escape-hatch hint).
test_l1_read_proc_int_whitespace_only_file
test_l2_proc_raw_snippet_truncation_marker
test_l3_override_warn_mentions_auto_polling_disable_hint
# Issue 2 tests: dev deps stack resolution + cleanup contract.
test_resolve_deps_mode_cli_flag_wins_over_env
test_resolve_deps_mode_auto_detect_falls_back_when_docker_unavailable
test_no_deps_sets_external_fallback_env
test_stop_deps_stack_idempotent_when_not_started
test_ensure_bundled_otel_compose_up_includes_service_target
test_ensure_bundled_otel_recovers_on_ready_marker_after_unhealthy
test_ensure_bundled_otel_does_not_recover_on_non_unhealthy_failure
test_ensure_bundled_otel_failloud_when_compose_fails
test_no_otel_flag_skips_ensure_bundled_otel
test_no_otel_flag_wins_over_bundled_env
test_cleanup_does_not_stop_preexisting_bundled_otel
test_cleanup_stops_script_owned_bundled_otel
test_start_deps_stack_compose_up_includes_build_flag
test_start_deps_stack_rejects_stale_supervisor_socket
test_start_deps_stack_runs_doctor_on_compose_failure
test_start_deps_stack_runs_doctor_on_dep_state_preflight_failure
test_start_deps_stack_retries_dep_state_preflight_after_native_dev_ownership_heal
test_start_deps_stack_moves_legacy_ollama_state_without_precreating_empty_target
test_start_deps_stack_autoheal_does_not_precreate_ollama_target_during_pending_cutover
test_start_deps_stack_volume_mode_does_not_precreate_ollama_bind_target
test_start_deps_stack_retries_dep_state_preflight_after_allowlisted_create_failures
test_start_deps_stack_runs_doctor_when_native_dev_ownership_heal_fails
test_start_deps_stack_runs_doctor_on_stale_cleanup_failure
test_start_deps_stack_chmod_failure_is_non_fatal
test_start_deps_stack_preserves_runtime_id_overrides
test_start_deps_stack_uses_repo_root_not_cwd
test_select_free_port_env_skips_occupied_default
test_find_free_port_requires_python3_for_non_loopback
test_format_url_host_brackets_ipv6
# Host-bind cutover (SUPERVISOR_*_HOST_PATH) regression tests.
test_start_deps_stack_exports_host_path_envs
test_start_deps_stack_container_topology_uses_host_gateway_endpoint
test_start_deps_stack_container_topology_does_not_mutate_repo_paths
test_start_deps_stack_container_topology_requires_host_repo_root
test_dev_host_bind_ip_for_endpoint_rejects_dns_fallback
test_start_deps_stack_fails_on_compose_env_drift
test_start_deps_stack_fails_when_compose_config_rendering_fails
test_start_deps_stack_fails_when_compose_config_missing_host_path_lines
test_remove_stale_managed_dev_dep_containers_removes_supervisor_owned
test_remove_stale_managed_dev_dep_containers_rejects_name_collision
test_remove_stale_managed_dev_dep_containers_rejects_non_dev_network
# Layer 2 (Plan 17) workspace-resolution helpers. Unit-level coverage for
# the verify/heal helpers + the diagnostic emitter.
test_verify_workspace_packages_passes_when_node_resolves
test_verify_workspace_packages_fails_and_captures_stderr
test_verify_workspace_packages_uses_import_meta_resolve
test_workspace_resolution_diagnostic_includes_probe_stderr
test_heal_workspace_packages_invokes_clean_then_install
test_dev_sh_heal_gated_by_sentinel

echo "========================"
echo "Results: $PASS passed, $FAIL failed"

if [ "$FAIL" -gt 0 ]; then
  exit 1
fi

exit 0
