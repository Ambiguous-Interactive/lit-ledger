#!/usr/bin/env pwsh
#Requires -Version 7.0

<#
.SYNOPSIS
    Remove every node_modules/ directory in the repo so a subsequent
    `npm install` can rebuild from a clean state.

.DESCRIPTION
    Recovery escape hatch for cross-platform install churn: switching
    between WSL/Linux and Windows-native shells in the same checkout
    leaves node_modules/ populated with a mix of platform-specific
    binaries plus Linux-only symlinks that Windows tools cannot follow.
    The symptom is Vite reporting
        Failed to resolve import "@lit-ledger/api-client"
    (see .llm/skills/quick-launch-dev-troubleshooting/SKILL.md and
    .llm/skills/dev-launcher-contracts/SKILL.md).

    Deletion prefers `rimraf` (a project devDependency) because rimraf
    transparently handles long Windows paths, locked junctions, and EBUSY
    retries that PowerShell's Remove-Item cannot. We invoke rimraf via
    `node <resolved-bin> <target>` rather than via npx: on modern npm,
    npx with a missing package no longer fails cleanly — it prompts
    "OK to proceed?" interactively and on a non-TTY pipe (the typical
    Start-Process / PSReadLine scenario) returns a cryptic
    `npx canceled due to missing packages and no YES option` error that
    aborts the heal. The node-bin invocation has no npm/npx involvement
    at all (just node + a resolved filesystem path), so it cannot
    exhibit that failure mode.

    Order matters: workspaces are processed FIRST (sorted for
    determinism), and root node_modules/ is processed LAST. rimraf
    itself lives in root node_modules/, so deleting root first would
    wipe rimraf out from under every subsequent workspace deletion.

    Defense in depth: we re-probe rimraf availability before each
    deletion and switch to native Remove-Item if rimraf becomes
    unresolvable mid-script. The mode switch is logged.

    Native fallback: if rimraf is not resolvable from the local npm
    store, we drop to PowerShell's native
    `Remove-Item -LiteralPath -Recurse -Force`. The recovery scenario
    deliberately removes rimraf, so a hard dependency on it would defeat
    this script's purpose.

    Idempotent: missing node_modules/ directories are skipped quietly.
    Discovers the repo root via `git rev-parse --show-toplevel` and
    refuses to run outside a git working tree.
#>

$ErrorActionPreference = 'Stop'

function Write-Status([string]$Message) {
    Write-Host "clean-node-modules: $Message"
}

function Stop-WithError([string]$Message) {
    # Avoid Write-Error here: with $ErrorActionPreference = 'Stop' it throws
    # immediately and the subsequent `exit 1` is unreachable, so the parent
    # process sees a PowerShell exception trace rather than a clean exit 1.
    # [Console]::Error.WriteLine writes the diagnostic verbatim and the
    # explicit exit gives the caller the conventional non-zero status.
    [Console]::Error.WriteLine("clean-node-modules: $Message")
    exit 1
}

# `node` is mandatory (rimraf probe + node-bin invocation). `git` is
# mandatory (we resolve repo root via `git rev-parse`). `npx` is NO
# LONGER required because we resolve the rimraf bin via require.resolve
# and invoke it through `node` directly — no npm/npx in the deletion
# path at all (eliminates the "npx canceled due to missing packages and
# no YES option" failure mode on Windows).
foreach ($tool in @('git', 'node')) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        Stop-WithError "$tool is required but was not found on PATH"
    }
}

$repoRoot = (& git rev-parse --show-toplevel 2>$null)
if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($repoRoot)) {
    Stop-WithError "must be run inside a git working tree"
}
$repoRoot = $repoRoot.Trim()

$rootPackageJson = Join-Path $repoRoot 'package.json'
if (-not (Test-Path -LiteralPath $rootPackageJson -PathType Leaf)) {
    Stop-WithError "no package.json at repo root: $repoRoot"
}

