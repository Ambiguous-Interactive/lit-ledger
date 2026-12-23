#!/usr/bin/env bash
# =============================================================================
# workspace-dep-spec-contracts.test.sh
#
# Locks in Layer 1 of plan/it-looks-like-running-generic-metcalfe.md: every
# internal workspace dependency (a `dependencies` / `devDependencies` /
# `peerDependencies` entry whose KEY is itself a declared workspace package
# under `@lit-ledger/*`) MUST be specified as `"*"` -- not `"file:..."`,
# `"workspace:*"`, or a literal version range like `"^0.1.0"`.
#
# Why: `file:` specs let npm fall back to copy/pack-extract under some
# conditions, especially on Windows + dirty state, which produces a
# junction-less directory or an outright missing entry. The canonical npm
# workspaces form is `"*"`; npm then deterministically resolves workspace
# members to symlinks/junctions. Version-range specs trigger registry lookups
# for private workspace packages that are never published.
#
# The contract walks the root package.json's `workspaces` field (supports
# both array form and `{ packages: [...] }` object form), discovers every
# tracked workspace package.json under those globs, and asserts the value
# of any `@lit-ledger/<x>` dep is exactly `"*"`.
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

contract_init "workspace dep spec contracts"

ROOT_PACKAGE_JSON="$REPO_ROOT/package.json"
contract_assert_file_exists "$ROOT_PACKAGE_JSON" "root package.json must exist to declare workspaces"

if ! command -v node >/dev/null 2>&1; then
    contract_record_failure \
        "node is required to parse workspace package.json files" \
        "scripts/workspace-dep-spec-contracts.test.sh" \
        "tool" \
        "install node and rerun"
    contract_finish
fi

# Read the workspaces field. Same parse approach as
# scripts/clean-node-modules.sh so the contract and the recovery script
# agree on which workspace globs apply. --input-type=commonjs guards
# against a future "type":"module" flip making require() unavailable.
workspaces_raw="$(
    cd "$REPO_ROOT" && node --input-type=commonjs -e "
        const fs = require('fs');
        const ws = JSON.parse(fs.readFileSync('package.json','utf8')).workspaces;
        const arr = Array.isArray(ws) ? ws : (ws && ws.packages) || [];
        console.log(arr.join('\n'));
    " 2>/dev/null
)" || {
    contract_record_failure \
        "failed to read workspaces field from root package.json" \
        "package.json" \
        "field" \
        "workspaces"
    contract_finish
}

# Expand each workspace glob into a list of workspace package directories.
# Each directory is recorded only if it actually contains a package.json so
# bare directories (e.g. an empty packages/ scaffold) do not crash the loop.
workspace_dirs=()
while IFS= read -r pattern; do
    [ -z "$pattern" ] && continue
    pattern="${pattern#./}"
    while IFS= read -r match; do
        [ -z "$match" ] && continue
        if [[ -f "$REPO_ROOT/$match/package.json" ]]; then
            workspace_dirs+=("$REPO_ROOT/$match")
        fi
    done < <(
        cd "$REPO_ROOT" && (
            shopt -s nullglob
            for m in $pattern; do
                [ -d "$m" ] && printf '%s\n' "$m"
            done | LC_ALL=C sort
        )
    )
done <<< "$workspaces_raw"

# Collect the set of workspace package NAMES so we can identify which
# `@lit-ledger/*` deps are internal workspace members (vs published
# packages that happen to share the @lit-ledger/ scope, of which there
# are currently none -- but the check stays scoped to real workspace
# members so a future published `@lit-ledger/<foo>` does not trip it).
workspace_names=()
for dir in "${workspace_dirs[@]+"${workspace_dirs[@]}"}"; do
    name="$(
        cd "$REPO_ROOT" && node --input-type=commonjs -e '
            const fs = require("fs");
            const pj = JSON.parse(fs.readFileSync(process.argv[1], "utf8"));
            if (pj.name) console.log(pj.name);
        ' "$dir/package.json" 2>/dev/null
    )" || name=""
    if [[ -n "$name" ]]; then
        workspace_names+=("$name")
    fi
done

# Build a newline-joined index of workspace names so the per-dep check
# can do an exact-match lookup via printf+grep without a bash 3.2-hostile
# associative array.
workspace_name_index=""
for n in "${workspace_names[@]+"${workspace_names[@]}"}"; do
    workspace_name_index+="$n
"
done

is_workspace_dep() {
    local key="$1"
    [[ "$key" == @lit-ledger/* ]] || return 1
    printf '%s' "$workspace_name_index" | grep -Fxq -- "$key"
}

# For each workspace package.json, check every dep section for @lit-ledger/*
# keys whose values are not exactly "*". The node helper streams one
# `<section>\t<key>\t<value>` line per dep entry so the bash loop can
# attribute violations precisely (section, key, value) without re-parsing.
for dir in "${workspace_dirs[@]+"${workspace_dirs[@]}"}"; do
    rel_pj="${dir#"$REPO_ROOT"/}/package.json"
    deps_dump="$(
        cd "$REPO_ROOT" && node --input-type=commonjs -e '
            const fs = require("fs");
            const pj = JSON.parse(fs.readFileSync(process.argv[1], "utf8"));
            for (const section of ["dependencies", "devDependencies", "peerDependencies"]) {
                const obj = pj[section] || {};
                for (const [k, v] of Object.entries(obj)) {
                    process.stdout.write(section + "\t" + k + "\t" + v + "\n");
                }
            }
        ' "$dir/package.json" 2>/dev/null
    )" || {
        contract_record_failure \
            "failed to parse workspace package.json" \
            "$rel_pj" \
            "json" \
            "$dir/package.json"
        continue
    }
    while IFS=$'\t' read -r section key value; do
        [ -z "$key" ] && continue
        if is_workspace_dep "$key"; then
            if [[ "$value" != "*" ]]; then
                contract_record_failure \
                    "internal workspace dep must be specified as \"*\" (not file:/workspace:/version range) -- npm fall-back to copy/pack-extract on file: specs produces broken junctions on Windows; see plan/it-looks-like-running-generic-metcalfe.md (Layer 1)" \
                    "$rel_pj" \
                    "spec" \
                    "${section}.${key} = ${value} (set to \"*\" -- see .llm/skills/dev-launcher-contracts/SKILL.md for rationale)"
            fi
        fi
    done <<< "$deps_dump"
done

contract_finish
