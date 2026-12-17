#!/usr/bin/env bash

# Shared helpers for dev launcher dependency runtime management.

readonly DEV_DEPS_MANAGED_BY_LABEL="lit-ledger-supervisor"
readonly DEV_DEPS_CALIBRE_CONTAINER="lit-ledger-calibre"
readonly DEV_DEPS_OLLAMA_CONTAINER="lit-ledger-ollama"
readonly DEV_DEPS_NETWORK_NAME="lit-ledger-deps-dev"
readonly DEV_DEP_STATE_AUTOHEAL_IMAGE="alpine:3.25"

# shellcheck disable=SC2034  # Read by dev.sh / dev-deps-up.sh after sourced preflight calls.
DEV_DEP_STATE_PREFLIGHT_REASON=""
# shellcheck disable=SC2034  # Read by dev.sh / dev-deps-up.sh after sourced preflight calls.
DEV_DEP_STATE_PREFLIGHT_PATH=""

# The conventional host docker daemon unix socket. docker/docker-compose.yml
# hard-mounts exactly this path into the supervisor container regardless of
# DOCKER_HOST, so its owning gid is the one that must be baked into the
# supervisor image's `docker` group via the DOCKER_GID build arg.
readonly DEV_DEPS_DOCKER_SOCKET_PATH="/var/run/docker.sock"
# Compose's documented DOCKER_GID default (docker/docker-compose.yml,
# docker/Dockerfile.supervisor). Used only as a last-resort fallback.
readonly DEV_DEPS_DOCKER_GID_DEFAULT="999"

# resolve_docker_gid prints the gid to bake into the supervisor image's
# `docker` group as the DOCKER_GID build arg. Resolution order (a strict
# superset of the historical `getent group docker` behaviour):
#
#   1. An already-set non-empty DOCKER_GID wins — the operator (or an outer
#      CI step) has deliberately chosen it.
#   2. Otherwise stat the bind-mounted host socket and use its owning gid.
#      This is the most robust source: on some runners the socket is owned by
#      a group that is NOT literally named "docker" (root group, a
#      numeric-only group, …), which `getent group docker` misses entirely
#      while a stat of the socket reflects the real owner.
#   3. Otherwise fall back to `getent group docker` (the old behaviour, kept
#      so hosts without a stat-able socket still resolve the named group).
#   4. Otherwise the compose default 999.
#
# Shares the socket -> getent -> 999 fallback chain with resolveDockerGID in
# internal/supervisor/compose_socket_integration_test.go. The two differ
# DELIBERATELY on operator precedence: these launchers honor an explicit,
# operator-set DOCKER_GID first (preserving the historical
# `${DOCKER_GID:-...}` override contract — a strict superset of the old
# getent-only behaviour), whereas the integration test treats any inherited
# DOCKER_GID as potentially stale and lets the actual socket owner win so a
# leftover value cannot silently re-introduce the EACCES crash-loop it exists
# to catch.
resolve_docker_gid() {
  if [ -n "${DOCKER_GID:-}" ]; then
    printf '%s\n' "${DOCKER_GID}"
    return 0
  fi
  local socket_gid=""
  if socket_gid="$(stat -c '%g' "$DEV_DEPS_DOCKER_SOCKET_PATH" 2>/dev/null)" \
    && [ -n "$socket_gid" ]; then
    printf '%s\n' "$socket_gid"
    return 0
  fi
  if socket_gid="$(stat -f '%g' "$DEV_DEPS_DOCKER_SOCKET_PATH" 2>/dev/null)" \
    && [ -n "$socket_gid" ]; then
    printf '%s\n' "$socket_gid"
    return 0
  fi
  local group_gid=""
  if group_gid="$(getent group docker 2>/dev/null | cut -d: -f3)" \
    && [ -n "$group_gid" ]; then
    printf '%s\n' "$group_gid"
    return 0
  fi
  printf '%s\n' "$DEV_DEPS_DOCKER_GID_DEFAULT"
}

dev_deps_container_names() {
  printf '%s\n' \
    "$DEV_DEPS_CALIBRE_CONTAINER" \
    "$DEV_DEPS_OLLAMA_CONTAINER"
}

