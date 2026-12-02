#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly RELEASE_WORKFLOW=".github/workflows/release.yml"
readonly CI_WORKFLOW=".github/workflows/ci.yml"
readonly GORELEASER_CONFIG=".goreleaser.yml"
readonly DOCKERFILE="docker/Dockerfile"

contract_init "release contracts"

contract_assert_file_exists "$RELEASE_WORKFLOW" "release workflow file must exist"
contract_assert_file_exists "$GORELEASER_CONFIG" "goreleaser config must exist"
contract_assert_file_exists "$DOCKERFILE" "docker image build file must exist"

assert_fixed_string_in_file 'goreleaser/goreleaser-action' \
    "release workflow must use goreleaser action" "$RELEASE_WORKFLOW"
assert_fixed_string_in_file 'fetch-depth: 0' \
    "release workflow must checkout with fetch-depth: 0" "$RELEASE_WORKFLOW"
assert_pattern_in_file '^[[:space:]]*id-token:[[:space:]]*write' \
    "release workflow must grant id-token: write for attestations" "$RELEASE_WORKFLOW"
assert_pattern_in_file '^[[:space:]]*attestations:[[:space:]]*write' \
    "release workflow must grant attestations: write" "$RELEASE_WORKFLOW"
assert_fixed_string_in_file 'linux/amd64,linux/arm64' \
    "release workflow must push multi-arch docker images" "$RELEASE_WORKFLOW"
assert_fixed_string_in_file "\${GITHUB_REPOSITORY,,}" \
    "release workflow must lowercase the GHCR image path" "$RELEASE_WORKFLOW"
assert_fixed_string_in_file 'dist/*_windows_arm64.zip' \
    "CI must verify and upload a Windows ARM64 release archive" "$CI_WORKFLOW"
assert_fixed_string_in_file './release-snapshot/unpacked/lit-ledger.exe' \
    "native Windows smoke test must start the executable from the release archive" "$CI_WORKFLOW"
assert_fixed_string_in_file "path: \${{ runner.temp }}/lit-ledger-release-build" \
    "release snapshot must save a dedicated Go build cache" "$CI_WORKFLOW"
assert_fixed_string_in_file "GOCACHE: \${{ runner.temp }}/lit-ledger-release-build" \
    "GoReleaser must write to the dedicated release snapshot cache" "$CI_WORKFLOW"
assert_fixed_string_in_file "name: lit-ledger-windows-arm64-release-attempt-\${{ github.run_attempt }}" \
    "snapshot reruns must keep separately named archives" "$CI_WORKFLOW"
assert_fixed_string_in_file "artifact-ids: \${{ needs.release-snapshot.outputs.windows-artifact-id }}" \
    "native Windows smoke must use the archive ID from its snapshot dependency" "$CI_WORKFLOW"
assert_fixed_string_in_file 'cache-dependency-path: package-lock.json' \
    "release workflow npm cache must key from root workspace lockfile" "$RELEASE_WORKFLOW"
assert_absent_fixed_string_in_file 'cache-dependency-path: web/package-lock.json' \
    "release workflow must not cache against web-local lockfile for release builds" "$RELEASE_WORKFLOW"

assert_fixed_string_in_file 'RUN npm ci' \
    "Docker frontend build must install from the root workspace" "$DOCKERFILE"
assert_fixed_string_in_file 'RUN npm run build:packages' \
    "Docker frontend build must build shared packages before web" "$DOCKERFILE"
assert_fixed_string_in_file 'RUN npm run build --workspace web' \
    "Docker frontend build must build the web workspace from root" "$DOCKERFILE"
assert_absent_fixed_string_in_file 'WORKDIR /app/web' \
    "Docker frontend build must not switch into web for npm install/build" "$DOCKERFILE"
assert_absent_fixed_string_in_file 'COPY web/package.json web/package-lock.json ./' \
    "Docker frontend build must not copy only web-local npm manifests" "$DOCKERFILE"

assert_fixed_string_in_file '    - npm ci' \
    "GoReleaser must install from the root workspace" "$GORELEASER_CONFIG"
assert_fixed_string_in_file '    - npm run build:packages' \
    "GoReleaser must build shared packages before web" "$GORELEASER_CONFIG"
assert_fixed_string_in_file '    - npm run build --workspace web' \
    "GoReleaser must build the web workspace from root" "$GORELEASER_CONFIG"
assert_absent_fixed_string_in_file 'npm --prefix web ci' \
    "GoReleaser must not use web-local npm ci" "$GORELEASER_CONFIG"
assert_absent_fixed_string_in_file 'npm --prefix web run build' \
    "GoReleaser must not use web-local npm build" "$GORELEASER_CONFIG"

contract_finish
