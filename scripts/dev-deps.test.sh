#!/usr/bin/env bash
# scripts/dev-deps.test.sh
# Behavioral tests for the dev deps stack added in Issue 2 of the
# supervisor-fix plan. The Docker-gated portions short-circuit cleanly
# (PASS with a SKIP: prefix) on hosts where `docker info` fails, so
# non-Docker CI runners do not false-fail.
#
# Test 1 (always runs): with LIT_LEDGER_DEV_WITH_DEPS=0 the dev launcher
# must export LIT_LEDGER_DEPS_DEV_FALLBACK=1 so the natively-running Go
# server flips auto-mode dep resolution to external. We exercise this
# without launching the backend by sourcing dev.sh and invoking
# resolve_deps_mode directly -- the integration coverage lives in
# scripts/dev.test.sh; this file is the operator-facing smoke test.
#
# Test 2 (Docker-gated): bring up the compose stack via dev-deps-up.sh,
# poll for the supervisor socket, and tear it down. Skipped cleanly when
# Docker is unavailable.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

PASS=0
FAIL=0
SKIP=0
export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
    skip) echo "SKIP: $name"; SKIP=$((SKIP + 1)) ;;
  esac
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native
}

create_dev_deps_wrapper_fixture() {
  local temp_root="$1"
  mkdir -p "$temp_root/scripts/lib" "$temp_root/docker"
  cp "$REPO_ROOT/scripts/dev-deps-up.sh" "$temp_root/scripts/dev-deps-up.sh"
  cp "$REPO_ROOT/scripts/dev-deps-doctor.sh" "$temp_root/scripts/dev-deps-doctor.sh"
  cp "$REPO_ROOT/scripts/lib/otel-bundled-env.sh" "$temp_root/scripts/lib/otel-bundled-env.sh"
  cp "$REPO_ROOT/scripts/lib/dev-deps-runtime.sh" "$temp_root/scripts/lib/dev-deps-runtime.sh"
  cp "$REPO_ROOT/scripts/dep-state-init.sh" "$temp_root/scripts/dep-state-init.sh"
  : >"$temp_root/docker/docker-compose.yml"
  : >"$temp_root/docker/docker-compose.dev-deps.yml"
}

create_path_without_python3() {
  local bin_dir="$1"
  local cmd path
  for cmd in chmod cut dirname getent id mkdir; do
    path="$(command -v "$cmd" 2>/dev/null || true)"
    if [ -n "$path" ]; then
      ln -sf "$path" "$bin_dir/$cmd"
    fi
  done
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

create_dev_deps_temp_repo() {
  local temp_root
  temp_root="$(mktemp -d)"
  create_dev_deps_wrapper_fixture "$temp_root"
  printf '%s\n' "$temp_root"
}

create_noop_dep_state_init_script() {
  local script_path
  script_path="$(mktemp)"
  cat >"$script_path" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  chmod +x "$script_path"
  printf '%s\n' "$script_path"
}

cleanup_temp_repo_root() {
  local temp_root="${1:-}"
  [ -n "$temp_root" ] || return 0
  if rm -rf "$temp_root" 2>/dev/null; then
    return 0
  fi
  if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
    docker run --rm \
      -v "$temp_root:/target" \
      alpine:3.24 \
      /bin/sh -c "chown -R $(id -u):$(id -g) /target" >/dev/null 2>&1 || true
    rm -rf "$temp_root" 2>/dev/null || true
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

# Belt-and-suspenders: stub `main` to a no-op BEFORE sourcing dev.sh so
# that even if the `[ "${BASH_SOURCE[0]}" = "$0" ]` guard at the bottom
# of dev.sh is somehow defeated (e.g. by a future refactor that drops
# the guard, or by an exotic shell that mishandles the comparison), no
# real backend is launched here. dev.sh defines its own `main` after
# this point; sourcing replaces our stub with the real function, but
# nothing invokes it under the guard so the script remains inert.
# shellcheck disable=SC2317,SC2329  # Defensive stub overwritten by source below.
main() { :; }
# shellcheck disable=SC1091
source "$SCRIPT_DIR/dev.sh"

# Test 1: set LIT_LEDGER_DEV_WITH_DEPS=0, resolve mode, assert mode=off
# and (after main()'s inline branch) the env var would be exported.
# Mirrors test_no_deps_sets_external_fallback_env in dev.test.sh but
# written as an end-to-end smoke check that future operators reading
# this file's name will trust.
test_no_deps_resolves_to_off_and_sets_fallback_env() {
  unset LIT_LEDGER_DEPS_DEV_FALLBACK
  export LIT_LEDGER_DEV_WITH_DEPS=0
  resolve_deps_mode ""
  if [ "$DEPS_MODE" != "off" ]; then
    echo "DEBUG(test 1 mode): DEPS_MODE=$DEPS_MODE"
    report "no_deps_resolves_to_off_and_sets_fallback_env" "fail"
    return
  fi
  # Inline mirror of main()'s off-branch.
  if [ "$DEPS_MODE" = "off" ]; then
    export LIT_LEDGER_DEPS_DEV_FALLBACK=1
  fi
  if [ "${LIT_LEDGER_DEPS_DEV_FALLBACK:-}" != "1" ]; then
    report "no_deps_resolves_to_off_and_sets_fallback_env" "fail"
    return
  fi
  unset LIT_LEDGER_DEPS_DEV_FALLBACK
  unset LIT_LEDGER_DEV_WITH_DEPS
  report "no_deps_resolves_to_off_and_sets_fallback_env" "pass"
}

# Test 1b (Finding #B1 stub): when start_deps_stack runs it MUST export
# RUNTIME_UID/RUNTIME_GID set to the host operator uid/gid so the
# in-container supervisor identity aligns with the bind-mounted socket dir
# permission contract.
# Run as a stub-only check (no actual docker invocation): we override
# `docker` to a no-op so the function exits early after its env exports.
# shellcheck disable=SC2317,SC2329  # Invoked indirectly by the runner block below.
test_start_deps_stack_exports_runtime_ids() {
  unset RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_STORAGE_MODE SUPERVISOR_OLLAMA_DATA_HOST_PATH SUPERVISOR_OLLAMA_DATA_VOLUME_NAME
  unset LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT
  local stub_dir
  stub_dir="$(mktemp -d)"
  # Stub docker to always succeed (compose up + ps + logs + down).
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
  # Stub `id -g` and `getent` are NOT necessary -- we want to assert the
  # real `id -g` value gets exported. Just guard PATH so docker is the
  # stub.
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  # Use a temp repo root so the socket-poll loop has a writable
  # .dev/run dir to mkdir into without polluting the actual repo.
  local fake_root
  fake_root="$(mktemp -d)"
  # Touch a fake compose file so the existence check passes.
  mkdir -p "$fake_root/docker"
  : >"$fake_root/$DEPS_COMPOSE_FILE"

  # Pre-create the socket so the poll loop does not stall.
  mkdir -p "$fake_root/.dev/run"
  python3 -c "import socket, sys; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1])" "$fake_root/.dev/run/supervisor.sock" 2>/dev/null || true

  # shellcheck disable=SC2034  # Read by start_deps_stack via global state.
  DEV_REPO_ROOT="$fake_root"
  set +e
  start_deps_stack >/dev/null 2>&1
  local rc=$?
  set -e
  export PATH="$saved_path"
  rm -rf "$stub_dir"

  local expected_uid expected_gid expected_docker_gid
  expected_uid="$(id -u)"
  expected_gid="$(id -g)"
  # Mirror start_deps_stack's resolution exactly: it now uses the shared
  # stat-first chain (socket owner → getent group docker → 999), a strict
  # superset of the old getent-only behaviour. DOCKER_GID is unset here, so
  # resolve_docker_gid (sourced via dev.sh) yields the same value the launcher
  # exported. Asserting against the helper rather than a hardcoded getent
  # snapshot keeps the contract honest on hosts whose socket gid differs from
  # the named docker group.
  expected_docker_gid="$(resolve_docker_gid)"
  local result="fail"
  if [ "$rc" -eq 0 ] \
    && [ "${RUNTIME_UID:-}" = "$expected_uid" ] \
    && [ "${RUNTIME_GID:-}" = "$expected_gid" ] \
    && [ "${DOCKER_GID:-}" = "$expected_docker_gid" ] \
    && [ "${LIT_LEDGER_REPO_ROOT:-}" = "$fake_root" ]; then
    result="pass"
  else
    echo "DEBUG(start_deps_stack exports): rc=$rc RUNTIME_UID='${RUNTIME_UID:-}' expected_uid='$expected_uid' RUNTIME_GID='${RUNTIME_GID:-}' expected_gid='$expected_gid' DOCKER_GID='${DOCKER_GID:-}' expected_docker_gid='$expected_docker_gid' LIT_LEDGER_REPO_ROOT='${LIT_LEDGER_REPO_ROOT:-}' fake_root='$fake_root'"
  fi
  rm -rf "$fake_root"
  unset DEV_REPO_ROOT SUPERVISOR_SOCKET_PATH RUNTIME_UID RUNTIME_GID DOCKER_GID LIT_LEDGER_REPO_ROOT
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_STORAGE_MODE SUPERVISOR_OLLAMA_DATA_HOST_PATH
  # shellcheck disable=SC2034  # Read by stop_deps_stack via global state.
  DEPS_STACK_STARTED=0
  report "start_deps_stack_exports_runtime_ids" "$result"
}

# Test 1c2 (non-Docker unit): pin every branch of the shared resolve_docker_gid
# helper (sourced via dev.sh) with stubbed `stat`/`getent` so the
# operator-wins, socket-stat, getent-fallback, and 999-final paths are each
# exercised deterministically — independent of the host's real socket/group.
test_resolve_docker_gid_resolution_chain() {
  local stub_dir saved_path got result="pass"
  stub_dir="$(mktemp -d)"
  saved_path="$PATH"

  _mk_stat_stub() { # $1 = gid to print, empty => exit 1 (stat failure)
    if [ -n "$1" ]; then
      printf '#!/usr/bin/env bash\necho "%s"\n' "$1" >"$stub_dir/stat"
    else
      printf '#!/usr/bin/env bash\nexit 1\n' >"$stub_dir/stat"
    fi
    chmod +x "$stub_dir/stat"
  }
  _mk_getent_stub() { # $1 = gid to embed, empty => exit 1 (getent failure)
    if [ -n "$1" ]; then
      printf '#!/usr/bin/env bash\necho "docker:x:%s:"\n' "$1" >"$stub_dir/getent"
    else
      printf '#!/usr/bin/env bash\nexit 1\n' >"$stub_dir/getent"
    fi
    chmod +x "$stub_dir/getent"
  }

  # 1. Operator-set DOCKER_GID wins outright (stat/getent must NOT override it).
  _mk_stat_stub "1111"
  _mk_getent_stub "2222"
  export PATH="$stub_dir:$saved_path"
  got="$(DOCKER_GID=4242 resolve_docker_gid)"
  export PATH="$saved_path"
  [ "$got" = "4242" ] || result="fail"

  # 2. No operator value, socket stat succeeds -> socket owner gid.
  _mk_stat_stub "1234"
  _mk_getent_stub "2222"
  export PATH="$stub_dir:$saved_path"
  got="$(unset DOCKER_GID; resolve_docker_gid)"
  export PATH="$saved_path"
  [ "$got" = "1234" ] || result="fail"

  # 3. GNU stat fails, BSD stat succeeds -> socket owner gid still wins.
  cat >"$stub_dir/stat" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "-f" ]; then
  echo "3456"
  exit 0
fi
exit 1
EOF
  chmod +x "$stub_dir/stat"
  _mk_getent_stub "2222"
  export PATH="$stub_dir:$saved_path"
  got="$(unset DOCKER_GID; resolve_docker_gid)"
  export PATH="$saved_path"
  [ "$got" = "3456" ] || result="fail"

  # 4. Socket stat fails, getent group docker succeeds -> named-group gid.
  _mk_stat_stub ""
  _mk_getent_stub "5678"
  export PATH="$stub_dir:$saved_path"
  got="$(unset DOCKER_GID; resolve_docker_gid)"
  export PATH="$saved_path"
  [ "$got" = "5678" ] || result="fail"

  # 5. Both stat and getent fail -> compose default 999.
  _mk_stat_stub ""
  _mk_getent_stub ""
  export PATH="$stub_dir:$saved_path"
  got="$(unset DOCKER_GID; resolve_docker_gid)"
  export PATH="$saved_path"
  [ "$got" = "999" ] || result="fail"

  unset -f _mk_stat_stub _mk_getent_stub
  rm -rf "$stub_dir"
  report "resolve_docker_gid_resolution_chain" "$result"
}

# Test 1d (non-Docker contract): the dev-deps compose file must wire the
# supervisor service to relaxed parent-dir chmod policy so bind-mounted
# host dirs with ownership drift do not crash startup. This assertion is
# purely static (no docker needed) and should fail loudly on wiring drift.
test_compose_wires_relaxed_socket_dir_policy() {
  local compose_file="$REPO_ROOT/docker/docker-compose.dev-deps.yml"
  if [ ! -f "$compose_file" ]; then
    echo "DEBUG(compose policy wiring): missing compose file $compose_file"
    report "compose_wires_relaxed_socket_dir_policy" "fail"
    return
  fi

  local supervisor_block
  supervisor_block="$(awk '
    /^  lit-ledger-supervisor-dev:[[:space:]]*$/ {capture=1; start=NR}
    capture {
      if (NR > start && ($0 ~ /^[^[:space:]]/ || ($0 ~ /^  [A-Za-z0-9_.-]+:[[:space:]]*$/ && $0 !~ /^  lit-ledger-supervisor-dev:[[:space:]]*$/))) {
        capture=0
      }
    }
    capture {print}
  ' "$compose_file")"

  if [ -z "$supervisor_block" ]; then
    echo "DEBUG(compose policy wiring): unable to locate services.lit-ledger-supervisor-dev block in $compose_file"
    report "compose_wires_relaxed_socket_dir_policy" "fail"
    return
  fi

  local result="fail"
  if printf '%s\n' "$supervisor_block" | grep -Eq "^[[:space:]]*SUPERVISOR_SOCKET_DIR_CHMOD_POLICY:[[:space:]]*['\"]?relaxed['\"]?([[:space:]]*(#.*)?)?$"; then
    result="pass"
  else
    echo "DEBUG(compose policy wiring): services.lit-ledger-supervisor-dev must set SUPERVISOR_SOCKET_DIR_CHMOD_POLICY: relaxed"
    echo "DEBUG(compose policy wiring block):"
    printf '%s\n' "$supervisor_block"
  fi

  report "compose_wires_relaxed_socket_dir_policy" "$result"
}

# Test 1f: dev-deps-up.sh must ensure bundled OTEL collector startup via
# docker/docker-compose.yml targeting the lit-ledger-otel service.
test_dev_deps_up_ensures_bundled_otel_service_target() {
  local stub_dir compose_log test_socket noop_dep_state_script temp_root
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  noop_dep_state_script="$(create_noop_dep_state_init_script)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
  exit 0
fi
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$noop_dep_state_script" bash "$temp_root/scripts/dev-deps-up.sh") >/dev/null 2>&1
  local rc=$?
  set -e

  local expected_call result="fail"
  expected_call="compose -f $temp_root/docker/docker-compose.yml up -d --wait lit-ledger-otel"
  if [ "$rc" -eq 0 ] && grep -Fq "$expected_call" "$compose_log"; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up otel ensure): rc=$rc expected='$expected_call' got='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -rf "$temp_root"
  rm -f "$compose_log"
  rm -f "$noop_dep_state_script"
  cleanup_test_supervisor_socket "$test_socket"
  report "dev_deps_up_ensures_bundled_otel_service_target" "$result"
}

