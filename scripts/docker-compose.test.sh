#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
DOCKERFILE="$REPO_ROOT/docker/Dockerfile"
COMPOSE_FILE="$REPO_ROOT/docker/docker-compose.yml"

extract_dockerfile_var() {
  local var_name="$1"
  local token
  token="$(grep -oE "${var_name}=[^[:space:]\\]+" "$DOCKERFILE" | head -n1 || true)"
  token="${token#"${var_name}"=}"
  token="${token%\"}"
  token="${token#\"}"
  token="${token%\'}"
  token="${token#\'}"
  printf '%s\n' "$token"
}

docker_data_dir="$(extract_dockerfile_var "DATA_DIR")"
docker_db_path="$(extract_dockerfile_var "DB_PATH")"

if grep -Eiq '[[:space:]]go\.sum([[:space:]\\]|$)' "$DOCKERFILE"; then
  if [[ ! -f "$REPO_ROOT/go.sum" ]]; then
    echo "FAIL: $DOCKERFILE expects go.sum but $REPO_ROOT/go.sum is missing"
    exit 1
  fi
fi

compose_data_dir="$(awk '/^[[:space:]]+DATA_DIR:[[:space:]]+/ {print $2; exit}' "$COMPOSE_FILE")"
compose_db_path="$(awk '/^[[:space:]]+DB_PATH:[[:space:]]+/ {print $2; exit}' "$COMPOSE_FILE")"
compose_mount_target="$(sed -nE 's|^[[:space:]]*-[[:space:]]*\./data:([^[:space:]]+).*|\1|p' "$COMPOSE_FILE" | head -n1)"

compose_images=()
while IFS= read -r image; do
  [[ -z "$image" ]] && continue
  compose_images+=("$image")
done <<< "$(awk '/^[[:space:]]+image:[[:space:]]+/ {print $2}' "$COMPOSE_FILE")"

if [[ ${#compose_images[@]} -eq 0 ]]; then
  echo "FAIL: no image entries found in $COMPOSE_FILE"
  exit 1
fi

for raw_image in "${compose_images[@]}"; do
  image="$raw_image"
  image="${image%\"}"
  image="${image#\"}"
  image="${image%\'}"
  image="${image#\'}"

  if [[ "$image" == *":latest" ]]; then
    echo "FAIL: image uses forbidden ':latest' tag in $COMPOSE_FILE"
    echo "  image: $image"
    echo "  Use an explicit version tag or digest."
    exit 1
  fi

  # Validate digest: @sha256:... or @sha512:... with hex suffix.
  if [[ "$image" =~ @(sha256|sha512):[a-fA-F0-9]+$ ]]; then
    continue
  fi

  image_basename="${image##*/}"
  if [[ "$image_basename" != *:* ]]; then
    echo "FAIL: image is not pinned with an explicit tag or digest in $COMPOSE_FILE"
    echo "  image: $image"
    echo "  Add a version tag (for example ':1.2.3') or an immutable digest ('@sha256:...')."
    exit 1
  fi
done

if [[ -z "$docker_data_dir" || -z "$docker_db_path" ]]; then
  echo "FAIL: could not parse DATA_DIR/DB_PATH from $DOCKERFILE"
  exit 1
fi

if [[ -z "$compose_data_dir" || -z "$compose_db_path" || -z "$compose_mount_target" ]]; then
  echo "FAIL: could not parse DATA_DIR/DB_PATH/./data mount from $COMPOSE_FILE"
  exit 1
fi

if [[ "$compose_data_dir" != "$docker_data_dir" ]]; then
  echo "FAIL: compose DATA_DIR does not match Dockerfile DATA_DIR"
  echo "  compose:    $compose_data_dir"
  echo "  Dockerfile: $docker_data_dir"
  exit 1
fi

if [[ "$compose_mount_target" != "$compose_data_dir" ]]; then
  echo "FAIL: compose ./data mount target does not match DATA_DIR"
  echo "  mount target: $compose_mount_target"
  echo "  DATA_DIR:     $compose_data_dir"
  exit 1
fi

if [[ "$compose_db_path" != "$docker_db_path" ]]; then
  echo "FAIL: compose DB_PATH does not match Dockerfile DB_PATH"
  echo "  compose:    $compose_db_path"
  echo "  Dockerfile: $docker_db_path"
  exit 1
fi

case "$compose_db_path" in
  "$compose_data_dir"/*) ;;
  *)
    echo "FAIL: compose DB_PATH is not inside DATA_DIR"
    echo "  DB_PATH:  $compose_db_path"
    echo "  DATA_DIR: $compose_data_dir"
    exit 1
    ;;
esac

echo "PASS: Docker compose and runtime data path configuration are consistent"
