#!/usr/bin/env pwsh
#Requires -Version 7.0

param(
    [switch]$BackendOnly,
    [switch]$WithDeps,
    [switch]$NoDeps,
    [switch]$NoOtel,
    [int]$ApiStartPort = 8080,
    [int]$ViteStartPort = 5173
)

$ErrorActionPreference = 'Stop'

$script:DefaultFdSoftTarget = 4096
$script:DefaultHealthTimeoutColdSec = 60
$script:DefaultHealthTimeoutWarmSec = 20
$script:DefaultStartupMode = 'cold'
$script:StartupState = 'init'
$script:StartupProfile = 'cold'

function Set-StartupState([string]$State) {
    $script:StartupState = $State
    Write-Host "STATE: $State"
}

function Get-PositiveIntFromEnv(
    [string]$Name,
    [int]$DefaultValue
) {
    $raw = [Environment]::GetEnvironmentVariable($Name)
    if ([string]::IsNullOrWhiteSpace($raw)) {
        return $DefaultValue
    }

    [int]$parsed = 0
    if (-not [int]::TryParse($raw, [ref]$parsed) -or $parsed -le 0) {
        throw "$Name must be a positive integer (received: '$raw')"
    }

    return $parsed
}

function Resolve-HealthTimeout {
    $mode = [Environment]::GetEnvironmentVariable('LIT_LEDGER_DEV_STARTUP_MODE')
    if ([string]::IsNullOrWhiteSpace($mode)) {
        $mode = $script:DefaultStartupMode
    }

    $cold = Get-PositiveIntFromEnv -Name 'LIT_LEDGER_DEV_HEALTH_TIMEOUT_COLD_SEC' -DefaultValue $script:DefaultHealthTimeoutColdSec
    $warm = Get-PositiveIntFromEnv -Name 'LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC' -DefaultValue $script:DefaultHealthTimeoutWarmSec

    switch ($mode.ToLowerInvariant()) {
        'cold' {
            $script:StartupProfile = 'cold'
            return $cold
        }
        'warm' {
            $script:StartupProfile = 'warm'
            return $warm
        }
        default {
            throw "LIT_LEDGER_DEV_STARTUP_MODE must be 'cold' or 'warm' (received: '$mode')"
        }
    }
}

function Assert-RequiredCommands([bool]$BackendOnlyMode) {
    $required = @('go')
    if (-not $BackendOnlyMode) {
        # `node` is required in addition to `npm` because the post-install
        # workspace-resolution probe (Test-WorkspaceResolution) shells out
        # to `node --input-type=module -e ...`. A toolchain with `npm` but
        # no `node` on PATH would otherwise fail downstream with a generic
        # CommandNotFoundException instead of this targeted pre-flight
        # error.
        $required += 'npm'
        $required += 'node'
    }

    if ($IsLinux -or $IsMacOS) {
        $required += 'setsid'
    }

    foreach ($cmd in $required) {
        if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
            if ($cmd -eq 'setsid') {
                throw @"
Required command not found: setsid
Linux/macOS dev startup requires setsid for reliable process-group cleanup.
Remediation:
  - Linux: install util-linux (provides setsid)
  - macOS: install/provide setsid and ensure it is on PATH
"@
            }

            throw "Required command not found: $cmd"
        }
    }
}

function Resolve-DependencyMode {
    if ($NoOtel) {
        $env:OTEL_OPT_OUT = '1'
    }

    if ($WithDeps -and $NoDeps) {
        throw 'Use only one of -WithDeps or -NoDeps'
    }

    if ($NoDeps) {
        $env:LIT_LEDGER_DEPS_DEV_FALLBACK = '1'
        Write-Host 'Dependency mode: external fallback (-NoDeps)'
        return
    }

    if ($IsWindows) {
        if ($WithDeps) {
            throw 'Windows native -WithDeps is not supported yet because the supervisor RPC uses a Unix socket. Use -NoDeps with an external Ollama/Calibre setup.'
        }
        $env:LIT_LEDGER_DEPS_DEV_FALLBACK = '1'
        Write-Host 'Dependency mode: external fallback (Windows native)'
        return
    }

    if ($WithDeps) {
        throw 'PowerShell -WithDeps is not implemented on Unix yet; use scripts/dev.sh --with-deps for supervisor-managed dependencies.'
    }

    $env:LIT_LEDGER_DEPS_DEV_FALLBACK = '1'
    Write-Host 'Dependency mode: external fallback (PowerShell default)'
}

function Ensure-FdLimit {
    if (-not ($IsLinux -or $IsMacOS)) {
        Write-Host "Skipping FD preflight on unsupported OS: $([System.Runtime.InteropServices.RuntimeInformation]::OSDescription)"
        return
    }

    $target = Get-PositiveIntFromEnv -Name 'LIT_LEDGER_DEV_FD_SOFT_TARGET' -DefaultValue $script:DefaultFdSoftTarget

    $bashCmd = Get-Command bash -ErrorAction SilentlyContinue
    if ($null -eq $bashCmd) {
        throw "FD preflight requires 'bash' to read open-file limits on this platform"
    }

    $soft = (& bash -lc 'ulimit -Sn' 2>$null)
    $hard = (& bash -lc 'ulimit -Hn' 2>$null)

    if ([string]::IsNullOrWhiteSpace($soft) -or [string]::IsNullOrWhiteSpace($hard)) {
        throw 'Unable to read open-file limits via ulimit'
    }

    $soft = $soft.Trim()
    $hard = $hard.Trim()

    if ($soft -eq 'unlimited') {
        Write-Host 'FD preflight: soft limit already unlimited'
        return
    }

    [int]$softInt = 0
    if (-not [int]::TryParse($soft, [ref]$softInt) -or $softInt -le 0) {
        throw "Unsupported soft FD limit value from ulimit: '$soft'"
    }

    [int]$hardInt = 0
    if ($hard -ne 'unlimited' -and (-not [int]::TryParse($hard, [ref]$hardInt) -or $hardInt -le 0)) {
        throw "Unsupported hard FD limit value from ulimit: '$hard'"
    }

    if ($softInt -ge $target) {
        Write-Host "FD preflight: soft limit $softInt satisfies target $target"
        return
    }

    throw @"
Open-file soft limit ($softInt) is below required target ($target).
Remediation:
  1) Current hard limit: $hard
  2) Try current shell: ulimit -n $target
  3) Linux (persistent): update /etc/security/limits.conf and ensure pam_limits is enabled
  4) macOS (persistent): use launchctl to raise maxfiles soft/hard limits
  5) Re-run this script after increasing limits
