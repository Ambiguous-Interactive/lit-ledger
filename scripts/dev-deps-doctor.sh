#!/usr/bin/env bash
# =============================================================================
# dev-deps-doctor.sh
#
# Read-only diagnostics for the dev dependency stack managed by
# `scripts/dev.sh --with-deps` / `scripts/dev-deps-up.sh`.
#
# Always safe:
#   - never edits files
#   - never starts/stops containers
#   - exits 0 even when Docker is unavailable or probes fail
#
# Reports:
#   - launcher topology and resolved host-path inputs
#   - current SUPERVISOR_* env and best-effort rendered compose env
#   - host path stats for .dev/run and dep data directories
#   - supervisor container state, env, mounts, socket probe, and log tail
#   - managed dep container state/log tails for calibre + ollama
#
# Emits one parsed diagnosis line at the end so launcher failure paths can
# surface a stable summary alongside the fuller dump.
# =============================================================================
set -u

REPO_ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
readonly REPO_ROOT
# shellcheck source=scripts/lib/dev-deps-runtime.sh
source "$REPO_ROOT/scripts/lib/dev-deps-runtime.sh"
readonly COMPOSE_FILE="$REPO_ROOT/docker/docker-compose.dev-deps.yml"
readonly DEP_STATE_INIT_CONTAINER="lit-ledger-dep-state-init-dev"
readonly SUPERVISOR_CONTAINER="lit-ledger-supervisor-dev"
readonly CALIBRE_CONTAINER="lit-ledger-calibre"
readonly OLLAMA_CONTAINER="lit-ledger-ollama"
readonly SOCKET_PATH_IN_CONTAINER="/run/lit-ledger/supervisor.sock"
readonly LOCAL_SOCKET_PATH="$REPO_ROOT/.dev/run/supervisor.sock"
readonly DOCTOR_REASON="${LIT_LEDGER_DEV_DEPS_DOCTOR_REASON:-manual}"
readonly DEP_STATE_AUTOHEAL_PATH="${LIT_LEDGER_DEV_DEP_STATE_AUTOHEAL_PATH:-}"

DIAGNOSIS="inconclusive"
DEP_ISSUE_CLASS=""
DEP_ISSUE_DEP=""
DEP_ISSUE_PRIORITY=0
DEP_ABSENT_COUNT=0
SUPERVISOR_SOCKET_RC=2
SUPERVISOR_STATE=""
TOPOLOGY=""
INIT_HELPER_DIAGNOSIS=""
STATE_CUTOVER_DIAGNOSIS=""
UNWRITABLE_HOST_PATH=""

section() {
  printf -- '------ %s ------\n' "$1"
}

run_capture() {
  local label="$1"
  shift
  printf '$ %s\n' "$*"
  "$@" 2>&1
  local rc=$?
  printf '[%s exit=%d]\n' "$label" "$rc"
  return "$rc"
}

dev_running_in_container() {
  case "${LIT_LEDGER_DEV_DOCKER_TOPOLOGY:-}" in
    container) return 0 ;;
    native) return 1 ;;
    "") ;;
    *) ;;
  esac
  if [ -f "/.dockerenv" ] || [ -f "/run/.containerenv" ]; then
    return 0
  fi
  if [ -r "/proc/1/cgroup" ] && grep -Eq '(docker|containerd|kubepods|libpod)' /proc/1/cgroup 2>/dev/null; then
    return 0
  fi
  return 1
}

detect_topology() {
  if dev_running_in_container; then
    printf 'container\n'
    return 0
  fi
  printf 'native\n'
}

resolve_host_repo_root() {
  if [ "$TOPOLOGY" = "container" ]; then
    printf '%s\n' "${LIT_LEDGER_DOCKER_HOST_REPO_ROOT:-<unset>}"
    return 0
  fi
  printf '%s\n' "$REPO_ROOT"
}

resolve_host_repo_subpath() {
  local subpath="$1"
  local host_root
  host_root="$(resolve_host_repo_root)"
  if [ "$host_root" = "<unset>" ]; then
    printf '%s\n' "$host_root"
    return 0
  fi
  printf '%s/%s\n' "$host_root" "$subpath"
}

