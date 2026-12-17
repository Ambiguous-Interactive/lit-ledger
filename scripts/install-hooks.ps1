#!/usr/bin/env pwsh
#Requires -Version 7.0

<#
.SYNOPSIS
    Install git hooks from .githooks/ and run the dev startup reliability
    dependency preflight. Windows-native equivalent of install-hooks.sh.

.DESCRIPTION
    Mirrors scripts/install-hooks.sh so that Windows users running
    `npm run hooks:install` from PowerShell (where `bash` and POSIX
    `make` may not be on PATH inside any bash that npm finds first —
    e.g. WSL bash, which does not inherit scoop-installed Windows
    binaries) get the same setup result without needing to bounce
    through a POSIX shell.

    The git alias body for `git stage-safe` is kept byte-for-byte
    identical to install-hooks.sh so the alias works the same way
    regardless of which installer wrote it. The alias still shells out
    to `bash` at invocation time — that is intentional: it matches
    install-hooks.sh exactly, and `git stage-safe` is invoked from
    contexts (hooks, agents) that already have bash available.

    `chmod +x` is intentionally NOT issued from this script. NTFS does
    not carry the POSIX executable bit, hook files are tracked in the
    git index with mode 100755 (asserted by
    hook-preflight-contracts.test.sh), and git for Windows invokes
    hooks via their shebang line regardless of working-tree mode.
    Calling `git update-index --chmod=+x` here would dirty the index
    and is therefore avoided.
#>

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Write-Status([string]$Message) {
    Write-Host $Message
}

function Stop-WithError([string]$Message) {
    # Avoid Write-Error: with $ErrorActionPreference = 'Stop' it throws an
    # exception and the subsequent `exit 1` becomes unreachable, so callers
    # see a PowerShell stack trace instead of a clean non-zero status.
    [Console]::Error.WriteLine($Message)
    exit 1
}

# Locate a POSIX bash that can actually see the Windows-native PATH (so
# scoop-installed tools like shellcheck/node/npm are discoverable). The WSL
# launcher at %SystemRoot%\System32\bash.exe runs inside a Linux VM whose
# PATH does NOT include scoop's Windows binaries — invoking the preflight
# through WSL bash reproduces the very failure mode this installer exists
# to fix. We therefore explicitly skip System32\bash.exe and prefer Git for
# Windows / scoop bash, falling back to any other non-WSL bash on PATH.
function Find-NativeBash {
    $systemRoot = [System.Environment]::GetFolderPath('Windows')
    if ([string]::IsNullOrEmpty($systemRoot)) { $systemRoot = $env:SystemRoot }
    # Defensive fallback (Windows only): in sandboxed/restricted environments
    # both lookups above may return empty, which would silently disable the
    # WSL-launcher exclusion below and let System32\bash.exe back in. The
    # canonical NT path is well-known, so hard-coding it as a last resort is
    # strictly safer than comparing against an empty string. On non-Windows
    # platforms we leave $systemRoot empty — there is no WSL launcher to skip
    # and `Join-Path 'C:\Windows' ...` would error out because the drive does
    # not exist.
    if ([string]::IsNullOrEmpty($systemRoot) -and $IsWindows) { $systemRoot = 'C:\Windows' }
    $wslLauncher = if ($systemRoot) { (Join-Path $systemRoot 'System32\bash.exe').ToLowerInvariant() } else { '' }

    $candidates = New-Object System.Collections.Generic.List[string]
    foreach ($envName in @('ProgramFiles', 'ProgramFiles(x86)', 'ProgramW6432', 'LOCALAPPDATA')) {
        $base = [System.Environment]::GetEnvironmentVariable($envName)
        if ($base) {
            $candidates.Add((Join-Path $base 'Git\bin\bash.exe'))
            $candidates.Add((Join-Path $base 'Git\usr\bin\bash.exe'))
            $candidates.Add((Join-Path $base 'Programs\Git\bin\bash.exe'))
        }
    }
    if ($env:USERPROFILE) {
        $candidates.Add((Join-Path $env:USERPROFILE 'scoop\apps\git\current\bin\bash.exe'))
        $candidates.Add((Join-Path $env:USERPROFILE 'scoop\shims\bash.exe'))
        $candidates.Add((Join-Path $env:USERPROFILE 'scoop\apps\msys2\current\usr\bin\bash.exe'))
    }
    foreach ($cand in $candidates) {
        if ($cand -and (Test-Path -LiteralPath $cand -PathType Leaf)) {
            return $cand
        }
    }

    # Last-ditch: scan PATH for bash entries, skipping the WSL launcher.
    $found = Get-Command bash -All -ErrorAction SilentlyContinue
    if ($found) {
        foreach ($cmd in $found) {
            $src = $cmd.Source
            if ([string]::IsNullOrEmpty($src)) { continue }
            if ($src.ToLowerInvariant() -eq $wslLauncher) { continue }
            return $src
        }
    }
    return $null
}