"@
}

function Find-FreePort([int]$StartPort) {
    $port = $StartPort
    $attempts = 0

    while ($attempts -lt 100) {
        if ($port -gt 65535) {
            throw "Port search exceeded valid range (65535)"
        }
        try {
            $listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, $port)
            $listener.Start()
            $listener.Stop()
            return $port
        }
        catch {
            $port++
            $attempts++
        }
    }

    throw "Could not find a free port after 100 attempts starting at $StartPort"
}

function Wait-Healthy(
    [int]$Port,
    [System.Diagnostics.Process]$BackendProcess,
    [int]$TimeoutSec
) {
    if ($TimeoutSec -le 0) {
        throw "TimeoutSec must be greater than zero"
    }

    $deadline = (Get-Date).AddSeconds($TimeoutSec)

    Write-Host -NoNewline 'Waiting for API server to be healthy'
    while ((Get-Date) -lt $deadline) {
        if ($BackendProcess.HasExited) {
            throw "Backend process exited before becoming healthy (pid=$($BackendProcess.Id), exit=$($BackendProcess.ExitCode), state=$($script:StartupState))"
        }

        try {
            $null = Invoke-RestMethod -Uri "http://localhost:$Port/api/health" -TimeoutSec 1
            Write-Host ' ready!'
            return
        }
        catch {
            Write-Host -NoNewline '.'
            Start-Sleep -Milliseconds 500
        }
    }

    Write-Host ' TIMEOUT'
    throw "API server did not become healthy within ${TimeoutSec}s (profile=$($script:StartupProfile), state=$($script:StartupState))"
}

function Write-ClickableUrl([string]$Url) {
    $esc = [char]27
    Write-Host "${esc}]8;;${Url}${esc}\${Url}${esc}]8;;${esc}\"
}

$script:childProcesses = @()
$script:sessionLeaderPids = [System.Collections.Generic.HashSet[int]]::new()

function Add-ChildProcess(
    [System.Diagnostics.Process]$Process,
    [switch]$SessionLeader
) {
    if ($null -ne $Process) {
        $script:childProcesses += $Process

        if ($SessionLeader) {
            $null = $script:sessionLeaderPids.Add([int]$Process.Id)
        }
    }
}

function Resolve-WindowsCommandPath([string]$Name) {
    # Filter to Application so PowerShell's ExternalScript precedence does NOT
    # return npm.ps1 (or similar .ps1 wrappers) ahead of npm.cmd, AND take the
    # first match: Get-Command -CommandType Application returns an array when
    # the name resolves on multiple PATH entries (a user who ran `npm install
    # -g` has both `C:\Program Files\nodejs\npm.cmd` and `%APPDATA%\npm\npm.cmd`;
    # nvm-windows / volta / fnm do the same). PATH-precedence first match wins,
    # matching cmd.exe's own search order. Without `Select-Object -First 1` the
    # array is coerced to a space-joined string at the `[string]` parameter
    # boundary of Resolve-LaunchInvocation, producing /d /c "<a> <b>" garbage.
    # Pure helper (no $IsWindows gate) so a Linux test can exercise the multi-
    # match behavior; production callers (Start-ManagedProcess) gate on $isUnix.
    $command = Get-Command $Name -CommandType Application -ErrorAction SilentlyContinue |
        Select-Object -First 1
    if ($null -ne $command -and -not [string]::IsNullOrWhiteSpace($command.Source)) {
        return [string]$command.Source
    }
    return $Name
}

