#!/usr/bin/env bash
# scripts/dev-deps-otel-required.test.sh
# Pins the post-cutover contract for `scripts/dev-deps-up.sh`: the
# bundled OTEL collector is a HARD prereq when LIT_LEDGER_OTEL_BUNDLED
# is unset/true. A `docker compose up lit-ledger-otel` failure aborts
# the wrapper with a remediation hint instead of warning and continuing
# (which silently disabled exporters at backend startup and produced the
# original "OTLP endpoint unreachable" startup WARN the bundled-OTEL
# fix targets).
#
# Cases:
#   1. Stubbed docker succeeds for the otel `up` -> exit 0; the deps
#      stack `up` is also invoked.
#   2. Stubbed docker fails for the otel `up` -> non-zero exit; the
#      deps stack `up` is NOT invoked (the wrapper aborts before
#      `exec docker compose ... dev-deps`).
#   3. LIT_LEDGER_OTEL_BUNDLED=false -> the wrapper does NOT invoke
#      `docker compose ... up ... lit-ledger-otel` at all; the deps
#      stack `up` is invoked; exit 0.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

_create_dev_deps_wrapper_fixture() {
  local temp_root="$1"
  mkdir -p "$temp_root/scripts/lib" "$temp_root/docker"
  cp "$REPO_ROOT/scripts/dev-deps-up.sh" "$temp_root/scripts/dev-deps-up.sh"
  cp "$REPO_ROOT/scripts/lib/dev-deps-runtime.sh" "$temp_root/scripts/lib/dev-deps-runtime.sh"
  cp "$REPO_ROOT/scripts/lib/otel-bundled-env.sh" "$temp_root/scripts/lib/otel-bundled-env.sh"
  cat >"$temp_root/scripts/dep-state-init.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  chmod +x "$temp_root/scripts/dev-deps-up.sh" "$temp_root/scripts/dep-state-init.sh"
  : >"$temp_root/docker/docker-compose.yml"
  : >"$temp_root/docker/docker-compose.dev-deps.yml"
}

