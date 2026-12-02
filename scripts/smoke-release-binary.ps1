#Requires -Version 7.4
param([Parameter(Mandatory)][string]$Binary)

$ErrorActionPreference = 'Stop'
$binaryPath = (Resolve-Path -LiteralPath $Binary).ProviderPath
$listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, 0)
try {
    $listener.Start()
    $port = $listener.LocalEndpoint.Port
}
finally {
    $listener.Stop()
}

$data = [System.IO.Directory]::CreateTempSubdirectory('lit-ledger-smoke-').FullName
$stdout = Join-Path $data 'stdout.log'
$stderr = Join-Path $data 'stderr.log'
$server = $null
try {
    $server = Start-Process -FilePath $binaryPath -WorkingDirectory $data -PassThru -NoNewWindow `
        -RedirectStandardOutput $stdout -RedirectStandardError $stderr `
        -Environment @{ DATA_DIR = $data; DB_PATH = (Join-Path $data 'smoke.db'); PORT = [string]$port }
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
    foreach ($log in @($stdout, $stderr)) {
        if (Test-Path -LiteralPath $log) { Get-Content -LiteralPath $log -Tail 30 }
    }
    throw
}
finally {
    if ($null -ne $server) {
        if (-not $server.HasExited) { $server.Kill() }
        $server.WaitForExit()
        $server.Dispose()
    }
    Remove-Item -LiteralPath $data -Recurse -Force
}
