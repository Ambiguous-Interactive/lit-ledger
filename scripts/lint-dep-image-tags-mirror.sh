#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

if (cd "$REPO_ROOT" && go run ./cmd/generate-dep-image-tags -check); then
    printf '%s\n' '[lint-dep-image-tags-mirror] OK: dependency image anchors are current'
else
    printf '%s\n' "[lint-dep-image-tags-mirror] FAIL: run \`make generate-dep-image-tags\`" >&2
    exit 1
fi
