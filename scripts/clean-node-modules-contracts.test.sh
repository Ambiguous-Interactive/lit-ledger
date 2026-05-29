#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

contract_init "clean-node-modules recovery script contracts"

BASH_SCRIPT="$REPO_ROOT/scripts/clean-node-modules.sh"
PS_SCRIPT="$REPO_ROOT/scripts/clean-node-modules.ps1"
MAKEFILE="$REPO_ROOT/Makefile"
ROOT_PACKAGE_JSON="$REPO_ROOT/package.json"

contract_assert_file_exists "$BASH_SCRIPT" "clean-node-modules.sh recovery helper must exist"
contract_assert_file_exists "$PS_SCRIPT" "clean-node-modules.ps1 recovery helper must exist"
contract_assert_file_exists "$MAKEFILE" "Makefile must exist to expose the clean-node-modules target"
contract_assert_file_exists "$ROOT_PACKAGE_JSON" "root package.json must exist to declare rimraf"

# The bash script must be executable so `bash scripts/clean-node-modules.sh`
# AND direct invocation (`./scripts/clean-node-modules.sh`) both work.
if [[ -f "$BASH_SCRIPT" && ! -x "$BASH_SCRIPT" ]]; then
  contract_record_failure \
    "clean-node-modules.sh must be executable" \
    "scripts/clean-node-modules.sh" \
    "mode" \
    "chmod +x scripts/clean-node-modules.sh"
fi

# Deletion MUST invoke rimraf via `node <resolved-bin> <target>` — NOT via
# `npx --no-install rimraf`. The npx path is fragile on modern npm/Windows:
# when the requested package is missing, `npx --no-install` no longer fails
# cleanly. It prompts "OK to proceed?" interactively, and on a non-TTY pipe
# returns the cryptic
#     npx canceled due to missing packages and no YES option: ["rimraf@6.x"]
# error — which is exactly the reproduction the user reported on Windows
# ARM64. The node-bin path has no npm/npx involvement at all, so this
# failure mode cannot recur.
#
# Assert the node-bin invocation shape exists, and assert the legacy
# npx-based invocation is GONE (defense against regressions).
# shellcheck disable=SC2016 # literal `$target` is the source-text variable name.
assert_fixed_string_in_file 'node "$current_rimraf_bin" "$target"' \
  "clean-node-modules.sh must invoke rimraf via 'node <resolved-bin> <target>' (the npx --no-install path is fragile on Windows; see the npx-canceled-no-YES-option reproduction)" \
  "$BASH_SCRIPT"
# shellcheck disable=SC2016
assert_fixed_string_in_file '& node $currentRimrafBin $target' \
  "clean-node-modules.ps1 must invoke rimraf via '& node \$currentRimrafBin \$target' (the npx --no-install path is fragile on Windows; see the npx-canceled-no-YES-option reproduction)" \
  "$PS_SCRIPT"

# The deletion path must NOT shell out to npx at all (the bug was rooted in
# npx's interactive-prompt failure mode). assert_absent_fixed_string covers
# both `npx --no-install rimraf` and `npx --no rimraf` regressions.
assert_absent_fixed_string_in_file 'npx --no-install rimraf' \
  "clean-node-modules.sh must NOT invoke rimraf via npx --no-install (fragile on Windows; switch to 'node <bin> <target>')" \
  "$BASH_SCRIPT"
assert_absent_fixed_string_in_file 'npx --no-install rimraf' \
  "clean-node-modules.ps1 must NOT invoke rimraf via npx --no-install (fragile on Windows; switch to 'node <bin> <target>')" \
  "$PS_SCRIPT"
assert_absent_pattern_in_file 'npx --no rimraf' \
  "clean-node-modules.sh must not use the deprecated npx --no shortform" \
  "$BASH_SCRIPT"
assert_absent_pattern_in_file 'npx --no rimraf' \
  "clean-node-modules.ps1 must not use the deprecated npx --no shortform" \
  "$PS_SCRIPT"

# Both scripts must keep a native deletion fallback so a user who already
# nuked node_modules (and lost transitive rimraf) can still recover.
#
# Match the executable invocation (not the prose in the header docstring).
# Specifically require the literal call shape `rm -rf -- "$target"` and
# `Remove-Item -LiteralPath $target -Recurse -Force` — fixed-string asserts
# so a regression that deletes the fallback code path but leaves the
# header explanatory comment intact still fails this contract.
# shellcheck disable=SC2016
assert_fixed_string_in_file 'rm -rf -- "$target"' \
  "clean-node-modules.sh must keep a native rm -rf -- \"\$target\" fallback for the rimraf-missing recovery path" \
  "$BASH_SCRIPT"
# shellcheck disable=SC2016
assert_fixed_string_in_file 'Remove-Item -LiteralPath $target -Recurse -Force' \
  "clean-node-modules.ps1 must keep a native Remove-Item -LiteralPath \$target -Recurse -Force fallback" \
  "$PS_SCRIPT"

# Probe MUST use a resolution-based check, not a rimraf CLI flag. rimraf
# 5.x removed `--version` (exits 1 with "unknown option"), so any probe
# that invokes `rimraf --version` (or a `rimraf <CLI flag>` capability
# check) silently pins the probe to fail on every recent rimraf and forces
# the native fallback even when rimraf IS installed. The require.resolve
# form depends only on rimraf being resolvable from cwd; works across
# rimraf 3, 4, 5, 6.
# shellcheck disable=SC2016 # literal single-quoted JS for source-text match.
assert_fixed_string_in_file "require.resolve('rimraf/package.json')" \
  "clean-node-modules.sh must probe rimraf via require.resolve('rimraf/package.json') (rimraf 5.x removed --version, and we need the bin path)" \
  "$BASH_SCRIPT"
