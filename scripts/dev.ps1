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
        $required += 'npm'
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

function Start-ManagedProcess(
    [string]$FilePath,
    [string[]]$ArgumentList,
    [string]$WorkingDirectory
) {
    $isUnix = $IsLinux -or $IsMacOS
    $setsidCmd = $null
    if ($isUnix) {
        $setsidCmd = Get-Command setsid -ErrorAction SilentlyContinue
        if ($null -eq $setsidCmd) {
            throw "Required command disappeared during startup: setsid"
        }
    }

    if ($isUnix) {
        $setsidArgs = @($FilePath) + $ArgumentList
        if ([string]::IsNullOrWhiteSpace($WorkingDirectory)) {
            $proc = Start-Process -NoNewWindow -PassThru -FilePath 'setsid' -ArgumentList $setsidArgs
        }
        else {
            $proc = Start-Process -NoNewWindow -PassThru -FilePath 'setsid' -ArgumentList $setsidArgs -WorkingDirectory $WorkingDirectory
        }

        return [pscustomobject]@{
            Process = $proc
            SessionLeader = $true
        }
    }

    if ([string]::IsNullOrWhiteSpace($WorkingDirectory)) {
        $proc = Start-Process -NoNewWindow -PassThru -FilePath $FilePath -ArgumentList $ArgumentList
    }
    else {
        $proc = Start-Process -NoNewWindow -PassThru -FilePath $FilePath -ArgumentList $ArgumentList -WorkingDirectory $WorkingDirectory
    }

    return [pscustomobject]@{
        Process = $proc
        SessionLeader = $false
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
        $descendantIds = Get-DescendantProcessIds -RootPid $sweepRootPid
        if ($null -eq $descendantIds -or $descendantIds.Count -eq 0) {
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

function Start-Backend([int]$Port) {
    $env:PORT = $Port
    Start-ManagedProcess -FilePath 'go' -ArgumentList @('run', '-tags', 'fts5', './cmd/server') -WorkingDirectory ''
}

function Start-Frontend([int]$ApiPort, [int]$VitePort) {
    $env:LIT_LEDGER_API_PORT = $ApiPort
    Start-ManagedProcess -FilePath 'npm' `
        -ArgumentList @('run', 'dev', '--', '--port', "$VitePort", '--strictPort', 'false') `
        -WorkingDirectory (Join-Path $PSScriptRoot '..' 'web')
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

Register-EngineEvent PowerShell.Exiting -Action {
    foreach ($proc in $script:childProcesses) {
        Stop-ProcessTree -Process $proc
    }
} | Out-Null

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

    Set-StartupState 'start_backend'
    $backendLaunch = Start-Backend -Port $apiPort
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
}
