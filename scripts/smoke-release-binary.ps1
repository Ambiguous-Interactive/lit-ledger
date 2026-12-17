#Requires -Version 7.4
[CmdletBinding(DefaultParameterSetName = 'Binary')]
param(
    [Parameter(Mandatory, Position = 0, ParameterSetName = 'Binary')][string]$Binary,
    [Parameter(Mandatory, ParameterSetName = 'Archive')][string]$ArchiveDirectory
)

$ErrorActionPreference = 'Stop'
$work = [System.IO.Directory]::CreateTempSubdirectory('lit-ledger-smoke-').FullName
$data = Join-Path $work 'data'
$stdout = Join-Path $data 'stdout.log'
$stderr = Join-Path $data 'stderr.log'
$server = $null
$logFiles = @()
$logCopies = @()
$failed = $false
try {
    if ($PSCmdlet.ParameterSetName -eq 'Archive') {
        $archives = @(Get-ChildItem -LiteralPath $ArchiveDirectory -File -Filter '*_windows_arm64.zip')
        if ($archives.Count -ne 1) {
            throw "Expected one Windows ARM64 release archive in '$ArchiveDirectory', found $($archives.Count)"
        }
        $unpacked = Join-Path $work 'unpacked'
        Expand-Archive -LiteralPath $archives[0].FullName -DestinationPath $unpacked
        $Binary = Join-Path $unpacked 'lit-ledger.exe'
        if (-not (Test-Path -LiteralPath $Binary -PathType Leaf)) {
            throw "Release archive '$($archives[0].Name)' does not contain lit-ledger.exe at its root"
        }
    }
    $binaryPath = (Resolve-Path -LiteralPath $Binary).ProviderPath
    $null = [System.IO.Directory]::CreateDirectory($data)
    $listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, 0)
    try {
        $listener.Start()
        $port = $listener.LocalEndpoint.Port
    }
    finally {
        $listener.Stop()
    }

    # ProcessStartInfo accepts literal paths for the executable and its working directory.
    $startInfo = [System.Diagnostics.ProcessStartInfo]::new($binaryPath)
    $startInfo.WorkingDirectory = $data
    $startInfo.UseShellExecute = $false
    $startInfo.CreateNoWindow = $true
    $startInfo.RedirectStandardOutput = $true
    $startInfo.RedirectStandardError = $true

    # A local smoke run must never inherit deployment storage or service settings.
    $environment = $startInfo.Environment
    $environment.Clear()
    foreach ($name in @('PATH', 'SystemRoot', 'WINDIR')) {
        $value = [Environment]::GetEnvironmentVariable($name)
        if ($null -ne $value) { $environment[$name] = $value }
    }
    $environment['DATA_DIR'] = $data
    $environment['DB_PATH'] = Join-Path $data 'smoke.db'
    $environment['PORT'] = [string]$port
    $environment['TEMP'] = $data
    $environment['TMP'] = $data
    $environment['TMPDIR'] = $data
    $environment['LIT_LEDGER_OTEL_BUNDLED'] = 'false'

    foreach ($log in @($stdout, $stderr)) {
        # Disable buffering so the readiness line is visible while the server runs.
        $logFiles += [System.IO.FileStream]::new($log, 'CreateNew', 'Write', 'Read', 1, $true)
    }
    $server = [System.Diagnostics.Process]::Start($startInfo)
    $logCopies += $server.StandardOutput.BaseStream.CopyToAsync($logFiles[0])
    $logCopies += $server.StandardError.BaseStream.CopyToAsync($logFiles[1])
    $timer = [System.Diagnostics.Stopwatch]::StartNew()
    while (-not $server.HasExited -and $timer.Elapsed.TotalSeconds -lt 30) {
        $started = Select-String -LiteralPath $stderr -SimpleMatch 'http server started on' -Quiet
        if ($started) {
            $response = Invoke-RestMethod "http://127.0.0.1:$port/api/health" -TimeoutSec 5
            if ($response.data.status -ne 'ok') { throw 'Server health response was not ready' }
            Write-Host 'PASS: release executable started and returned healthy'
            return
        }
        Start-Sleep -Milliseconds 250
    }
    if ($server.HasExited) {
        throw "Release executable exited with code $($server.ExitCode) before readiness"
    }
    throw 'Release executable did not start within 30 seconds'
}
catch {
    $failed = $true
    throw
}
finally {
    try {
        if ($null -ne $server) {
            if (-not $server.HasExited) { $server.Kill() }
            $server.WaitForExit()
            [void][System.Threading.Tasks.Task]::WaitAll($logCopies, 5000)
        }
    }
    finally {
        if ($null -ne $server) { $server.Dispose() }
        foreach ($file in $logFiles) { $file.Dispose() }
        if ($failed) {
            foreach ($log in @($stdout, $stderr)) {
                if (Test-Path -LiteralPath $log) { Get-Content -LiteralPath $log -Tail 30 }
            }
        }
        Remove-Item -LiteralPath $work -Recurse -Force
    }
}