foreach ($tool in @('git')) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        Stop-WithError "install-hooks: required tool '$tool' was not found on PATH. On Windows, install via scoop: 'scoop install $tool'."
    }
}

$repoRoot = (& git rev-parse --show-toplevel 2>$null)
if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($repoRoot)) {
    Stop-WithError 'install-hooks: must run inside a git working tree (git rev-parse --show-toplevel failed).'
}
$repoRoot = $repoRoot.Trim()
$hooksPath = '.githooks'
$hooksDir = Join-Path $repoRoot $hooksPath

Write-Status 'Installing git hooks...'

& git config core.hooksPath "$hooksPath"
if ($LASTEXITCODE -ne 0) {
    Stop-WithError 'install-hooks: git config core.hooksPath failed.'
}

# Stage-safe alias body is kept identical to install-hooks.sh so behavior
# does not diverge based on which installer was used. Quoting the variable
# on the call site is defensive: PowerShell already passes the variable as
# a single argument verbatim, but the explicit quotes make intent clear and
# mirror install-hooks.sh.
$stageSafeAlias = '!f() { repo_root="$(git rev-parse --show-toplevel)" && bash "$repo_root/scripts/stage-safe.sh" "$@"; }; f'
& git config alias.stage-safe "$stageSafeAlias"
if ($LASTEXITCODE -ne 0) {
    Stop-WithError 'install-hooks: git config alias.stage-safe failed.'
}

Write-Status "Git hooks installed from $hooksDir"
# Emit the configured hooks path unconditionally to match install-hooks.sh
# output exactly. A failure of `git config` here is already covered by the
# preceding write above succeeding, but we still print a trimmed value
# (empty if git unexpectedly emits nothing) rather than skipping the line.
$configuredPath = & git config core.hooksPath
if ($null -eq $configuredPath) { $configuredPath = '' }
Write-Status "Hook path set to: $($configuredPath.ToString().Trim())"
Write-Status 'Git alias installed: git stage-safe -- <paths|git-add-args>'

Write-Status ''
Write-Status 'Running dev startup reliability dependency preflight...'

# On Windows we deliberately bypass `make` for the preflight: scoop's GNU
# Make defaults its recipe SHELL to cmd.exe when /bin/sh is unavailable,
# which cannot parse the POSIX recipe body. Instead we invoke the extracted
# scripts/check-dev-reliability-deps.sh script directly using a non-WSL
# bash so scoop-installed tools (shellcheck/node/npm) are visible. The
# Unix installer (install-hooks.sh) still goes through `make` because
# /bin/sh is the canonical recipe shell on Linux/macOS.
$bashExe = Find-NativeBash
if (-not $bashExe) {
    Stop-WithError @'
install-hooks: no non-WSL bash was found on PATH. The dev startup reliability
preflight is implemented as a POSIX shell script. Install one of:
  * Git for Windows (provides bash.exe at "C:\Program Files\Git\bin\bash.exe"), or
  * 'scoop install git' (then restart your PowerShell so scoop\shims is on PATH),
then re-run: npm run hooks:install

Note: the WSL launcher at %SystemRoot%\System32\bash.exe is intentionally
skipped because its Linux-side PATH does not include scoop-installed Windows
binaries (shellcheck/node/npm), which would reproduce the original failure.
'@
}

$preflightScript = Join-Path $repoRoot 'scripts/check-dev-reliability-deps.sh'
if (-not (Test-Path -LiteralPath $preflightScript -PathType Leaf)) {
    Stop-WithError "install-hooks: preflight script not found at $preflightScript"
}

& $bashExe $preflightScript
if ($LASTEXITCODE -ne 0) {
    Stop-WithError 'Dependency preflight failed. Fix missing tools above and re-run: npm run hooks:install'
}

Write-Status 'Dependency preflight passed'