docker_container_exists() {
  local name="${1:?container name required}"
  local container_id
  container_id="$(docker inspect --format '{{.Id}}' "$name" 2>/dev/null || true)"
  [ -n "$container_id" ]
}

docker_container_label_value() {
  local name="${1:?container name required}"
  local key="${2:?label key required}"
  docker inspect --format "{{index .Config.Labels \"$key\"}}" "$name" 2>/dev/null || true
}

docker_container_network_mode() {
  local name="${1:?container name required}"
  docker inspect --format '{{.HostConfig.NetworkMode}}' "$name" 2>/dev/null || true
}

remove_stale_managed_dev_dep_containers() {
  local context="${1:-startup}"
  local name managed_by dep_id network_mode

  for name in $(dev_deps_container_names); do
    if ! docker_container_exists "$name"; then
      continue
    fi
    managed_by="$(docker_container_label_value "$name" "managed-by")"
    dep_id="$(docker_container_label_value "$name" "lit-ledger.dep")"
    if [ "$managed_by" != "$DEV_DEPS_MANAGED_BY_LABEL" ]; then
      echo "ERROR: dev dependency container name collision during $context: $name exists but is not managed by $DEV_DEPS_MANAGED_BY_LABEL" >&2
      echo "       Remediation: stop/remove or rename that container, then retry the dev launcher." >&2
      return 1
    fi
    network_mode="$(docker_container_network_mode "$name")"
    if [ "$network_mode" != "$DEV_DEPS_NETWORK_NAME" ]; then
      echo "ERROR: dev dependency container name collision during $context: $name is managed by $DEV_DEPS_MANAGED_BY_LABEL but is attached to $network_mode (expected $DEV_DEPS_NETWORK_NAME for stale dev deps)" >&2
      echo "       Remediation: stop the non-dev stack or remove the conflicting container explicitly before retrying the dev launcher." >&2
      return 1
    fi
    echo "[dev-deps-runtime] removing stale managed dep container during $context: $name (dep=${dep_id:-unknown})" >&2
    if ! docker rm -f "$name" >/dev/null 2>&1; then
      echo "ERROR: failed to remove stale managed dep container during $context: $name" >&2
      return 1
    fi
  done

  return 0
}

remove_stale_managed_dev_dep_containers_best_effort() {
  local context="${1:-cleanup}"
  if ! remove_stale_managed_dev_dep_containers "$context"; then
    echo "[dev-deps-runtime] WARN: stale managed dep cleanup during $context did not complete cleanly" >&2
    return 1
  fi
  return 0
}

reset_dev_dep_state_preflight_result() {
  DEV_DEP_STATE_PREFLIGHT_REASON=""
  DEV_DEP_STATE_PREFLIGHT_PATH=""
}

dev_dep_state_dir_has_entries() {
  local dir="${1:?dir required}"
  local path=""
  [ -d "$dir" ] || return 1
  while IFS= read -r path; do
    [ -e "$path" ] && return 0
  done < <(find "$dir" -mindepth 1 -maxdepth 1 -print 2>/dev/null)
  return 1
}

dev_runtime_topology() {
  case "${LIT_LEDGER_DEV_DOCKER_TOPOLOGY:-}" in
    container)
      printf 'container\n'
      return 0
      ;;
    native)
      printf 'native\n'
      return 0
      ;;
  esac
  if [ -f "/.dockerenv" ] || [ -f "/run/.containerenv" ]; then
    printf 'container\n'
    return 0
  fi
  if [ -r "/proc/1/cgroup" ] && grep -Eq '(docker|containerd|kubepods|libpod)' /proc/1/cgroup 2>/dev/null; then
    printf 'container\n'
    return 0
  fi
  printf 'native\n'
}

dev_dep_state_allowlisted_paths() {
  local repo_root="${1:?repo root required}"
  printf '%s\n' \
    "$repo_root/data/calibre-config" \
    "$repo_root/data/calibre-config/Calibre Library" \
    "$repo_root/.dev/state/ollama"
}

dev_dep_state_allowlisted_container_paths() {
  printf '%s\n' \
    "/repo/data/calibre-config" \
    "/repo/data/calibre-config/Calibre Library" \
    "/repo/.dev/state/ollama"
}