function Resolve-LaunchInvocation(
    [string]$FilePath,
    [string[]]$ArgumentList,
    [ValidateSet('Windows', 'Unix')][string]$Platform,
    [string]$ComSpec,
    [string]$PwshExePath = ''
) {
    if ($null -eq $ArgumentList) { $ArgumentList = @() }
    if ($Platform -eq 'Windows') {
        $ext = [System.IO.Path]::GetExtension($FilePath)
        if ($ext -in @('.cmd', '.bat', '')) {
            if ([string]::IsNullOrWhiteSpace($ComSpec)) {
                throw "Cannot launch '$FilePath' on Windows: ComSpec (cmd.exe) is not available"
            }
            # Wrap the program path in LITERAL double-quote characters BEFORE handing
            # to Start-Process. PowerShell's Start-Process -ArgumentList joins array
            # elements with spaces WITHOUT quoting tokens that contain whitespace
            # (ProcessStartInfo.Arguments = string.Join(' ', array); see PowerShell
            # #15131). So a spaced program path inside the array (the default
            # Node-on-Windows install at 'C:\Program Files\nodejs\npm.cmd' is the
            # common case) would arrive at cmd.exe unquoted, get split on whitespace
            # at 'C:\Program', and cmd would emit
            # "is not recognized as an internal or external command". By embedding
            # the quotes in the array element ourselves, the joined Arguments string
            # contains them; on Windows .NET passes Arguments verbatim to
            # CreateProcess, and cmd.exe's "exactly two quote characters around an
            # executable name" preservation rule (active without '/s') keeps the
            # program path quoted as we intend.
            #
            # We pass '/d', '/c' (NOT '/d', '/s', '/c'). The '/s' flag would strip
            # the leading/trailing quotes of the post-/c text, defeating the
            # preservation rule on this single-program-quote form.
            $quotedProgram = '"' + $FilePath + '"'
            # Defense-in-depth: this form supports a SPACED PROGRAM PATH only, not
            # spaced argument values — those would push the quote count past 2 and
            # trip cmd's old quote-stripping behavior. We have no such caller today
            # (all current args are simple flags + ports). Throw explicitly to
            # surface any future regression rather than silently producing broken
            # cmdlines. The spaced WorkingDirectory is passed as a separate
            # Start-Process parameter and never appears on the cmd command line.
            foreach ($a in $ArgumentList) {
                if ($a -match '\s' -or $a -match '"') {
                    throw "Cmd-route does not support arguments containing whitespace or double-quotes (got: '$a'). Refactor Resolve-LaunchInvocation to the canonical 'cmd /d /s /c ""<outer-wrapped inner>""' form to support that case."
                }
            }
            return [pscustomobject]@{ FilePath = $ComSpec; ArgumentList = @('/d', '/c', $quotedProgram) + $ArgumentList }
        }
        if ($ext -eq '.ps1') {
            if ([string]::IsNullOrWhiteSpace($PwshExePath)) {
                throw "Cannot launch '$FilePath' on Windows: PowerShell executable path is not available"
            }
            # Route .ps1 through pwsh -NoProfile -File. CreateProcess cannot load .ps1
            # as a PE; pwsh is the canonical interpreter. -NoProfile keeps launch fast
            # and avoids inheriting interactive profile side-effects.
            # Defense-in-depth: in the production call graph this branch is
            # currently unreachable because Resolve-WindowsCommandPath filters
            # Get-Command to -CommandType Application, so .ps1 wrappers like
            # npm.ps1 are never selected ahead of npm.cmd. We keep the branch
            # belt-and-braces for any FUTURE caller of Resolve-LaunchInvocation
            # that bypasses Resolve-WindowsCommandPath (tests, new launch paths).
            return [pscustomobject]@{ FilePath = $PwshExePath; ArgumentList = @('-NoProfile', '-File', $FilePath) + $ArgumentList }
        }
        # Direct .exe launch: Start-Process invokes CreateProcess on the file, which
        # requires a real PE (Portable Executable) image. A non-PE file with a .exe
        # extension would fail with "%1 is not a valid Win32 application" — see the
        # invariant note on Resolve-BackendBinaryPath.
        return [pscustomobject]@{ FilePath = $FilePath; ArgumentList = $ArgumentList }
    }
    return [pscustomobject]@{ FilePath = 'setsid'; ArgumentList = @($FilePath) + $ArgumentList }
}

function Start-ManagedProcess(
    [string]$FilePath,
    [string[]]$ArgumentList,
    [string]$WorkingDirectory
) {
    if ($null -eq $ArgumentList) { $ArgumentList = @() }
    $isUnix = $IsLinux -or $IsMacOS
    if ($isUnix) {
        $setsidCmd = Get-Command setsid -ErrorAction SilentlyContinue
        if ($null -eq $setsidCmd) {
            throw "Required command disappeared during startup: setsid"
        }
    }

    $platform = if ($isUnix) { 'Unix' } else { 'Windows' }

    # On Windows, resolve the command to its real on-disk path so that bare
    # names like 'npm' map to 'npm.cmd' (CreateProcess cannot launch the
    # extensionless Bash shim directly). Resolve-WindowsCommandPath filters
    # to -CommandType Application (avoiding ExternalScript precedence picking
    # npm.ps1 over npm.cmd — npm/cli#470 / DEV article on PowerShell precedence)
    # AND takes the first match (Get-Command returns an array when multiple
    # PATH entries match — common with `npm install -g`, nvm-windows, volta,
    # fnm — which would otherwise coerce to a space-joined string at the
    # [string] parameter boundary of Resolve-LaunchInvocation and produce
    # garbage cmd.exe args). The helper returns the literal name unchanged
    # when no Application match exists.
    $resolvedFilePath = $FilePath
    $pwshExePath = ''
    if (-not $isUnix) {
        $resolvedFilePath = Resolve-WindowsCommandPath -Name $FilePath

        # PwshExePath is passed as a parameter (rather than reading $PSHOME inside
        # Resolve-LaunchInvocation) to preserve that function as a pure helper so
        # Windows behavior can be asserted from the Linux test lane.
        $candidate = Join-Path $PSHOME 'pwsh.exe'
        if (Test-Path -LiteralPath $candidate) {
            $pwshExePath = $candidate
        }
    }

    $invocation = Resolve-LaunchInvocation -FilePath $resolvedFilePath -ArgumentList $ArgumentList -Platform $platform -ComSpec $env:ComSpec -PwshExePath $pwshExePath

    $startArgs = @{
        NoNewWindow = $true
        PassThru    = $true
        FilePath    = $invocation.FilePath
    }
    if ($invocation.ArgumentList.Count -gt 0) {
        $startArgs['ArgumentList'] = $invocation.ArgumentList
    }
    if (-not [string]::IsNullOrWhiteSpace($WorkingDirectory)) {
        $startArgs['WorkingDirectory'] = $WorkingDirectory
    }

    $proc = Start-Process @startArgs

    return [pscustomobject]@{
        Process = $proc
        SessionLeader = $isUnix
    }
}

function Get-ParentProcessId([System.Diagnostics.Process]$Process) {
    if ($null -eq $Process) {
        return $null
    }

    try {
        $parentProperty = $Process.PSObject.Properties['Parent']
        if ($null -eq $parentProperty -or $null -eq $Process.Parent) {
            return $null
        }

        return [int]$Process.Parent.Id
    }
    catch {
        return $null
    }
}