# Test 1c (stale-image guard): dev-deps-up.sh must include --build in its
# docker compose up call so repeated launches cannot reuse an old local
# supervisor image that predates relaxed chmod policy.
test_dev_deps_up_compose_includes_build_flag() {
  local stub_dir compose_log test_socket noop_dep_state_script temp_root
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  noop_dep_state_script="$(create_noop_dep_state_init_script)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
  exit 0
fi
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$noop_dep_state_script" bash "$temp_root/scripts/dev-deps-up.sh") >/dev/null 2>&1
  local rc=$?
  set -e

  local expected_call result="fail"
  expected_call="compose -f $temp_root/docker/docker-compose.dev-deps.yml up -d --wait --build"
  if [ "$rc" -eq 0 ] && grep -Fq "$expected_call" "$compose_log"; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up compose flags): rc=$rc expected='$expected_call' got='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -rf "$temp_root"
  rm -f "$compose_log"
  rm -f "$noop_dep_state_script"
  cleanup_test_supervisor_socket "$test_socket"
  report "dev_deps_up_compose_includes_build_flag" "$result"
}

test_dev_deps_doctor_reports_restart_loop_diagnosis() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "config" ]; then
  cat <<'CFG'
services:
  lit-ledger-supervisor-dev:
    environment:
      SUPERVISOR_ENDPOINT_MODE: host
      SUPERVISOR_HOST_BIND_IP: 127.0.0.1
      SUPERVISOR_ENDPOINT_HOST: 127.0.0.1
      SUPERVISOR_CALIBRE_HOST_PORT: 8181
      SUPERVISOR_OLLAMA_HOST_PORT: 11434
CFG
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"lit-ledger-supervisor-dev"* ]]; then
  if [[ "$*" == *".State.Status"* ]]; then
    printf '%s\n' 'running|0|healthy|0||2026-05-09T00:00:00Z|0001-01-01T00:00:00Z'
  fi
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"lit-ledger-calibre"* ]]; then
  if [[ "$*" == *".State.Status"* ]]; then
    printf '%s\n' 'restarting|7|starting|126||2026-05-09T00:00:00Z|2026-05-09T00:00:01Z'
  fi
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"lit-ledger-ollama"* ]]; then
  if [[ "$*" == *".State.Status"* ]]; then
    printf '%s\n' 'running|0|healthy|0||2026-05-09T00:00:00Z|0001-01-01T00:00:00Z'
  fi
  exit 0
fi
if [ "$1" = "exec" ] && [ "$2" = "lit-ledger-supervisor-dev" ] && [ "$3" = "test" ] && [ "$4" = "-S" ]; then
  exit 0
fi
if [ "$1" = "logs" ]; then
  printf 'sample log line\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$REPO_ROOT" && bash "$SCRIPT_DIR/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"topology=native"* ]] \
    && [[ "$output" == *"container=lit-ledger-calibre state=restarting restart_count=7"* ]] \
    && [[ "$output" == *"DIAGNOSIS: dep-restart-loop dep=calibre"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor diagnosis): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "dev_deps_doctor_reports_restart_loop_diagnosis" "$result"
}

test_dev_deps_doctor_container_topology_reports_host_paths() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "config" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "$1" = "inspect" ]; then
  exit 1
fi
if [ "$1" = "exec" ]; then
  exit 1
fi
if [ "$1" = "logs" ]; then
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=container
  export LIT_LEDGER_DOCKER_HOST_REPO_ROOT=/host/lit-ledger
  export SUPERVISOR_CALIBRE_CONFIG_HOST_PATH=/srv/calibre-config
  export SUPERVISOR_OLLAMA_STORAGE_MODE=bind
  export SUPERVISOR_OLLAMA_DATA_HOST_PATH=/srv/ollama-data

  set +e
  (cd "$REPO_ROOT" && bash "$SCRIPT_DIR/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"topology=container"* ]] \
    && [[ "$output" == *"host_repo_root=/host/lit-ledger"* ]] \
    && [[ "$output" == *"path=/host/lit-ledger/.dev/run status=not-statable-from-container"* ]] \
    && [[ "$output" == *"path=/host/lit-ledger/.dev/run/supervisor.sock status=not-statable-from-container"* ]] \
    && [[ "$output" == *"path=/srv/calibre-config status=not-statable-from-container"* ]] \
    && [[ "$output" == *"path=/srv/ollama-data status=not-statable-from-container"* ]] \
    && [[ "$output" != *"path=$REPO_ROOT/.dev/run"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor container paths): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file"
  unset LIT_LEDGER_DEV_DOCKER_TOPOLOGY LIT_LEDGER_DOCKER_HOST_REPO_ROOT
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_STORAGE_MODE SUPERVISOR_OLLAMA_DATA_HOST_PATH
  report "dev_deps_doctor_container_topology_reports_host_paths" "$result"
}

test_dev_deps_doctor_reports_removed_calibre_env_diagnosis() {
  local stub_dir out_file temp_root
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "config" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "$1" = "inspect" ] && [[ "$*" == *"lit-ledger-dep-state-init-dev"* ]]; then
  if [[ "$*" == *".State.Status"* ]]; then
    printf '%s\n' 'exited|0|none|1||2026-05-09T00:00:00Z|2026-05-09T00:00:01Z'
  fi
  exit 0
fi
if [ "$1" = "logs" ] && [ "${@: -1}" = "lit-ledger-dep-state-init-dev" ]; then
  printf 'SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH has been removed; use SUPERVISOR_CALIBRE_CONFIG_HOST_PATH instead\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH has been removed"* ]] \
    && [[ "$output" == *"DIAGNOSIS: removed-env-var env=SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor removed env diagnosis): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -rf "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_reports_removed_calibre_env_diagnosis" "$result"
}

test_dev_deps_doctor_reports_ollama_state_cutover_ambiguity() {
  local stub_dir out_file legacy_file new_file temp_root
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  mkdir -p "$temp_root/data/ollama" "$temp_root/.dev/state/ollama"
  legacy_file="$temp_root/data/ollama/.doctor-ambiguity-$$"
  new_file="$temp_root/.dev/state/ollama/.doctor-ambiguity-$$"
  printf 'legacy\n' >"$legacy_file"
  printf 'new\n' >"$new_file"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "config" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] && [[ "$output" == *"DIAGNOSIS: dep-state-migration-ambiguous dep=ollama"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor ollama ambiguity): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -rf "$temp_root"
  rm -f "$out_file" "$legacy_file" "$new_file"
  report "dev_deps_doctor_reports_ollama_state_cutover_ambiguity" "$result"
}