resolve_host_bind_path() {
  local env_name="$1"
  local default_subpath="$2"
  local configured="${!env_name-}"
  if [ -n "$configured" ]; then
    printf '%s\n' "$configured"
    return 0
  fi
  resolve_host_repo_subpath "$default_subpath"
}

resolve_host_calibre_library_path() {
  local config_path=""
  config_path="$(resolve_host_bind_path SUPERVISOR_CALIBRE_CONFIG_HOST_PATH "data/calibre-config")"
  if [ "$config_path" = "<unset>" ]; then
    printf '%s\n' "$config_path"
    return 0
  fi
  printf '%s/Calibre Library\n' "$config_path"
}

resolve_host_ollama_bind_path() {
  resolve_host_bind_path SUPERVISOR_OLLAMA_DATA_HOST_PATH ".dev/state/ollama"
}

ollama_storage_mode_is_bind() {
  [ "${SUPERVISOR_OLLAMA_STORAGE_MODE:-bind}" = "bind" ]
}

path_is_repo_backed_allowlisted_host_path() {
  local path="$1"
  local host_root=""
  host_root="$(resolve_host_repo_root)"
  [ "$host_root" != "<unset>" ] || return 1
  case "$path" in
    "$host_root/data/calibre-config"|"$host_root/data/calibre-config/Calibre Library"|"$host_root/.dev/state/ollama")
      return 0
      ;;
  esac
  return 1
}

diagnosis_unwritable_path() {
  local diagnosis="${1:-}"
  case "$diagnosis" in
    dep-data-dir-unwritable\ path=*)
      printf '%s\n' "${diagnosis#dep-data-dir-unwritable path=}"
      return 0
      ;;
  esac
  return 1
}

