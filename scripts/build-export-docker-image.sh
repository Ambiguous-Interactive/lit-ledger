#!/usr/bin/env bash
set -euo pipefail

# Builds the production Docker image from a public-export directory
# (Focus item O6b, #373). This script is the one source of truth for the
# gate command: scripts/export-public-tree.sh --gates calls it as the
# export suite's Docker image build gate, and CI's export-verification
# job (.github/workflows/ci.yml) calls it for the authoritative run,
# because the devcontainer has no Docker daemon.
#
# Usage:
#   scripts/build-export-docker-image.sh <export-dir>

if (( $# != 1 )); then
    echo "usage: scripts/build-export-docker-image.sh <export-dir>" >&2
    exit 2
fi

export_dir="$1"
# The provenance marker is what makes the directory a verified export:
# a source checkout also holds docker/Dockerfile, and building it here
# would read as if the export had been validated when it was not.
if [[ ! -f "$export_dir/.public-export.json" ]]; then
    echo "build-export-docker-image: '$export_dir' must be a public-export directory holding .public-export.json (run scripts/export-public-tree.sh first)" >&2
    exit 1
fi
if [[ ! -f "$export_dir/docker/Dockerfile" ]]; then
    echo "build-export-docker-image: '$export_dir' must be a public-export directory holding docker/Dockerfile" >&2
    exit 1
fi

# The image build needs the whole export as its context: the Dockerfile
# builds the frontend from the workspace manifests and the Go server
# with the embedded assets. Building from the export directory proves
# the fresh-commit cutover (O7, #376) would ship a buildable tree, not
# just a tracked-tree superset of one.
cd "$export_dir"
docker build --file docker/Dockerfile --tag lit-ledger-export:export-gate .