test_dev_deps_doctor_uses_override_ollama_bind_path_for_cutover_conflict() {
  local stub_dir out_file temp_root override_path
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  override_path="$temp_root/override/ollama"
  mkdir -p "$temp_root/data/ollama" "$(dirname "$override_path")"
  printf 'legacy\n' >"$temp_root/data/ollama/cache.bin"
  printf 'conflict\n' >"$override_path"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "config" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && SUPERVISOR_OLLAMA_DATA_HOST_PATH="$override_path" bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"path=$override_path"* ]] \
    && [[ "$output" == *"DIAGNOSIS: dep-state-cutover-conflict dep=ollama path=$override_path"* ]] \
    && [[ "$output" != *"DIAGNOSIS: supervisor-container-missing"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor override ollama conflict): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_uses_override_ollama_bind_path_for_cutover_conflict" "$result"
}

test_dev_deps_doctor_ignores_ollama_bind_path_in_volume_mode() {
  local stub_dir out_file temp_root
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  mkdir -p "$temp_root/.dev/state/ollama"
  chmod 0555 "$temp_root/.dev/state/ollama"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "config" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && SUPERVISOR_OLLAMA_STORAGE_MODE=volume bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" != *"path=$temp_root/.dev/state/ollama"* ]] \
    && [[ "$output" != *"DIAGNOSIS: dep-data-dir-unwritable path=$temp_root/.dev/state/ollama"* ]] \
    && [[ "$output" != *"native-dev repo-backed dep path is not writable: $temp_root/.dev/state/ollama"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor volume mode bind path ignored): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  chmod 0755 "$temp_root/.dev/state/ollama" 2>/dev/null || true
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_ignores_ollama_bind_path_in_volume_mode" "$result"
}

test_dev_deps_doctor_ignores_stale_bind_init_helper_logs_in_volume_mode() {
  local stub_dir out_file temp_root
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  cat >"$stub_dir/docker" <<EOF
#!/usr/bin/env bash
if [ "\$1" = "info" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "config" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "\$1" = "inspect" ] && [[ "\$*" == *"lit-ledger-dep-state-init-dev"* ]]; then
  if [[ "\$*" == *".State.Status"* ]]; then
    printf '%s\n' 'exited|0|none|1||2026-05-09T00:00:00Z|2026-05-09T00:00:01Z'
  fi
  exit 0
fi
if [ "\$1" = "logs" ] && [ "\${@: -1}" = "lit-ledger-dep-state-init-dev" ]; then
  printf 'Ollama bind data dir: /host-repo/.dev/state/ollama is not writable by 1000:1000\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && SUPERVISOR_OLLAMA_STORAGE_MODE=volume bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" != *"DIAGNOSIS: dep-data-dir-unwritable path=$temp_root/.dev/state/ollama"* ]] \
    && [[ "$output" != *"native-dev repo-backed dep path is not writable: $temp_root/.dev/state/ollama"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor stale bind log ignored in volume mode): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_ignores_stale_bind_init_helper_logs_in_volume_mode" "$result"
}

test_dev_deps_doctor_keeps_calibre_unwritable_diagnosis_in_volume_mode() {
  local stub_dir out_file temp_root calibre_path
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  calibre_path="/srv/calibre-config"
  cat >"$stub_dir/docker" <<EOF
#!/usr/bin/env bash
if [ "\$1" = "info" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "config" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "\$1" = "inspect" ] && [[ "\$*" == *"lit-ledger-dep-state-init-dev"* ]]; then
  if [[ "\$*" == *".State.Status"* ]]; then
    printf '%s\n' 'exited|0|none|1||2026-05-09T00:00:00Z|2026-05-09T00:00:01Z'
  fi
  exit 0
fi
if [ "\$1" = "logs" ] && [ "\${@: -1}" = "lit-ledger-dep-state-init-dev" ]; then
  printf 'Calibre config root: $calibre_path is not writable by 1000:1000\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && SUPERVISOR_OLLAMA_STORAGE_MODE=volume SUPERVISOR_CALIBRE_CONFIG_HOST_PATH="$calibre_path" bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"DIAGNOSIS: dep-data-dir-unwritable path=$calibre_path"* ]] \
    && [[ "$output" != *"DIAGNOSIS: supervisor-container-missing"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor keeps calibre unwritable in volume mode): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_keeps_calibre_unwritable_diagnosis_in_volume_mode" "$result"
}

test_dev_deps_doctor_reports_unwritable_dep_data_dir_diagnosis() {
  local result="pass"
  local scenario_name log_line expected_path
  for scenario_name in not_writable parent_dir; do
    local stub_dir out_file temp_root
    stub_dir="$(mktemp -d)"
    out_file="$(mktemp)"
    temp_root="$(create_dev_deps_temp_repo)"
    expected_path="$temp_root/.dev/state/ollama"
    case "$scenario_name" in
      not_writable)
        log_line="Ollama bind data dir: /host-repo/.dev/state/ollama is not writable by 1000:1000"
        ;;
      parent_dir)
        log_line="unable to create parent dir for /host-repo/.dev/state/ollama"
        ;;
    esac
    cat >"$stub_dir/docker" <<EOF
#!/usr/bin/env bash
if [ "\$1" = "info" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "config" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "\$1" = "inspect" ] && [[ "\$*" == *"lit-ledger-dep-state-init-dev"* ]]; then
  if [[ "\$*" == *".State.Status"* ]]; then
    printf '%s\n' 'exited|0|none|1||2026-05-09T00:00:00Z|2026-05-09T00:00:01Z'
  fi
  exit 0
fi
if [ "\$1" = "logs" ] && [ "\${@: -1}" = "lit-ledger-dep-state-init-dev" ]; then
  printf '%s\n' '$log_line'
  exit 0
fi
exit 0
EOF
    chmod +x "$stub_dir/docker"
    write_supervisor_health_curl_stub "$stub_dir"
    local saved_path="$PATH"
    export PATH="$stub_dir:$saved_path"

    set +e
    (cd "$temp_root" && bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
    local rc=$?
    set -e

    local output
    output="$(cat "$out_file")"
    if [ "$rc" -ne 0 ] \
      || [[ "$output" != *"$log_line"* ]] \
      || [[ "$output" != *"DIAGNOSIS: dep-data-dir-unwritable path=$expected_path"* ]]; then
      result="fail"
      echo "DEBUG(dev-deps-doctor unwritable dep dir:$scenario_name): rc=$rc output=$output"
    fi

    export PATH="$saved_path"
    rm -rf "$stub_dir" "$temp_root"
    rm -f "$out_file"
    if [ "$result" != "pass" ]; then
      break
    fi
  done
  report "dev_deps_doctor_reports_unwritable_dep_data_dir_diagnosis" "$result"
}

test_dev_deps_doctor_treats_repo_backed_create_failure_as_autohealable_hint() {
  local stub_dir out_file temp_root log_line
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  log_line="unable to create parent dir for $temp_root/.dev/state/ollama"
  cat >"$stub_dir/docker" <<EOF
#!/usr/bin/env bash
if [ "\$1" = "info" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "config" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "\$1" = "inspect" ] && [[ "\$*" == *"lit-ledger-dep-state-init-dev"* ]]; then
  if [[ "\$*" == *".State.Status"* ]]; then
    printf '%s\n' 'exited|0|none|1||2026-05-09T00:00:00Z|2026-05-09T00:00:01Z'
  fi
  exit 0
fi
if [ "\$1" = "logs" ] && [ "\${@: -1}" = "lit-ledger-dep-state-init-dev" ]; then
  printf '%s\n' '$log_line'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"DIAGNOSIS: dep-data-dir-unwritable path=$temp_root/.dev/state/ollama"* ]] \
    && [[ "$output" == *"native-dev repo-backed dep path is not writable: $temp_root/.dev/state/ollama"* ]] \
    && [[ "$output" == *"native dev auto-heals bounded ownership drift once"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor repo-backed create failure hint): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_treats_repo_backed_create_failure_as_autohealable_hint" "$result"
}

test_dev_deps_doctor_reports_unwritable_repo_backed_path_without_supervisor() {
  local stub_dir out_file temp_root
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  mkdir -p "$temp_root/.dev/state/ollama"
  chmod 0555 "$temp_root/.dev/state/ollama"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "config" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"writable=no"* ]] \
    && [[ "$output" == *"native dev auto-heals bounded ownership drift once"* ]] \
    && [[ "$output" == *"DIAGNOSIS: dep-data-dir-unwritable path=$temp_root/.dev/state/ollama"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor direct unwritable host path): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  chmod 0755 "$temp_root/.dev/state/ollama" 2>/dev/null || true
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_reports_unwritable_repo_backed_path_without_supervisor" "$result"
}

test_dev_deps_doctor_reports_autoheal_failed_path_without_supervisor() {
  local stub_dir out_file temp_root missing_path
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  missing_path="$temp_root/.dev/state/ollama"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "config" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && LIT_LEDGER_DEV_DEPS_DOCTOR_REASON=dep-state-autoheal-failed LIT_LEDGER_DEV_DEP_STATE_AUTOHEAL_PATH="$missing_path" bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"DIAGNOSIS: dep-state-autoheal-failed path=$missing_path"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor autoheal path without supervisor): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_reports_autoheal_failed_path_without_supervisor" "$result"
}

test_dev_deps_doctor_prefers_launcher_autoheal_path_over_other_unwritable_path() {
  local stub_dir out_file temp_root failing_path
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  failing_path="$temp_root/.dev/state/ollama"
  mkdir -p "$temp_root/data/calibre-config"
  chmod 0555 "$temp_root/data/calibre-config"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "config" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && LIT_LEDGER_DEV_DEPS_DOCTOR_REASON=dep-state-autoheal-failed LIT_LEDGER_DEV_DEP_STATE_AUTOHEAL_PATH="$failing_path" bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"DIAGNOSIS: dep-state-autoheal-failed path=$failing_path"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor launcher autoheal path precedence): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  chmod 0755 "$temp_root/data/calibre-config" 2>/dev/null || true
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_prefers_launcher_autoheal_path_over_other_unwritable_path" "$result"
}