# _make_docker_stub <stub_dir> <fail_on_otel_up:0|1>
# Writes a `docker` shim into stub_dir that records every invocation to
# $COMPOSE_LOG_PATH and returns the requested exit code for the bundled
# OTEL `up` call. The dev-deps compose `config` path returns the rendered
# host-path envs the real wrapper requires before starting the stack.
_make_docker_stub() {
  local stub_dir="$1" fail_on_otel_up="$2"
  cat >"$stub_dir/docker" <<EOF
#!/usr/bin/env bash
printf '%s\n' "\$*" >>"\${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [ "\${1:-}" = "compose" ] \
  && [ "\${2:-}" = "-f" ] \
  && [[ "\${3:-}" == */docker/docker-compose.yml ]] \
  && [ "\${4:-}" = "up" ] \
  && [ "\${5:-}" = "-d" ] \
  && [ "\${6:-}" = "--wait" ] \
  && [ "\${7:-}" = "lit-ledger-otel" ]; then
  exit ${fail_on_otel_up}
fi
if [ "\${1:-}" = "compose" ] \
  && [ "\${2:-}" = "-f" ] \
  && [[ "\${3:-}" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "\${4:-}" = "config" ]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "\${LIT_LEDGER_REPO_ROOT:-}" "\${LIT_LEDGER_REPO_ROOT:-}"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
}

_write_supervisor_health_curl_stub() {
  local stub_dir="$1"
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

_create_test_supervisor_socket() {
  local repo_root="$1"
  local socket_path="$repo_root/.dev/run/supervisor.sock"
  mkdir -p "$repo_root/.dev/run"
  python3 -c "import socket, sys; s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1]); s.close()" "$socket_path"
}

test_otel_up_success_returns_zero() {
  local stub_dir compose_log out_file temp_root
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  temp_root="$(mktemp -d)"
  _create_dev_deps_wrapper_fixture "$temp_root"
  _make_docker_stub "$stub_dir" 0
  _write_supervisor_health_curl_stub "$stub_dir"
  _create_test_supervisor_socket "$temp_root"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  unset LIT_LEDGER_OTEL_BUNDLED

  set +e
  (cd "$temp_root" && COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native bash "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local expected_otel="compose -f $temp_root/docker/docker-compose.yml up -d --wait lit-ledger-otel"
  local expected_deps="compose -f $temp_root/docker/docker-compose.dev-deps.yml up -d --wait --build"
  local result="fail"
  if [ "$rc" -eq 0 ] \
    && grep -Fq "$expected_otel" "$compose_log" \
    && grep -Fq "$expected_deps" "$compose_log"; then
    result="pass"
  else
    echo "DEBUG(otel_up_success): rc=$rc out='$(cat "$out_file")' calls='$(cat "$compose_log")'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$compose_log" "$out_file"
  report "otel_up_success_returns_zero" "$result"
}

test_otel_up_failure_aborts_with_nonzero_exit() {
  local stub_dir compose_log out_file temp_root
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  temp_root="$(mktemp -d)"
  _create_dev_deps_wrapper_fixture "$temp_root"
  _make_docker_stub "$stub_dir" 37
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  unset LIT_LEDGER_OTEL_BUNDLED

  set +e
  (cd "$temp_root" && COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native bash "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local expected_otel="compose -f $temp_root/docker/docker-compose.yml up -d --wait lit-ledger-otel"
  local unexpected_deps="compose -f $temp_root/docker/docker-compose.dev-deps.yml up -d --wait --build"
  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && grep -Fq "$expected_otel" "$compose_log" \
    && ! grep -Fq "$unexpected_deps" "$compose_log" \
    && [[ "$output" == *"ERROR: bundled OTEL collector failed to start"* ]] \
    && [[ "$output" == *"docker compose exited 37"* ]] \
    && [[ "$output" == *"LIT_LEDGER_OTEL_BUNDLED=false"* ]] \
    && [[ "$output" == *"--no-otel"* ]]; then
    result="pass"
  else
    echo "DEBUG(otel_up_failure_aborts): rc=$rc out=$output calls='$(cat "$compose_log")'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$compose_log" "$out_file"
  report "otel_up_failure_aborts_with_nonzero_exit" "$result"
}

test_lit_ledger_otel_bundled_false_skips_collector() {
  local stub_dir compose_log out_file temp_root
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  temp_root="$(mktemp -d)"
  _create_dev_deps_wrapper_fixture "$temp_root"
  # Stub docker to exit 0 for everything; the test asserts no otel call
  # happens regardless of stub success.
  _make_docker_stub "$stub_dir" 0
  _write_supervisor_health_curl_stub "$stub_dir"
  _create_test_supervisor_socket "$temp_root"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export LIT_LEDGER_OTEL_BUNDLED=false

  set +e
  (cd "$temp_root" && COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native bash "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local unexpected_otel="compose -f $temp_root/docker/docker-compose.yml up -d --wait lit-ledger-otel"
  local expected_deps="compose -f $temp_root/docker/docker-compose.dev-deps.yml up -d --wait --build"
  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && ! grep -Fq "$unexpected_otel" "$compose_log" \
    && grep -Fq "$expected_deps" "$compose_log" \
    && [[ "$output" == *"opt-out detected"* ]]; then
    result="pass"
  else
    echo "DEBUG(otel_bundled_false_skips): rc=$rc out=$output calls='$(cat "$compose_log")'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$compose_log" "$out_file"
  unset LIT_LEDGER_OTEL_BUNDLED
  report "lit_ledger_otel_bundled_false_skips_collector" "$result"
}

echo "Running dev-deps OTEL hard-prereq tests..."
echo "=========================================="

test_otel_up_success_returns_zero
test_otel_up_failure_aborts_with_nonzero_exit
test_lit_ledger_otel_bundled_false_skips_collector

echo "=========================================="
echo "Results: $PASS passed, $FAIL failed"

if [ "$FAIL" -gt 0 ]; then
  exit 1
fi
exit 0
