#!/usr/bin/env bash
# =============================================================================
# clean-node-modules.sh
#
# Remove every `node_modules/` directory in the repo (root + each workspace)
# so a subsequent `npm install` can rebuild from a clean state. Intended as
# the recovery escape hatch for cross-platform install churn: switching
# between WSL/Linux and Windows-native shells in the same checkout leaves
# `node_modules/` populated with a mix of platform-specific binaries plus
# Linux-only symlinks that Windows tools cannot follow. The symptom is
# Vite reporting `Failed to resolve import "@lit-ledger/api-client"`
# (see .llm/skills/quick-launch-dev-troubleshooting/SKILL.md and
# .llm/skills/dev-launcher-contracts/SKILL.md).
#
# Deletion prefers `rimraf` (a project devDependency) because rimraf
# transparently handles long Windows paths, locked junctions, and EBUSY
# retries that native `rm -rf` cannot. We invoke rimraf via
# `node <resolved-bin> <target>` rather than via npx: modern npm/npx no
# longer fails cleanly when the requested package is missing — it
# prompts "OK to proceed?" interactively and on a non-TTY pipe returns a
# cryptic `npx canceled due to missing packages and no YES option`
# error that aborts the whole heal. The node-bin invocation has no
# npm/npx involvement at all (just node + a resolved filesystem path),
# so it cannot exhibit that failure mode.
#
# Order matters: workspaces are processed FIRST (sorted for determinism),
# and root `node_modules/` is processed LAST. rimraf itself lives in the
# root `node_modules/`, so deleting root first wipes rimraf out from under
# every subsequent workspace deletion. With root last, every workspace
# deletion has rimraf available; the final root deletion is the one that
# erases rimraf, and it is also the last deletion — so a mid-script
# rimraf disappearance is impossible by construction.
#
# Defense in depth: we re-probe rimraf availability before each deletion
# and switch to native `rm -rf -- <target>` if rimraf becomes unresolvable
# mid-script (paranoia against weird states where rimraf was installed in
# a workspace instead of root). The mode switch is logged so the install
# path is observable.
#
# Native fallback: if rimraf is not resolvable from the npm store at all,
# we drop to native `rm -rf -- <path>` — which is exactly the recovery
# scenario this script exists for (a user who just nuked their root
# node_modules has no transitive rimraf to invoke). Each deletion logs
# which mode was used.
#
# Idempotent: missing `node_modules/` directories are skipped quietly. The
# script discovers the repo root via `git rev-parse --show-toplevel` and
# refuses to run outside a git working tree (so it cannot wipe an
# unrelated cwd by accident).
# =============================================================================
set -euo pipefail

die() {
    printf 'clean-node-modules: %s\n' "$*" >&2
    exit 1
}

if ! command -v git >/dev/null 2>&1; then
    die "git is required but was not found on PATH"
fi

if ! command -v node >/dev/null 2>&1; then
    die "node is required but was not found on PATH"
fi

repo_root="$(git rev-parse --show-toplevel 2>/dev/null)" || \
    die "must be run inside a git working tree"

cd "$repo_root"

if [ ! -f "$repo_root/package.json" ]; then
    die "no package.json at repo root: $repo_root"
fi

# Read the workspaces field from the root package.json. We use node so the
# JSON parse is identical on every platform (and so we don't take a jq
# dependency). --input-type=commonjs guards against a future root
# `"type": "module"` flip making `require()` unavailable.
#
# npm supports two `workspaces` shapes:
#   1. Array form:  "workspaces": ["packages/*", "web"]
#   2. Object form: "workspaces": { "packages": ["packages/*", "web"], ... }
# (see https://docs.npmjs.com/cli/v10/configuring-npm/package-json#workspaces).
# This project currently uses the array form, but downstream tooling
# (e.g. nohoist config) sometimes migrates to the object form; we handle
# both so the recovery helper does not silently no-op after such a flip.
workspaces_raw="$(
    node --input-type=commonjs -e "const ws = JSON.parse(require('fs').readFileSync('package.json','utf8')).workspaces; const arr = Array.isArray(ws) ? ws : (ws && ws.packages) || []; console.log(arr.join('\n'));"
)" || die "failed to read workspaces field from package.json"

# Collect target node_modules paths. ORDER: workspace targets first
# (sorted, for determinism), root node_modules LAST. See header for the
# full rationale — TL;DR: rimraf lives in root node_modules, so deleting
# root first would wipe out the tool every subsequent workspace deletion
# needs. With root last, rimraf survives every workspace deletion; the
# only deletion that loses rimraf is the final one (root itself), and
# nothing comes after it.
#
# Globs come from package.json (e.g. `packages/*`, `apps/*`) and are
# expanded inside a subshell scoped to the repo root so:
#   1. `cd "$repo_root"` makes the glob relative — bash does not need to
#      perform pathname expansion against an absolute path containing
#      whitespace (the previous unquoted `$repo_root/$pattern` form
#      mis-split spaced paths into multiple tokens).
#   2. `shopt -s nullglob` is scoped to the subshell so it cannot leak
#      into the rest of the script and surprise later globbing.
#   3. Output is sorted so log lines are deterministic across
#      filesystems (ext4 returns readdir order; APFS returns sorted).
targets=()