function Get-DescendantProcessIdsFromPgrep([int]$RootPid) {
    $descendants = [System.Collections.Generic.List[int]]::new()
    $seen = [System.Collections.Generic.HashSet[int]]::new()
    $queue = [System.Collections.Generic.Queue[int]]::new()
    $queue.Enqueue($RootPid)

    while ($queue.Count -gt 0) {
        $currentPid = $queue.Dequeue()
        $children = & pgrep -P $currentPid 2>$null
        if ($LASTEXITCODE -ne 0 -or $null -eq $children) {
            continue
        }

        foreach ($childLine in $children) {
            $trimmed = $childLine.Trim()
            if ([string]::IsNullOrWhiteSpace($trimmed)) {
                continue
            }

            [int]$childPid = 0
            if (-not [int]::TryParse($trimmed, [ref]$childPid)) {
                continue
            }

            if ($seen.Add($childPid)) {
                $descendants.Add($childPid)
                $queue.Enqueue($childPid)
            }
        }
    }

    return $descendants.ToArray()
}

function Get-DescendantProcessIds([int]$RootPid) {
    if (($IsLinux -or $IsMacOS) -and (Get-Command pgrep -ErrorAction SilentlyContinue)) {
        return Get-DescendantProcessIdsFromPgrep -RootPid $RootPid
    }

    $parentToChildren = @{}

    foreach ($candidate in Get-Process -ErrorAction SilentlyContinue) {
        $parentId = Get-ParentProcessId -Process $candidate
        if ($null -eq $parentId) {
            continue
        }

        if (-not $parentToChildren.ContainsKey($parentId)) {
            $parentToChildren[$parentId] = [System.Collections.Generic.List[int]]::new()
        }

        $parentToChildren[$parentId].Add([int]$candidate.Id)
    }

    $descendants = [System.Collections.Generic.List[int]]::new()
    $seen = [System.Collections.Generic.HashSet[int]]::new()
    $stack = [System.Collections.Generic.Stack[int]]::new()
    $stack.Push($RootPid)

    while ($stack.Count -gt 0) {
        $currentPid = $stack.Pop()
        if (-not $parentToChildren.ContainsKey($currentPid)) {
            continue
        }

        foreach ($childPid in $parentToChildren[$currentPid]) {
            if ($seen.Add($childPid)) {
                $descendants.Add($childPid)
                $stack.Push($childPid)
            }
        }
    }

    return $descendants.ToArray()
}

function Stop-ProcessGroup([int]$ProcessId) {
    if (-not ($IsLinux -or $IsMacOS)) {
        return
    }

    if (-not $script:sessionLeaderPids.Contains($ProcessId)) {
        return
    }

    if (-not (Get-Command bash -ErrorAction SilentlyContinue)) {
        return
    }

    & bash -lc "kill -TERM -- -$ProcessId 2>/dev/null || true" | Out-Null
    Start-Sleep -Milliseconds 50
    & bash -lc "kill -KILL -- -$ProcessId 2>/dev/null || true" | Out-Null
}

function Stop-ProcessTree([System.Diagnostics.Process]$Process) {
    if ($null -eq $Process) {
        return
    }

    $rootPid = [int]$Process.Id
    $sweepRootPid = $rootPid

    Stop-ProcessGroup -ProcessId $rootPid

    $proc = $null
    try {
        $proc = Get-Process -Id $rootPid -ErrorAction Stop
        $sweepRootPid = [int]$proc.Id
    }
    catch {
        # The root process may already have exited; group termination above still applies.
    }

    # Kill descendants before parent so nested subprocesses are not orphaned.
    # Run multiple passes to catch rapidly reparenting subprocesses.
    for ($pass = 0; $pass -lt 3; $pass++) {
        # Wrap with @( ) to force an array. PowerShell unrolls single-element
        # collections returned from functions to a scalar at the call site,
        # which makes the bare $descendantIds.Count below throw
        # "The property 'Count' cannot be found on this object" under
        # Set-StrictMode when exactly one descendant exists. This @( ) wrap
        # at every call site is the load-bearing defense; do NOT also
        # comma-prefix the callee return — the two combined double-wrap the
        # array (count becomes 1 around an empty inner array, etc.). The
        # ps1-array-unrolling-contracts.test.sh contract enforces the wrap.
        $descendantIds = @(Get-DescendantProcessIds -RootPid $sweepRootPid)
        if ($descendantIds.Count -eq 0) {
            break
        }

        foreach ($childPid in ($descendantIds | Sort-Object -Descending -Unique)) {
            Stop-Process -Id $childPid -Force -ErrorAction SilentlyContinue
        }

        Start-Sleep -Milliseconds 50
    }

    # Always attempt direct root PID termination as a fallback.
    Stop-Process -Id $rootPid -Force -ErrorAction SilentlyContinue

    $null = $script:sessionLeaderPids.Remove($rootPid)
}

function Resolve-BackendBinaryPath {
    $override = [Environment]::GetEnvironmentVariable('LIT_LEDGER_DEV_BACKEND_BIN')
    if (-not [string]::IsNullOrWhiteSpace($override)) {
        return $override
    }

    $name = 'lit-ledger-dev-backend-' + [guid]::NewGuid().ToString('N')
    if ($IsWindows) {
        # The .exe suffix is REQUIRED to be a real PE (Portable Executable) image:
        # dev.ps1 invokes this binary directly via Start-Process (CreateProcess),
        # which only accepts PE files for a .exe path. Emitting a non-PE file at
        # this path (e.g. a batch shim) would fail with
        # "%1 is not a valid Win32 application". `go build` produces a real PE.
        $name += '.exe'
    }

    return Join-Path ([System.IO.Path]::GetTempPath()) $name
}

