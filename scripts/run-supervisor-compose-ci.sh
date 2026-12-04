#!/usr/bin/env bash
set -euo pipefail

if [[ ${RUN_DOCKER_INTEGRATION:-} != 1 ]]; then
    echo 'Set RUN_DOCKER_INTEGRATION=1 on a disposable Docker host and checkout. The test removes the Compose volumes and may migrate repository-local dependency state.' >&2
    exit 1
fi

CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
docker compose version
docker info --format 'Docker server {{.ServerVersion}}'

exec go test -tags=docker_integration -timeout=10m -count=1 \
    -run='^TestSupervisorComposeSocket' ./internal/supervisor/...
