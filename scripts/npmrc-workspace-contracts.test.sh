#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

contract_init "npmrc workspace locality contracts"

# Nested git worktrees (agents create them under `.claude/worktrees/`) are
# checkouts of OTHER revisions that happen to live inside this directory tree.
# A `.npmrc` from a pre-policy revision sitting in one is not a violation of
# this checkout's policy, so scanning it turns any open agent worktree into a
# spurious failure. `git worktree list` is the authoritative enumeration —
# preferred over pruning a hardcoded path, so a worktree created anywhere is
# handled. Detached/administrative states that make the command fail leave the
# prune list empty and the scan behaves as before.
collect_nested_worktree_prunes() {
  local line worktree_path
  while IFS= read -r line; do
    [[ "$line" == worktree\ * ]] || continue
    worktree_path="${line#worktree }"
    [[ "$worktree_path" == "$REPO_ROOT" ]] && continue
    [[ "$worktree_path" == "$REPO_ROOT"/* ]] || continue
    printf '%s\0' "$worktree_path"
  done < <(git -C "$REPO_ROOT" worktree list --porcelain 2>/dev/null || true)
}

find_args=("$REPO_ROOT" '(' -path '*/node_modules')
while IFS= read -r -d '' nested_worktree; do
  find_args+=(-o -path "$nested_worktree")
done < <(collect_nested_worktree_prunes)
find_args+=(')' -prune -o -name .npmrc -print0)

while IFS= read -r -d '' npmrc_path; do
  rel_path="${npmrc_path#"$REPO_ROOT"/}"
  case "$rel_path" in
    .npmrc) ;;
    *)
      contract_record_failure \
        "workspace-local .npmrc files are forbidden; keep npm policy at the repo root" \
        "$rel_path" \
        "workspace-npmrc" \
        "move this config to .npmrc or add an explicit exemption to scripts/npmrc-workspace-contracts.test.sh"
      ;;
  esac
done < <(find "${find_args[@]}")

contract_finish