function Build-Backend([string]$OutputPath) {
    Write-Host 'Building backend (cold compiles can take several minutes)...'

    # Compile to completion BEFORE the timed health wait so the cold compile of
    # native dependencies (modernc.org/libc) cannot exceed the readiness timeout.
    # Stream output untimed; compilation is bounded, only readiness can hang.
    & go build -tags fts5 -o $OutputPath ./cmd/server
    if ($LASTEXITCODE -ne 0) {
        throw "Backend build failed (go build exit=$LASTEXITCODE)"
    }

    if (-not (Test-Path -LiteralPath $OutputPath)) {
        throw "Backend build did not produce expected binary: $OutputPath"
    }
}

function Get-FrontendViteBinPath([string]$RepoRoot) {
    $binName = if ($IsWindows) { 'vite.cmd' } else { 'vite' }
    return (Join-Path $RepoRoot (Join-Path 'node_modules/.bin' $binName))
}

function Get-FrontendDepsMissingChecks([string]$RepoRoot) {
    $missing = [System.Collections.Generic.List[string]]::new()

    $vitePackage = Join-Path $RepoRoot 'node_modules/vite/package.json'
    if (-not (Test-Path -LiteralPath $vitePackage)) {
        $missing.Add($vitePackage)
    }

    $viteBin = Get-FrontendViteBinPath -RepoRoot $RepoRoot
    if (-not (Test-Path -LiteralPath $viteBin)) {
        $missing.Add($viteBin)
    }

    return $missing.ToArray()
}

function Test-FrontendDepsInstalled([string]$RepoRoot) {
    return @(Get-FrontendDepsMissingChecks -RepoRoot $RepoRoot).Count -eq 0
}

function Invoke-NpmInRepo(
    [string]$RepoRoot,
    [string[]]$ArgumentList,
    [ref]$ExitCode,
    [switch]$SuppressOutput
) {
    if ($null -eq $ArgumentList) { $ArgumentList = @() }

    $isUnix = $IsLinux -or $IsMacOS
    $npmExe = 'npm'
    if (-not $isUnix) {
        $npmCommand = Get-Command npm -CommandType Application -ErrorAction SilentlyContinue |
            Select-Object -First 1
        if ($null -eq $npmCommand) {
            throw 'npm is required for frontend dependency checks but was not found on PATH'
        }
        $npmExe = Resolve-WindowsCommandPath -Name 'npm'
    }

    Push-Location -LiteralPath $RepoRoot
    try {
        if ($SuppressOutput) {
            & $npmExe @ArgumentList *> $null
        }
        else {
            & $npmExe @ArgumentList
        }
        $ExitCode.Value = $LASTEXITCODE
    }
    finally {
        Pop-Location
    }
}

function Assert-FrontendDepsUsable([string]$RepoRoot) {
    $missing = @(Get-FrontendDepsMissingChecks -RepoRoot $RepoRoot)
    if ($missing.Count -gt 0) {
        throw "frontend dependency readiness failed: missing $($missing -join ', ')"
    }

    $smokeArgs = @('exec', '--no', '--workspace', 'web', '--', 'vite', '--version')
    [int]$exitCode = 0
    Invoke-NpmInRepo -RepoRoot $RepoRoot -ArgumentList $smokeArgs -ExitCode ([ref]$exitCode) -SuppressOutput
    if ($exitCode -ne 0) {
        throw "frontend dependency readiness failed: npm exec --no --workspace web -- vite --version exited $exitCode"
    }

    return $true
}

function Get-FrontendDepsReadinessFailure([string]$RepoRoot) {
    try {
        $null = Assert-FrontendDepsUsable -RepoRoot $RepoRoot
        return ''
    }
    catch {
        return "$_"
    }
}

function Test-SkipFrontendInstallRequested {
    $skipInstall = [Environment]::GetEnvironmentVariable('LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL')
    if ([string]::IsNullOrEmpty($skipInstall)) {
        return $false
    }

    $lower = $skipInstall.ToLowerInvariant()
    return -not ($lower -eq '0' -or $lower -eq 'false')
}

function Install-FrontendDeps([string]$RepoRoot) {
    Write-Host 'Installing frontend dependencies (first run can take several minutes)...'

    # Streamed (no redirection). Untimed (npm install can take 5+ minutes when
    # tarballs are cold-fetched; the operator's network bounds it, not us).
    # Explicit include flags keep dev/optional deps available even when the
    # caller's shell has NODE_ENV=production.
    $installArgs = @('install', '--workspaces', '--include-workspace-root', '--include=dev', '--include=optional')
    [int]$exitCode = 0
    Invoke-NpmInRepo -RepoRoot $RepoRoot -ArgumentList $installArgs -ExitCode ([ref]$exitCode)
    if ($exitCode -ne 0) {
        throw "npm install failed (exit=$exitCode)"
    }

    # Post-install verification: npm exit code 0 is necessary but not
    # sufficient -- stale or architecture-mismatched shims can leave Vite
    # unusable even when package.json exists.
    Assert-FrontendDepsUsable -RepoRoot $RepoRoot | Out-Null
}