normalize_dep_state_host_path() {
  local path="$1"
  local host_root=""
  host_root="$(resolve_host_repo_root)"
  if [ "$host_root" = "<unset>" ]; then
    printf '%s\n' "$path"
    return 0
  fi
  case "$path" in
    /host-repo)
      printf '%s\n' "$host_root"
      return 0
      ;;
    /host-repo/*)
      printf '%s/%s\n' "$host_root" "${path#/host-repo/}"
      return 0
      ;;
  esac
  printf '%s\n' "$path"
}

dir_has_entries() {
  local dir="$1"
  [ -d "$dir" ] || return 1
  set -- "$dir"/.[!.]* "$dir"/..?* "$dir"/*
  local path
  for path in "$@"; do
    if [ -e "$path" ]; then
      return 0
    fi
  done
  return 1
}

ollama_bind_target_state() {
  local path="$1"
  if [ "$path" = "<unset>" ]; then
    printf 'unresolved\n'
    return 0
  fi
  if [ "$TOPOLOGY" = "container" ]; then
    printf 'unresolved\n'
    return 0
  fi
  if [ -L "$path" ]; then
    printf 'conflict-object\n'
    return 0
  fi
  if [ ! -e "$path" ]; then
    printf 'missing\n'
    return 0
  fi
  if [ ! -d "$path" ]; then
    printf 'conflict-object\n'
    return 0
  fi
  if dir_has_entries "$path"; then
    printf 'nonempty-dir\n'
    return 0
  fi
  printf 'empty-dir\n'
}

path_stat_line() {
  local path="$1"
  if [ ! -e "$path" ] && [ ! -S "$path" ]; then
    printf 'path=%s status=missing\n' "$path"
    return 0
  fi
  local out
  if out="$(stat -c 'path=%n type=%F uid=%u gid=%g mode=%a' "$path" 2>/dev/null)"; then
    printf '%s\n' "$out"
    return 0
  fi
  if out="$(stat -f 'path=%N type=%HT uid=%u gid=%g mode=%Lp' "$path" 2>/dev/null)"; then
    printf '%s\n' "$out"
    return 0
  fi
  printf 'path=%s status=stat-failed\n' "$path"
}

path_write_flag() {
  local path="$1"
  if [ ! -e "$path" ] && [ ! -S "$path" ]; then
    printf 'unknown'
    return 0
  fi
  if [ -w "$path" ]; then
    printf 'yes'
    return 0
  fi
  printf 'no'
}

emit_host_path_line() {
  local path="$1"
  local stat_line=""
  if [ "$path" = "<unset>" ]; then
    printf 'path=%s status=unresolved\n' "$path"
    return 0
  fi
  if [ "$TOPOLOGY" = "container" ]; then
    printf 'path=%s status=not-statable-from-container\n' "$path"
    return 0
  fi
  stat_line="$(path_stat_line "$path")"
  printf '%s writable=%s\n' "$stat_line" "$(path_write_flag "$path")"
}

first_unwritable_repo_backed_host_path() {
  local path=""
  [ "$TOPOLOGY" = "native" ] || return 1
  while IFS= read -r path; do
    if path_is_repo_backed_allowlisted_host_path "$path" \
      && [ -e "$path" ] \
      && [ ! -w "$path" ]; then
      printf '%s\n' "$path"
      return 0
    fi
  done <<EOF
$(resolve_host_bind_path SUPERVISOR_CALIBRE_CONFIG_HOST_PATH "data/calibre-config")
$(resolve_host_calibre_library_path)
$(if ollama_storage_mode_is_bind; then resolve_host_ollama_bind_path; fi)
EOF
  return 1
}

docker_container_state() {
  local container="$1"
  docker inspect --format '{{.State.Status}}|{{.RestartCount}}|{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}|{{.State.ExitCode}}|{{.State.Error}}|{{.State.StartedAt}}|{{.State.FinishedAt}}' "$container" 2>/dev/null
}

record_dep_issue() {
  local issue_class="$1"
  local dep="$2"
  local priority="$3"
  if [ "$priority" -gt "$DEP_ISSUE_PRIORITY" ]; then
    DEP_ISSUE_PRIORITY="$priority"
    DEP_ISSUE_CLASS="$issue_class"
    DEP_ISSUE_DEP="$dep"
  fi
}

inspect_dep_state() {
  local dep="$1"
  local container="$2"
  local raw state restart_count health exit_code error started_at finished_at
  raw="$(docker_container_state "$container" || true)"
  if [ -z "$raw" ]; then
    DEP_ABSENT_COUNT=$((DEP_ABSENT_COUNT + 1))
    return 0
  fi
  IFS='|' read -r state restart_count health exit_code error started_at finished_at <<EOF
$raw
EOF
  case "$state" in
    restarting)
      record_dep_issue "dep-restart-loop" "$dep" 40
      ;;
    exited|dead)
      record_dep_issue "dep-exited" "$dep" 30
      ;;
    running)
      case "$health" in
        unhealthy) record_dep_issue "dep-unhealthy" "$dep" 20 ;;
        starting) record_dep_issue "dep-health-starting" "$dep" 10 ;;
      esac
      ;;
  esac
}

emit_env_value() {
  local name="$1"
  printf '%s=%s\n' "$name" "${!name-<unset>}"
}

emit_rendered_compose_env() {
  if [ ! -f "$COMPOSE_FILE" ]; then
    printf 'compose_file=%s status=missing\n' "$COMPOSE_FILE"
    return 0
  fi
  if ! command -v docker >/dev/null 2>&1; then
    printf 'docker compose config unavailable: docker not on PATH\n'
    return 0
  fi
  local rendered
  rendered="$(docker compose -f "$COMPOSE_FILE" config 2>/dev/null || true)"
  if [ -z "$rendered" ]; then
    printf 'docker compose config unavailable\n'
    return 0
  fi
  printf '%s\n' "$rendered" \
    | grep -E '^[[:space:]-]*SUPERVISOR_[A-Z0-9_]+[[:space:]]*[:=]' \
    || printf '<no rendered SUPERVISOR_ env entries>\n'
}

emit_container_block() {
  local title="$1"
  local container="$2"

  section "$title"
  if ! command -v docker >/dev/null 2>&1; then
    printf 'docker not on PATH\n'
    return 0
  fi

  local raw state restart_count health exit_code error started_at finished_at
  raw="$(docker_container_state "$container" || true)"
  if [ -z "$raw" ]; then
    printf 'container=%s status=missing\n' "$container"
    return 0
  fi
  IFS='|' read -r state restart_count health exit_code error started_at finished_at <<EOF
$raw
EOF
  printf 'container=%s state=%s restart_count=%s health=%s exit_code=%s error=%s started_at=%s finished_at=%s\n' \
    "$container" "$state" "$restart_count" "$health" "$exit_code" "${error:-<none>}" "$started_at" "$finished_at"
  printf 'mounts:\n'
  docker inspect --format '{{range .Mounts}}{{println "  type=" .Type " src=" .Source " dst=" .Destination}}{{end}}' "$container" 2>/dev/null || true
  printf 'ports:\n'
  docker inspect --format '{{if .NetworkSettings.Ports}}{{range $port, $bindings := .NetworkSettings.Ports}}{{printf "  %s ->" $port}}{{range $bindings}}{{printf " %s:%s" .HostIp .HostPort}}{{end}}{{println}}{{end}}{{else}}  <none>{{end}}' "$container" 2>/dev/null || true
  printf 'health log (last 4):\n'
  docker inspect --format '{{if .State.Health}}{{range .State.Health.Log}}{{println .Start " exit=" .ExitCode " output=" .Output}}{{end}}{{else}}<no healthcheck data>{{end}}' "$container" 2>/dev/null | tail -n 4 || true
  printf 'last 20 log lines:\n'
  docker logs --tail=20 "$container" 2>&1 || true
}

classify_init_helper_issue() {
  local raw state logs dep_state_path
  raw="$(docker_container_state "$DEP_STATE_INIT_CONTAINER" || true)"
  if [ -z "$raw" ]; then
    return 0
  fi
  IFS='|' read -r state _ _ _ _ _ _ <<EOF
$raw
EOF
  logs="$(docker logs --tail=20 "$DEP_STATE_INIT_CONTAINER" 2>&1 || true)"
  dep_state_path="$(dev_dep_state_extract_unwritable_path "$logs" || true)"
  if [ -n "$dep_state_path" ]; then
    dep_state_path="$(normalize_dep_state_host_path "$dep_state_path")"
  fi
  case "$logs" in
    *"Calibre migration marker exists, but legacy path "*)
      INIT_HELPER_DIAGNOSIS="dep-state-migration-ambiguous dep=calibre"
      ;;
    *"Calibre migration is ambiguous:"*)
      INIT_HELPER_DIAGNOSIS="dep-state-migration-ambiguous dep=calibre"
      ;;
    *"Ollama bind-mode import marker exists, but legacy path "*)
      if ollama_storage_mode_is_bind; then
        INIT_HELPER_DIAGNOSIS="dep-state-migration-ambiguous dep=ollama"
      fi
      ;;
    *"Ollama volume-mode import marker exists, but legacy path "*)
      if ! ollama_storage_mode_is_bind; then
        INIT_HELPER_DIAGNOSIS="dep-state-migration-ambiguous dep=ollama"
      fi
      ;;
    *"Ollama bind-mode import is ambiguous:"*)
      if ollama_storage_mode_is_bind; then
        INIT_HELPER_DIAGNOSIS="dep-state-migration-ambiguous dep=ollama"
      fi
      ;;
    *"Ollama volume-mode import is ambiguous:"*)
      if ! ollama_storage_mode_is_bind; then
        INIT_HELPER_DIAGNOSIS="dep-state-migration-ambiguous dep=ollama"
      fi
      ;;
    *"Ollama bind-mode import target conflicts with existing path="*)
      if ollama_storage_mode_is_bind; then
        dep_state_path="${logs#*path=}"
        dep_state_path="${dep_state_path%%[^[:graph:]]*}"
        dep_state_path="$(normalize_dep_state_host_path "$dep_state_path")"
        INIT_HELPER_DIAGNOSIS="dep-state-cutover-conflict dep=ollama path=$dep_state_path"
      fi
      ;;
    *"Ollama bind data dir target conflicts with existing path="*)
      if ollama_storage_mode_is_bind; then
        dep_state_path="${logs#*path=}"
        dep_state_path="${dep_state_path%%[^[:graph:]]*}"
        dep_state_path="$(normalize_dep_state_host_path "$dep_state_path")"
        INIT_HELPER_DIAGNOSIS="dep-state-cutover-conflict dep=ollama path=$dep_state_path"
      fi
      ;;
    *"Ollama bind-mode import could not remove empty target directory path="*)
      if ollama_storage_mode_is_bind; then
        dep_state_path="${logs#*path=}"
        dep_state_path="${dep_state_path%%[^[:graph:]]*}"
        dep_state_path="$(normalize_dep_state_host_path "$dep_state_path")"
        INIT_HELPER_DIAGNOSIS="dep-state-cutover-conflict dep=ollama path=$dep_state_path"
      fi
      ;;
    *"SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH has been removed"*)
      INIT_HELPER_DIAGNOSIS="removed-env-var env=SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH"
      ;;
    *)
      if [ -n "$dep_state_path" ] \
        && { ollama_storage_mode_is_bind || [ "$dep_state_path" != "$(resolve_host_ollama_bind_path)" ]; }; then
        INIT_HELPER_DIAGNOSIS="dep-data-dir-unwritable path=$dep_state_path"
      fi
      ;;
  esac
}

TOPOLOGY="$(detect_topology)"

section "context"
printf 'reason=%s\n' "$DOCTOR_REASON"
printf 'dep_state_autoheal_path=%s\n' "${DEP_STATE_AUTOHEAL_PATH:-<unset>}"
printf 'topology=%s\n' "$TOPOLOGY"
printf 'repo_root=%s\n' "$REPO_ROOT"
printf 'host_repo_root=%s\n' "$(resolve_host_repo_root)"

section "launcher env"
emit_env_value LIT_LEDGER_DEV_DOCKER_TOPOLOGY
emit_env_value LIT_LEDGER_DOCKER_HOST_REPO_ROOT
emit_env_value LIT_LEDGER_REPO_ROOT
emit_env_value SUPERVISOR_ENDPOINT_MODE
emit_env_value SUPERVISOR_HOST_BIND_IP
emit_env_value SUPERVISOR_ENDPOINT_HOST
emit_env_value SUPERVISOR_CALIBRE_HOST_PORT
emit_env_value SUPERVISOR_OLLAMA_HOST_PORT
emit_env_value SUPERVISOR_CALIBRE_CONFIG_HOST_PATH
emit_env_value SUPERVISOR_OLLAMA_STORAGE_MODE
emit_env_value SUPERVISOR_OLLAMA_DATA_HOST_PATH
emit_env_value SUPERVISOR_OLLAMA_DATA_VOLUME_NAME
emit_env_value OLLAMA_URL

section "rendered compose env"
emit_rendered_compose_env

section "host paths"
emit_host_path_line "$(resolve_host_repo_subpath ".dev/run")"
emit_host_path_line "$(resolve_host_repo_subpath ".dev/run/supervisor.sock")"
emit_host_path_line "$(resolve_host_bind_path SUPERVISOR_CALIBRE_CONFIG_HOST_PATH "data/calibre-config")"
emit_host_path_line "$(resolve_host_calibre_library_path)"
if ollama_storage_mode_is_bind; then
  emit_host_path_line "$(resolve_host_ollama_bind_path)"
fi
emit_host_path_line "$(resolve_host_repo_subpath "data/calibre-libraries")"
emit_host_path_line "$(resolve_host_repo_subpath "data/ollama")"

if dir_has_entries "$REPO_ROOT/data/calibre-libraries" && dir_has_entries "$REPO_ROOT/data/calibre-config"; then
  STATE_CUTOVER_DIAGNOSIS="dep-state-migration-ambiguous dep=calibre"
elif dir_has_entries "$REPO_ROOT/data/ollama"; then
  if ollama_storage_mode_is_bind; then
    case "$(ollama_bind_target_state "$(resolve_host_ollama_bind_path)")" in
      nonempty-dir)
        STATE_CUTOVER_DIAGNOSIS="dep-state-migration-ambiguous dep=ollama"
        ;;
      conflict-object)
        STATE_CUTOVER_DIAGNOSIS="dep-state-cutover-conflict dep=ollama path=$(resolve_host_ollama_bind_path)"
        ;;
    esac
  fi
fi
UNWRITABLE_HOST_PATH="$(first_unwritable_repo_backed_host_path || true)"

section "tool presence"
if ! command -v docker >/dev/null 2>&1; then
  printf 'docker: NOT FOUND on PATH\n'
  DIAGNOSIS="docker-not-installed"
  printf '\nDIAGNOSIS: %s\n' "$DIAGNOSIS"
  exit 0
fi
printf 'docker: %s\n' "$(command -v docker)"
if ! docker info >/dev/null 2>&1; then
  printf 'docker info: daemon unreachable\n'
  DIAGNOSIS="docker-daemon-unreachable"
  printf '\nDIAGNOSIS: %s\n' "$DIAGNOSIS"
  exit 0
fi
printf 'docker info: ok\n'

section "compose ps"
run_capture "compose-ps" docker compose -f "$COMPOSE_FILE" ps

emit_container_block "supervisor" "$SUPERVISOR_CONTAINER"
emit_container_block "dep state init" "$DEP_STATE_INIT_CONTAINER"
classify_init_helper_issue

section "supervisor env"
docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$SUPERVISOR_CONTAINER" 2>/dev/null \
  | grep -E '^(SUPERVISOR_|LIT_LEDGER_REPO_ROOT=)' \
  || printf '<no supervisor env visible>\n'

section "supervisor socket probe"
if docker exec "$SUPERVISOR_CONTAINER" test -S "$SOCKET_PATH_IN_CONTAINER" >/dev/null 2>&1; then
  SUPERVISOR_SOCKET_RC=0
  printf 'container=%s socket=%s status=present\n' "$SUPERVISOR_CONTAINER" "$SOCKET_PATH_IN_CONTAINER"
else
  SUPERVISOR_SOCKET_RC=$?
  printf 'container=%s socket=%s status=missing rc=%s\n' "$SUPERVISOR_CONTAINER" "$SOCKET_PATH_IN_CONTAINER" "$SUPERVISOR_SOCKET_RC"
fi

emit_container_block "managed dep calibre" "$CALIBRE_CONTAINER"
emit_container_block "managed dep ollama" "$OLLAMA_CONTAINER"

section "remediation hints"
diagnosed_unwritable_path=""
diagnosed_unwritable_path="$(diagnosis_unwritable_path "$INIT_HELPER_DIAGNOSIS" || true)"
if [ "$DOCTOR_REASON" = "dep-state-autoheal-failed" ] && [ -n "$DEP_STATE_AUTOHEAL_PATH" ]; then
  if path_is_repo_backed_allowlisted_host_path "$DEP_STATE_AUTOHEAL_PATH"; then
    printf 'native-dev repo-backed dep path is not writable: %s\n' "$DEP_STATE_AUTOHEAL_PATH"
    printf 'native dev auto-heals bounded ownership drift once for: %s\n' \
      "data/calibre-config, data/calibre-config/Calibre Library, .dev/state/ollama"
    printf 'if startup still failed, repair ownership on the host path above and retry; production/standalone never auto-mutate dep data ownership.\n'
  else
    printf 'configured dep host path is not writable: %s\n' "$DEP_STATE_AUTOHEAL_PATH"
    printf 'only the native-dev repo-backed allowlist is eligible for bounded auto-heal; repair this operator-provided host path explicitly before retrying.\n'
  fi
elif [ -n "$UNWRITABLE_HOST_PATH" ]; then
  printf 'native-dev repo-backed dep path is not writable: %s\n' "$UNWRITABLE_HOST_PATH"
  printf 'native dev auto-heals bounded ownership drift once for: %s\n' \
    "data/calibre-config, data/calibre-config/Calibre Library, .dev/state/ollama"
  printf 'if startup still failed, repair ownership on the host path above and retry; production/standalone never auto-mutate dep data ownership.\n'
elif [ -n "$diagnosed_unwritable_path" ] && path_is_repo_backed_allowlisted_host_path "$diagnosed_unwritable_path"; then
  printf 'native-dev repo-backed dep path is not writable: %s\n' "$diagnosed_unwritable_path"
  printf 'native dev auto-heals bounded ownership drift once for: %s\n' \
    "data/calibre-config, data/calibre-config/Calibre Library, .dev/state/ollama"
  printf 'if startup still failed, repair ownership on the host path above and retry; production/standalone never auto-mutate dep data ownership.\n'
elif [ -n "$diagnosed_unwritable_path" ]; then
  printf 'configured dep host path is not writable: %s\n' "$diagnosed_unwritable_path"
  printf 'only the native-dev repo-backed allowlist is eligible for bounded auto-heal; repair this operator-provided host path explicitly before retrying.\n'
else
  printf 'no direct repo-backed dep path writability problem detected from doctor host-path probes\n'
fi

SUPERVISOR_STATE="$(docker_container_state "$SUPERVISOR_CONTAINER" || true)"
if [ -z "$SUPERVISOR_STATE" ]; then
  if [ "$DOCTOR_REASON" = "dep-state-autoheal-failed" ] && [ -n "$DEP_STATE_AUTOHEAL_PATH" ]; then
    DIAGNOSIS="dep-state-autoheal-failed path=$DEP_STATE_AUTOHEAL_PATH"
  elif [ -n "$INIT_HELPER_DIAGNOSIS" ]; then
    DIAGNOSIS="$INIT_HELPER_DIAGNOSIS"
  elif [ -n "$STATE_CUTOVER_DIAGNOSIS" ]; then
    DIAGNOSIS="$STATE_CUTOVER_DIAGNOSIS"
  elif [ "$DOCTOR_REASON" = "dep-state-autoheal-failed" ] && [ -n "$UNWRITABLE_HOST_PATH" ]; then
    DIAGNOSIS="dep-state-autoheal-failed path=$UNWRITABLE_HOST_PATH"
  elif [ -n "$UNWRITABLE_HOST_PATH" ]; then
    DIAGNOSIS="dep-data-dir-unwritable path=$UNWRITABLE_HOST_PATH"
  else
    DIAGNOSIS="supervisor-container-missing"
  fi
else
  IFS='|' read -r sup_state _ _ sup_exit_code _ <<EOF
$SUPERVISOR_STATE
EOF
  inspect_dep_state "calibre" "$CALIBRE_CONTAINER"
  inspect_dep_state "ollama" "$OLLAMA_CONTAINER"
  if [ "$DOCTOR_REASON" = "dep-state-autoheal-failed" ] && [ -n "$DEP_STATE_AUTOHEAL_PATH" ]; then
    DIAGNOSIS="dep-state-autoheal-failed path=$DEP_STATE_AUTOHEAL_PATH"
  elif [ -n "$INIT_HELPER_DIAGNOSIS" ]; then
    DIAGNOSIS="$INIT_HELPER_DIAGNOSIS"
  elif [ -n "$STATE_CUTOVER_DIAGNOSIS" ] && [ "$DOCTOR_REASON" = "dep-state-preflight-failed" ]; then
    DIAGNOSIS="$STATE_CUTOVER_DIAGNOSIS"
  elif [ "$DOCTOR_REASON" = "dep-state-autoheal-failed" ] && [ -n "$UNWRITABLE_HOST_PATH" ]; then
    DIAGNOSIS="dep-state-autoheal-failed path=$UNWRITABLE_HOST_PATH"
  elif [ "$sup_state" != "running" ]; then
    DIAGNOSIS="supervisor-not-running state=$sup_state exit=$sup_exit_code"
  elif [ "$SUPERVISOR_SOCKET_RC" -ne 0 ]; then
    DIAGNOSIS="supervisor-socket-missing"
  elif [ "$DEP_ISSUE_PRIORITY" -gt 0 ]; then
    DIAGNOSIS="$DEP_ISSUE_CLASS dep=$DEP_ISSUE_DEP"
  elif [ "$TOPOLOGY" = "native" ] && [ ! -S "$LOCAL_SOCKET_PATH" ]; then
    DIAGNOSIS="host-socket-missing"
  elif [ "$DEP_ABSENT_COUNT" -eq 2 ]; then
    DIAGNOSIS="managed-deps-not-created"
  else
    DIAGNOSIS="no-managed-dep-failure-detected"
  fi
fi

printf '\nDIAGNOSIS: %s\n' "$DIAGNOSIS"
exit 0
