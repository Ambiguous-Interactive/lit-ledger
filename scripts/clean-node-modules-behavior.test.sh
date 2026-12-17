#!/usr/bin/env bash
# =============================================================================
# clean-node-modules-behavior.test.sh
#
# Behavioral smoke test for scripts/clean-node-modules.sh.
#
# The sibling source-grep contract (scripts/clean-node-modules-contracts.test.sh)
# catches probe-shape drift at the text level, but cannot catch a probe that
# parses fine yet always returns the wrong rc, NOR the deletion-order
# regression that surfaced as the user's Windows ARM64 reproduction:
#
#     clean-node-modules: deleting (rimraf) C:\Code\lit-ledger\node_modules
#     clean-node-modules: deleting (rimraf) C:\Code\lit-ledger\web\node_modules
#     npm error npx canceled due to missing packages and no YES option:
#         ["rimraf@6.1.3"]
#     clean-node-modules: failed to delete C:\Code\lit-ledger\web\node_modules
#         via rimraf
#
# Root cause: rimraf lives in root node_modules. With root-first deletion
# order, the first deletion wiped rimraf out from under every subsequent
# workspace deletion, and `npx --no-install` on modern npm no longer fails
# cleanly when the package is missing — it prompts "OK to proceed?"
# interactively, which a non-TTY pipe rejects with "no YES option".
#
# This file validates the THREE invariants that close that regression:
#
#   1. Probe selects rimraf when resolvable (the original Stage 1 invariant).
#   2. Deletion order processes workspaces FIRST, root LAST (so rimraf
#      survives every workspace deletion).
#   3. Native fallback engages when rimraf is NOT resolvable from cwd
#      (recovery scenario: user already nuked node_modules).
#
# All three are exercised against hermetic fixtures (ad-hoc git working
# trees) so the test never mutates the surrounding repo's node_modules.
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

contract_init "clean-node-modules behavioral smoke"

BASH_SCRIPT="$REPO_ROOT/scripts/clean-node-modules.sh"
contract_assert_file_exists "$BASH_SCRIPT" "clean-node-modules.sh recovery helper must exist"

tmp_root=""
output_log=""
tmp_root_native=""
output_log_native=""
tmp_root_switch=""
output_log_switch=""

assign_clean_node_temp_file() {
    local out_var="$1"
    local description="$2"
    local template="${3:-}"
    if ! contract_assign_temp_file "$out_var" "$description" "$BASH_SCRIPT" "tempfile" "$template"; then
        contract_finish
    fi
}

assign_clean_node_temp_dir() {
    local out_var="$1"
    local description="$2"
    local template="$3"
    if ! contract_assign_temp_dir "$out_var" "$description" "$BASH_SCRIPT" "tempdir" "$template"; then
        contract_finish
    fi
}

# A prerequisite for the smoke run: rimraf must be resolvable from the repo
# root via node -e. If it is not (e.g. a freshly cloned checkout without
# `npm install`), we cannot validate the rimraf branch — record a single
# structured failure that points at the missing prerequisite rather than
# producing a flaky "should have observed rimraf but didn't" message.
if ! ( cd "$REPO_ROOT" && node -e "require.resolve('rimraf')" >/dev/null 2>&1 ); then
    contract_record_failure \
        "rimraf must be resolvable from the repo root to run the behavioral smoke; run 'npm install' first" \
        "$REPO_ROOT" \
        "prerequisite" \
        "node -e \"require.resolve('rimraf')\""
    contract_finish
fi

# Resolve the absolute on-disk path of the rimraf package so the fixture's
# symlink points at an immutable target. Using `require.resolve('rimraf')`
# returns the package's main entry; we walk up to the package directory
# (the parent of package.json) so the linker copies the entire package.
rimraf_pkg_dir="$( cd "$REPO_ROOT" && node -e "console.log(require('path').dirname(require.resolve('rimraf/package.json')))" )"
if [[ -z "$rimraf_pkg_dir" || ! -d "$rimraf_pkg_dir" ]]; then
    contract_record_failure \
        "could not resolve rimraf package directory for fixture symlink" \
        "$REPO_ROOT" \
        "prerequisite" \
        "$rimraf_pkg_dir"
    contract_finish
fi

# Resolve the rimraf bin path (script invokes via `node <bin> <target>` now).
rimraf_bin="$( cd "$REPO_ROOT" && node -e "
    const p = require('path');
    const pkgPath = require.resolve('rimraf/package.json');
    const pkg = require(pkgPath);
    const dir = p.dirname(pkgPath);
    const bin = typeof pkg.bin === 'string' ? pkg.bin : pkg.bin.rimraf;
    console.log(p.join(dir, bin));