function Test-WorkspaceResolution([string]$RepoRoot) {
    # Probes that the workspace npm packages (@lit-ledger/api-client and
    # @lit-ledger/domain) actually resolve from web/. Vite's dev server depends
    # on `node_modules/@lit-ledger/api-client` being a working symlink/junction
    # back to the workspace member. On Windows with stale Linux node_modules
    # state, `npm install --workspaces` can exit 0 while leaving that junction
    # broken, producing a silent "Failed to resolve import" once Vite boots.
    #
    # The probe runs `node` DIRECTLY (no cmd.exe routing). Node is a real .exe,
    # not a .cmd shim, so CreateProcess can launch it without cmd.exe's quote-
    # preservation gymnastics. Resolution is performed against web/ -- Vite's
    # cwd at runtime -- so probing here mirrors the actual import graph.
    #
    # Uses `import.meta.resolve(...)` (stable in node 20.6+, unflagged in 21+;
    # project CI pins Node 26) instead of `await import(...)`. The latter
    # would actually EXECUTE the target module:
    # packages/api-client/package.json declares `"main": "./src/index.ts"`,
    # and importing a .ts file requires node 22+ TypeScript stripping or a
    # loader. import.meta.resolve only resolves the URL - it does NOT load
    # the file - so this works on node 18+/20+/22+ regardless of TS-stripping
    # support. Semantically we want to verify the package is *resolvable*,
    # not *executable*.
    #
    # Captures stderr (e.g. ERR_MODULE_NOT_FOUND, ERR_PACKAGE_PATH_NOT_EXPORTED)
    # via `2>&1` and surfaces it on the returned object so
    # Get-WorkspaceResolutionDiagnostic can include the actual node error
    # instead of just the package name. The redundant inline write that used
    # to fire here was removed so Get-WorkspaceResolutionDiagnostic owns the
    # operator-visible narrative (single source of truth).
    #
    # Returns a [pscustomobject] with Ok ([bool]), FailedPackage ([string]),
    # and Stderr ([string]).
    $packages = @('@lit-ledger/api-client', '@lit-ledger/domain')
    $webDir = Join-Path $RepoRoot 'web'

    Push-Location -LiteralPath $webDir
    try {
        foreach ($pkg in $packages) {
            $script = "const url = import.meta.resolve('$pkg'); if (!url) process.exit(2);"
            # `2>&1` merges stderr into the success stream so PowerShell does
            # not raise a non-terminating error record; the merged output is
            # captured for the diagnostic and only surfaced when the probe
            # fails. ErrorRecord -> string is the same content node emitted.
            $probeOutput = & node --input-type=module -e $script 2>&1
            if ($LASTEXITCODE -ne 0) {
                $stderrText = ($probeOutput | ForEach-Object { $_.ToString() }) -join "`n"
                return [pscustomobject]@{ Ok = $false; FailedPackage = $pkg; Stderr = $stderrText }
            }
        }
    }
    finally {
        Pop-Location
    }

    return [pscustomobject]@{ Ok = $true; FailedPackage = ''; Stderr = '' }
}

function Get-WorkspaceResolutionDiagnostic([string]$RepoRoot, [string]$FailedPackage, [string]$ProbeStderr = '') {
    # Emits the fail-fast diagnostic when the workspace probe is not
    # recoverable (heal already ran, or operator opted out via
    # LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL). Includes node/npm/OS so the
    # support thread does not need to round-trip, names the failing package,
    # surfaces the verbatim node stderr (ERR_MODULE_NOT_FOUND etc) so the
    # actual resolver error is visible, and points at the recovery helpers
    # and the troubleshooting skill.
    $nodeVersion = ''
    try { $nodeVersion = (& node --version 2>$null) } catch { $nodeVersion = '<node not on PATH>' }
    if ([string]::IsNullOrWhiteSpace($nodeVersion)) { $nodeVersion = '<node not on PATH>' }

    $npmVersion = ''
    try { $npmVersion = (& npm --version 2>$null) } catch { $npmVersion = '<npm not on PATH>' }
    if ([string]::IsNullOrWhiteSpace($npmVersion)) { $npmVersion = '<npm not on PATH>' }

    $osInfo = [System.Environment]::OSVersion.VersionString

    $resolvedPkg = if ([string]::IsNullOrEmpty($FailedPackage)) { '<unknown>' } else { $FailedPackage }
    $webDir = Join-Path $RepoRoot 'web'

    $lines = [System.Collections.Generic.List[string]]::new()
    $lines.Add('ERROR: workspace package resolution failed -- frontend cannot launch') | Out-Null
    $lines.Add("       missing/broken: $resolvedPkg (probed from $webDir via node --input-type=module)") | Out-Null
    $lines.Add("       node:  $nodeVersion") | Out-Null
    $lines.Add("       npm:   $npmVersion") | Out-Null
    $lines.Add("       os:    $osInfo") | Out-Null
    if (-not [string]::IsNullOrWhiteSpace($ProbeStderr)) {
        $lines.Add('') | Out-Null
        $lines.Add('Node probe stderr (verbatim):') | Out-Null
        foreach ($probeLine in ($ProbeStderr -split "`r?`n")) {
            $lines.Add("       $probeLine") | Out-Null
        }
    }
    $lines.Add('') | Out-Null
    $lines.Add('Likely cause: cross-platform node_modules state churn (e.g. switching between') | Out-Null
    $lines.Add('WSL/Linux and Windows-native shells in the same checkout leaves stale') | Out-Null
    $lines.Add('junctions that npm install cannot recreate cleanly).') | Out-Null
    $lines.Add('') | Out-Null
    $lines.Add('Remediation:') | Out-Null
    $lines.Add('  1. Run the clean helper to nuke every node_modules/:') | Out-Null
    $lines.Add('       bash scripts/clean-node-modules.sh        # Linux/macOS/WSL') | Out-Null
    $lines.Add('       pwsh scripts/clean-node-modules.ps1       # Windows') | Out-Null
    $lines.Add('  2. Reinstall: npm install --workspaces --include-workspace-root --include=dev --include=optional') | Out-Null
    $lines.Add('  3. Retry the launcher.') | Out-Null
    $lines.Add('') | Out-Null
    $lines.Add('See .llm/skills/quick-launch-dev-troubleshooting/SKILL.md for the full playbook.') | Out-Null

    foreach ($line in $lines) {
        [Console]::Error.WriteLine($line)
    }
}