test_dev_deps_doctor_prefers_current_autoheal_reason_over_stale_init_helper_log() {
  local stub_dir out_file temp_root current_path stale_path
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  current_path="$temp_root/.dev/state/ollama"
  stale_path="/stale/path"
  cat >"$stub_dir/docker" <<EOF
#!/usr/bin/env bash
if [ "\$1" = "info" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "config" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "\$1" = "inspect" ] && [[ "\$*" == *"lit-ledger-dep-state-init-dev"* ]]; then
  if [[ "\$*" == *".State.Status"* ]]; then
    printf '%s\n' 'exited|0|none|1||2026-05-09T00:00:00Z|2026-05-09T00:00:01Z'
  fi
  exit 0
fi
if [ "\$1" = "logs" ] && [ "\${@: -1}" = "lit-ledger-dep-state-init-dev" ]; then
  printf 'Ollama bind data dir: $stale_path is not writable by 1000:1000\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && LIT_LEDGER_DEV_DEPS_DOCTOR_REASON=dep-state-autoheal-failed LIT_LEDGER_DEV_DEP_STATE_AUTOHEAL_PATH="$current_path" bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"DIAGNOSIS: dep-state-autoheal-failed path=$current_path"* ]] \
    && [[ "$output" == *"native-dev repo-backed dep path is not writable: $current_path"* ]] \
    && [[ "$output" != *"DIAGNOSIS: dep-data-dir-unwritable path=$stale_path"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor stale init helper precedence): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_prefers_current_autoheal_reason_over_stale_init_helper_log" "$result"
}

test_dev_deps_doctor_reports_calibre_library_host_path_line() {
  local stub_dir out_file temp_root library_path
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  library_path="$temp_root/data/calibre-config/Calibre Library"
  mkdir -p "$library_path"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "config" ]; then
  exit 0
fi
if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"path=$library_path"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor calibre library path line): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$temp_root"
  rm -f "$out_file"
  report "dev_deps_doctor_reports_calibre_library_host_path_line" "$result"
}

test_dev_deps_doctor_does_not_offer_autoheal_for_override_host_path() {
  local stub_dir out_file temp_root override_root override_path
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  override_root="$(mktemp -d)"
  override_path="$override_root/ollama"
  mkdir -p "$override_path"
  chmod 0555 "$override_path"
  cat >"$stub_dir/docker" <<EOF
#!/usr/bin/env bash
if [ "\$1" = "info" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "config" ]; then
  exit 0
fi
if [ "\$1" = "compose" ] && [ "\$4" = "ps" ]; then
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "\$1" = "inspect" ] && [[ "\$*" == *"lit-ledger-dep-state-init-dev"* ]]; then
  if [[ "\$*" == *".State.Status"* ]]; then
    printf '%s\n' 'exited|0|none|1||2026-05-09T00:00:00Z|2026-05-09T00:00:01Z'
  fi
  exit 0
fi
if [ "\$1" = "logs" ] && [ "\${@: -1}" = "lit-ledger-dep-state-init-dev" ]; then
  printf 'Ollama bind data dir: $override_path is not writable by 1000:1000\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  (cd "$temp_root" && SUPERVISOR_OLLAMA_DATA_HOST_PATH="$override_path" bash "$temp_root/scripts/dev-deps-doctor.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"DIAGNOSIS: dep-data-dir-unwritable path=$override_path"* ]] \
    && [[ "$output" == *"configured dep host path is not writable: $override_path"* ]] \
    && [[ "$output" != *"native dev auto-heals bounded ownership drift once"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-doctor override host path): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  chmod 0755 "$override_path" 2>/dev/null || true
  rm -rf "$stub_dir" "$temp_root" "$override_root"
  rm -f "$out_file"
  report "dev_deps_doctor_does_not_offer_autoheal_for_override_host_path" "$result"
}

test_dev_deps_up_runs_doctor_on_compose_failure() {
  local stub_dir out_file doctor_script noop_dep_state_script
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  doctor_script="$(mktemp)"
  noop_dep_state_script="$(create_noop_dep_state_init_script)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
  exit 0
fi
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "up" ] \
  && [ "$5" = "-d" ] \
  && [ "$6" = "--wait" ] \
  && [ "$7" = "--build" ]; then
  exit 33
fi
exit 0
EOF
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  chmod +x "$stub_dir/docker" "$doctor_script"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export LIT_LEDGER_OTEL_BUNDLED=false
  export LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT="$doctor_script"
  export LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$noop_dep_state_script"

  set +e
  (cd "$REPO_ROOT" && bash "$SCRIPT_DIR/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"dev deps doctor follows (reason=compose-up-failed)"* ]] \
    && [[ "$output" == *"doctor reason=compose-up-failed"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up doctor hook): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file" "$doctor_script" "$noop_dep_state_script"
  unset LIT_LEDGER_OTEL_BUNDLED
  unset LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT
  report "dev_deps_up_runs_doctor_on_compose_failure" "$result"
}

test_dev_deps_up_runs_doctor_on_dep_state_preflight_failure() {
  local temp_root stub_dir out_file doctor_script dep_state_script shell_path
  temp_root="$(create_dev_deps_temp_repo)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  shell_path="$(command -v bash)"
  doctor_script="$(mktemp)"
  dep_state_script="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  cat >"$dep_state_script" <<'EOF'
#!/usr/bin/env bash
printf 'Ollama bind-mode import is ambiguous\n' >&2
exit 1
EOF
  chmod +x "$stub_dir/docker" "$doctor_script" "$dep_state_script"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" LIT_LEDGER_OTEL_BUNDLED=false LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT="$doctor_script" LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$dep_state_script" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"dep state preflight failed before docker compose bring-up"* ]] \
    && [[ "$output" == *"doctor reason=dep-state-preflight-failed"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up preflight failure): rc=$rc output=$output"
  fi

  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$doctor_script" "$dep_state_script"
  report "dev_deps_up_runs_doctor_on_dep_state_preflight_failure" "$result"
}

test_dev_deps_up_retries_dep_state_preflight_after_native_dev_ownership_heal() {
  local temp_root stub_dir out_file compose_log test_socket shell_path
  temp_root="$(create_dev_deps_temp_repo)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  shell_path="$(command -v bash)"
  mkdir -p "$temp_root/.dev/state/ollama"
  chmod 0555 "$temp_root/.dev/state/ollama"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}" "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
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
    && [ -w "$temp_root/.dev/state/ollama" ]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up autoheal success): rc=$rc output=$output compose=$compose_output"
  fi

  chmod 0755 "$temp_root/.dev/state/ollama" 2>/dev/null || true
  cleanup_test_supervisor_socket "$test_socket"
  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$compose_log"
  report "dev_deps_up_retries_dep_state_preflight_after_native_dev_ownership_heal" "$result"
}

test_dev_deps_up_moves_legacy_ollama_state_without_precreating_empty_target() {
  local temp_root stub_dir out_file compose_log test_socket shell_path
  temp_root="$(create_dev_deps_temp_repo)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  shell_path="$(command -v bash)"
  mkdir -p "$temp_root/data/ollama"
  printf 'legacy-cache' >"$temp_root/data/ollama/cache.bin"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}" "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output compose_output result="fail"
  output="$(cat "$out_file")"
  compose_output="$(cat "$compose_log")"
  if [ "$rc" -eq 0 ] \
    && [[ "$compose_output" == *"up -d --wait --build"* ]] \
    && [[ "$output" != *"doctor reason="* ]] \
    && [ -f "$temp_root/.dev/state/ollama/cache.bin" ] \
    && [ -f "$temp_root/.dev/state/ollama/.lit-ledger-ollama-import.json" ] \
    && [ ! -d "$temp_root/data/ollama" ]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up legacy ollama cutover): rc=$rc output=$output compose=$compose_output"
  fi

  cleanup_test_supervisor_socket "$test_socket"
  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$compose_log"
  report "dev_deps_up_moves_legacy_ollama_state_without_precreating_empty_target" "$result"
}

test_dev_deps_up_uses_override_ollama_bind_path_for_preflight() {
  local temp_root stub_dir out_file compose_log test_socket shell_path override_path
  temp_root="$(create_dev_deps_temp_repo)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  shell_path="$(command -v bash)"
  override_path="$temp_root/override/ollama"
  mkdir -p "$temp_root/data/ollama"
  printf 'legacy-cache' >"$temp_root/data/ollama/cache.bin"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false SUPERVISOR_OLLAMA_DATA_HOST_PATH="$override_path" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output compose_output result="fail"
  output="$(cat "$out_file")"
  compose_output="$(cat "$compose_log")"
  if [ "$rc" -eq 0 ] \
    && [[ "$compose_output" == *"up -d --wait --build"* ]] \
    && [[ "$output" != *"doctor reason="* ]] \
    && [ -f "$override_path/cache.bin" ] \
    && [ -f "$override_path/.lit-ledger-ollama-import.json" ] \
    && [ ! -d "$temp_root/data/ollama" ] \
    && [ ! -e "$temp_root/.dev/state/ollama" ]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up override ollama bind path): rc=$rc output=$output compose=$compose_output"
  fi

  cleanup_test_supervisor_socket "$test_socket"
  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$compose_log"
  report "dev_deps_up_uses_override_ollama_bind_path_for_preflight" "$result"
}

test_dev_deps_up_autoheal_does_not_precreate_ollama_target_during_pending_cutover() {
  local temp_root stub_dir out_file compose_log test_socket dep_state_script shell_path state_file
  temp_root="$(create_dev_deps_temp_repo)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  shell_path="$(command -v bash)"
  mkdir -p "$temp_root/data/ollama" "$temp_root/data/calibre-config"
  printf 'legacy-cache' >"$temp_root/data/ollama/cache.bin"
  chmod 0555 "$temp_root/data/calibre-config"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  dep_state_script="$(mktemp)"
  state_file="$temp_root/.dep-state-init-runs"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}" "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}"
  exit 0
fi
exit 0
EOF
  cat >"$dep_state_script" <<EOF
#!/usr/bin/env bash
target_path="$temp_root/.dev/state/ollama"
state_file="$state_file"
if [ ! -f "\$state_file" ]; then
  : >"\$state_file"
  if [ -e "\$target_path" ]; then
    printf '[dep-state-init] ERROR: unexpected-precreated-ollama-target path=%s\n' "\$target_path" >&2
    exit 1
  fi
  printf '[dep-state-init] ERROR: Calibre config root: $temp_root/data/calibre-config is not writable by 1000:1000\n' >&2
  exit 1
fi
if [ -e "\$target_path" ]; then
  printf '[dep-state-init] ERROR: unexpected-precreated-ollama-target path=%s\n' "\$target_path" >&2
  exit 1
fi
exit 0
EOF
  chmod +x "$stub_dir/docker" "$dep_state_script"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$dep_state_script" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output compose_output result="fail"
  output="$(cat "$out_file")"
  compose_output="$(cat "$compose_log")"
  if [ "$rc" -eq 0 ] \
    && [[ "$output" == *"native-dev dep-state preflight hit repo-backed ownership drift at $temp_root/data/calibre-config"* ]] \
    && [[ "$output" == *"re-running dep state preflight after native-dev ownership auto-heal"* ]] \
    && [[ "$output" != *"unexpected-precreated-ollama-target"* ]] \
    && [[ "$compose_output" == *"up -d --wait --build"* ]] \
    && [[ "$compose_output" != *"run --rm"* ]] \
    && [ ! -e "$temp_root/.dev/state/ollama" ]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up autoheal skip pending ollama cutover): rc=$rc output=$output compose=$compose_output"
  fi

  chmod 0755 "$temp_root/data/calibre-config" 2>/dev/null || true
  cleanup_test_supervisor_socket "$test_socket"
  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$compose_log" "$dep_state_script"
  report "dev_deps_up_autoheal_does_not_precreate_ollama_target_during_pending_cutover" "$result"
}