" )"
if [[ -z "$rimraf_bin" || ! -e "$rimraf_bin" ]]; then
    contract_record_failure \
        "could not resolve rimraf bin path for fixture" \
        "$REPO_ROOT" \
        "prerequisite" \
        "$rimraf_bin"
    contract_finish
fi

# -----------------------------------------------------------------------------
# Fixture 1: rimraf resolvable -> probe selects rimraf, deletion succeeds,
# deletion ORDER is workspaces-first / root-last, root sentinel is removed.
# -----------------------------------------------------------------------------
assign_clean_node_temp_dir tmp_root "clean-node-modules rimraf fixture temp dir must be creatable" "${TMPDIR:-/tmp}/clean-node-modules-behavior-XXXXXX"
trap 'rm -rf "$tmp_root"' EXIT INT TERM

(
    cd "$tmp_root"
    git init -q
    git config user.email "behavior@example.com"
    git config user.name "Clean Node Modules Behavior"
    # Two-workspace fixture so deletion order is observable. The launcher
    # iterates root + workspace globs and (post-fix) deletes workspaces
    # FIRST in sorted order, then root LAST.
    cat > package.json <<'JSON'
{
  "name": "clean-node-modules-behavior-fixture",
  "private": true,
  "workspaces": ["pkg-a", "pkg-b"]
}
JSON
    mkdir -p pkg-a pkg-b
    cat > pkg-a/package.json <<'JSON'
{ "name": "pkg-a", "private": true }
JSON
    cat > pkg-b/package.json <<'JSON'
{ "name": "pkg-b", "private": true }
JSON

    # Workspace-level node_modules sentinels so deletion order is
    # observable: each appears in the launcher's stdout as a separate
    # "deleting (rimraf) <path>" line, and the order proves the fix.
    mkdir -p pkg-a/node_modules/sentinel
    mkdir -p pkg-b/node_modules/sentinel

    # Sentinel root node_modules content (alongside the rimraf install
    # below) is the FINAL deletion target.
    mkdir -p node_modules/sentinel
    # Symlink rimraf so the launcher's `require.resolve('rimraf')` probe
    # resolves from the fixture cwd. Absolute symlink because the
    # fixture is short-lived and never moved.
    ln -s "$rimraf_pkg_dir" node_modules/rimraf
    git add -A
    git commit -q -m "fixture"
)

assign_clean_node_temp_file output_log "clean-node-modules rimraf output log temp file must be creatable" "${TMPDIR:-/tmp}/clean-node-modules-behavior-log-XXXXXX"
rc=0
( cd "$tmp_root" && bash "$BASH_SCRIPT" ) >"$output_log" 2>&1 || rc=$?

if (( rc != 0 )); then
    contract_record_failure \
        "clean-node-modules.sh must exit 0 against the hermetic fixture; saw rc=$rc" \
        "$BASH_SCRIPT" \
        "exit-status" \
        "$(sed -n '1,60p' "$output_log")"
fi

if ! grep -Fq 'deletion mode: rimraf' "$output_log"; then
    contract_record_failure \
        "clean-node-modules.sh probe is broken — 'deletion mode: rimraf' missing from stdout when rimraf is resolvable from cwd" \
        "$BASH_SCRIPT" \
        "rimraf-probe" \
        "$(sed -n '1,60p' "$output_log")"
fi

# Deletion-order assertion: workspaces FIRST, root LAST. Capture the line
# number of each "deleting (...) <path>" log line; assert pkg-a < pkg-b <
# root in line-number order. This is the load-bearing invariant for the
# Windows ARM64 reproduction.
pkg_a_line="$(grep -nF "deleting" "$output_log" | grep -F "/pkg-a/node_modules" | head -n 1 | cut -d: -f1 || true)"
pkg_b_line="$(grep -nF "deleting" "$output_log" | grep -F "/pkg-b/node_modules" | head -n 1 | cut -d: -f1 || true)"
# Root match excludes pkg-a / pkg-b: a substring grep for "node_modules"
# would otherwise match workspace lines too.
root_line="$(grep -nF "deleting" "$output_log" \
    | grep -F "$tmp_root/node_modules" \
    | grep -vF "/pkg-a/" \
    | grep -vF "/pkg-b/" \
    | head -n 1 | cut -d: -f1 || true)"