dev_dep_state_path_is_allowlisted() {
  local repo_root="${1:?repo root required}"
  local candidate="${2:?candidate path required}"
  local path
  while IFS= read -r path; do
    if [ "$candidate" = "$path" ]; then
      return 0
    fi
  done < <(dev_dep_state_allowlisted_paths "$repo_root")
  return 1
}

dev_dep_state_resolved_ollama_bind_path() {
  local repo_root="${1:?repo root required}"
  if [ -n "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-}" ]; then
    printf '%s\n' "$SUPERVISOR_OLLAMA_DATA_HOST_PATH"
    return 0
  fi
  if [ -n "${LIT_LEDGER_OLLAMA_BIND_DIR:-}" ]; then
    printf '%s\n' "$LIT_LEDGER_OLLAMA_BIND_DIR"
    return 0
  fi
  printf '%s\n' "$repo_root/.dev/state/ollama"
}

dev_dep_state_should_manage_repo_ollama_bind_path() {
  local repo_root="${1:?repo root required}"
  [ "$(dev_dep_state_resolved_ollama_bind_path "$repo_root")" = "$repo_root/.dev/state/ollama" ]
}

dev_dep_state_pending_ollama_bind_cutover() {
  local repo_root="${1:?repo root required}"
  local legacy_dir=""
  if [ "${SUPERVISOR_OLLAMA_STORAGE_MODE:-bind}" != "bind" ]; then
    return 1
  fi
  if ! dev_dep_state_should_manage_repo_ollama_bind_path "$repo_root"; then
    return 1
  fi
  legacy_dir="${LIT_LEDGER_OLLAMA_LEGACY_DIR:-$repo_root/data/ollama}"
  dev_dep_state_dir_has_entries "$legacy_dir"
}

dev_dep_state_should_prepare_native_repo_ollama_bind_path() {
  local repo_root="${1:?repo root required}"
  if [ "${SUPERVISOR_OLLAMA_STORAGE_MODE:-bind}" != "bind" ]; then
    return 1
  fi
  if ! dev_dep_state_should_manage_repo_ollama_bind_path "$repo_root"; then
    return 1
  fi
  if dev_dep_state_pending_ollama_bind_cutover "$repo_root"; then
    return 1
  fi
  return 0
}

dev_dep_state_extract_unwritable_path() {
  local output="${1:-}"
  local line=""
  local detail=""
  local path=""
  while IFS= read -r line; do
    case "$line" in
      *"unable to create parent dir for "*)
        detail="${line#*ERROR: }"
        path="${detail##*unable to create parent dir for }"
        ;;
      *"unable to create "*)
        detail="${line#*ERROR: }"
        path="${detail##*unable to create }"
        ;;
      *" is not writable by "*)
        detail="${line#*ERROR: }"
        detail="${detail% is not writable by *}"
        path="${detail##*: }"
        ;;
    esac
  done <<EOF
$output
EOF
  [ -n "$path" ] || return 1
  printf '%s\n' "$path"
}

dev_dep_state_invoke_preflight_capture() {
  local repo_root="${1:?repo root required}"
  local dep_state_script="${2:?dep state script required}"
  local output_file="${3:?output file required}"
  local ollama_bind_dir=""
  local topology=""
  local had_errexit=0
  local rc=0
  topology="$(dev_runtime_topology)"
  if [ "$topology" = "native" ]; then
    ollama_bind_dir="$(dev_dep_state_resolved_ollama_bind_path "$repo_root")"
  fi
  if [[ $- == *e* ]]; then
    had_errexit=1
  fi
  set +e
  if [ "$topology" = "native" ]; then
    LIT_LEDGER_REPO_ROOT="$repo_root" \
      SUPERVISOR_OLLAMA_DATA_HOST_PATH="$ollama_bind_dir" \
      LIT_LEDGER_OLLAMA_BIND_DIR="$ollama_bind_dir" \
      SUPERVISOR_OLLAMA_STORAGE_MODE="${SUPERVISOR_OLLAMA_STORAGE_MODE:-bind}" \
      /bin/sh "$dep_state_script" >"$output_file" 2>&1
  else
    env -u SUPERVISOR_OLLAMA_DATA_HOST_PATH -u LIT_LEDGER_OLLAMA_BIND_DIR \
      LIT_LEDGER_REPO_ROOT="$repo_root" \
      SUPERVISOR_OLLAMA_STORAGE_MODE="${SUPERVISOR_OLLAMA_STORAGE_MODE:-bind}" \
      /bin/sh "$dep_state_script" >"$output_file" 2>&1
  fi
  rc=$?
  if [ "$had_errexit" -eq 1 ]; then
    set -e
  fi
  return "$rc"
}

