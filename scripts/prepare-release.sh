#!/usr/bin/env bash
set -euo pipefail

# prepare-release.sh — verify the release toolchain and export the
# container image name for the release workflow.
#
# Extracted from the `Prepare release tools and image name` step
# (id: release) of .github/workflows/release.yml so the checks live in
# a runnable, testable script instead of inline workflow YAML.
#
# Usage:
#   bash scripts/prepare-release.sh
#
# Inputs travel via env — never as interpolated run-line text:
#   SYFT_PATH         (required) path to the syft binary installed by
#                     the anchore/sbom-action step, which must run first
#   GITHUB_REPOSITORY (required) owner/name repository; lowercased into
#                     the GHCR image path
#   GITHUB_PATH       when set, syft's directory is appended so
#                     GoReleaser finds the binary; when unset (local
#                     runs) the directory is printed instead
#   GITHUB_OUTPUT     when set, image=ghcr.io/<lowercased repo> is
#                     appended; when unset (local runs) the image name
#                     is printed instead
#
# Exit codes: 2 usage error (unexpected arguments); 1 missing
# SYFT_PATH or GITHUB_REPOSITORY, or syft missing/not executable.

if [[ $# -gt 0 ]]; then
    echo "prepare-release: usage: $0 (inputs travel via env: SYFT_PATH, GITHUB_REPOSITORY)" >&2
    exit 2
fi

if [[ -z "${SYFT_PATH:-}" ]]; then
    echo "prepare-release: SYFT_PATH must hold the syft binary path from the 'Install Syft' step" >&2
    exit 1
fi
if [[ -z "${GITHUB_REPOSITORY:-}" ]]; then
    echo "prepare-release: GITHUB_REPOSITORY must name owner/repo for the GHCR image path" >&2
    exit 1
fi

# Same presence gate the inline step had: syft must already be on disk.
if ! test -x "$SYFT_PATH"; then
    echo "prepare-release: syft is not executable at SYFT_PATH=$SYFT_PATH; the 'Install Syft' step must run first" >&2
    exit 1
fi

syft_dir="$(dirname "$SYFT_PATH")"
image_repo="${GITHUB_REPOSITORY,,}"

if [[ -n "${GITHUB_PATH:-}" ]]; then
    printf '%s\n' "$syft_dir" >> "$GITHUB_PATH"
else
    echo "prepare-release: GITHUB_PATH not set (local run); syft directory: $syft_dir"
fi

if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
    printf 'image=ghcr.io/%s\n' "$image_repo" >> "$GITHUB_OUTPUT"
else
    echo "prepare-release: GITHUB_OUTPUT not set (local run); image would be ghcr.io/$image_repo"
fi
