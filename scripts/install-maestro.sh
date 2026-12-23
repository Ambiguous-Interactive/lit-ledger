#!/usr/bin/env bash
set -euo pipefail

# install-maestro.sh — download the Maestro CLI release archive, verify
# its pinned sha256, unpack it, and register the binary on GITHUB_PATH.
#
# Extracted from the `Install Maestro` step of the
# `android-emulator-sign-in` job in .github/workflows/mobile-e2e.yml
# (the runner-specific `Enable KVM` step stays inline) so the
# download/verify/unpack sequence lives in a runnable, testable script
# instead of inline workflow YAML. The checksum check is fail-closed: a
# mismatched archive is deleted and nothing is installed.
#
# Usage:
#   bash scripts/install-maestro.sh
#
# Inputs travel via env — never as interpolated run-line text:
#   MAESTRO_VERSION      (required) Maestro CLI release version; the
#                        download URL derives cli-<version> from it
#   MAESTRO_SHA256       (required) sha256 of that release's maestro.zip
#   MAESTRO_DOWNLOAD_URL override the archive URL (tests point it at a
#                        file:// fixture; default: the maestro release)
#   MAESTRO_INSTALL_DIR  where to unpack (default: $RUNNER_TEMP, or a
#                        fresh temp directory for local runs)
#   GITHUB_PATH          when set, <install-dir>/maestro/bin is appended;
#                        when unset (local runs) the directory is printed
#
# Exit codes: 2 usage error (unexpected arguments, malformed
# MAESTRO_VERSION or MAESTRO_SHA256); 1 missing required env, failed
# download, checksum mismatch, or unexpected archive layout.

if [[ $# -gt 0 ]]; then
    echo "install-maestro: usage: $0 (inputs travel via env: MAESTRO_VERSION, MAESTRO_SHA256)" >&2
    exit 2
fi

if [[ -z "${MAESTRO_VERSION:-}" ]]; then
    echo "install-maestro: MAESTRO_VERSION must name the Maestro CLI release (e.g. 2.13.0)" >&2
    exit 1
fi
if [[ -z "${MAESTRO_SHA256:-}" ]]; then
    echo "install-maestro: MAESTRO_SHA256 must hold the release zip's sha256 digest" >&2
    exit 1
fi
if [[ ! "$MAESTRO_VERSION" =~ ^[0-9A-Za-z._-]+$ ]]; then
    echo "install-maestro: MAESTRO_VERSION must be a bare release tag, got: $MAESTRO_VERSION" >&2
    exit 2
fi
if [[ ! "$MAESTRO_SHA256" =~ ^[0-9a-fA-F]{64}$ ]]; then
    echo "install-maestro: MAESTRO_SHA256 must be a 64-hex-char sha256 digest, got: $MAESTRO_SHA256" >&2
    exit 2
fi

install_dir="${MAESTRO_INSTALL_DIR:-${RUNNER_TEMP:-}}"
if [[ -z "$install_dir" ]]; then
    install_dir="$(mktemp -d "${TMPDIR:-/tmp}/install-maestro.XXXXXX")"
fi
mkdir -p "$install_dir"
install_dir="$(cd "$install_dir" && pwd -P)"

download_url="${MAESTRO_DOWNLOAD_URL:-https://github.com/mobile-dev-inc/maestro/releases/download/cli-$MAESTRO_VERSION/maestro.zip}"
zip_path="$install_dir/maestro.zip"

if ! curl -fsSL -o "$zip_path" "$download_url"; then
    echo "install-maestro: download failed: $download_url" >&2
    exit 1
fi

# Fail closed: anything but the verified digest refuses to install.
if ! printf '%s  %s\n' "$MAESTRO_SHA256" "$zip_path" | sha256sum --check; then
    echo "install-maestro: sha256 mismatch for $zip_path (expected $MAESTRO_SHA256); refusing to install" >&2
    rm -f -- "$zip_path"
    exit 1
fi

# Extract into a clean directory so a stale maestro/bin/maestro from a
# previous install cannot mask an archive whose layout changed.
rm -rf "${install_dir:?}/maestro"
unzip -q "$zip_path" -d "$install_dir"
bin_dir="$install_dir/maestro/bin"
if [[ ! -x "$bin_dir/maestro" ]]; then
    echo "install-maestro: $bin_dir/maestro missing after unpacking; the upstream archive layout changed" >&2
    exit 1
fi

if [[ -n "${GITHUB_PATH:-}" ]]; then
    printf '%s\n' "$bin_dir" >> "$GITHUB_PATH"
else
    echo "install-maestro: GITHUB_PATH not set (local run); add $bin_dir to your PATH to use maestro"
fi