# Read the workspaces field via node so the JSON parse is identical to
# the bash companion (and no jq dependency). --input-type=commonjs guards
# against a future root `"type": "module"` flip. Pass the absolute path
# through the environment so we never need to escape backslashes (or
# embedded spaces) into a JavaScript string literal.
#
# npm supports two `workspaces` shapes:
#   1. Array form:  "workspaces": ["packages/*", "web"]
#   2. Object form: "workspaces": { "packages": ["packages/*", "web"], ... }
# (see https://docs.npmjs.com/cli/v10/configuring-npm/package-json#workspaces).
# This project currently uses the array form, but downstream tooling
# sometimes migrates to the object form; both companion scripts must
# parse both shapes so the recovery helper does not silently no-op.
$env:CLEAN_NODE_MODULES_ROOT_PACKAGE_JSON = $rootPackageJson
try {
    $workspacesRaw = & node --input-type=commonjs -e "const ws = JSON.parse(require('fs').readFileSync(process.env.CLEAN_NODE_MODULES_ROOT_PACKAGE_JSON,'utf8')).workspaces; const arr = Array.isArray(ws) ? ws : (ws && ws.packages) || []; console.log(arr.join('\n'));"
    if ($LASTEXITCODE -ne 0) {
        Stop-WithError "failed to read workspaces field from package.json"
    }
}
finally {
    Remove-Item Env:CLEAN_NODE_MODULES_ROOT_PACKAGE_JSON -ErrorAction SilentlyContinue
}

$workspacePatterns = @()
if ($null -ne $workspacesRaw) {
    foreach ($line in ($workspacesRaw -split "`r?`n")) {
        $trimmed = $line.Trim()
        if (-not [string]::IsNullOrWhiteSpace($trimmed)) {
            # Strip leading ./ ../ .\ ..\ so the pattern is relative to
            # repo root regardless of which path style appears in
            # package.json. -replace handles all four uniformly; the prior
            # TrimStart('.', '/') only stripped chars (not pairs/sequences).
            $trimmed = $trimmed -replace '^[.\\/]+', ''
            $workspacePatterns += $trimmed
        }
    }
}

# Collect target node_modules paths. ORDER: workspace targets first
# (sorted, for determinism), root node_modules LAST. See header for the
# full rationale — TL;DR: rimraf lives in root node_modules, so deleting
# root first would wipe out the tool every subsequent workspace deletion
# needs. With root last, rimraf survives every workspace deletion; only
# the final deletion loses rimraf, and nothing comes after it.
$targets = New-Object System.Collections.Generic.List[string]

foreach ($pattern in $workspacePatterns) {
    # $repoRoot is a LITERAL filesystem path; it must NOT be interpreted
    # as a PowerShell wildcard. A repo checked out into a path containing
    # `[` / `]` (legal on every supported filesystem — npm itself permits
    # it) would otherwise silently match zero entries because Get-Item -Path
    # treats `[abc]` as a character class. The workspace `$pattern`,
    # however, IS intended to expand as a glob (e.g. `packages/*`), so we
    # only escape the repo-root portion and join the user-supplied pattern
    # in afterwards.
    $escapedRepoRoot = [System.Management.Automation.WildcardPattern]::Escape($repoRoot)
    $globPath = Join-Path $escapedRepoRoot $pattern
    # Get-Item supports glob patterns natively; SilentlyContinue makes
    # non-matching patterns expand to zero entries.
    $globMatches = Get-Item -Path $globPath -ErrorAction SilentlyContinue |
        Sort-Object -Property FullName
    foreach ($globMatch in $globMatches) {
        if ($globMatch.PSIsContainer) {
            [void]$targets.Add((Join-Path $globMatch.FullName 'node_modules'))
        }
    }
}

# Root LAST — see ordering note above.
[void]$targets.Add((Join-Path $repoRoot 'node_modules'))

Write-Status "repo root: $repoRoot"
Write-Status 'workspaces field:'
foreach ($pattern in $workspacePatterns) {
    Write-Host "  - $pattern"
}