if [[ -z "$pkg_a_line" || -z "$pkg_b_line" || -z "$root_line" ]]; then
    contract_record_failure \
        "clean-node-modules.sh deletion log missing expected targets (pkg-a, pkg-b, root); got pkg_a='$pkg_a_line' pkg_b='$pkg_b_line' root='$root_line'" \
        "$BASH_SCRIPT" \
        "deletion-order" \
        "$(sed -n '1,60p' "$output_log")"
elif (( pkg_a_line >= root_line )) || (( pkg_b_line >= root_line )); then
    contract_record_failure \
        "clean-node-modules.sh must delete workspaces BEFORE root (rimraf lives in root). Saw pkg_a@$pkg_a_line, pkg_b@$pkg_b_line, root@$root_line — root must be LAST" \
        "$BASH_SCRIPT" \
        "deletion-order" \
        "$(sed -n '1,60p' "$output_log")"
fi

# Confirm the root sentinel was actually removed — a probe that selects
# rimraf but then no-ops the deletion would otherwise pass the stdout
# check.
if [[ -e "$tmp_root/node_modules" ]]; then
    contract_record_failure \
        "clean-node-modules.sh selected rimraf but did not remove the root node_modules" \
        "$BASH_SCRIPT" \
        "deletion" \
        "$tmp_root/node_modules still exists"
fi

# Confirm workspace sentinels were also removed.
if [[ -e "$tmp_root/pkg-a/node_modules" ]] || [[ -e "$tmp_root/pkg-b/node_modules" ]]; then
    contract_record_failure \
        "clean-node-modules.sh did not remove workspace node_modules" \
        "$BASH_SCRIPT" \
        "deletion" \
        "pkg-a or pkg-b node_modules still exists"
fi

rm -f "$output_log"
rm -rf "$tmp_root"

# -----------------------------------------------------------------------------
# Fixture 2: rimraf NOT resolvable -> probe selects native, deletion still
# succeeds via `rm -rf -- <target>`. This is the recovery scenario the
# script exists for (user already nuked their root node_modules).
# -----------------------------------------------------------------------------
assign_clean_node_temp_dir tmp_root_native "clean-node-modules native fixture temp dir must be creatable" "${TMPDIR:-/tmp}/clean-node-modules-behavior-native-XXXXXX"
trap 'rm -rf "$tmp_root_native"' EXIT INT TERM

pushd "$tmp_root_native" >/dev/null
git init -q
    git config user.email "behavior@example.com"
    git config user.name "Clean Node Modules Behavior Native"
    cat > package.json <<'JSON'
{
  "name": "clean-node-modules-behavior-native-fixture",
  "private": true,
  "workspaces": ["pkg-a"]
}
JSON
    mkdir -p pkg-a
    cat > pkg-a/package.json <<'JSON'
{ "name": "pkg-a", "private": true }
JSON
    # Sentinel node_modules content — NO rimraf install. The launcher's
    # probe must drop to native deletion and remove these targets via
    # `rm -rf`.
    mkdir -p pkg-a/node_modules/sentinel
    mkdir -p node_modules/sentinel
git add -A
git commit -q -m "fixture-native"
popd >/dev/null

assign_clean_node_temp_file output_log_native "clean-node-modules native output log temp file must be creatable" "${TMPDIR:-/tmp}/clean-node-modules-behavior-native-log-XXXXXX"
rc_native=0
# IMPORTANT: prevent the launcher from resolving rimraf via the parent
# repo's node_modules. `node` walks UP from cwd looking for node_modules,
# so a hermetic fixture under /tmp normally can't reach the real repo's
# node_modules — but mktemp on Linux may place tmp_root under
# /tmp, and node's resolution stops at filesystem root. The fixture is
# under /tmp, which has no ancestor node_modules, so resolution will fail
# cleanly. Still, set NODE_PATH='' to be defensive against any user-set
# global override.
( cd "$tmp_root_native" && NODE_PATH='' bash "$BASH_SCRIPT" ) \
    >"$output_log_native" 2>&1 || rc_native=$?

if (( rc_native != 0 )); then
    contract_record_failure \
        "clean-node-modules.sh must exit 0 in the rimraf-missing recovery scenario; saw rc=$rc_native" \
        "$BASH_SCRIPT" \
        "exit-status-native" \
        "$(sed -n '1,60p' "$output_log_native")"
fi