dev_dep_state_path_owned_by() {
  local path="${1:?path required}"
  local uid="${2:?uid required}"
  local gid="${3:?gid required}"
  local actual_uid=""
  local actual_gid=""
  if actual_uid="$(stat -c '%u' "$path" 2>/dev/null)" \
    && actual_gid="$(stat -c '%g' "$path" 2>/dev/null)"; then
    :
  elif actual_uid="$(stat -f '%u' "$path" 2>/dev/null)" \
    && actual_gid="$(stat -f '%g' "$path" 2>/dev/null)"; then
    :
  else
    return 1
  fi
  [ "$actual_uid" = "$uid" ] && [ "$actual_gid" = "$gid" ]
}

dev_dep_state_is_writable_dir() {
  local dir="${1:?dir required}"
  local probe=""
  [ -d "$dir" ] || return 1
  probe="$dir/.lit-ledger-autoheal-write-test.$$"
  if ! ( : >"$probe" ) 2>/dev/null; then
    return 1
  fi
  rm -f "$probe" >/dev/null 2>&1 || true
  return 0
}

dev_dep_state_try_host_mode_repair() {
  local repo_root="${1:?repo root required}"
  local uid="${2:?uid required}"
  local gid="${3:?gid required}"
  local path=""
  while IFS= read -r path; do
    if [ "$path" = "$repo_root/.dev/state/ollama" ] && dev_dep_state_pending_ollama_bind_cutover "$repo_root"; then
      continue
    fi
    mkdir -p "$path" >/dev/null 2>&1 || true
    if [ -d "$path" ] && dev_dep_state_path_owned_by "$path" "$uid" "$gid"; then
      chmod 0775 "$path" >/dev/null 2>&1 || true
    fi
  done < <(dev_dep_state_allowlisted_paths "$repo_root")
}

dev_dep_state_try_docker_ownership_repair() {
  local repo_root="${1:?repo root required}"
  local uid="${2:?uid required}"
  local gid="${3:?gid required}"
  local container_path_args=(
    "/repo/data/calibre-config"
    "/repo/data/calibre-config/Calibre Library"
  )
  if ! dev_dep_state_pending_ollama_bind_cutover "$repo_root"; then
    container_path_args+=("/repo/.dev/state/ollama")
  fi
  docker run --rm \
    -u 0:0 \
    -v "$repo_root:/repo" \
    "$DEV_DEP_STATE_AUTOHEAL_IMAGE" \
    /bin/sh -eu -c '
uid="$1"
gid="$2"
shift 2
for path in "$@"; do
  mkdir -p "$path"
  chown -R "$uid:$gid" "$path"
  find "$path" -type d -exec chmod 0775 {} +
  find "$path" -type f -exec chmod u+rw,g+rw {} +
done
' sh "$uid" "$gid" "${container_path_args[@]}"
}

attempt_native_dev_dep_state_autoheal() {
  local repo_root="${1:?repo root required}"
  local target_path="${2:?target path required}"
  local uid=""
  local gid=""
  uid="$(id -u)"
  gid="$(id -g)"

  dev_dep_state_try_host_mode_repair "$repo_root" "$uid" "$gid"
  if dev_dep_state_is_writable_dir "$target_path"; then
    echo "[dev-deps-runtime] native-dev dep-state ownership auto-heal repaired $target_path via host mode fix" >&2
    return 0
  fi

  if ! command -v docker >/dev/null 2>&1; then
    echo "ERROR: native-dev dep-state ownership auto-heal requires docker to repair $target_path when host chmod cannot" >&2
    return 1
  fi
  if ! docker info >/dev/null 2>&1; then
    echo "ERROR: native-dev dep-state ownership auto-heal requires a reachable docker daemon to repair $target_path" >&2
    return 1
  fi

  echo "[dev-deps-runtime] native-dev dep-state ownership auto-heal falling back to docker helper for bounded repo-backed paths" >&2
  if ! dev_dep_state_try_docker_ownership_repair "$repo_root" "$uid" "$gid"; then
    echo "ERROR: docker helper failed while repairing native-dev dep-state ownership for $target_path" >&2
    return 1
  fi
  if ! dev_dep_state_is_writable_dir "$target_path"; then
    echo "ERROR: docker helper completed, but $target_path is still not writable by ${uid}:${gid}" >&2
    return 1
  fi
  echo "[dev-deps-runtime] native-dev dep-state ownership auto-heal repaired $target_path via docker helper" >&2
  return 0
}

