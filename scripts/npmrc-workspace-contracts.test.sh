#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

contract_init "npmrc workspace locality contracts"

while IFS= read -r -d '' npmrc_path; do
  rel_path="${npmrc_path#"$REPO_ROOT"/}"
  case "$rel_path" in
    .npmrc)
      ;;
    *)
      contract_record_failure \
        "workspace-local .npmrc files are forbidden; keep npm policy at the repo root" \
        "$rel_path" \
        "workspace-npmrc" \
        "move this config to .npmrc or add an explicit exemption to scripts/npmrc-workspace-contracts.test.sh"
      ;;
  esac
done < <(
  find "$REPO_ROOT" \
    -path '*/node_modules' -prune \
    -o -name .npmrc -print0
)

contract_finish