function Invoke-WorkspaceHeal([string]$RepoRoot) {
    # One-shot heal for a failing Test-WorkspaceResolution. Sets the sentinel
    # LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED=1 so a recursive failure cannot loop;
    # the caller is responsible for honoring that sentinel on subsequent probes.
    # Delegates the actual node_modules deletion to scripts/clean-node-modules.ps1
    # (the same helper users invoke manually) so the heal path and the manual
    # recovery path stay byte-for-byte identical. Re-runs the standard
    # `npm install --workspaces ...` afterwards so the post-install state
    # matches Install-FrontendDeps. Throws on failure.
    $env:LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED = '1'

    $cleanScript = Join-Path $RepoRoot 'scripts/clean-node-modules.ps1'
    Write-Host "Invoke-WorkspaceHeal: invoking $cleanScript to remove stale node_modules state"

    # Invoke the cleaner directly with the call operator. We are ALREADY
    # inside pwsh; re-launching `pwsh -NoProfile -File ...` would spawn a
    # child process (~500ms startup + extra PID) for no functional gain.
    # clean-node-modules.ps1 sets its own $ErrorActionPreference = 'Stop',
    # so a hard error inside it terminates the script under PS rules; we
    # still check $LASTEXITCODE as belt-and-suspenders for non-throwing
    # native-tool failures inside the cleaner.
    & $cleanScript
    if ($LASTEXITCODE -ne 0) {
        throw "Invoke-WorkspaceHeal: scripts/clean-node-modules.ps1 failed (exit=$LASTEXITCODE)"
    }

    Write-Host 'Invoke-WorkspaceHeal: reinstalling workspaces (this may take several minutes)...'
    $installArgs = @('install', '--workspaces', '--include-workspace-root', '--include=dev', '--include=optional')
    [int]$exitCode = 0
    Invoke-NpmInRepo -RepoRoot $RepoRoot -ArgumentList $installArgs -ExitCode ([ref]$exitCode)
    if ($exitCode -ne 0) {
        throw "Invoke-WorkspaceHeal: npm install failed after clean (exit=$exitCode)"
    }
    Write-Host 'Invoke-WorkspaceHeal: reinstall complete'
}

function Start-Backend([int]$Port, [string]$BinaryPath) {
    $env:PORT = $Port
    Start-ManagedProcess -FilePath $BinaryPath -ArgumentList @() -WorkingDirectory ''
}

function Start-Frontend([int]$ApiPort, [int]$VitePort) {
    $env:LIT_LEDGER_API_PORT = $ApiPort
    $repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).ProviderPath
    Start-ManagedProcess -FilePath 'npm' `
        -ArgumentList @('run', 'dev', '--workspace', 'web', '--', '--port', "$VitePort", '--strictPort', 'false') `
        -WorkingDirectory $repoRoot
}

function Wait-ForChildProcesses(
    [System.Diagnostics.Process]$BackendProcess,
    [System.Diagnostics.Process]$FrontendProcess
) {
    while ($true) {
        if ($BackendProcess.HasExited) {
            throw "Backend process exited unexpectedly (pid=$($BackendProcess.Id), exit=$($BackendProcess.ExitCode), state=$($script:StartupState))"
        }

        if ($null -ne $FrontendProcess -and $FrontendProcess.HasExited) {
            throw "Frontend process exited unexpectedly (pid=$($FrontendProcess.Id), exit=$($FrontendProcess.ExitCode), state=$($script:StartupState))"
        }

        Start-Sleep -Seconds 1
    }
}

