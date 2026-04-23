#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly RELEASE_WORKFLOW=".github/workflows/release.yml"

contract_init "release contracts"

contract_assert_file_exists "$RELEASE_WORKFLOW" "release workflow file must exist"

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

contract_finish
