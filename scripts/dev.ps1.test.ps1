#!/usr/bin/env pwsh
#Requires -Version 7.0

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Get-CurrentPwshPath {
    if ($IsWindows) {
        return Join-Path $PSHOME 'pwsh.exe'
    }

    return Join-Path $PSHOME 'pwsh'
}

function Find-FreePort([int]$StartPort) {
    $port = $StartPort
    for ($i = 0; $i -lt 100; $i++) {
        if ($port -gt 65535) {
            throw 'Port search exceeded valid range (65535)'
        }

        try {
            $listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, $port)
            $listener.Start()
            $listener.Stop()
            return $port
        }
        catch {
            $port++
        }
    }

    throw "Could not find a free port after 100 attempts starting at $StartPort"
}

function Test-DevPs1FailsFastWithoutSetsidOnUnix {
    if (-not ($IsLinux -or $IsMacOS)) {
        Write-Host 'SKIP: setsid preflight behavior applies only on Linux/macOS'
        return
    }

    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'
    $tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-ps1-setsid-missing-" + [guid]::NewGuid().ToString('N'))
    $fakeGoPath = Join-Path $tempRoot 'go'
    $stdoutPath = Join-Path $tempRoot 'stdout.log'
    $stderrPath = Join-Path $tempRoot 'stderr.log'
    $pwshPath = Get-CurrentPwshPath

    $originalPath = $env:PATH
    $originalFdTarget = $env:LIT_LEDGER_DEV_FD_SOFT_TARGET

    try {
        $null = New-Item -ItemType Directory -Path $tempRoot -Force

        $fakeGoScript = @'
#!/usr/bin/env bash
exit 0
'@
        Set-Content -Path $fakeGoPath -Value $fakeGoScript -NoNewline -Encoding utf8NoBOM
        chmod +x -- $fakeGoPath

        $env:PATH = $tempRoot
        $env:LIT_LEDGER_DEV_FD_SOFT_TARGET = '1'

        $proc = Start-Process -FilePath $pwshPath `
            -ArgumentList @('-NoProfile', '-File', $devScript, '--BackendOnly') `
            -PassThru `
            -Wait `
            -NoNewWindow `
            -RedirectStandardOutput $stdoutPath `
            -RedirectStandardError $stderrPath

        if ($proc.ExitCode -eq 0) {
            $stdout = if (Test-Path $stdoutPath) { Get-Content -Path $stdoutPath -Raw } else { '' }
            $stderr = if (Test-Path $stderrPath) { Get-Content -Path $stderrPath -Raw } else { '' }
            throw "Expected dev.ps1 to fail when setsid is missing, but it exited 0`nSTDOUT:`n$stdout`nSTDERR:`n$stderr"
        }

        $combined = @(
            if (Test-Path $stdoutPath) { Get-Content -Path $stdoutPath -Raw }
            if (Test-Path $stderrPath) { Get-Content -Path $stderrPath -Raw }
        ) -join "`n"

        if ($combined -notmatch 'Required command not found: setsid') {
            throw "Expected missing setsid error message was not found`nOUTPUT:`n$combined"
        }

        if ($combined -notmatch 'install util-linux') {
            throw "Expected Linux remediation text about util-linux was not found`nOUTPUT:`n$combined"
        }

        if ($combined -notmatch 'provide setsid') {
            throw "Expected remediation text about providing setsid on PATH was not found`nOUTPUT:`n$combined"
        }

        Write-Host 'PASS: dev.ps1 fails fast without setsid on Linux/macOS'
    }
    finally {
        $env:PATH = $originalPath
        $env:LIT_LEDGER_DEV_FD_SOFT_TARGET = $originalFdTarget

        if (Test-Path $tempRoot) {
            Remove-Item -Path $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

function Test-DevPs1BackendOnlyWithFakeGo {
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-ps1-test-" + [guid]::NewGuid().ToString('N'))
    $null = New-Item -ItemType Directory -Path $tempRoot -Force

    $fakeGoPath = Join-Path $tempRoot 'go'
    $launcherPath = Join-Path $tempRoot 'launch-dev.sh'
    $devPidFile = Join-Path $tempRoot 'dev.pid'
    $stdoutPath = Join-Path $tempRoot 'dev.stdout.log'
    $stderrPath = Join-Path $tempRoot 'dev.stderr.log'
    $backendRootPidFile = Join-Path $tempRoot 'backend-root.pid'
    $workerPidFile = Join-Path $tempRoot 'worker.pid'
    $backendEnvFile = Join-Path $tempRoot 'backend-env.txt'
    $pwshPath = Get-CurrentPwshPath

    $originalPath = $env:PATH
    $originalFdTarget = $env:LIT_LEDGER_DEV_FD_SOFT_TARGET
    $originalMode = $env:LIT_LEDGER_DEV_STARTUP_MODE
    $originalWarmTimeout = $env:LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC
    $originalPidFile = $env:LIT_LEDGER_DEV_PS1_TEST_PID_FILE
    $originalRootPidFile = $env:LIT_LEDGER_DEV_PS1_TEST_ROOT_PID_FILE
    $originalEnvFile = $env:LIT_LEDGER_DEV_PS1_TEST_ENV_FILE

    $launcherProcess = $null
    $devPid = $null
    $backendRootPid = $null
    $workerPid = $null

    try {
        $fakeGoScript = @'
#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" != "run" ]]; then
  echo "unexpected go args: $*" >&2
  exit 97
fi

{
  printf 'LIT_LEDGER_DEPS_DEV_FALLBACK=%s\n' "${LIT_LEDGER_DEPS_DEV_FALLBACK:-}"
  printf 'OTEL_OPT_OUT=%s\n' "${OTEL_OPT_OUT:-}"
} > "${LIT_LEDGER_DEV_PS1_TEST_ENV_FILE}"

echo "$$" > "${LIT_LEDGER_DEV_PS1_TEST_ROOT_PID_FILE}"

bash -c '
python3 -u - <<"PY" &
import http.server
import os
import socketserver

pid_file = os.environ["LIT_LEDGER_DEV_PS1_TEST_PID_FILE"]
port = int(os.environ["PORT"])

with open(pid_file, "w", encoding="ascii") as f:
    f.write(str(os.getpid()))

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/api/health":
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b"ok")
            return
        self.send_response(404)
        self.end_headers()

    def log_message(self, format, *args):
        return

with socketserver.TCPServer(("127.0.0.1", port), Handler) as server:
    server.serve_forever()
PY
wait
'
'@
        Set-Content -Path $fakeGoPath -Value $fakeGoScript -NoNewline -Encoding utf8NoBOM
        chmod +x -- $fakeGoPath

        $launcherScript = @'
#!/usr/bin/env bash
set -euo pipefail

'{0}' -NoProfile -File "$1" --BackendOnly --NoOtel -ApiStartPort "$2" >"$3" 2>"$4" &
echo "$!" >"$5"
wait "$!"
'@ -f $pwshPath
        Set-Content -Path $launcherPath -Value $launcherScript -NoNewline -Encoding utf8NoBOM
        chmod +x -- $launcherPath

        $port = Find-FreePort -StartPort 19080

        $env:PATH = "${tempRoot}:$originalPath"
        $env:LIT_LEDGER_DEV_FD_SOFT_TARGET = '1'
        $env:LIT_LEDGER_DEV_STARTUP_MODE = 'warm'
        $env:LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC = '10'
        $env:LIT_LEDGER_DEV_PS1_TEST_PID_FILE = $workerPidFile
        $env:LIT_LEDGER_DEV_PS1_TEST_ROOT_PID_FILE = $backendRootPidFile
        $env:LIT_LEDGER_DEV_PS1_TEST_ENV_FILE = $backendEnvFile

        $launcherProcess = Start-Process -FilePath $launcherPath `
            -WorkingDirectory $repoRoot `
            -ArgumentList @($devScript, "$port", $stdoutPath, $stderrPath, $devPidFile) `
            -PassThru

        $deadline = (Get-Date).AddSeconds(20)
        $sawRunning = $false
        $sawUrl = $false

        while ((Get-Date) -lt $deadline) {
            if ($null -eq $devPid -and (Test-Path $devPidFile)) {
                $devPidRaw = (Get-Content -Path $devPidFile -Raw).Trim()
                if (-not [string]::IsNullOrWhiteSpace($devPidRaw)) {
                    $devPid = [int]$devPidRaw
                }
            }

            $stdout = if (Test-Path $stdoutPath) { Get-Content -Path $stdoutPath -Raw } else { '' }
            $stderr = if (Test-Path $stderrPath) { Get-Content -Path $stderrPath -Raw } else { '' }

            if ($stdout -match 'STATE: running') {
                $sawRunning = $true
            }

            if ($stdout -match ([Regex]::Escape("http://localhost:$port"))) {
                $sawUrl = $true
            }

            if ($sawRunning -and $sawUrl -and (Test-Path $workerPidFile) -and (Test-Path $backendRootPidFile)) {
                break
            }

            if ($null -ne $devPid -and -not (Get-Process -Id $devPid -ErrorAction SilentlyContinue)) {
                throw "dev.ps1 exited before readiness (pid=$devPid)`nSTDOUT:`n$stdout`nSTDERR:`n$stderr"
            }

            if ($launcherProcess.HasExited -and $null -eq $devPid) {
                throw "dev.ps1 launcher exited before child pid discovery (exit=$($launcherProcess.ExitCode))`nSTDOUT:`n$stdout`nSTDERR:`n$stderr"
            }

            Start-Sleep -Milliseconds 100
        }

        if ($null -eq $devPid) {
            $stderr = if (Test-Path $stderrPath) { Get-Content -Path $stderrPath -Raw } else { '' }
            $stdout = if (Test-Path $stdoutPath) { Get-Content -Path $stdoutPath -Raw } else { '' }
            throw "Did not capture dev.ps1 process id before readiness timeout`nSTDOUT:`n$stdout`nSTDERR:`n$stderr"
        }

        if (-not $sawRunning) {
            throw 'Did not observe STATE: running in dev.ps1 output'
        }

        if (-not $sawUrl) {
            throw "Did not observe readiness URL for port $port in dev.ps1 output"
        }

        if (-not (Test-Path $workerPidFile)) {
            throw 'Fake backend worker pid file was not created'
        }

        if (-not (Test-Path $backendRootPidFile)) {
            throw 'Fake backend root pid file was not created'
        }

        if (-not (Test-Path $backendEnvFile)) {
            throw 'Fake backend env file was not created'
        }

        $backendEnv = Get-Content -Path $backendEnvFile -Raw
        if ($backendEnv -notmatch 'LIT_LEDGER_DEPS_DEV_FALLBACK=1') {
            throw "Expected -NoDeps to set LIT_LEDGER_DEPS_DEV_FALLBACK=1 for backend`nENV:`n$backendEnv"
        }

        if ($backendEnv -notmatch 'OTEL_OPT_OUT=1') {
            throw "Expected -NoOtel to set OTEL_OPT_OUT=1 for backend`nENV:`n$backendEnv"
        }

        $workerPidRaw = (Get-Content -Path $workerPidFile -Raw).Trim()
        if ([string]::IsNullOrWhiteSpace($workerPidRaw)) {
            throw 'Fake backend worker pid file was empty'
        }

        $workerPid = [int]$workerPidRaw

        $backendRootPidRaw = (Get-Content -Path $backendRootPidFile -Raw).Trim()
        if ([string]::IsNullOrWhiteSpace($backendRootPidRaw)) {
            throw 'Fake backend root pid file was empty'
        }

        $backendRootPid = [int]$backendRootPidRaw

        if (-not (Get-Process -Id $workerPid -ErrorAction SilentlyContinue)) {
            throw "Fake backend worker process was not running (pid=$workerPid)"
        }

        if (-not (Get-Process -Id $backendRootPid -ErrorAction SilentlyContinue)) {
            throw "Fake backend root process was not running (pid=$backendRootPid)"
        }

        Stop-Process -Id $backendRootPid -Force -ErrorAction SilentlyContinue

        $devStopDeadline = (Get-Date).AddSeconds(5)
        while ((Get-Date) -lt $devStopDeadline) {
            if (-not (Get-Process -Id $devPid -ErrorAction SilentlyContinue)) {
                break
            }
            Start-Sleep -Milliseconds 100
        }

        if (Get-Process -Id $devPid -ErrorAction SilentlyContinue) {
            Stop-Process -Id $devPid -Force -ErrorAction SilentlyContinue
            throw 'dev.ps1 process did not terminate promptly after backend crash'
        }

        if ($null -ne $launcherProcess -and -not $launcherProcess.HasExited) {
            Wait-Process -Id $launcherProcess.Id -Timeout 2 -ErrorAction SilentlyContinue
        }

        $cleanupDeadline = (Get-Date).AddSeconds(5)
        while ((Get-Date) -lt $cleanupDeadline) {
            if (-not (Get-Process -Id $workerPid -ErrorAction SilentlyContinue)) {
                break
            }
            Start-Sleep -Milliseconds 100
        }

        if (Get-Process -Id $workerPid -ErrorAction SilentlyContinue) {
            throw "cleanup did not terminate fake backend grandchild process tree (worker pid still alive: $workerPid)"
        }

        Write-Host 'PASS: dev.ps1 backend-only behavior test'
    }
    finally {
        if ($null -ne $devPid -and (Get-Process -Id $devPid -ErrorAction SilentlyContinue)) {
            Stop-Process -Id $devPid -Force -ErrorAction SilentlyContinue
        }

        if ($null -ne $launcherProcess -and -not $launcherProcess.HasExited) {
            Stop-Process -Id $launcherProcess.Id -Force -ErrorAction SilentlyContinue
            Wait-Process -Id $launcherProcess.Id -Timeout 2 -ErrorAction SilentlyContinue
        }

        if ($null -ne $workerPid -and (Get-Process -Id $workerPid -ErrorAction SilentlyContinue)) {
            Stop-Process -Id $workerPid -Force -ErrorAction SilentlyContinue
        }

        $env:PATH = $originalPath
        $env:LIT_LEDGER_DEV_FD_SOFT_TARGET = $originalFdTarget
        $env:LIT_LEDGER_DEV_STARTUP_MODE = $originalMode
        $env:LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC = $originalWarmTimeout
        $env:LIT_LEDGER_DEV_PS1_TEST_PID_FILE = $originalPidFile
        $env:LIT_LEDGER_DEV_PS1_TEST_ROOT_PID_FILE = $originalRootPidFile
        $env:LIT_LEDGER_DEV_PS1_TEST_ENV_FILE = $originalEnvFile

        if (Test-Path $tempRoot) {
            Remove-Item -Path $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

function Test-DevPs1InotifyPreflightNoOp {
    # Windows uses ReadDirectoryChangesW; the Linux inotify limits do not
    # apply. dev.ps1 intentionally does not implement the inotify preflight,
    # so the expected invariant is "dev.ps1 parses/loads without referencing
    # Linux-only inotify paths" — any Windows-relevant behavior is already
    # exercised by the full backend-only test above. On non-Windows hosts
    # this test reports SKIP to keep parity minimal.
    if (-not $IsWindows) {
        Write-Host 'SKIP: inotify preflight is Linux-only; dev.ps1 is a no-op here'
        return
    }

    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'
    $contents = Get-Content -Path $devScript -Raw

    if ($contents -match 'max_user_instances' -or $contents -match 'max_user_watches') {
        throw 'dev.ps1 unexpectedly references Linux inotify sysctl keys'
    }

    Write-Host 'PASS: dev.ps1 does not implement Linux-only inotify preflight'
}

Test-DevPs1FailsFastWithoutSetsidOnUnix
Test-DevPs1BackendOnlyWithFakeGo
Test-DevPs1InotifyPreflightNoOp