while IFS= read -r pattern; do
    [ -z "$pattern" ] && continue
    # Strip any leading ./ so the glob is relative to repo_root.
    pattern="${pattern#./}"
    # Subshell scope: cd + nullglob + sort all stay local.
    while IFS= read -r match; do
        [ -z "$match" ] && continue
        if [ -d "$repo_root/$match" ]; then
            targets+=("$repo_root/$match/node_modules")
        fi
    done < <(
        cd "$repo_root" && (
            shopt -s nullglob
            for m in $pattern; do
                [ -d "$m" ] && printf '%s\n' "$m"
            done
        ) | LC_ALL=C sort
    )
done <<< "$workspaces_raw"

# Root LAST so rimraf survives every workspace deletion (see header).
targets+=("$repo_root/node_modules")

printf 'clean-node-modules: repo root: %s\n' "$repo_root"
printf 'clean-node-modules: workspaces field:\n'
while IFS= read -r pattern; do
    [ -z "$pattern" ] && continue
    printf '  - %s\n' "$pattern"
done <<< "$workspaces_raw"

# Resolve the rimraf bin path via node + require.resolve. We probe via
# `require.resolve('rimraf/package.json')` rather than a rimraf CLI flag
# because rimraf 5.x removed `--version` (exits 1 with "unknown option"),
# which would otherwise pin the probe to fail on every recent rimraf and
# silently force the native fallback even when rimraf IS installed. The
# require.resolve form works across rimraf 3–6 because it depends only on
# rimraf being resolvable from cwd's node_modules tree, not on any CLI
# surface. The recovery scenario (root node_modules deleted) leaves
# rimraf unresolvable, so a hard dependency on it would defeat the
# script's purpose — and the require.resolve probe correctly returns
# non-zero in that state, dropping us to the native `rm -rf` fallback.
#
# Returns the absolute path to the rimraf bin script on stdout when
# rimraf is resolvable; empty string + nonzero rc otherwise. Callers MUST
# tolerate either outcome (caller-side fallback to native deletion).
resolve_rimraf_bin() {
    node --input-type=commonjs -e "
        try {
            const path = require('path');
            const pkgPath = require.resolve('rimraf/package.json');
            const pkg = require(pkgPath);
            const dir = path.dirname(pkgPath);
            const bin = typeof pkg.bin === 'string' ? pkg.bin : pkg.bin.rimraf;
            process.stdout.write(path.join(dir, bin));
        } catch (e) { process.exit(1); }
    " 2>/dev/null
}

# Print initial deletion mode. We re-probe before each deletion (defense
# in depth — see header), so this is informational; the per-deletion log
# line is the load-bearing one for observability.
initial_rimraf_bin="$(resolve_rimraf_bin || true)"
if [ -n "$initial_rimraf_bin" ]; then
    rimraf_mode="rimraf"
else
    rimraf_mode="native"
fi
printf 'clean-node-modules: deletion mode: %s\n' "$rimraf_mode"

deleted=0
skipped=0
for target in "${targets[@]}"; do
    if [ -e "$target" ] || [ -L "$target" ]; then
        # Re-probe rimraf availability before EACH deletion. Catches the
        # paranoid case where rimraf was installed in a workspace
        # node_modules instead of root, and a prior workspace deletion
        # therefore wiped it out mid-script. With root-last ordering this
        # should not happen for the canonical layout, but the re-probe
        # makes the script robust against weird states.
        if [ "$rimraf_mode" = "rimraf" ]; then
            current_rimraf_bin="$(resolve_rimraf_bin || true)"
            if [ -z "$current_rimraf_bin" ]; then
                printf 'clean-node-modules: rimraf no longer resolvable; switching to native deletion mode\n'
                rimraf_mode="native"
            fi
        fi

        printf 'clean-node-modules: deleting (%s) %s\n' "$rimraf_mode" "$target"
        if [ "$rimraf_mode" = "rimraf" ]; then
            # Invoke rimraf via `node <bin> <target>` — no npm/npx
            # involvement, so the "no YES option" interactive-prompt
            # failure mode cannot happen.
            if ! node "$current_rimraf_bin" "$target"; then
                printf 'clean-node-modules: rimraf deletion failed; falling back to native rm -rf for %s\n' "$target"
                if ! rm -rf -- "$target"; then
                    die "failed to delete $target via rm -rf"
                fi
            else
                # Post-deletion verification: rimraf has been observed
                # (rarely) to exit 0 while leaving a partial deletion
                # when files are locked on Windows. Trusting only
                # $? would let that state escape and break the
                # subsequent `npm install`. Re-test the path; if it
                # still exists, log a warning and finish the job with
                # native `rm -rf`.
                if [ -e "$target" ] || [ -L "$target" ]; then
                    printf 'clean-node-modules: rimraf exited 0 but %s still exists; falling back to native rm -rf\n' "$target"
                    rm -rf -- "$target" || die "failed to delete $target via rm -rf"
                fi
            fi
        else
            if ! rm -rf -- "$target"; then
                die "failed to delete $target via rm -rf"
            fi
        fi
        deleted=$((deleted + 1))
    else
        printf 'clean-node-modules: skip (absent) %s\n' "$target"
        skipped=$((skipped + 1))
    fi
done

printf 'clean-node-modules: done (deleted=%d, skipped=%d). Run "npm install" to rebuild.\n' \
    "$deleted" "$skipped"