run_dev_dep_state_preflight() {
  local repo_root="${1:?repo root required}"
  local dep_state_script="${2:-$repo_root/scripts/dep-state-init.sh}"
  local output_file=""
  local preflight_output=""
  local unwritable_path=""
  local topology=""

  reset_dev_dep_state_preflight_result
  if [ ! -f "$dep_state_script" ]; then
    echo "ERROR: dep state init script missing: $dep_state_script" >&2
    return 1
  fi

  echo "[dev-deps-runtime] running dep state preflight via scripts/dep-state-init.sh" >&2
  output_file="$(mktemp)"
  if dev_dep_state_invoke_preflight_capture "$repo_root" "$dep_state_script" "$output_file"; then
    rm -f "$output_file"
    return 0
  fi
  preflight_output="$(cat "$output_file")"
  rm -f "$output_file"

  topology="$(dev_runtime_topology)"
  unwritable_path="$(dev_dep_state_extract_unwritable_path "$preflight_output" || true)"
  if [ "$topology" = "native" ] \
    && [ -n "$unwritable_path" ] \
    && dev_dep_state_path_is_allowlisted "$repo_root" "$unwritable_path"; then
    printf '%s\n' "$preflight_output" >&2
    echo "[dev-deps-runtime] native-dev dep-state preflight hit repo-backed ownership drift at $unwritable_path; attempting one bounded auto-heal pass" >&2
    if ! attempt_native_dev_dep_state_autoheal "$repo_root" "$unwritable_path"; then
      # shellcheck disable=SC2034  # Read by sourced callers after this function returns.
      DEV_DEP_STATE_PREFLIGHT_REASON="dep-state-autoheal-failed"
      # shellcheck disable=SC2034  # Read by sourced callers after this function returns.
      DEV_DEP_STATE_PREFLIGHT_PATH="$unwritable_path"
      echo "ERROR: dep state auto-heal failed before docker compose bring-up" >&2
      echo "       path: $unwritable_path" >&2
      echo "       Remediation: repair ownership for the bounded native-dev dep paths and retry." >&2
      echo "                    Allowlisted paths: $repo_root/data/calibre-config, $repo_root/data/calibre-config/Calibre Library, $repo_root/.dev/state/ollama" >&2
      echo "                    Production/standalone dep state ownership is never auto-mutated." >&2
      return 1
    fi

    echo "[dev-deps-runtime] re-running dep state preflight after native-dev ownership auto-heal" >&2
    output_file="$(mktemp)"
    if dev_dep_state_invoke_preflight_capture "$repo_root" "$dep_state_script" "$output_file"; then
      rm -f "$output_file"
      return 0
    fi
    preflight_output="$(cat "$output_file")"
    rm -f "$output_file"
    printf '%s\n' "$preflight_output" >&2
    # shellcheck disable=SC2034  # Read by sourced callers after this function returns.
    DEV_DEP_STATE_PREFLIGHT_REASON="dep-state-autoheal-failed"
    # shellcheck disable=SC2034  # Read by sourced callers after this function returns.
    DEV_DEP_STATE_PREFLIGHT_PATH="$unwritable_path"
    echo "ERROR: dep state auto-heal did not resolve startup preflight for $unwritable_path" >&2
    echo "       Remediation: inspect the failure above, repair the bounded native-dev dep paths explicitly, then retry." >&2
    return 1
  fi

  printf '%s\n' "$preflight_output" >&2
  echo "ERROR: dep state preflight failed before docker compose bring-up" >&2
  return 1
}