# Resolve the rimraf bin path via node + require.resolve. We probe via
# `require.resolve('rimraf/package.json')` rather than a rimraf CLI flag
# because rimraf 5.x removed `--version` (exits 1 with "unknown option"),
# which would otherwise pin the probe to fail on every recent rimraf and
# silently force the native Remove-Item fallback even when rimraf IS
# installed — defeating this script's purpose on Windows, where rimraf
# handles locked junctions and long paths that PowerShell's Remove-Item
# cannot. The require.resolve form works across rimraf 3–6 because it
# depends only on rimraf being resolvable from cwd's node_modules tree,
# not on any CLI surface. The probe runs `node` directly (no cmd.exe
# routing) because `node` is a real executable on PATH (not an
# extensionless shim) on both Linux and Windows.
#
# Returns the absolute path to the rimraf bin script when rimraf is
# resolvable; empty string otherwise. Callers MUST tolerate either
# outcome (caller-side fallback to native Remove-Item).
function Resolve-RimrafBin {
    $script = @"
try {
    const path = require('path');
    const pkgPath = require.resolve('rimraf/package.json');
    const pkg = require(pkgPath);
    const dir = path.dirname(pkgPath);
    const bin = typeof pkg.bin === 'string' ? pkg.bin : pkg.bin.rimraf;
    process.stdout.write(path.join(dir, bin));
} catch (e) { process.exit(1); }
"@
    $resolved = & node --input-type=commonjs -e $script 2>$null
    if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($resolved)) {
        return ''
    }
    return $resolved.Trim()
}

# Print initial deletion mode. We re-probe before each deletion (defense
# in depth), so this is informational; the per-deletion log line is the
# load-bearing one for observability.
$initialRimrafBin = Resolve-RimrafBin
if (-not [string]::IsNullOrWhiteSpace($initialRimrafBin)) {
    $rimrafMode = 'rimraf'
} else {
    $rimrafMode = 'native'
}
Write-Status "deletion mode: $rimrafMode"

$deleted = 0
$skipped = 0
foreach ($target in $targets) {
    if (Test-Path -LiteralPath $target) {
        # Re-probe rimraf availability before EACH deletion. Catches the
        # paranoid case where rimraf was installed in a workspace
        # node_modules instead of root, and a prior workspace deletion
        # wiped it out mid-script.
        $currentRimrafBin = ''
        if ($rimrafMode -eq 'rimraf') {
            $currentRimrafBin = Resolve-RimrafBin
            if ([string]::IsNullOrWhiteSpace($currentRimrafBin)) {
                Write-Status 'rimraf no longer resolvable; switching to native deletion mode'
                $rimrafMode = 'native'
            }
        }

        Write-Status "deleting ($rimrafMode) $target"
        if ($rimrafMode -eq 'rimraf') {
            # Invoke rimraf via `node <bin> <target>` — no npm/npx
            # involvement, so the "no YES option" interactive-prompt
            # failure mode on Windows cannot happen. PowerShell's `&`
            # operator passes each argument individually to
            # CreateProcess, so embedded spaces in $target (e.g.
            # `C:\Some Path\node_modules`) and in $currentRimrafBin are
            # both handled correctly without manual quoting.
            & node $currentRimrafBin $target
            if ($LASTEXITCODE -ne 0) {
                Write-Status "rimraf deletion failed; falling back to native Remove-Item for $target"
                Remove-Item -LiteralPath $target -Recurse -Force -ErrorAction Stop
            }
            else {
                # Post-deletion verification: on Windows, rimraf has
                # been observed (rarely) to exit 0 while leaving a
                # partial deletion when files are locked. Trusting only
                # $LASTEXITCODE would let that state escape and break
                # the subsequent `npm install`. Re-test the path; if it
                # still exists, log a warning and finish the job with
                # native Remove-Item.
                if (Test-Path -LiteralPath $target) {
                    Write-Status "rimraf exited 0 but $target still exists; falling back to native Remove-Item"
                    Remove-Item -LiteralPath $target -Recurse -Force -ErrorAction Stop
                }
            }
        }
        else {
            # Native fallback handles any path rimraf cannot reach. On
            # Windows this is best-effort against junctions/long paths;
            # the rimraf path is preferred whenever available.
            Remove-Item -LiteralPath $target -Recurse -Force -ErrorAction Stop
        }
        $deleted++
    }
    else {
        Write-Status "skip (absent) $target"
        $skipped++
    }
}

Write-Status "done (deleted=$deleted, skipped=$skipped). Run 'npm install' to rebuild."
# The optional rimraf probe can leave a nonzero native exit code after a
# successful Remove-Item fallback. Report the cleanup result to the launcher.
exit 0