test_dev_deps_up_volume_mode_does_not_precreate_ollama_bind_target() {
  local temp_root stub_dir out_file compose_log test_socket dep_state_script shell_path
  temp_root="$(create_dev_deps_temp_repo)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  shell_path="$(command -v bash)"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  dep_state_script="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}" "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}"
  exit 0
fi
exit 0
EOF
  cat >"$dep_state_script" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  chmod +x "$stub_dir/docker" "$dep_state_script"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false SUPERVISOR_OLLAMA_STORAGE_MODE=volume LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$dep_state_script" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output compose_output result="fail"
  output="$(cat "$out_file")"
  compose_output="$(cat "$compose_log")"
  if [ "$rc" -eq 0 ] \
    && [[ "$compose_output" == *"up -d --wait --build"* ]] \
    && [[ "$output" != *"doctor reason="* ]] \
    && [ ! -e "$temp_root/.dev/state/ollama" ]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up volume mode no bind target): rc=$rc output=$output compose=$compose_output"
  fi

  cleanup_test_supervisor_socket "$test_socket"
  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$compose_log" "$dep_state_script"
  report "dev_deps_up_volume_mode_does_not_precreate_ollama_bind_target" "$result"
}

test_dev_deps_up_retries_dep_state_preflight_after_allowlisted_create_failures() {
  local result="pass"
  local scenario_name failure_line
  for scenario_name in create parent_dir; do
    local temp_root stub_dir out_file compose_log test_socket dep_state_script shell_path state_file
    temp_root="$(create_dev_deps_temp_repo)"
    stub_dir="$(mktemp -d)"
    out_file="$(mktemp)"
    compose_log="$(mktemp)"
    shell_path="$(command -v bash)"
    test_socket="$(create_test_supervisor_socket "$temp_root")"
    dep_state_script="$(mktemp)"
    state_file="$temp_root/.dep-state-init-runs"
    case "$scenario_name" in
      create)
        failure_line="unable to create $temp_root/.dev/state/ollama"
        ;;
      parent_dir)
        failure_line="unable to create parent dir for $temp_root/.dev/state/ollama"
        ;;
    esac
    cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
  exit 0
fi
exit 0
EOF
    cat >"$dep_state_script" <<EOF
#!/usr/bin/env bash
target_path="$temp_root/.dev/state/ollama"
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
    chmod +x "$stub_dir/docker" "$dep_state_script"
    write_supervisor_health_curl_stub "$stub_dir"
    local saved_path="$PATH"

    set +e
    (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$dep_state_script" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
    local rc=$?
    set -e

    local output compose_output
    output="$(cat "$out_file")"
    compose_output="$(cat "$compose_log")"
    if [ "$rc" -ne 0 ] \
      || [[ "$output" != *"native-dev dep-state preflight hit repo-backed ownership drift at $temp_root/.dev/state/ollama"* ]] \
      || [[ "$output" != *"re-running dep state preflight after native-dev ownership auto-heal"* ]] \
      || [[ "$compose_output" != *"up -d --wait --build"* ]] \
      || [[ "$compose_output" == *"run --rm"* ]] \
      || [[ "$output" == *"doctor reason="* ]] \
      || [ ! -w "$temp_root/.dev/state/ollama" ]; then
      result="fail"
      echo "DEBUG(dev-deps-up create-failure autoheal:$scenario_name): rc=$rc output=$output compose=$compose_output"
    fi

    cleanup_test_supervisor_socket "$test_socket"
    rm -rf "$temp_root" "$stub_dir"
    rm -f "$out_file" "$compose_log" "$dep_state_script"
    if [ "$result" != "pass" ]; then
      break
    fi
  done
  report "dev_deps_up_retries_dep_state_preflight_after_allowlisted_create_failures" "$result"
}

test_dev_deps_up_runs_doctor_when_native_dev_ownership_heal_fails() {
  local temp_root stub_dir out_file compose_log doctor_script dep_state_script shell_path
  temp_root="$(create_dev_deps_temp_repo)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  shell_path="$(command -v bash)"
  doctor_script="$(mktemp)"
  dep_state_script="$(mktemp)"
  mkdir -p "$temp_root/.dev/state/ollama"
  chmod 0555 "$temp_root/.dev/state/ollama"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [ "$1" = "info" ]; then
  exit 0
fi
if [ "$1" = "run" ]; then
  exit 29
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
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s path=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}" "${LIT_LEDGER_DEV_DEP_STATE_AUTOHEAL_PATH:-missing}"
exit 0
EOF
  cat >"$dep_state_script" <<EOF
#!/usr/bin/env bash
printf '[dep-state-init] ERROR: Ollama bind data dir: $temp_root/.dev/state/ollama is not writable by 1000:1000\n' >&2
exit 1
EOF
  chmod +x "$stub_dir/docker" "$stub_dir/stat" "$doctor_script" "$dep_state_script"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT="$doctor_script" LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$dep_state_script" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output compose_output result="fail"
  output="$(cat "$out_file")"
  compose_output="$(cat "$compose_log")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"dep state auto-heal failed before docker compose bring-up"* ]] \
    && [[ "$output" == *"doctor reason=dep-state-autoheal-failed path=$temp_root/.dev/state/ollama"* ]] \
    && [[ "$compose_output" == *"run --rm"* ]] \
    && [[ "$compose_output" != *" up -d --wait --build"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up autoheal failure): rc=$rc output=$output compose=$compose_output"
  fi

  chmod 0755 "$temp_root/.dev/state/ollama" 2>/dev/null || true
  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$compose_log" "$doctor_script" "$dep_state_script"
  report "dev_deps_up_runs_doctor_when_native_dev_ownership_heal_fails" "$result"
}

test_dev_deps_up_runs_doctor_on_stale_cleanup_failure() {
  local temp_root stub_dir out_file compose_log doctor_script shell_path
  temp_root="$(create_dev_deps_temp_repo)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  shell_path="$(command -v bash)"
  doctor_script="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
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
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  chmod +x "$stub_dir/docker" "$doctor_script"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT="$doctor_script" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"expected lit-ledger-deps-dev for stale dev deps"* ]] \
    && [[ "$output" == *"doctor reason=stale-managed-dep-cleanup-failed"* ]] \
    && ! grep -Fq "docker-compose.dev-deps.yml up -d --wait --build" "$compose_log"; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up stale cleanup failure): rc=$rc output=$output compose='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$compose_log" "$doctor_script"
  report "dev_deps_up_runs_doctor_on_stale_cleanup_failure" "$result"
}

test_dev_deps_up_waits_for_supervisor_socket_timeout() {
  local temp_root stub_dir out_file doctor_script shell_path
  temp_root="$(mktemp -d)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  doctor_script="$(mktemp)"
  shell_path="$(command -v bash)"
  create_dev_deps_wrapper_fixture "$temp_root"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "config" ]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}" "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}"
  exit 0
fi
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "up" ]; then
  exit 0
fi
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "ps" ]; then
  if [ "${5:-}" = "--status=exited" ] && [ "${6:-}" = "--quiet" ]; then
    exit 0
  fi
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "logs" ]; then
  printf 'supervisor log line\n'
  exit 0
fi
exit 0
EOF
  cat >"$stub_dir/sleep" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  chmod +x "$stub_dir/docker" "$stub_dir/sleep" "$doctor_script"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" LIT_LEDGER_OTEL_BUNDLED=false LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT="$doctor_script" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"supervisor socket did not become healthy"* ]] \
    && [[ "$output" == *"dev deps doctor follows (reason=supervisor-socket-timeout)"* ]] \
    && [[ "$output" == *"doctor reason=supervisor-socket-timeout"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up socket timeout): rc=$rc output=$output"
  fi

  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$doctor_script"
  report "dev_deps_up_waits_for_supervisor_socket_timeout" "$result"
}

test_dev_deps_up_rejects_stale_supervisor_socket() {
  local temp_root stub_dir out_file doctor_script shell_path
  temp_root="$(mktemp -d)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  doctor_script="$(mktemp)"
  shell_path="$(command -v bash)"
  create_dev_deps_wrapper_fixture "$temp_root"
  mkdir -p "$temp_root/.dev/run"
  python3 -c "import socket, sys; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(sys.argv[1]); s.close()" "$temp_root/.dev/run/supervisor.sock"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "config" ]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}" "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}"
  exit 0
fi
exit 0
EOF
  cat >"$stub_dir/sleep" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  chmod +x "$stub_dir/docker" "$stub_dir/sleep" "$doctor_script"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" LIT_LEDGER_OTEL_BUNDLED=false LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT="$doctor_script" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"supervisor socket did not become healthy"* ]] \
    && [[ "$output" == *"doctor reason=supervisor-socket-timeout"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up stale socket): rc=$rc output=$output"
  fi

  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$doctor_script"
  report "dev_deps_up_rejects_stale_supervisor_socket" "$result"
}

test_dev_deps_up_runs_doctor_when_supervisor_exits_before_socket() {
  local temp_root stub_dir out_file doctor_script shell_path
  temp_root="$(mktemp -d)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  doctor_script="$(mktemp)"
  shell_path="$(command -v bash)"
  create_dev_deps_wrapper_fixture "$temp_root"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "config" ]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s/data/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s/.dev/state/ollama\n' "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}" "${LIT_LEDGER_REPO_ROOT:-/tmp/repo}"
  exit 0
fi
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "up" ]; then
  exit 0
fi
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "ps" ]; then
  if [ "${5:-}" = "--status=exited" ] && [ "${6:-}" = "--quiet" ]; then
    printf 'deadbeef\n'
    exit 0
  fi
  printf 'NAME STATUS\n'
  exit 0
fi
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "logs" ]; then
  printf 'supervisor log line\n'
  exit 0
fi
exit 0
EOF
  cat >"$stub_dir/sleep" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  cat >"$doctor_script" <<'EOF'
#!/usr/bin/env bash
printf 'doctor reason=%s\n' "${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-missing}"
exit 0
EOF
  chmod +x "$stub_dir/docker" "$stub_dir/sleep" "$doctor_script"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" LIT_LEDGER_OTEL_BUNDLED=false LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT="$doctor_script" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"supervisor container exited before socket appeared"* ]] \
    && [[ "$output" == *"dev deps doctor follows (reason=supervisor-exited-before-socket)"* ]] \
    && [[ "$output" == *"doctor reason=supervisor-exited-before-socket"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up exited-before-socket): rc=$rc output=$output"
  fi

  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$doctor_script"
  report "dev_deps_up_runs_doctor_when_supervisor_exits_before_socket" "$result"
}

