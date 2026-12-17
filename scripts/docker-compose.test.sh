#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
DOCKERFILE="$REPO_ROOT/docker/Dockerfile"
COMPOSE_FILE="$REPO_ROOT/docker/docker-compose.yml"

contract_init "Docker compose and runtime data path configuration"

contract_assert_file_exists "$DOCKERFILE" "docker/Dockerfile must exist"
contract_assert_file_exists "$COMPOSE_FILE" "docker/docker-compose.yml must exist"

extract_dockerfile_var() {
  local var_name="$1"
  local out_var="$2"
  local token grep_stderr grep_out rc=0
  if ! contract_assign_temp_file \
    grep_stderr \
    "extract_dockerfile_var grep stderr temp file must be creatable for ${var_name}" \
    "$DOCKERFILE" \
    "tempfile"; then
    printf -v "$out_var" '%s' ''
    return 0
  fi
  # Discriminate grep exit codes explicitly. The previous `|| true` at the
  # end of the pipeline silenced exit 2 (invalid regex, I/O), which on
  # variable-name input rarely matters but would confuse debugging.
  grep_out="$(grep -oE -- "${var_name}=[^[:space:]\\]+" "$DOCKERFILE" 2>"$grep_stderr")" || rc=$?
  local stderr_output
  stderr_output="$(cat "$grep_stderr")"
  rm -f "$grep_stderr"
  case "$rc" in
    0) ;;
    1)
      printf -v "$out_var" '%s' ''
      return 0
      ;;
    *)
      local stderr_first_line="${stderr_output%%$'\n'*}"
      contract_record_failure \
        "extract_dockerfile_var grep error for ${var_name}" \
        "$DOCKERFILE" \
        "grep-error" \
        "${var_name}=... (exit=$rc stderr=${stderr_first_line})"
      printf -v "$out_var" '%s' ''
      return 0
      ;;
  esac
  token="$(printf '%s\n' "$grep_out" | head -n1)"
  token="${token#"${var_name}"=}"
  token="${token%\"}"
  token="${token#\"}"
  token="${token%\'}"
  token="${token#\'}"
  printf -v "$out_var" '%s' "$token"
}

if [[ -f "$DOCKERFILE" ]]; then
  extract_dockerfile_var "DATA_DIR" docker_data_dir
  extract_dockerfile_var "DB_PATH" docker_db_path

  if grep -Eiq '[[:space:]]go\.sum([[:space:]\\]|$)' "$DOCKERFILE"; then
    if [[ ! -f "$REPO_ROOT/go.sum" ]]; then
      contract_record_failure "Dockerfile expects go.sum but repo go.sum is missing" \
          "$DOCKERFILE" "path" "$REPO_ROOT/go.sum"
    fi
  fi
else
  docker_data_dir=""
  docker_db_path=""
fi

if [[ -f "$COMPOSE_FILE" ]]; then
  compose_data_dir="$(awk '/^[[:space:]]+DATA_DIR:[[:space:]]+/ {print $2; exit}' "$COMPOSE_FILE")"
  compose_db_path="$(awk '/^[[:space:]]+DB_PATH:[[:space:]]+/ {print $2; exit}' "$COMPOSE_FILE")"
  # App data lives in the `app-data` Docker named volume (NOT a host ./data
  # bind): Docker seeds it from the image's chowned /app/data so the non-root
  # appuser can write it with zero operator config. Parse the named-volume
  # mount target (`- app-data:<target>`) and cross-check it against DATA_DIR
  # below. A regression to a host `<repo-root>/data:/app/data` bind would leave
  # compose_mount_target empty and fail the "could not parse" check below; the
  # Go contract (docker/supervisor_compose_contract_test.go) also forbids it.
  compose_mount_target="$(sed -nE 's|^[[:space:]]*-[[:space:]]*app-data:([^[:space:]]+).*|\1|p' "$COMPOSE_FILE" | head -n1)"

  compose_images=()
  while IFS= read -r image; do
    [[ -z "$image" ]] && continue
    compose_images+=("$image")
  done <<< "$(awk '/^[[:space:]]+image:[[:space:]]+/ {print $2}' "$COMPOSE_FILE")"

  if [[ ${#compose_images[@]} -eq 0 ]]; then
    contract_record_failure "no image entries found in compose file" \
        "$COMPOSE_FILE" "pattern" '^[[:space:]]+image:[[:space:]]+'
  fi

  for raw_image in "${compose_images[@]+"${compose_images[@]}"}"; do
    image="$raw_image"
    image="${image%\"}"
    image="${image#\"}"
    image="${image%\'}"
    image="${image#\'}"

    if [[ "$image" == *":latest" ]]; then
      contract_record_failure "image uses forbidden ':latest' tag (use an explicit version tag or digest)" \
          "$COMPOSE_FILE" "image" "$image"
      continue
    fi

    # Validate digest: @sha256:... or @sha512:... with hex suffix.
    if [[ "$image" =~ @(sha256|sha512):[a-fA-F0-9]+$ ]]; then
      continue
    fi

    image_basename="${image##*/}"
    if [[ "$image_basename" != *:* ]]; then
      contract_record_failure "image is not pinned with an explicit tag or digest (use ':1.2.3' or '@sha256:...')" \
          "$COMPOSE_FILE" "image" "$image"
    fi
  done
else
  compose_data_dir=""
  compose_db_path=""
  compose_mount_target=""
fi

if [[ -f "$DOCKERFILE" && ( -z "$docker_data_dir" || -z "$docker_db_path" ) ]]; then
  contract_record_failure "could not parse DATA_DIR/DB_PATH from Dockerfile" \
      "$DOCKERFILE" "pattern" "DATA_DIR=... / DB_PATH=..."
fi

if [[ -f "$COMPOSE_FILE" && ( -z "$compose_data_dir" || -z "$compose_db_path" || -z "$compose_mount_target" ) ]]; then
  contract_record_failure "could not parse DATA_DIR/DB_PATH/data bind mount from compose file" \
      "$COMPOSE_FILE" "pattern" "DATA_DIR: ... / DB_PATH: ... / - app-data:<target>"
fi

if [[ -n "$compose_data_dir" && -n "$docker_data_dir" && "$compose_data_dir" != "$docker_data_dir" ]]; then
  contract_record_failure "compose DATA_DIR does not match Dockerfile DATA_DIR" \
      "$COMPOSE_FILE" "mismatch" "compose=$compose_data_dir dockerfile=$docker_data_dir"
fi

if [[ -n "$compose_mount_target" && -n "$compose_data_dir" && "$compose_mount_target" != "$compose_data_dir" ]]; then
  contract_record_failure "compose data bind mount target does not match DATA_DIR" \
      "$COMPOSE_FILE" "mismatch" "mount=$compose_mount_target data_dir=$compose_data_dir"
fi

if [[ -n "$compose_db_path" && -n "$docker_db_path" && "$compose_db_path" != "$docker_db_path" ]]; then
  contract_record_failure "compose DB_PATH does not match Dockerfile DB_PATH" \
      "$COMPOSE_FILE" "mismatch" "compose=$compose_db_path dockerfile=$docker_db_path"
fi

if [[ -n "$compose_db_path" && -n "$compose_data_dir" ]]; then
  case "$compose_db_path" in
    "$compose_data_dir"/*) ;;
    *)
      contract_record_failure "compose DB_PATH is not inside DATA_DIR" \
          "$COMPOSE_FILE" "mismatch" "db_path=$compose_db_path data_dir=$compose_data_dir"
      ;;
  esac
fi

contract_finish
