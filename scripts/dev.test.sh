#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Source find_free_port from dev.sh without running main
# shellcheck disable=SC1091
source "$SCRIPT_DIR/dev.sh"

PASS=0
FAIL=0
CLEANUP_PID=""

with_env_reset() {
  unset ALEX_DEV_STARTUP_MODE
  unset ALEX_DEV_HEALTH_TIMEOUT_COLD_SEC
  unset ALEX_DEV_HEALTH_TIMEOUT_WARM_SEC
  STARTUP_PROFILE="cold"
  HEALTH_TIMEOUT_SEC=""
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
  export ALEX_DEV_STARTUP_MODE="warm"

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
  export ALEX_DEV_STARTUP_MODE="WARM"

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
  export ALEX_DEV_STARTUP_MODE="warm"
  export ALEX_DEV_HEALTH_TIMEOUT_COLD_SEC="77"
  export ALEX_DEV_HEALTH_TIMEOUT_WARM_SEC="11"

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

echo "Running dev.sh tests..."
echo "========================"

test_valid_range
test_actually_free
test_skips_occupied
test_timeout_policy_default_cold
test_timeout_policy_warm
test_timeout_policy_mode_case_insensitive
test_timeout_policy_custom_values
test_wait_healthy_backend_exit_failfast
test_monitor_children_frontend_exit_failfast

echo "========================"
echo "Results: $PASS passed, $FAIL failed"

if [ "$FAIL" -gt 0 ]; then
  exit 1
fi

exit 0