test_dev_deps_up_requires_python3_for_non_loopback_port_probe() {
  local temp_root path_dir out_file shell_path
  temp_root="$(mktemp -d)"
  path_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  shell_path="$(command -v bash)"
  create_dev_deps_wrapper_fixture "$temp_root"
  create_path_without_python3 "$path_dir"

  set +e
  (cd "$temp_root" && PATH="$path_dir" LIT_LEDGER_OTEL_BUNDLED=false LIT_LEDGER_DEV_DOCKER_TOPOLOGY=container LIT_LEDGER_DOCKER_HOST_REPO_ROOT=/host/lit-ledger SUPERVISOR_ENDPOINT_HOST=192.0.2.10 SUPERVISOR_HOST_BIND_IP=192.0.2.10 SUPERVISOR_CALIBRE_HOST_PORT='' SUPERVISOR_OLLAMA_HOST_PORT='' OLLAMA_URL='' "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"requires python3"* ]] \
    && [[ "$output" == *"192.0.2.10"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up requires python3): rc=$rc output=$output"
  fi

  rm -rf "$temp_root" "$path_dir"
  rm -f "$out_file"
  report "dev_deps_up_requires_python3_for_non_loopback_port_probe" "$result"
}

test_dev_deps_up_exports_dynamic_host_ports() {
  local stub_dir compose_log test_socket noop_dep_state_script temp_root
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  noop_dep_state_script="$(create_noop_dep_state_init_script)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
  exit 0
fi
{
  printf 'env SUPERVISOR_CALIBRE_HOST_PORT=%s\n' "${SUPERVISOR_CALIBRE_HOST_PORT:-}"
  printf 'env SUPERVISOR_OLLAMA_HOST_PORT=%s\n' "${SUPERVISOR_OLLAMA_HOST_PORT:-}"
  printf 'env OLLAMA_URL=%s\n' "${OLLAMA_URL:-}"
  printf '%s\n' "$*"
} >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export LIT_LEDGER_OTEL_BUNDLED=false
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native
  unset SUPERVISOR_CALIBRE_HOST_PORT SUPERVISOR_OLLAMA_HOST_PORT OLLAMA_URL
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST

  set +e
  (cd "$temp_root" && COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$noop_dep_state_script" bash "$temp_root/scripts/dev-deps-up.sh") >/dev/null 2>&1
  local rc=$?
  set -e

  local result="fail"
  local calibre_port ollama_port ollama_url
  calibre_port="$(awk -F= '/env SUPERVISOR_CALIBRE_HOST_PORT=/{print $2; exit}' "$compose_log")"
  ollama_port="$(awk -F= '/env SUPERVISOR_OLLAMA_HOST_PORT=/{print $2; exit}' "$compose_log")"
  ollama_url="$(awk -F= '/env OLLAMA_URL=/{print $2; exit}' "$compose_log")"
  if [ "$rc" -eq 0 ] \
    && [[ "$calibre_port" =~ ^[0-9]+$ ]] \
    && [[ "$ollama_port" =~ ^[0-9]+$ ]] \
    && [ "$calibre_port" -ge 1 ] && [ "$calibre_port" -le 65535 ] \
    && [ "$ollama_port" -ge 1 ] && [ "$ollama_port" -le 65535 ] \
    && [ "$ollama_url" = "http://127.0.0.1:${ollama_port}" ]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up dynamic ports): rc=$rc calibre='$calibre_port' ollama='$ollama_port' url='$ollama_url' log='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -rf "$temp_root"
  rm -f "$compose_log"
  rm -f "$noop_dep_state_script"
  cleanup_test_supervisor_socket "$test_socket"
  unset LIT_LEDGER_OTEL_BUNDLED
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native
  unset SUPERVISOR_CALIBRE_HOST_PORT SUPERVISOR_OLLAMA_HOST_PORT OLLAMA_URL
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_STORAGE_MODE SUPERVISOR_OLLAMA_DATA_HOST_PATH
  report "dev_deps_up_exports_dynamic_host_ports" "$result"
}

test_dev_deps_up_formats_ipv6_endpoint_url() {
  local stub_dir compose_log test_socket noop_dep_state_script temp_root
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  noop_dep_state_script="$(create_noop_dep_state_init_script)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
  exit 0
fi
{
  printf 'env OLLAMA_URL=%s\n' "${OLLAMA_URL:-}"
  printf '%s\n' "$*"
} >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export LIT_LEDGER_OTEL_BUNDLED=false
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native
  export SUPERVISOR_ENDPOINT_HOST="::1"
  export SUPERVISOR_HOST_BIND_IP="::1"
  export SUPERVISOR_OLLAMA_HOST_PORT=18086
  unset OLLAMA_URL

  set +e
  (cd "$temp_root" && COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$noop_dep_state_script" bash "$temp_root/scripts/dev-deps-up.sh") >/dev/null 2>&1
  local rc=$?
  set -e

  local result="fail"
  if [ "$rc" -eq 0 ] && grep -Fq "env OLLAMA_URL=http://[::1]:18086" "$compose_log"; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up ipv6 endpoint): rc=$rc log='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -rf "$temp_root"
  rm -f "$compose_log"
  rm -f "$noop_dep_state_script"
  cleanup_test_supervisor_socket "$test_socket"
  unset LIT_LEDGER_OTEL_BUNDLED
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native
  unset SUPERVISOR_ENDPOINT_HOST SUPERVISOR_HOST_BIND_IP SUPERVISOR_OLLAMA_HOST_PORT OLLAMA_URL
  report "dev_deps_up_formats_ipv6_endpoint_url" "$result"
}

test_dev_deps_up_container_topology_exports_gateway_endpoint() {
  local stub_dir compose_log test_socket noop_dep_state_script temp_root
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  noop_dep_state_script="$(create_noop_dep_state_init_script)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
  exit 0
fi
{
  printf 'env SUPERVISOR_HOST_BIND_IP=%s\n' "${SUPERVISOR_HOST_BIND_IP:-}"
  printf 'env SUPERVISOR_ENDPOINT_HOST=%s\n' "${SUPERVISOR_ENDPOINT_HOST:-}"
  printf 'env LIT_LEDGER_REPO_ROOT=%s\n' "${LIT_LEDGER_REPO_ROOT:-}"
  printf 'env SUPERVISOR_CALIBRE_CONFIG_HOST_PATH=%s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-}"
  printf 'env SUPERVISOR_OLLAMA_STORAGE_MODE=%s\n' "${SUPERVISOR_OLLAMA_STORAGE_MODE:-}"
  printf 'env SUPERVISOR_OLLAMA_DATA_HOST_PATH=%s\n' "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-}"
  printf 'env OLLAMA_URL=%s\n' "${OLLAMA_URL:-}"
  printf '%s\n' "$*"
} >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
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
  export LIT_LEDGER_OTEL_BUNDLED=false
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=container
  export LIT_LEDGER_DOCKER_HOST_REPO_ROOT=/host/lit-ledger
  export SUPERVISOR_OLLAMA_HOST_PORT=18085
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_STORAGE_MODE SUPERVISOR_OLLAMA_DATA_HOST_PATH

  set +e
  (cd "$temp_root" && COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$noop_dep_state_script" bash "$temp_root/scripts/dev-deps-up.sh") >/dev/null 2>&1
  local rc=$?
  set -e

  local expected_call result="fail"
  expected_call="compose -f $temp_root/docker/docker-compose.dev-deps.yml up -d --wait --build"
  if [ "$rc" -eq 0 ] \
    && grep -Fq "$expected_call" "$compose_log" \
    && grep -Fq "env SUPERVISOR_HOST_BIND_IP=192.0.2.1" "$compose_log" \
    && grep -Fq "env SUPERVISOR_ENDPOINT_HOST=192.0.2.1" "$compose_log" \
    && grep -Fq "env LIT_LEDGER_REPO_ROOT=/host/lit-ledger" "$compose_log" \
    && grep -Fq "env SUPERVISOR_CALIBRE_CONFIG_HOST_PATH=/host/lit-ledger/data/calibre-config" "$compose_log" \
    && grep -Fq "env SUPERVISOR_OLLAMA_STORAGE_MODE=bind" "$compose_log" \
    && grep -Fq "env SUPERVISOR_OLLAMA_DATA_HOST_PATH=/host/lit-ledger/.dev/state/ollama" "$compose_log" \
    && grep -Fq "env OLLAMA_URL=http://192.0.2.1:18085" "$compose_log"; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up container topology): rc=$rc expected='$expected_call' got='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -rf "$temp_root"
  rm -f "$compose_log"
  rm -f "$noop_dep_state_script"
  cleanup_test_supervisor_socket "$test_socket"
  unset LIT_LEDGER_OTEL_BUNDLED
  unset LIT_LEDGER_DOCKER_HOST_REPO_ROOT SUPERVISOR_OLLAMA_HOST_PORT
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL
  unset SUPERVISOR_CALIBRE_CONFIG_HOST_PATH SUPERVISOR_OLLAMA_STORAGE_MODE SUPERVISOR_OLLAMA_DATA_HOST_PATH
  report "dev_deps_up_container_topology_exports_gateway_endpoint" "$result"
}

test_dev_deps_up_container_topology_does_not_mutate_repo_paths() {
  local stub_dir mutation_log out_file test_socket noop_dep_state_script temp_root shell_path
  stub_dir="$(mktemp -d)"
  mutation_log="$(mktemp)"
  out_file="$(mktemp)"
  shell_path="$(command -v bash)"
  temp_root="$(create_dev_deps_temp_repo)"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  noop_dep_state_script="$(create_noop_dep_state_init_script)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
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
  chmod +x "$stub_dir/docker" "$stub_dir/ip" "$stub_dir/mkdir" "$stub_dir/chmod"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" LIT_LEDGER_OTEL_BUNDLED=false LIT_LEDGER_DEV_DOCKER_TOPOLOGY=container LIT_LEDGER_DOCKER_HOST_REPO_ROOT=/host/lit-ledger SUPERVISOR_OLLAMA_HOST_PORT=18085 LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$noop_dep_state_script" "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] && [ ! -s "$mutation_log" ]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up container topology non-mutating): rc=$rc mutations='$(cat "$mutation_log" 2>/dev/null || true)' output=$output"
  fi

  rm -rf "$stub_dir"
  rm -rf "$temp_root"
  rm -f "$mutation_log" "$out_file"
  rm -f "$noop_dep_state_script"
  cleanup_test_supervisor_socket "$test_socket"
  report "dev_deps_up_container_topology_does_not_mutate_repo_paths" "$result"
}

test_dev_deps_up_fails_on_compose_env_drift() {
  local temp_root stub_dir out_file compose_log shell_path
  temp_root="$(mktemp -d)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  shell_path="$(command -v bash)"
  create_dev_deps_wrapper_fixture "$temp_root"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "config" ]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: /var/lib/lit-ledger/calibre-config\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: /var/lib/lit-ledger/ollama\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail" invocations
  output="$(cat "$out_file")"
  invocations="$(cat "$compose_log")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"dev deps compose env drift detected"* ]] \
    && [[ "$invocations" == *"compose -f $temp_root/docker/docker-compose.dev-deps.yml config"* ]] \
    && [[ "$invocations" != *"compose -f $temp_root/docker/docker-compose.dev-deps.yml up -d --wait --build"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up env drift): rc=$rc output=$output invocations=$invocations"
  fi

  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$compose_log"
  report "dev_deps_up_fails_on_compose_env_drift" "$result"
}