if ! grep -Fq 'deletion mode: native' "$output_log_native"; then
    contract_record_failure \
        "clean-node-modules.sh must select 'deletion mode: native' when rimraf is not resolvable from cwd (recovery scenario)" \
        "$BASH_SCRIPT" \
        "native-fallback" \
        "$(sed -n '1,60p' "$output_log_native")"
fi

# Native-mode deletion must still remove the targets.
if [[ -e "$tmp_root_native/node_modules" ]] || [[ -e "$tmp_root_native/pkg-a/node_modules" ]]; then
    contract_record_failure \
        "clean-node-modules.sh selected native but did not remove node_modules targets" \
        "$BASH_SCRIPT" \
        "native-deletion" \
        "$(sed -n '1,60p' "$output_log_native")"
fi

rm -f "$output_log_native"
rm -rf "$tmp_root_native"

# -----------------------------------------------------------------------------
# Fixture 3: mid-script mode switch. rimraf is reachable from cwd ONLY via
# a root `node_modules/rimraf` symlink that points into
# `pkg-a/node_modules/rimraf`. With workspaces sorted, pkg-a is deleted
# FIRST — that deletion wipes the symlink target. Before pkg-b's deletion,
# the script's per-deletion re-probe must observe the now-dangling rimraf
# install, switch to native mode, and finish the run in native mode.
#
# This proves the re-probe + mid-loop mode switch actually works in
# practice (not just in source-grep) — the load-bearing defense-in-depth
# invariant called out in the script header.
# -----------------------------------------------------------------------------
assign_clean_node_temp_dir tmp_root_switch "clean-node-modules mode-switch fixture temp dir must be creatable" "${TMPDIR:-/tmp}/clean-node-modules-behavior-switch-XXXXXX"
trap 'rm -rf "$tmp_root_switch"' EXIT INT TERM

pushd "$tmp_root_switch" >/dev/null
git init -q
    git config user.email "behavior@example.com"
    git config user.name "Clean Node Modules Behavior Switch"
    cat > package.json <<'JSON'
{
  "name": "clean-node-modules-behavior-switch-fixture",
  "private": true,
  "workspaces": ["pkg-a", "pkg-b"]
}
JSON
    mkdir -p pkg-a pkg-b
    cat > pkg-a/package.json <<'JSON'
{ "name": "pkg-a", "private": true }
JSON
    cat > pkg-b/package.json <<'JSON'
{ "name": "pkg-b", "private": true }
JSON

    # rimraf lives ONLY inside pkg-a/node_modules. Root node_modules
    # contains JUST a symlink at node_modules/rimraf -> the workspace
    # copy. With this layout, the initial probe resolves rimraf (via
    # the symlink) so deletion mode starts as "rimraf". The first
    # deletion (sorted: pkg-a) wipes the symlink target. The re-probe
    # before pkg-b deletion sees the dangling symlink, fails
    # require.resolve, and switches to native mode.
    mkdir -p pkg-a/node_modules
    ln -s "$rimraf_pkg_dir" pkg-a/node_modules/rimraf
    # Workspace sentinel content alongside the rimraf install so the
    # pkg-a deletion line is observable in the log.
    mkdir -p pkg-a/node_modules/sentinel
    mkdir -p pkg-b/node_modules/sentinel
    mkdir -p node_modules
    ln -s "$tmp_root_switch/pkg-a/node_modules/rimraf" node_modules/rimraf
git add -A
git commit -q -m "fixture-switch"
popd >/dev/null

assign_clean_node_temp_file output_log_switch "clean-node-modules mode-switch output log temp file must be creatable" "${TMPDIR:-/tmp}/clean-node-modules-behavior-switch-log-XXXXXX"
rc_switch=0
( cd "$tmp_root_switch" && bash "$BASH_SCRIPT" ) >"$output_log_switch" 2>&1 || rc_switch=$?

if (( rc_switch != 0 )); then
    contract_record_failure \
        "clean-node-modules.sh must exit 0 in the mid-script mode-switch scenario; saw rc=$rc_switch" \
        "$BASH_SCRIPT" \
        "exit-status-switch" \
        "$(sed -n '1,80p' "$output_log_switch")"
fi

# The initial deletion mode banner must say rimraf — the probe resolves
# the package via root's symlink before any deletion has run.
mode_line="$(grep -nF 'deletion mode:' "$output_log_switch" | head -n 1 | cut -d: -f1 || true)"
if [[ -z "$mode_line" ]]; then
    contract_record_failure \
        "clean-node-modules.sh must log an initial 'deletion mode: <mode>' banner; missing from stdout" \
        "$BASH_SCRIPT" \
        "mode-switch" \
        "$(sed -n '1,80p' "$output_log_switch")"
