#!/usr/bin/env bash
set -euo pipefail

readonly RELEASE_WORKFLOW=".github/workflows/release.yml"

if [[ ! -f "$RELEASE_WORKFLOW" ]]; then
    echo "missing $RELEASE_WORKFLOW" >&2
    exit 1
fi

if ! grep -q 'goreleaser/goreleaser-action' "$RELEASE_WORKFLOW"; then
    echo "release workflow must use goreleaser action" >&2
    exit 1
fi

if ! grep -q 'fetch-depth: 0' "$RELEASE_WORKFLOW"; then
    echo "release workflow must checkout with fetch-depth: 0" >&2
    exit 1
fi

if ! grep -Eq '^[[:space:]]*id-token:[[:space:]]*write' "$RELEASE_WORKFLOW"; then
    echo "release workflow must grant id-token: write for attestations" >&2
    exit 1
fi

if ! grep -Eq '^[[:space:]]*attestations:[[:space:]]*write' "$RELEASE_WORKFLOW"; then
    echo "release workflow must grant attestations: write" >&2
    exit 1
fi

if ! grep -q 'linux/amd64,linux/arm64' "$RELEASE_WORKFLOW"; then
    echo "release workflow must push multi-arch docker images" >&2
    exit 1
fi

echo "release contracts passed"