# shellcheck disable=SC2016
assert_fixed_string_in_file "require.resolve('rimraf/package.json')" \
  "clean-node-modules.ps1 must probe rimraf via require.resolve('rimraf/package.json') (rimraf 5.x removed --version, and we need the bin path)" \
  "$PS_SCRIPT"
# Belt-and-braces: the broken `rimraf --version` form must never come back.
assert_absent_fixed_string_in_file 'rimraf --version' \
  "clean-node-modules.sh must not probe rimraf via the broken --version flag (rimraf 5.x removed it)" \
  "$BASH_SCRIPT"
assert_absent_fixed_string_in_file 'rimraf --version' \
  "clean-node-modules.ps1 must not probe rimraf via the broken --version flag (rimraf 5.x removed it)" \
  "$PS_SCRIPT"

# Deletion order: root node_modules MUST be processed LAST. The script
# builds `targets` as workspace-paths-first, then appends the root path at
# the end. Assert the canonical append shape so a regression that
# reorders (or re-prepends) root fails this contract.
#
# rimraf lives in root node_modules. If root is deleted first, every
# subsequent workspace deletion has lost rimraf. With root last, only
# the final deletion (root itself) loses rimraf — and nothing comes
# after it. This is the load-bearing ordering invariant for the Windows
# ARM64 "npx canceled due to missing packages and no YES option"
# reproduction.
# shellcheck disable=SC2016
assert_fixed_string_in_file 'targets+=("$repo_root/node_modules")' \
  "clean-node-modules.sh must append root node_modules LAST to the targets list (rimraf lives in root; deleting it first would break every subsequent workspace deletion)" \
  "$BASH_SCRIPT"
# shellcheck disable=SC2016
assert_fixed_string_in_file "[void]\$targets.Add((Join-Path \$repoRoot 'node_modules'))" \
  "clean-node-modules.ps1 must append root node_modules LAST to the targets list (rimraf lives in root; deleting it first would break every subsequent workspace deletion)" \
  "$PS_SCRIPT"

# Per-deletion re-probe: defense in depth against rimraf disappearing
# mid-script (paranoid case where rimraf was installed somewhere other
# than root). Both scripts must log the mode switch when it happens.
assert_fixed_string_in_file 'rimraf no longer resolvable; switching to native deletion mode' \
  "clean-node-modules.sh must log a mode switch when rimraf becomes unresolvable mid-script (per-deletion re-probe)" \
  "$BASH_SCRIPT"
assert_fixed_string_in_file 'rimraf no longer resolvable; switching to native deletion mode' \
  "clean-node-modules.ps1 must log a mode switch when rimraf becomes unresolvable mid-script (per-deletion re-probe)" \
  "$PS_SCRIPT"

# Post-deletion verification: rimraf has been observed (rarely) on Windows
# to exit 0 while leaving a partial deletion when files are locked. Each
# script must re-test the target after a successful rimraf invocation and
# fall back to native deletion if the path still exists. Trusting only
# $? / $LASTEXITCODE would let that state escape and break the next
# `npm install`.
assert_fixed_string_in_file 'rimraf exited 0 but' \
  "clean-node-modules.sh must verify the target was actually removed after rimraf exits 0 (defense against silent partial-deletion on Windows)" \
  "$BASH_SCRIPT"
assert_fixed_string_in_file 'rimraf exited 0 but' \
  "clean-node-modules.ps1 must verify the target was actually removed after rimraf exits 0 (defense against silent partial-deletion on Windows)" \
  "$PS_SCRIPT"
# Belt-and-braces: PowerShell post-rimraf re-test must use Test-Path
# -LiteralPath (so a path containing wildcard metacharacters like `[` is
# not interpreted as a wildcard pattern by Test-Path).
# shellcheck disable=SC2016 # literal `$target` is the source-text variable name.
assert_fixed_string_in_file 'Test-Path -LiteralPath $target' \
  "clean-node-modules.ps1 must re-test the target after rimraf via Test-Path -LiteralPath \$target" \
  "$PS_SCRIPT"

# The Makefile must expose a clean-node-modules target so agents and humans
# have a single discoverable entry point on Unix shells.
if [[ -f "$MAKEFILE" ]]; then
  if ! grep -Eq '^clean-node-modules:' "$MAKEFILE"; then
    contract_record_failure \
      "Makefile must expose a clean-node-modules target" \
      "Makefile" \
      "target" \
      "^clean-node-modules:"
  fi
fi

# Root package.json must declare rimraf in devDependencies so the
# node-bin invocation resolves deterministically after `npm install`.
# Use node so the JSON parse is identical on every platform and survives
# trailing-comma / formatting drift that a grep would mishandle.
if [[ -f "$ROOT_PACKAGE_JSON" ]]; then
  if ! ( cd "$REPO_ROOT" && \
        node --input-type=commonjs -e "process.exit(JSON.parse(require('fs').readFileSync('package.json','utf8')).devDependencies?.rimraf ? 0 : 1)" \
        >/dev/null 2>&1 ); then
    contract_record_failure \
      "root package.json must declare rimraf in devDependencies so the recovery script can resolve it via require.resolve" \
      "package.json" \
      "field" \
      "devDependencies.rimraf"
  fi
fi

contract_finish