elif ! grep -Fq 'deletion mode: rimraf' "$output_log_switch"; then
    contract_record_failure \
        "clean-node-modules.sh initial deletion mode must be 'rimraf' when rimraf is resolvable via a symlink at fixture init time" \
        "$BASH_SCRIPT" \
        "mode-switch" \
        "$(sed -n '1,80p' "$output_log_switch")"
fi

# pkg-a deletion line must appear, and must be in rimraf mode.
pkg_a_switch_line="$(grep -nF 'deleting (rimraf)' "$output_log_switch" | grep -F '/pkg-a/node_modules' | head -n 1 | cut -d: -f1 || true)"
if [[ -z "$pkg_a_switch_line" ]]; then
    contract_record_failure \
        "clean-node-modules.sh must delete pkg-a/node_modules in 'rimraf' mode (initial probe must select rimraf via the symlink)" \
        "$BASH_SCRIPT" \
        "mode-switch" \
        "$(sed -n '1,80p' "$output_log_switch")"
fi

# The mid-script mode-switch banner must appear AFTER pkg-a deletion but
# BEFORE the pkg-b deletion line.
switch_line="$(grep -nF 'rimraf no longer resolvable; switching to native deletion mode' "$output_log_switch" | head -n 1 | cut -d: -f1 || true)"
if [[ -z "$switch_line" ]]; then
    contract_record_failure \
        "clean-node-modules.sh must log the mid-script mode-switch banner after pkg-a's rimraf install is wiped" \
        "$BASH_SCRIPT" \
        "mode-switch" \
        "$(sed -n '1,80p' "$output_log_switch")"
fi

pkg_b_switch_line="$(grep -nF 'deleting (native)' "$output_log_switch" | grep -F '/pkg-b/node_modules' | head -n 1 | cut -d: -f1 || true)"
if [[ -z "$pkg_b_switch_line" ]]; then
    contract_record_failure \
        "clean-node-modules.sh must delete pkg-b/node_modules in 'native' mode after the mid-script mode switch" \
        "$BASH_SCRIPT" \
        "mode-switch" \
        "$(sed -n '1,80p' "$output_log_switch")"
fi

# Ordering invariant: pkg-a (rimraf) < switch banner < pkg-b (native).
if [[ -n "$pkg_a_switch_line" && -n "$switch_line" && -n "$pkg_b_switch_line" ]]; then
    if (( pkg_a_switch_line >= switch_line )) || (( switch_line >= pkg_b_switch_line )); then
        contract_record_failure \
            "clean-node-modules.sh mid-script mode switch must occur AFTER pkg-a deletion and BEFORE pkg-b deletion; saw pkg_a@$pkg_a_switch_line, switch@$switch_line, pkg_b@$pkg_b_switch_line" \
            "$BASH_SCRIPT" \
            "mode-switch" \
            "$(sed -n '1,80p' "$output_log_switch")"
    fi
fi

# Root node_modules deletion must happen in native mode (the switch is
# permanent for the rest of the loop) and must succeed.
root_switch_line="$(grep -nF 'deleting (native)' "$output_log_switch" \
    | grep -F "$tmp_root_switch/node_modules" \
    | grep -vF '/pkg-a/' \
    | grep -vF '/pkg-b/' \
    | head -n 1 | cut -d: -f1 || true)"
if [[ -z "$root_switch_line" ]]; then
    contract_record_failure \
        "clean-node-modules.sh must delete root node_modules in 'native' mode (mode switch is sticky for the rest of the loop)" \
        "$BASH_SCRIPT" \
        "mode-switch" \
        "$(sed -n '1,80p' "$output_log_switch")"
fi

# Final state: every node_modules target must be gone.
if [[ -e "$tmp_root_switch/pkg-a/node_modules" ]] \
    || [[ -e "$tmp_root_switch/pkg-b/node_modules" ]] \
    || [[ -e "$tmp_root_switch/node_modules" ]]; then
    contract_record_failure \
        "clean-node-modules.sh did not remove all node_modules targets in the mode-switch scenario" \
        "$BASH_SCRIPT" \
        "mode-switch" \
        "$(sed -n '1,80p' "$output_log_switch")"
fi

rm -f "$output_log_switch"
rm -rf "$tmp_root_switch"

contract_finish
