#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
DOCKERFILE="$REPO_ROOT/docker/Dockerfile.supervisor"

fail() {
  printf 'FAIL: %s\n' "$1" >&2
  exit 1
}

require_literal() {
  local literal="$1" description="$2"
  if ! grep -Fq -- "$literal" "$DOCKERFILE"; then
    fail "docker/Dockerfile.supervisor missing $description: $literal"
  fi
}

# shellcheck disable=SC2016 # These are Dockerfile literals, not shell expansions in this test.
require_literal 'runtime_group="$(awk -F: -v gid="${RUNTIME_GID}"' 'RUNTIME_GID lookup before addgroup'
# shellcheck disable=SC2016
require_literal 'docker_group="$(awk -F: -v gid="${DOCKER_GID}"' 'DOCKER_GID lookup before addgroup'
# shellcheck disable=SC2016
require_literal 'if [ -z "${runtime_group}" ]; then addgroup -g "${RUNTIME_GID}" runtime && runtime_group=runtime; fi' 'runtime group creation only when gid is unused'
# shellcheck disable=SC2016
require_literal 'if [ -z "${docker_group}" ]; then addgroup -g "${DOCKER_GID}" docker && docker_group=docker; fi' 'docker group creation only when gid is unused'
# shellcheck disable=SC2016
require_literal 'adduser -S -u "${RUNTIME_UID}" -G "${runtime_group}" supervisor' 'supervisor primary group resolved from RUNTIME_GID'
# shellcheck disable=SC2016
require_literal 'addgroup supervisor "${docker_group}"' 'supervisor supplementary group resolved from DOCKER_GID'
# shellcheck disable=SC2016
require_literal 'chown supervisor:"${runtime_group}" /run/lit-ledger' 'socket directory chown uses resolved runtime group'

# shellcheck disable=SC2016 # Dockerfile literal, not shell expansion.
if grep -Fq '&& addgroup -g "${DOCKER_GID}" docker' "$DOCKERFILE"; then
  fail 'docker group must not be created unconditionally; gid 999 already exists in alpine:3.24'
fi

printf 'PASS: supervisor Dockerfile tolerates existing numeric runtime/docker groups\n'