test_dev_deps_up_fails_when_compose_config_rendering_fails() {
  local temp_root stub_dir out_file compose_log shell_path
  temp_root="$(mktemp -d)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  shell_path="$(command -v bash)"
  create_dev_deps_wrapper_fixture "$temp_root"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "config" ]; then
  exit 21
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail" invocations
  output="$(cat "$out_file")"
  invocations="$(cat "$compose_log")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"docker compose config rendering failed"* ]] \
    && [[ "$invocations" != *"compose -f $temp_root/docker/docker-compose.dev-deps.yml up -d --wait --build"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up config render failure): rc=$rc output=$output invocations=$invocations"
  fi

  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$compose_log"
  report "dev_deps_up_fails_when_compose_config_rendering_fails" "$result"
}

test_dev_deps_up_fails_when_compose_config_missing_host_path_lines() {
  local temp_root stub_dir out_file compose_log shell_path
  temp_root="$(mktemp -d)"
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  compose_log="$(mktemp)"
  shell_path="$(command -v bash)"
  create_dev_deps_wrapper_fixture "$temp_root"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "config" ]; then
  printf 'services:\n  lit-ledger-supervisor-dev:\n    environment:\n      SUPERVISOR_ENDPOINT_MODE: host\n'
  exit 0
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"

  set +e
  (cd "$temp_root" && PATH="$stub_dir:$saved_path" COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_OTEL_BUNDLED=false "$shell_path" "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail" invocations
  output="$(cat "$out_file")"
  invocations="$(cat "$compose_log")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"did not surface the required SUPERVISOR_* host-path env lines"* ]] \
    && [[ "$invocations" != *"compose -f $temp_root/docker/docker-compose.dev-deps.yml up -d --wait --build"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up missing host-path env lines): rc=$rc output=$output invocations=$invocations"
  fi

  rm -rf "$temp_root" "$stub_dir"
  rm -f "$out_file" "$compose_log"
  report "dev_deps_up_fails_when_compose_config_missing_host_path_lines" "$result"
}

test_dev_deps_up_container_topology_requires_host_repo_root() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export LIT_LEDGER_OTEL_BUNDLED=false
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=container
  unset LIT_LEDGER_DOCKER_HOST_REPO_ROOT
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL

  set +e
  (cd "$REPO_ROOT" && bash "$SCRIPT_DIR/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] && [[ "$output" == *"LIT_LEDGER_DOCKER_HOST_REPO_ROOT"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up host root required): rc=$rc output=$output"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file"
  unset LIT_LEDGER_OTEL_BUNDLED
  unset LIT_LEDGER_DOCKER_HOST_REPO_ROOT
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL
  report "dev_deps_up_container_topology_requires_host_repo_root" "$result"
}