# When dot-sourced for unit testing, skip the startup/cleanup entry point so
# the pure helper functions can be exercised in isolation.
if ([string]::IsNullOrWhiteSpace([Environment]::GetEnvironmentVariable('LIT_LEDGER_DEV_PS1_SKIP_MAIN'))) {
    Register-EngineEvent PowerShell.Exiting -Action {
        foreach ($proc in $script:childProcesses) {
            Stop-ProcessTree -Process $proc
        }
    } | Out-Null

    $backendBin = $null
    try {
        Set-StartupState 'preflight'
        Assert-RequiredCommands -BackendOnlyMode $BackendOnly.IsPresent
        Resolve-DependencyMode
        Ensure-FdLimit

        $healthTimeoutSec = Resolve-HealthTimeout
        Write-Host "Startup timeout policy: profile=$($script:StartupProfile) timeout=${healthTimeoutSec}s"

        Set-StartupState 'select_ports'
        $apiPort = Find-FreePort -StartPort $ApiStartPort
        Write-Host "API port: $apiPort"

        $vitePort = $null
        if (-not $BackendOnly) {
            $vitePort = Find-FreePort -StartPort $ViteStartPort
            Write-Host "Vite port: $vitePort"
        }

        # Symmetry with `build_backend` (cold compile): the first checkout of
        # this repo has no node_modules, so a vanilla `npm run dev` exits with
        # `'vite' is not recognized` (Round-5 user report on Windows). Detect
        # the missing-deps state and auto-run `npm install` at the workspace
        # ROOT (npm workspaces hoist vite there) before any frontend launch.
        # The new state appears in the visible state stream ONLY when an
        # install is actually needed -- a warm checkout's state sequence is
        # unchanged. Operators who manage their own deps (CI cache restore,
        # bind-mounted node_modules) can set LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL=1
        # to short-circuit the detect+install branch entirely.
        # FIX 6 (Round-6): $repoRoot is only used inside this gate; resolving
        # it here keeps the variable scoped to its only consumer.
        if (-not $BackendOnly) {
            $repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).ProviderPath
            $readinessFailure = Get-FrontendDepsReadinessFailure -RepoRoot $repoRoot
            if (-not [string]::IsNullOrEmpty($readinessFailure)) {
                if (-not (Test-SkipFrontendInstallRequested)) {
                    Set-StartupState 'install_frontend_deps'
                    Install-FrontendDeps -RepoRoot $repoRoot
                }
                else {
                    # Operator set the skip knob but the frontend is not
                    # ready. Emit the failed check so the later Vite launch
                    # failure is attributable.
                    $skipInstall = [Environment]::GetEnvironmentVariable('LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL')
                    $skipWarn = "WARN: LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL='" + $skipInstall + "' is set but frontend dependency readiness failed (" + $readinessFailure + "). The frontend will likely fail to launch with " + '"' + "'vite' is not recognized" + '"' + " or stale shim errors. Unset the env or run 'npm install --workspaces --include-workspace-root --include=dev --include=optional' manually in the repo root."
                    Write-Host $skipWarn
                }
            }

            # Workspace-resolution probe + one-shot heal.
            # `npm install --workspaces` exit 0 is necessary but not sufficient
            # on Windows with cross-platform install state: the @lit-ledger/*
            # junctions in node_modules can be missing or unreadable even when
            # npm reports success, which surfaces later as Vite's "Failed to
            # resolve import @lit-ledger/api-client" -- AFTER the launcher
            # already reported STATE: running. Probe the resolution here,
            # BEFORE wait_backend_healthy / Start-Frontend.
            Set-StartupState 'verify_workspace'
            $probe = Test-WorkspaceResolution -RepoRoot $repoRoot
            if (-not $probe.Ok) {
                $healAttempted = [Environment]::GetEnvironmentVariable('LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED')
                if ($healAttempted -eq '1') {
                    # The sentinel is set either by an in-process heal earlier
                    # in this run (true post-heal failure) or by the operator
                    # before launch (no heal actually ran). Distinguish the two
                    # cases so the diagnostic is not misattributed when the env
                    # was inherited.
                    [Console]::Error.WriteLine('ERROR: workspace resolution failed and auto-heal not retried because LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED=1 is set (either the launcher already attempted heal during this run, or you set it manually). To retry heal: Remove-Item Env:LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED and re-run scripts\dev.ps1.')
                    Get-WorkspaceResolutionDiagnostic -RepoRoot $repoRoot -FailedPackage $probe.FailedPackage -ProbeStderr $probe.Stderr
                    throw "Workspace resolution failed and auto-heal not retried (LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED=1 already set; missing/broken: $($probe.FailedPackage))"
                }
                if (Test-SkipFrontendInstallRequested) {
                    [Console]::Error.WriteLine('ERROR: workspace resolution failed but LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL is set; auto-heal is skipped because the operator explicitly opted out of install management')
                    Get-WorkspaceResolutionDiagnostic -RepoRoot $repoRoot -FailedPackage $probe.FailedPackage -ProbeStderr $probe.Stderr
                    throw "Workspace resolution failed and auto-heal skipped by LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL (missing/broken: $($probe.FailedPackage))"
                }
                Set-StartupState 'heal_workspace'
                Invoke-WorkspaceHeal -RepoRoot $repoRoot
                $reprobe = Test-WorkspaceResolution -RepoRoot $repoRoot
                if (-not $reprobe.Ok) {
                    [Console]::Error.WriteLine('ERROR: workspace resolution still failing after one-shot heal')
                    Get-WorkspaceResolutionDiagnostic -RepoRoot $repoRoot -FailedPackage $reprobe.FailedPackage -ProbeStderr $reprobe.Stderr
                    throw "Workspace resolution still failing after one-shot heal (missing/broken: $($reprobe.FailedPackage))"
                }
            }
        }

        Set-StartupState 'build_backend'
        $backendBin = Resolve-BackendBinaryPath
        Build-Backend -OutputPath $backendBin

        Set-StartupState 'start_backend'
        $backendLaunch = Start-Backend -Port $apiPort -BinaryPath $backendBin
        $backendProcess = $backendLaunch.Process
        Add-ChildProcess -Process $backendProcess -SessionLeader:$backendLaunch.SessionLeader

        Set-StartupState 'wait_backend_healthy'
        Wait-Healthy -Port $apiPort -BackendProcess $backendProcess -TimeoutSec $healthTimeoutSec

        $viteProcess = $null
        if (-not $BackendOnly) {
            Set-StartupState 'start_frontend'
            $frontendLaunch = Start-Frontend -ApiPort $apiPort -VitePort $vitePort
            $viteProcess = $frontendLaunch.Process
            Add-ChildProcess -Process $viteProcess -SessionLeader:$frontendLaunch.SessionLeader
        }

        Set-StartupState 'running'

        if ($BackendOnly) {
            Write-ClickableUrl "http://localhost:$apiPort"
        }
        else {
            Write-ClickableUrl "http://localhost:$vitePort"
        }

        Wait-ForChildProcesses -BackendProcess $backendProcess -FrontendProcess $viteProcess
    }
    finally {
        foreach ($proc in $script:childProcesses) {
            Stop-ProcessTree -Process $proc
        }

        # Remove the temp backend binary unless the user supplied an explicit path.
        # Retry the deletion on Windows: after Stop-Process -Force the OS may still
        # hold the image-file handle for 10s-100s of ms while it tears down the
        # process. A single Remove-Item -ErrorAction SilentlyContinue would silently
        # leak multi-MB .exe files in %TEMP% across every dev run. Worst case ~1s.
        if ([string]::IsNullOrWhiteSpace([Environment]::GetEnvironmentVariable('LIT_LEDGER_DEV_BACKEND_BIN')) -and
            $null -ne $backendBin -and (Test-Path -LiteralPath $backendBin)) {
            for ($i = 0; $i -lt 10; $i++) {
                Remove-Item -LiteralPath $backendBin -Force -ErrorAction SilentlyContinue
                if (-not (Test-Path -LiteralPath $backendBin)) { break }
                Start-Sleep -Milliseconds 100
            }
        }
    }
}