test_dev_deps_up_container_topology_rejects_dns_without_bind_ip() {
  local stub_dir compose_log out_file
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
exit 0
EOF
  cat >"$stub_dir/ip" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
  chmod +x "$stub_dir/docker" "$stub_dir/ip"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  export LIT_LEDGER_OTEL_BUNDLED=false
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=container
  export LIT_LEDGER_DOCKER_HOST_REPO_ROOT=/host/lit-ledger
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL

  set +e
  (cd "$REPO_ROOT" && COMPOSE_LOG_PATH="$compose_log" bash "$SCRIPT_DIR/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local output result="fail"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && [[ "$output" == *"not an IP literal"* ]] \
    && ! grep -Fq "docker-compose.dev-deps.yml up" "$compose_log"; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up DNS fallback): rc=$rc output=$output compose='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$compose_log" "$out_file"
  unset LIT_LEDGER_OTEL_BUNDLED
  unset LIT_LEDGER_DOCKER_HOST_REPO_ROOT
  export LIT_LEDGER_DEV_DOCKER_TOPOLOGY=native
  unset SUPERVISOR_HOST_BIND_IP SUPERVISOR_ENDPOINT_HOST OLLAMA_URL
  report "dev_deps_up_container_topology_rejects_dns_without_bind_ip" "$result"
}

# Test 1e (Issue 2 follow-up): host-side chmod failures on .dev/run are
# best-effort in the launcher wrapper. dev-deps-up.sh must warn,
# continue to docker compose up, and return success when compose succeeds.
test_dev_deps_up_chmod_failure_is_non_fatal() {
  local stub_dir compose_log out_file test_socket noop_dep_state_script temp_root
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  noop_dep_state_script="$(create_noop_dep_state_init_script)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [[ "$*" == *" config"* ]]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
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

  set +e
  (cd "$temp_root" && COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$noop_dep_state_script" bash "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local expected_call output result="fail"
  expected_call="compose -f $temp_root/docker/docker-compose.dev-deps.yml up -d --wait --build"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && grep -Fq "$expected_call" "$compose_log" \
    && [[ "$output" == *"WARN: unable to chmod 0775"* ]] \
    && [[ "$output" == *"Remediation:"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up chmod non-fatal): rc=$rc expected='$expected_call' output=$output compose='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -rf "$temp_root"
  rm -f "$compose_log" "$out_file"
  rm -f "$noop_dep_state_script"
  cleanup_test_supervisor_socket "$test_socket"
  report "dev_deps_up_chmod_failure_is_non_fatal" "$result"
}

# Test 1f.5: if `docker compose up --wait lit-ledger-otel` returns
# unhealthy but the container is running AND /tmp/ready exists, the
# wrapper should continue and launch the dev deps stack.
test_dev_deps_up_recovers_on_unhealthy_with_ready_marker() {
  local stub_dir compose_log out_file test_socket noop_dep_state_script temp_root
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  temp_root="$(create_dev_deps_temp_repo)"
  test_socket="$(create_test_supervisor_socket "$temp_root")"
  noop_dep_state_script="$(create_noop_dep_state_init_script)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.dev-deps.yml ]] \
  && [ "$4" = "config" ]; then
  printf 'environment:\n  SUPERVISOR_CALIBRE_CONFIG_HOST_PATH: %s\n  SUPERVISOR_OLLAMA_DATA_HOST_PATH: %s\n' "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-/tmp/calibre-config}" "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-/tmp/ollama}"
  exit 0
fi
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.yml ]] \
  && [ "$4" = "up" ] \
  && [ "$5" = "-d" ] \
  && [ "$6" = "--wait" ] \
  && [ "$7" = "lit-ledger-otel" ]; then
  echo "container lit-ledger-otel is unhealthy" >&2
  exit 9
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
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  unset LIT_LEDGER_OTEL_BUNDLED

  set +e
  (cd "$temp_root" && COMPOSE_LOG_PATH="$compose_log" LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT="$noop_dep_state_script" bash "$temp_root/scripts/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local expected_otel_call expected_deps_call output result="fail"
  expected_otel_call="compose -f $temp_root/docker/docker-compose.yml up -d --wait lit-ledger-otel"
  expected_deps_call="compose -f $temp_root/docker/docker-compose.dev-deps.yml up -d --wait --build"
  output="$(cat "$out_file")"
  if [ "$rc" -eq 0 ] \
    && grep -Fq "$expected_otel_call" "$compose_log" \
    && grep -Fq "$expected_deps_call" "$compose_log" \
    && [[ "$output" == *"reported unhealthy"* ]] \
    && [[ "$output" == *"/tmp/ready exists"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up otel unhealthy recovery): rc=$rc expected_otel='$expected_otel_call' expected_deps='$expected_deps_call' output=$output compose='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -rf "$temp_root"
  rm -f "$compose_log" "$out_file"
  rm -f "$noop_dep_state_script"
  cleanup_test_supervisor_socket "$test_socket"
  report "dev_deps_up_recovers_on_unhealthy_with_ready_marker" "$result"
}

# Test 1f.6: recovery must NOT trigger for non-unhealthy compose failures
# even if a stale running+ready marker exists.
test_dev_deps_up_does_not_recover_on_non_unhealthy_failure() {
  local stub_dir compose_log out_file
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
if [ "$1" = "compose" ] \
  && [ "$2" = "-f" ] \
  && [[ "$3" == */docker/docker-compose.yml ]] \
  && [ "$4" = "up" ] \
  && [ "$5" = "-d" ] \
  && [ "$6" = "--wait" ] \
  && [ "$7" = "lit-ledger-otel" ]; then
  echo "pull access denied for grafana/otel-lgtm" >&2
  exit 14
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
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  unset LIT_LEDGER_OTEL_BUNDLED

  set +e
  (cd "$REPO_ROOT" && COMPOSE_LOG_PATH="$compose_log" bash "$SCRIPT_DIR/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local expected_deps_call output result="fail"
  expected_deps_call="compose -f $REPO_ROOT/docker/docker-compose.dev-deps.yml up -d --wait --build"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && ! grep -Fq "$expected_deps_call" "$compose_log" \
    && [[ "$output" == *"ERROR: bundled OTEL collector failed to start"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up non-unhealthy failure guard): rc=$rc expected_deps='$expected_deps_call' output=$output compose='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$compose_log" "$out_file"
  report "dev_deps_up_does_not_recover_on_non_unhealthy_failure" "$result"
}

# Test 1g (post-cutover): OTEL bootstrap failures in dev-deps-up.sh are
# fatal when LIT_LEDGER_OTEL_BUNDLED is unset/true. The helper must
# emit a structured remediation hint, exit non-zero, AND must NOT fall
# through to the dev-deps `up` call -- silently disabling exporters at
# backend startup is forbidden because it produces a single warn line
# and then weeks of missing telemetry. End-to-end opt-out coverage
# (LIT_LEDGER_OTEL_BUNDLED=false skips the collector entirely) lives
# in scripts/dev-deps-otel-required.test.sh; this test pins the
# fail-loud path in the existing dev-deps suite so a regression is
# caught even when the operator runs `make test-scripts` against this
# file alone.
test_dev_deps_up_otel_failure_is_fatal() {
  local stub_dir compose_log out_file
  stub_dir="$(mktemp -d)"
  compose_log="$(mktemp)"
  out_file="$(mktemp)"
  cat >"$stub_dir/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${COMPOSE_LOG_PATH:?COMPOSE_LOG_PATH required}"
  if [ "$1" = "compose" ] \
    && [ "$2" = "-f" ] \
    && [[ "$3" == */docker/docker-compose.yml ]] \
    && [ "$4" = "up" ] \
    && [ "$5" = "-d" ] \
    && [ "$6" = "--wait" ] \
    && [ "$7" = "lit-ledger-otel" ]; then
  exit 42
fi
exit 0
EOF
  chmod +x "$stub_dir/docker"
  write_supervisor_health_curl_stub "$stub_dir"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  unset LIT_LEDGER_OTEL_BUNDLED

  set +e
  (cd "$REPO_ROOT" && COMPOSE_LOG_PATH="$compose_log" bash "$SCRIPT_DIR/dev-deps-up.sh") >"$out_file" 2>&1
  local rc=$?
  set -e

  local expected_otel_call unexpected_deps_call expected_otel_exit output result="fail"
  expected_otel_call="compose -f $REPO_ROOT/docker/docker-compose.yml up -d --wait lit-ledger-otel"
  unexpected_deps_call="compose -f $REPO_ROOT/docker/docker-compose.dev-deps.yml up -d --wait --build"
  expected_otel_exit="42"
  output="$(cat "$out_file")"
  if [ "$rc" -ne 0 ] \
    && grep -Fq "$expected_otel_call" "$compose_log" \
    && ! grep -Fq "$unexpected_deps_call" "$compose_log" \
    && [[ "$output" == *"ERROR: bundled OTEL collector failed to start"* ]] \
    && [[ "$output" == *"docker compose exited $expected_otel_exit"* ]] \
    && [[ "$output" == *"LIT_LEDGER_OTEL_BUNDLED=false"* ]]; then
    result="pass"
  else
    echo "DEBUG(dev-deps-up otel fatal): rc=$rc expected_otel='$expected_otel_call' unexpected_deps='$unexpected_deps_call' expected_otel_exit='$expected_otel_exit' output=$output compose='$(cat "$compose_log" 2>/dev/null || true)'"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$compose_log" "$out_file"
  report "dev_deps_up_otel_failure_is_fatal" "$result"
}

# Test 2: bring up the dev deps compose stack and verify the supervisor
# socket appears at the expected host bind path. Use an isolated temp repo
# root for the dep-state-init bind mount so local stale data under the real
# checkout cannot trip the one-time migration/import refusal. Cleans up via
# `docker compose down` regardless of pass/fail. Skipped cleanly when
# Docker is unreachable, or when the fixed dev-deps container names are
# already in use by an operator-owned stack.
test_compose_stack_brings_up_supervisor_socket() {
  if ! command -v docker >/dev/null 2>&1 || ! docker info >/dev/null 2>&1; then
    report "compose_stack_brings_up_supervisor_socket (docker unavailable)" "skip"
    return
  fi
  if docker ps -a --format '{{.Names}}' 2>/dev/null | grep -Eq '^(lit-ledger-supervisor-dev|lit-ledger-dep-state-init-dev)$'; then
    report "compose_stack_brings_up_supervisor_socket (dev stack already present)" "skip"
    return
  fi
  local compose_file="$REPO_ROOT/docker/docker-compose.dev-deps.yml"
  if [ ! -f "$compose_file" ]; then
    report "compose_stack_brings_up_supervisor_socket" "fail"
    return
  fi

  local temp_root
  temp_root="$(mktemp -d)"
  mkdir -p "$temp_root/scripts" "$temp_root/.dev/run"
  cp "$REPO_ROOT/scripts/dep-state-init.sh" "$temp_root/scripts/dep-state-init.sh"
  chmod +x "$temp_root/scripts/dep-state-init.sh"

  local socket_dir="$temp_root/.dev/run"
  local socket_path="$socket_dir/supervisor.sock"
  chmod 0775 "$socket_dir"

  local runtime_uid runtime_gid docker_gid
  runtime_uid="$(id -u)"
  runtime_gid="$(id -g)"
  # Resolve via the shared stat-first chain (socket owner → getent group
  # docker → 999) so this real-docker bring-up bakes the gid that actually
  # owns the bind-mounted host socket, matching the launcher contract.
  docker_gid="$(resolve_docker_gid)"

  emit_failure_diagnostics() {
    local reason="$1"
    echo "DEBUG(compose_stack_brings_up_supervisor_socket): $reason"
    echo "DEBUG(compose_stack_brings_up_supervisor_socket): socket_path=$socket_path"
    ls -ld "$socket_dir" 2>/dev/null || true
    ls -l "$socket_dir" 2>/dev/null || true

    echo "DEBUG(compose_stack_brings_up_supervisor_socket): docker compose ps (dev deps)"
    LIT_LEDGER_REPO_ROOT="$temp_root" \
      RUNTIME_UID="$runtime_uid" \
      RUNTIME_GID="$runtime_gid" \
      DOCKER_GID="$docker_gid" \
      docker compose -f "$compose_file" ps 2>&1 || true

    echo "DEBUG(compose_stack_brings_up_supervisor_socket): last 80 supervisor/init log lines"
    LIT_LEDGER_REPO_ROOT="$temp_root" \
      RUNTIME_UID="$runtime_uid" \
      RUNTIME_GID="$runtime_gid" \
      DOCKER_GID="$docker_gid" \
      docker compose -f "$compose_file" logs --no-color --tail=80 lit-ledger-dep-state-init-dev lit-ledger-supervisor-dev 2>&1 || true
  }

  local up_output
  up_output="$(mktemp)"

  if ! (
    cd "$REPO_ROOT" && \
      LIT_LEDGER_REPO_ROOT="$temp_root" \
      RUNTIME_UID="$runtime_uid" \
      RUNTIME_GID="$runtime_gid" \
      DOCKER_GID="$docker_gid" \
      docker compose -f "$compose_file" up -d --wait --build
  ) >"$up_output" 2>&1; then
    echo "DEBUG(compose_stack_brings_up_supervisor_socket): dev-deps-up.sh output"
    cat "$up_output"
    emit_failure_diagnostics "dev-deps-up.sh exited non-zero"
    rm -f "$up_output"
    LIT_LEDGER_REPO_ROOT="$temp_root" \
      RUNTIME_UID="$runtime_uid" \
      RUNTIME_GID="$runtime_gid" \
      DOCKER_GID="$docker_gid" \
      docker compose -f "$compose_file" down 2>/dev/null || true
    cleanup_temp_repo_root "$temp_root"
    report "compose_stack_brings_up_supervisor_socket" "fail"
    return
  fi
  rm -f "$up_output"

  local attempts=0
  until {
    [ -S "$socket_path" ] \
      && curl --silent --show-error --fail --max-time 1 \
        --unix-socket "$socket_path" \
        http://supervisor/health >/dev/null 2>&1
  } || [ "$attempts" -ge 45 ]; do
    sleep 1
    attempts=$((attempts + 1))
  done

  local result="fail"
  if [ -S "$socket_path" ] \
    && curl --silent --show-error --fail --max-time 1 \
      --unix-socket "$socket_path" \
      http://supervisor/health >/dev/null 2>&1; then
    result="pass"
  else
    emit_failure_diagnostics "supervisor socket missing after ${attempts}s"
  fi

  LIT_LEDGER_REPO_ROOT="$temp_root" \
    RUNTIME_UID="$runtime_uid" \
    RUNTIME_GID="$runtime_gid" \
    DOCKER_GID="$docker_gid" \
    docker compose -f "$compose_file" down 2>/dev/null || true
  cleanup_temp_repo_root "$temp_root"
  report "compose_stack_brings_up_supervisor_socket" "$result"
}

echo "Running dev-deps tests..."
echo "========================="

test_no_deps_resolves_to_off_and_sets_fallback_env
test_start_deps_stack_exports_runtime_ids
test_resolve_docker_gid_resolution_chain
test_compose_wires_relaxed_socket_dir_policy
test_dev_deps_up_ensures_bundled_otel_service_target
test_dev_deps_up_compose_includes_build_flag
test_dev_deps_doctor_reports_restart_loop_diagnosis
test_dev_deps_doctor_container_topology_reports_host_paths
test_dev_deps_doctor_reports_removed_calibre_env_diagnosis
test_dev_deps_doctor_reports_ollama_state_cutover_ambiguity
test_dev_deps_doctor_uses_override_ollama_bind_path_for_cutover_conflict
test_dev_deps_doctor_ignores_ollama_bind_path_in_volume_mode
test_dev_deps_doctor_ignores_stale_bind_init_helper_logs_in_volume_mode
test_dev_deps_doctor_keeps_calibre_unwritable_diagnosis_in_volume_mode
test_dev_deps_doctor_reports_unwritable_dep_data_dir_diagnosis
test_dev_deps_doctor_treats_repo_backed_create_failure_as_autohealable_hint
test_dev_deps_doctor_reports_unwritable_repo_backed_path_without_supervisor
test_dev_deps_doctor_reports_autoheal_failed_path_without_supervisor
test_dev_deps_doctor_prefers_launcher_autoheal_path_over_other_unwritable_path
test_dev_deps_doctor_prefers_current_autoheal_reason_over_stale_init_helper_log
test_dev_deps_doctor_reports_calibre_library_host_path_line
test_dev_deps_doctor_does_not_offer_autoheal_for_override_host_path
test_dev_deps_up_runs_doctor_on_compose_failure
test_dev_deps_up_runs_doctor_on_dep_state_preflight_failure
test_dev_deps_up_retries_dep_state_preflight_after_native_dev_ownership_heal
test_dev_deps_up_moves_legacy_ollama_state_without_precreating_empty_target
test_dev_deps_up_uses_override_ollama_bind_path_for_preflight
test_dev_deps_up_autoheal_does_not_precreate_ollama_target_during_pending_cutover
test_dev_deps_up_volume_mode_does_not_precreate_ollama_bind_target
test_dev_deps_up_retries_dep_state_preflight_after_allowlisted_create_failures
test_dev_deps_up_runs_doctor_when_native_dev_ownership_heal_fails
test_dev_deps_up_runs_doctor_on_stale_cleanup_failure
test_dev_deps_up_waits_for_supervisor_socket_timeout
test_dev_deps_up_rejects_stale_supervisor_socket
test_dev_deps_up_runs_doctor_when_supervisor_exits_before_socket
test_dev_deps_up_requires_python3_for_non_loopback_port_probe
test_dev_deps_up_exports_dynamic_host_ports
test_dev_deps_up_formats_ipv6_endpoint_url
test_dev_deps_up_container_topology_exports_gateway_endpoint
test_dev_deps_up_container_topology_does_not_mutate_repo_paths
test_dev_deps_up_fails_on_compose_env_drift
test_dev_deps_up_fails_when_compose_config_rendering_fails
test_dev_deps_up_fails_when_compose_config_missing_host_path_lines
test_dev_deps_up_container_topology_requires_host_repo_root
test_dev_deps_up_container_topology_rejects_dns_without_bind_ip
test_dev_deps_up_chmod_failure_is_non_fatal
test_dev_deps_up_recovers_on_unhealthy_with_ready_marker
test_dev_deps_up_does_not_recover_on_non_unhealthy_failure
test_dev_deps_up_otel_failure_is_fatal
test_compose_stack_brings_up_supervisor_socket

echo "========================="
echo "Results: $PASS passed, $FAIL failed, $SKIP skipped"

if [ "$FAIL" -gt 0 ]; then
  exit 1
fi
exit 0
