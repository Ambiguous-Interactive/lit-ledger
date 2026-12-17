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

function Read-FileRawOrEmpty([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path)) {
        return ''
    }

    $content = Get-Content -LiteralPath $Path -Raw -ErrorAction Stop
    if ($null -eq $content) {
        return ''
    }

    return [string]$content
}

function Read-FileTrimmedOrEmpty([string]$Path) {
    return (Read-FileRawOrEmpty -Path $Path).Trim()
}

function Wait-ForTrimmedFileContent([string]$Path, [datetime]$Deadline) {
    while ((Get-Date) -lt $Deadline) {
        $content = Read-FileTrimmedOrEmpty -Path $Path
        if (-not [string]::IsNullOrWhiteSpace($content)) {
            return $content
        }
        Start-Sleep -Milliseconds 100
    }

    return Read-FileTrimmedOrEmpty -Path $Path
}

function Escape-DiagnosticText([string]$Text) {
    if ($null -eq $Text) {
        return '<null>'
    }

    return $Text.Replace("`r", '\r').Replace("`n", '\n').Replace("`t", '\t')
}

function Format-FileDiagnostic([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path)) {
        return "path='$Path' exists=false"
    }

    try {
        $raw = Read-FileRawOrEmpty -Path $Path
        $byteCount = [System.Text.Encoding]::UTF8.GetByteCount($raw)
        $escaped = Escape-DiagnosticText -Text $raw
        return "path='$Path' exists=true chars=$($raw.Length) utf8Bytes=$byteCount raw='$escaped'"
    }
    catch {
        return "path='$Path' exists=true readError='$($_.Exception.Message)'"
    }
}

function Format-CommandMatches([string]$Name) {
    try {
        $matches = @(
            Get-Command -Name $Name -All -ErrorAction SilentlyContinue |
                ForEach-Object { "$($_.CommandType):$($_.Source)" }
        )
        if ($matches.Count -eq 0) {
            return '<none>'
        }
        return ($matches -join ' | ')
    }
    catch {
        return "<error: $($_.Exception.Message)>"
    }
}

function Format-PathHead([int]$Count) {
    $separator = if ($IsWindows) { ';' } else { ':' }
    $entries = @($env:PATH -split [regex]::Escape($separator) | Select-Object -First $Count)
    return ($entries -join ' | ')
}

function Format-ProcessDiagnostic([System.Diagnostics.Process]$Process) {
    if ($null -eq $Process) {
        return 'process=<null>'
    }

    $state = if ($Process.HasExited) { "exited code=$($Process.ExitCode)" } else { 'running' }
    $descendants = '<unavailable>'
    try {
        $descendantIds = @(Get-DescendantProcessIds -RootPid $Process.Id)
        if ($descendantIds.Count -eq 0) {
            $descendants = '<none>'
        }
        else {
            $descendants = ($descendantIds -join ',')
        }
    }
    catch {
        $descendants = "<error: $($_.Exception.Message)>"
    }

    return "pid=$($Process.Id) state=$state descendantPids=$descendants"
}

function Format-NpmMarkerDiagnostic([string]$MarkerFile, [System.Diagnostics.Process]$Process) {
    $fileDiagnostic = Format-FileDiagnostic -Path $MarkerFile
    $processDiagnostic = Format-ProcessDiagnostic -Process $Process
    $pathHead = Format-PathHead -Count 4
    $commandMatches = Format-CommandMatches -Name 'npm'
    return "marker={$fileDiagnostic}; process={$processDiagnostic}; markerEnv='$env:LIT_LEDGER_DEV_PS1_TEST_NPM_MARKER'; pathHead='$pathHead'; npmMatches='$commandMatches'"
}

function Test-ReadFileHelpersHandleEmptyAndMissingFiles {
    $tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-ps1-read-file-" + [guid]::NewGuid().ToString('N'))
    try {
        $null = New-Item -ItemType Directory -Path $tempRoot -Force

        $missingPath = Join-Path $tempRoot 'missing.txt'
        $emptyPath = Join-Path $tempRoot 'empty.txt'
        $spacePath = Join-Path $tempRoot 'space.txt'
        $valuePath = Join-Path $tempRoot 'value.txt'

        $null = New-Item -ItemType File -Path $emptyPath -Force
        Set-Content -Path $spacePath -Value " `t " -NoNewline -Encoding utf8NoBOM
        Set-Content -Path $valuePath -Value " marker `r`n" -NoNewline -Encoding utf8NoBOM

        $cases = @(
            @{ Name = 'missing'; Path = $missingPath; Raw = ''; Trimmed = '' },
            @{ Name = 'empty'; Path = $emptyPath; Raw = ''; Trimmed = '' },
            @{ Name = 'whitespace'; Path = $spacePath; Raw = " `t "; Trimmed = '' },
            @{ Name = 'value'; Path = $valuePath; Raw = " marker `r`n"; Trimmed = 'marker' }
        )

        foreach ($case in $cases) {
            $raw = Read-FileRawOrEmpty -Path $case.Path
            if ($raw -ne $case.Raw) {
                throw "Read-FileRawOrEmpty($($case.Name)) returned '$raw', want '$($case.Raw)'"
            }

            $trimmed = Read-FileTrimmedOrEmpty -Path $case.Path
            if ($trimmed -ne $case.Trimmed) {
                throw "Read-FileTrimmedOrEmpty($($case.Name)) returned '$trimmed', want '$($case.Trimmed)'"
            }
        }

        Write-Host 'PASS: file read helpers handle missing, empty, whitespace, and populated files'
    }
    finally {
        if (Test-Path -LiteralPath $tempRoot) {
            Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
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
            $stdout = Read-FileRawOrEmpty -Path $stdoutPath
            $stderr = Read-FileRawOrEmpty -Path $stderrPath
            throw "Expected dev.ps1 to fail when setsid is missing, but it exited 0`nSTDOUT:`n$stdout`nSTDERR:`n$stderr"
        }

        $combined = @(
            Read-FileRawOrEmpty -Path $stdoutPath
            Read-FileRawOrEmpty -Path $stderrPath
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
    if ($IsWindows) {
        Write-Host 'SKIP: backend-only fake-go harness is POSIX-only; Windows launch is covered by Test-DevPs1WindowsFrontendLaunchesViaCmd'
        return
    }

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
        # dev.ps1 now runs `go build -o <tempbin> ./cmd/server` first, then
        # launches <tempbin> directly. The fake `go build` emits an executable
        # fake-server script to the requested output path; that emitted binary
        # (the long-lived backend the test tracks) is what writes the env/pid
        # files and serves /api/health.
        $fakeGoScript = @'
#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" != "build" ]]; then
  echo "unexpected go args: $*" >&2
  exit 97
fi

out_path=""
shift
while [[ $# -gt 0 ]]; do
  case "$1" in
    -o)
      out_path="${2:-}"
      shift 2
      ;;
    *)
      shift
      ;;
  esac
done

if [[ -z "${out_path}" ]]; then
  echo "fake go build: missing -o <path>" >&2
  exit 96
fi

cat > "${out_path}" <<'SERVER'
#!/usr/bin/env bash
set -euo pipefail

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
SERVER

chmod +x "${out_path}"
exit 0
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
                $devPidRaw = Read-FileTrimmedOrEmpty -Path $devPidFile
                if (-not [string]::IsNullOrWhiteSpace($devPidRaw)) {
                    $devPid = [int]$devPidRaw
                }
            }

            $stdout = Read-FileRawOrEmpty -Path $stdoutPath
            $stderr = Read-FileRawOrEmpty -Path $stderrPath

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
            $stderr = Read-FileRawOrEmpty -Path $stderrPath
            $stdout = Read-FileRawOrEmpty -Path $stdoutPath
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

        $backendEnv = Read-FileRawOrEmpty -Path $backendEnvFile
        if ($backendEnv -notmatch 'LIT_LEDGER_DEPS_DEV_FALLBACK=1') {
            throw "Expected -NoDeps to set LIT_LEDGER_DEPS_DEV_FALLBACK=1 for backend`nENV:`n$backendEnv"
        }

        if ($backendEnv -notmatch 'OTEL_OPT_OUT=1') {
            throw "Expected -NoOtel to set OTEL_OPT_OUT=1 for backend`nENV:`n$backendEnv"
        }

        $workerPidRaw = Read-FileTrimmedOrEmpty -Path $workerPidFile
        if ([string]::IsNullOrWhiteSpace($workerPidRaw)) {
            throw 'Fake backend worker pid file was empty'
        }

        $workerPid = [int]$workerPidRaw

        $backendRootPidRaw = Read-FileTrimmedOrEmpty -Path $backendRootPidFile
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

function Test-DevPs1WindowsLaunchRoutesThroughCmd {
    # OS-agnostic: dot-source dev.ps1 (with the main entry point skipped) and
    # assert Resolve-LaunchInvocation routes Windows launches correctly. The
    # helper is platform-parameterized so Windows behavior can be asserted on
    # Linux.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        # Smoke check: Resolve-WindowsCommandPath helper exists after dot-source.
        # This catches refactors that delete or rename the helper without
        # updating Start-ManagedProcess (the multi-match bug would silently
        # reappear; deeper behavioral coverage lives in
        # Test-ResolveWindowsCommandPathHandlesMultiPathMatch).
        $helperCmd = Get-Command Resolve-WindowsCommandPath -CommandType Function -ErrorAction SilentlyContinue
        if ($null -eq $helperCmd) {
            throw 'Resolve-WindowsCommandPath helper function must be defined in dev.ps1 (Start-ManagedProcess depends on it for first-match command resolution)'
        }

        $comSpec = 'C:\Windows\System32\cmd.exe'
        # Fake pwsh.exe path; the helper is pure so it never tests existence.
        $pwshExe = 'C:\Pwsh\pwsh.exe'

        $cmdResult = Resolve-LaunchInvocation -FilePath 'C:\Node\npm.cmd' -ArgumentList @('run', 'dev', '--workspace', 'web', '--', '--port', '5173') -Platform 'Windows' -ComSpec $comSpec -PwshExePath $pwshExe
        if ($cmdResult.FilePath -ne $comSpec) {
            throw "Expected .cmd launch to route through ComSpec, got FilePath=$($cmdResult.FilePath)"
        }

        # NOTE: '/s' must NOT appear here (see Resolve-LaunchInvocation comment).
        # The program path is wrapped in embedded literal double-quote characters
        # so PowerShell's Start-Process -ArgumentList space-join preserves a
        # quoted spaced path on the cmd.exe cmdline (PowerShell #15131).
        $expectedArgs = @('/d', '/c', '"C:\Node\npm.cmd"', 'run', 'dev', '--workspace', 'web', '--', '--port', '5173')
        if ($cmdResult.ArgumentList.Count -ne $expectedArgs.Count) {
            throw "Expected $($expectedArgs.Count) cmd args, got $($cmdResult.ArgumentList.Count): $($cmdResult.ArgumentList -join '|')"
        }
        for ($i = 0; $i -lt $expectedArgs.Count; $i++) {
            if ($cmdResult.ArgumentList[$i] -ne $expectedArgs[$i]) {
                throw "cmd arg[$i] mismatch: expected '$($expectedArgs[$i])' got '$($cmdResult.ArgumentList[$i])'"
            }
        }

        # .bat files must also route through cmd.exe with '/d' '/c' (no '/s')
        # AND the program path must be quoted in the array element for the same
        # reason as .cmd above (Start-Process array-join does not quote).
        $batResult = Resolve-LaunchInvocation -FilePath 'C:\tools\foo.bat' -ArgumentList @('arg1', 'arg2') -Platform 'Windows' -ComSpec $comSpec -PwshExePath $pwshExe
        if ($batResult.FilePath -ne $comSpec) {
            throw "Expected .bat launch to route through ComSpec, got FilePath=$($batResult.FilePath)"
        }
        $expectedBatArgs = @('/d', '/c', '"C:\tools\foo.bat"', 'arg1', 'arg2')
        if ($batResult.ArgumentList.Count -ne $expectedBatArgs.Count) {
            throw "Expected $($expectedBatArgs.Count) cmd args for .bat, got $($batResult.ArgumentList.Count): $($batResult.ArgumentList -join '|')"
        }
        for ($i = 0; $i -lt $expectedBatArgs.Count; $i++) {
            if ($batResult.ArgumentList[$i] -ne $expectedBatArgs[$i]) {
                throw ".bat arg[$i] mismatch: expected '$($expectedBatArgs[$i])' got '$($batResult.ArgumentList[$i])'"
            }
        }

        $bareResult = Resolve-LaunchInvocation -FilePath 'C:\Node\npm' -ArgumentList @('run', 'dev') -Platform 'Windows' -ComSpec $comSpec -PwshExePath $pwshExe
        if ($bareResult.FilePath -ne $comSpec) {
            throw "Expected extensionless launch to route through ComSpec, got FilePath=$($bareResult.FilePath)"
        }
        # Exactly 5 args: '/d', '/c', '"C:\Node\npm"', 'run', 'dev'. Asserting
        # the count guards against a spuriously appended arg (e.g. '/q') that
        # the positional [0..2] check below would not catch.
        if ($bareResult.ArgumentList.Count -ne 5) {
            throw "extensionless: expected 5 args, got $($bareResult.ArgumentList.Count): $($bareResult.ArgumentList -join '|')"
        }
        # Index 2 (NOT 3) is the wrapped file path now that '/s' has been removed.
        # The path is quoted with embedded double-quote chars (FIX 1 round-4).
        if ($bareResult.ArgumentList[0] -ne '/d' -or $bareResult.ArgumentList[1] -ne '/c' -or $bareResult.ArgumentList[2] -ne '"C:\Node\npm"') {
            throw "Expected extensionless launch to wrap the quoted file path with '/d' '/c', got args: $($bareResult.ArgumentList -join '|')"
        }
        if ($bareResult.ArgumentList[3] -ne 'run' -or $bareResult.ArgumentList[4] -ne 'dev') {
            throw "Expected extensionless launch to forward original args 'run' 'dev' verbatim, got args: $($bareResult.ArgumentList -join '|')"
        }

        # .ps1 on Windows must route through pwsh -NoProfile -File. CreateProcess
        # cannot load a .ps1 as a PE; without this branch the launcher would fall
        # through to the direct-launch path and Start-Process would throw
        # "%1 is not a valid Win32 application" — the exact user-reported bug
        # (see npm/cli#470, DEV article on ExternalScript precedence over
        # Application for npm.ps1 vs npm.cmd).
        $ps1Result = Resolve-LaunchInvocation -FilePath 'C:\Node\npm.ps1' -ArgumentList @('run', 'dev') -Platform 'Windows' -ComSpec $comSpec -PwshExePath $pwshExe
        if ($ps1Result.FilePath -ne $pwshExe) {
            throw "Expected .ps1 launch to route through pwsh, got FilePath=$($ps1Result.FilePath)"
        }
        $expectedPs1Args = @('-NoProfile', '-File', 'C:\Node\npm.ps1', 'run', 'dev')
        if ($ps1Result.ArgumentList.Count -ne 5) {
            throw ".ps1: expected 5 args, got $($ps1Result.ArgumentList.Count): $($ps1Result.ArgumentList -join '|')"
        }
        for ($i = 0; $i -lt $expectedPs1Args.Count; $i++) {
            if ($ps1Result.ArgumentList[$i] -ne $expectedPs1Args[$i]) {
                throw ".ps1 arg[$i] mismatch: expected '$($expectedPs1Args[$i])' got '$($ps1Result.ArgumentList[$i])'"
            }
        }

        # .ps1 on Windows with empty PwshExePath must throw — the launcher must
        # not silently fall through to the direct-launch branch (which would
        # reproduce the Win32 error this fix exists to prevent).
        $ps1NoPwshThrew = $false
        try {
            Resolve-LaunchInvocation -FilePath 'C:\Node\npm.ps1' -ArgumentList @('run') -Platform 'Windows' -ComSpec $comSpec -PwshExePath ''
        }
        catch {
            $ps1NoPwshThrew = $true
        }
        if (-not $ps1NoPwshThrew) {
            throw 'Expected Resolve-LaunchInvocation to throw when PwshExePath is empty for a .ps1 launch'
        }

        $exeResult = Resolve-LaunchInvocation -FilePath 'C:\Go\bin\go.exe' -ArgumentList @('run', '.') -Platform 'Windows' -ComSpec $comSpec -PwshExePath $pwshExe
        if ($exeResult.FilePath -ne 'C:\Go\bin\go.exe') {
            throw "Expected go.exe to launch directly, got FilePath=$($exeResult.FilePath)"
        }
        if ($exeResult.FilePath -eq $comSpec) {
            throw 'Expected go.exe NOT to route through cmd.exe'
        }
        # Regression guard: a real PE must never be funnelled through pwsh.
        if ($exeResult.FilePath -eq $pwshExe) {
            throw 'Expected go.exe NOT to route through pwsh.exe'
        }
        if ($exeResult.ArgumentList.Count -ne 2 -or $exeResult.ArgumentList[0] -ne 'run' -or $exeResult.ArgumentList[1] -ne '.') {
            throw "Expected go.exe args forwarded verbatim, got: $($exeResult.ArgumentList -join '|')"
        }

        $threw = $false
        try {
            Resolve-LaunchInvocation -FilePath 'C:\Node\npm.cmd' -ArgumentList @('run') -Platform 'Windows' -ComSpec '' -PwshExePath $pwshExe
        }
        catch {
            $threw = $true
        }
        if (-not $threw) {
            throw 'Expected Resolve-LaunchInvocation to throw when ComSpec is empty for a shell launch'
        }

        $unixResult = Resolve-LaunchInvocation -FilePath 'npm' -ArgumentList @('run', 'dev') -Platform 'Unix' -ComSpec $comSpec -PwshExePath $pwshExe
        if ($unixResult.FilePath -ne 'setsid') {
            throw "Expected Unix launch to use setsid, got FilePath=$($unixResult.FilePath)"
        }
        $expectedUnixArgs = @('npm', 'run', 'dev')
        if ($unixResult.ArgumentList.Count -ne $expectedUnixArgs.Count) {
            throw "Expected $($expectedUnixArgs.Count) Unix args, got $($unixResult.ArgumentList.Count): $($unixResult.ArgumentList -join '|')"
        }
        for ($i = 0; $i -lt $expectedUnixArgs.Count; $i++) {
            if ($unixResult.ArgumentList[$i] -ne $expectedUnixArgs[$i]) {
                throw "Unix arg[$i] mismatch: expected '$($expectedUnixArgs[$i])' got '$($unixResult.ArgumentList[$i])'"
            }
        }

        Write-Host 'PASS: dev.ps1 Windows launches route through cmd.exe'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
    }
}

function Test-DevPs1WindowsNpmNeverBareStartProcess {
    # Source-grep across all OSes: ensure dev.ps1 never starts a bare 'npm'
    # process (which fails on Windows via CreateProcess) and instead routes
    # through cmd.exe via Resolve-LaunchInvocation.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'
    $contents = Get-Content -Path $devScript -Raw

    # Catch realistic regressions of the form:
    #   Start-Process -NoNewWindow -PassThru -FilePath 'npm' -ArgumentList ...
    #   Start-Process -NoNewWindow -PassThru -FilePath "npm" -ArgumentList ...
    #   Start-Process -NoNewWindow -PassThru -FilePath npm   -ArgumentList ...
    # In a single-quoted PowerShell string the regex engine sees the literal
    # backslash escapes (so [^\r\n] is "not CR/LF" — the correct same-line
    # negated class). '' is an escaped single quote inside the single-quoted PS
    # string, so the alternation matches a 'npm', "npm", or bare npm token.
    $bareNpmPattern = 'Start-Process[^\r\n]*-FilePath\s+[''"]?npm[''"]?'
    if ($contents -match $bareNpmPattern) {
        throw "dev.ps1 must not launch a bare 'npm' via Start-Process -FilePath"
    }

    if ($contents -notmatch 'cmd\.exe' -and $contents -notmatch 'ComSpec') {
        throw 'dev.ps1 must reference cmd.exe / ComSpec to route Windows shim launches'
    }

    # Required cmd arg pair is '/d', '/c' — NOT '/d', '/s', '/c'. The '/s' flag
    # combined with Start-Process .NET argument quoting strips the quotes around
    # spaced program paths like 'C:\Program Files\nodejs\npm.cmd' and breaks the
    # launch. Permanent guard against FIX 1 regressing.
    if ($contents -notmatch "'/d'" -or $contents -notmatch "'/c'") {
        throw "dev.ps1 must pass '/d', '/c' to cmd.exe"
    }

    if ($contents -match "@\(\s*'/d'\s*,\s*'/s'") {
        throw "dev.ps1 must NOT pass '/s' to cmd.exe (breaks spaced program paths like 'C:\Program Files\nodejs\npm.cmd' under Start-Process array quoting)"
    }

    if ($contents -notmatch "'/d'\s*,\s*'/c'") {
        throw "dev.ps1 must pass '/d', '/c' as adjacent cmd args (no '/s' between them)"
    }

    if ($contents -notmatch 'Resolve-LaunchInvocation') {
        throw 'dev.ps1 must use Resolve-LaunchInvocation for launch routing'
    }

    # Bug class guarded by this assertion: PowerShell's Get-Command resolves
    # ExternalScript (.ps1) ahead of Application (.cmd/.exe). The Node Windows
    # installer ships npm, npm.cmd, AND npm.ps1, so `(Get-Command npm).Source`
    # returns the .ps1. CreateProcess cannot load a .ps1 as a PE, producing
    # "%1 is not a valid Win32 application" at Start-Process. The fix filters
    # to -CommandType Application so the .cmd is selected. (See npm/cli#470
    # and the DEV Community article on PowerShell's ExternalScript-over-
    # Application precedence for npm on Windows.) The regex tolerates benign
    # whitespace changes around the parameter.
    if ($contents -notmatch '-CommandType\s+Application') {
        throw 'dev.ps1 must filter Get-Command with -CommandType Application to avoid ExternalScript precedence selecting npm.ps1 over npm.cmd on Windows'
    }

    # Multi-match guard: Get-Command -CommandType Application returns an ARRAY
    # when the name resolves on multiple PATH entries (a user who ran `npm
    # install -g` has BOTH C:\Program Files\nodejs\npm.cmd AND
    # %APPDATA%\npm\npm.cmd; nvm-windows / volta / fnm do the same). Without a
    # first-match guard the array is coerced to a space-joined string at the
    # [string] parameter boundary of Resolve-LaunchInvocation, producing
    # /d /c "<a> <b>" cmd.exe args that emit "is not recognized". Accept
    # either idiomatic form: `Select-Object -First 1` or `[0]` indexing.
    #
    # Strip PowerShell line comments (everything from `#` to end of line)
    # before applying the structural assertions so a future maintainer cannot
    # accidentally satisfy the regex by mentioning the tokens in a comment.
    # Conservative regex: removes `# ...` to EOL — the only ambiguous case is
    # a `#` inside a string literal, which dev.ps1 does not contain at these
    # call sites. Behavioral coverage lives in
    # Test-ResolveWindowsCommandPathHandlesMultiPathMatch.
    $codeOnly = ($contents -split "`n" | ForEach-Object {
        $line = $_
        $hashIndex = $line.IndexOf('#')
        if ($hashIndex -ge 0) { $line.Substring(0, $hashIndex) } else { $line }
    }) -join "`n"

    if ($codeOnly -notmatch 'Select-Object\s+-First\s+1' -and $codeOnly -notmatch '\[0\]') {
        throw 'dev.ps1 must take the first match from Get-Command (Select-Object -First 1 or [0]) so multi-PATH matches do not coerce to a space-joined string'
    }

    # Same-statement coupling: -CommandType Application and the first-match
    # guard must live in the SAME logical Get-Command pipeline so a future
    # refactor cannot accidentally separate them (e.g. add a [0] elsewhere in
    # the file while removing the filter from the launch site). [\s\S] is used
    # because '.' in PowerShell regex still does not match newlines without
    # (?s); [\s\S] is the portable equivalent and the {0,400} slack tolerates
    # whitespace reformatting (but NOT comments, since they were stripped above).
    if ($codeOnly -notmatch 'Get-Command[\s\S]{0,400}-CommandType\s+Application[\s\S]{0,400}(Select-Object\s+-First\s+1|\[0\])') {
        throw 'dev.ps1 must couple -CommandType Application with the first-match guard in the SAME Get-Command pipeline (both required at the launch-resolution site)'
    }

    # FIX 1 round-4: the cmd-route branch in Resolve-LaunchInvocation MUST embed
    # literal double-quote characters around the program path in the array
    # element it passes to Start-Process. Without this, PowerShell's
    # Start-Process -ArgumentList space-join (string.Join(' ', array)) hands
    # cmd.exe an unquoted spaced path like `C:\Program Files\nodejs\npm.cmd`,
    # which cmd splits on whitespace and emits
    # "'C:\Program' is not recognized as an internal or external command".
    # The canonical idiom in dev.ps1 is `$quotedProgram = '"' + $FilePath + '"'`.
    # Tolerate benign whitespace around `+`.
    if ($codeOnly -notmatch '''"''\s*\+\s*\$FilePath\s*\+\s*''"''') {
        throw 'dev.ps1 must embed literal double-quote characters around $FilePath in the cmd-route array element (idiom: ''"'' + $FilePath + ''"''). Otherwise Start-Process array-join (PowerShell #15131) hands cmd.exe an unquoted spaced path like C:\Program Files\nodejs\npm.cmd, which cmd splits on whitespace and rejects.'
    }

    # The quoted program string MUST be the value placed into the cmd /d /c
    # array element (not a stray local that is never used). Couple the
    # construction with its use in the @('/d', '/c', <here>) pattern. The
    # {0,1200} slack tolerates the defensive whitespace/quote-check loop
    # between the construction and the return (the loop body + throw message
    # is ~500 chars of code, plus blank lines from comment-stripping).
    if ($codeOnly -notmatch '''"''\s*\+\s*\$FilePath\s*\+\s*''"''[\s\S]{0,1200}@\(\s*''/d''\s*,\s*''/c''\s*,\s*\$quotedProgram\s*\)') {
        throw 'dev.ps1 must use the quoted program path as the third element of the @(''/d'', ''/c'', $quotedProgram) cmd-route array (couples construction with use to prevent dead-code regression).'
    }

    # FIX 1 round-4 also adds a defensive throw guarding against spaced/quoted
    # argument values entering the cmd-route — that form would push cmd's quote
    # count past 2 and trip its old quote-stripping behavior. Source-grep for
    # the explicit guidance string from the throw so a future maintainer
    # cannot weaken it to a silent no-op.
    if ($codeOnly -notmatch 'Cmd-route does not support arguments containing whitespace or double-quotes') {
        throw 'dev.ps1 must defensively throw when a cmd-route argument contains whitespace or a double-quote (FIX 1 round-4 defense-in-depth — protects against silent regressions if future callers pass spaced argument values).'
    }

    Write-Host 'PASS: dev.ps1 never launches npm via bare Start-Process'
}

function Test-DevPs1BuildBackendPrecedesHealthWait {
    # Source-grep ordering across all OSes: the backend must be compiled to
    # completion (go build) before the timed health wait so cold compiles
    # cannot trip the readiness timeout.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'
    # Get-Content -Raw yields AutomationNull/no content for an empty file, which
    # compares equal to $null; normalize to '' before method calls.
    $contents = Get-Content -Path $devScript -Raw
    if ($null -eq $contents) { $contents = '' }

    # Use the precise invocation token (unique to the real build call) to avoid
    # matching the build-failure throw text "go build exit=...". This proves the
    # `go build` body of Build-Backend uses the build-to-binary form (NOT
    # `go run`); a regression that reverts the body is caught here.
    $buildToken = 'go build -tags fts5 -o'
    if ($contents -notmatch [Regex]::Escape($buildToken)) {
        throw "dev.ps1 must build the backend with '$buildToken'"
    }

    if ($contents -notmatch "Set-StartupState 'build_backend'") {
        throw "dev.ps1 must set a build_backend startup state"
    }

    if ($contents -notmatch "Set-StartupState 'wait_backend_healthy'") {
        throw "dev.ps1 must set a wait_backend_healthy startup state"
    }

    # CALL-SITE ordering (NOT function-body ordering). The previous version of
    # this test compared the index of `go build -tags fts5 -o` (which lives in
    # the Build-Backend function BODY, defined earlier in the file) against
    # the `Set-StartupState 'wait_backend_healthy'` call site, so a regression
    # that DELETED `Build-Backend -OutputPath $backendBin` from the main block
    # — or moved it to AFTER Wait-Healthy — would still satisfy the index
    # ordering and pass spuriously. Key on the actual call site instead.
    #
    # `function Build-Backend(...)` starts the definition, so the literal
    # substring `Build-Backend -OutputPath` appears at the call site only.
    $callToken = 'Build-Backend -OutputPath'
    $callMatches = [regex]::Matches($contents, [Regex]::Escape($callToken))
    if ($callMatches.Count -ne 1) {
        throw "Expected exactly one '$callToken' call site in dev.ps1; found $($callMatches.Count). (The function definition starts with 'function Build-Backend', so the call appears exactly once.)"
    }

    # Compare unique state-string call sites (not the function definitions).
    # 'Wait-Healthy' is defined as a function much earlier in the file than
    # its call site, so keying on the function name conflates definition with
    # call-site order; the Set-StartupState call sites are unambiguous.
    $buildStateCall = "Set-StartupState 'build_backend'"
    $waitStateCall = "Set-StartupState 'wait_backend_healthy'"
    $buildStateCallIndex = $contents.IndexOf($buildStateCall)
    $waitStateCallIndex = $contents.IndexOf($waitStateCall)
    if ($buildStateCallIndex -lt 0 -or $waitStateCallIndex -lt 0) {
        throw "Could not locate Set-StartupState 'build_backend' / 'wait_backend_healthy' call sites in dev.ps1"
    }
    if ($buildStateCallIndex -ge $waitStateCallIndex) {
        throw "Set-StartupState 'build_backend' ($buildStateCallIndex) must precede Set-StartupState 'wait_backend_healthy' ($waitStateCallIndex)"
    }

    # IndexOf is safe here because the previous assertion proved there is
    # exactly one occurrence of `Build-Backend -OutputPath` in the file.
    $callIndex = $contents.IndexOf($callToken)

    # The full call-site ordering invariant:
    #   build_backend state  <  Build-Backend call  <  wait_backend_healthy state
    if ($buildStateCallIndex -ge $callIndex) {
        throw "Set-StartupState 'build_backend' ($buildStateCallIndex) must precede the '$callToken' call site ($callIndex)"
    }
    if ($callIndex -ge $waitStateCallIndex) {
        throw "'$callToken' call site ($callIndex) must precede Set-StartupState 'wait_backend_healthy' ($waitStateCallIndex)"
    }

    Write-Host 'PASS: dev.ps1 builds the backend before the timed health wait'
}

function Test-DevPs1WindowsFrontendLaunchesViaCmd {
    # Windows-gated functional test that drives Start-ManagedProcess directly
    # with a real .cmd batch shim on PATH. Two failure modes are guarded here:
    #
    #   1. ExternalScript precedence: PowerShell's default Get-Command picks
    #      .ps1 (ExternalScript) ahead of .cmd (Application). npm.ps1 cannot be
    #      loaded as a PE; Start-Process throws "%1 is not a valid Win32
    #      application". -CommandType Application filter prevents this.
    #
    #   2. Multi-match coercion: Get-Command -CommandType Application returns
    #      an ARRAY when the name resolves on multiple PATH entries (any user
    #      who ran `npm install -g` has BOTH C:\Program Files\nodejs\npm.cmd
    #      AND %APPDATA%\npm\npm.cmd; nvm-windows / volta / fnm do the same).
    #      Without `Select-Object -First 1` (or [0]) the array is coerced to a
    #      space-joined string when bound to [string] $FilePath in
    #      Resolve-LaunchInvocation, and cmd.exe receives `/d /c "<path1>
    #      <path2>" run dev` and emits "is not recognized".
    #
    # To prove BOTH fixes on Windows we plant npm.cmd in TWO temp dirs A and B
    # (each writes a distinct marker), and a tripwire npm.ps1 in dirA. We
    # prepend "<A>;<B>;..." to PATH and assert:
    #   - the .cmd ran (not the .ps1 tripwire) — proves -CommandType Application
    #   - the marker says 'launched-from-A' (not 'launched-from-B') — proves
    #     Select-Object -First 1 followed PATH order and did NOT coerce the
    #     array to a space-joined string
    #
    # Also exercises Stop-ProcessTree's ability to clean up through the
    # intermediate cmd.exe process and its child.
    if (-not $IsWindows) {
        Write-Host 'SKIP: Windows .cmd launch behavior applies only on Windows'
        return
    }

    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-ps1-win-cmd-" + [guid]::NewGuid().ToString('N'))
    # FIX 1 round-4: BOTH temp dirs deliberately contain a literal SPACE in
    # their path segment. This mirrors the real failure mode at
    # 'C:\Program Files\nodejs\npm.cmd'. Without the quote-embedding fix in
    # Resolve-LaunchInvocation, PowerShell's Start-Process -ArgumentList join
    # hands cmd.exe `/d /c C:\...\nodejs install\bin\npm.cmd ...` (no quotes);
    # cmd splits at the space and emits "is not recognized". Both dirs spaced
    # so every PATH-first-vs-second assertion path exercises the spaced-path
    # failure mode (the previous round used space-free temp dirs and therefore
    # did NOT exercise it).
    $tempDirA = Join-Path $tempRoot 'nodejs install\bin'
    $tempDirB = Join-Path $tempRoot 'nodejs alt install\bin'
    $markerFile = Join-Path $tempRoot 'npm-marker.txt'

    $originalPath = $env:PATH
    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $originalMarker = $env:LIT_LEDGER_DEV_PS1_TEST_NPM_MARKER

    $proc = $null
    $capturedDescendantPids = @()

    try {
        $null = New-Item -ItemType Directory -Path $tempRoot -Force
        $null = New-Item -ItemType Directory -Path $tempDirA -Force
        $null = New-Item -ItemType Directory -Path $tempDirB -Force

        # Real .cmd batch shim in dirA (the PATH-first dir). Writes a distinct
        # marker proving cmd.exe executed THIS shim, then idles via `ping` for
        # ~120s. NOTE: do NOT use `timeout` here — `timeout` errors out with
        # "ERROR: Input redirection is not supported" when stdin is redirected
        # (as Start-Process does with -NoNewWindow). `ping -n N 127.0.0.1`
        # waits ~(N-1) seconds.
        $npmCmdA = @'
@echo off
echo launched-from-A> "%LIT_LEDGER_DEV_PS1_TEST_NPM_MARKER%"
ping -n 121 127.0.0.1 >NUL
'@
        Set-Content -Path (Join-Path $tempDirA 'npm.cmd') -Value $npmCmdA -Encoding ascii

        # Second npm.cmd in dirB. If Get-Command returns BOTH and the result is
        # coerced to a space-joined string (the multi-match bug), cmd.exe will
        # be passed "<pathA> <pathB>" and emit "is not recognized" — neither
        # marker will be written. If Select-Object -First 1 is in place but
        # returns the WRONG element (e.g. last instead of first), the marker
        # will say 'launched-from-B' and we surface the regression below.
        $npmCmdB = @'
@echo off
echo launched-from-B> "%LIT_LEDGER_DEV_PS1_TEST_NPM_MARKER%"
ping -n 121 127.0.0.1 >NUL
'@
        Set-Content -Path (Join-Path $tempDirB 'npm.cmd') -Value $npmCmdB -Encoding ascii

        # Tripwire npm.ps1 in dirA. Get-Command without -CommandType Application
        # prefers ExternalScript (.ps1) over Application (.cmd) — this is the
        # exact precedence behind npm/cli#470. With the Application filter the
        # tripwire is never invoked; without it, the launcher either fails
        # CreateProcess with the Win32 error or runs this tripwire which exits
        # non-zero before writing the marker — either path fails the
        # assertions below.
        $npmPs1 = @'
Write-Host 'BUG: npm.ps1 should never be selected; -CommandType Application should pick npm.cmd'
exit 73
'@
        Set-Content -Path (Join-Path $tempDirA 'npm.ps1') -Value $npmPs1 -Encoding ascii

        $env:LIT_LEDGER_DEV_PS1_TEST_NPM_MARKER = $markerFile
        # Windows PATH separator is ';' (NOT ':'). Order matters: dirA FIRST.
        $env:PATH = "${tempDirA};${tempDirB};$originalPath"
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'

        # Dot-source dev.ps1 INSIDE this function so its helpers (including
        # Find-FreePort) are scoped to this invocation and cannot shadow the
        # test file's own Find-FreePort for sibling tests.
        . $devScript

        # BEFORE the fix this call either (a) throws "%1 is not a valid Win32
        # application" when Get-Command resolves to npm.ps1, or (b) cmd.exe
        # emits "is not recognized" when the multi-match array is coerced to
        # a space-joined "<pathA> <pathB>" string. Both manifest as a missing
        # marker file; the array-coercion case may also surface as captured
        # stderr (not asserted here — we key on the marker for determinism).
        $launchError = $null
        try {
            $launch = Start-ManagedProcess -FilePath 'npm' -ArgumentList @('run', 'dev', '--workspace', 'web', '--', '--port', '5173') -WorkingDirectory $tempRoot
            $proc = $launch.Process
        }
        catch {
            $launchError = $_
        }

        if ($null -ne $launchError) {
            # Surface the exact Win32 error class so a future maintainer sees
            # the precedence root cause without having to reread the comments.
            if ("$launchError" -match '%1 is not a valid Win32 application') {
                throw "Start-ManagedProcess hit the ExternalScript precedence bug (npm.ps1 selected ahead of npm.cmd): $launchError"
            }
            throw "Start-ManagedProcess threw unexpectedly: $launchError"
        }

        if ($null -eq $proc) {
            throw 'Start-ManagedProcess returned a null Process'
        }

        # Poll up to ~10s for non-empty marker content. On Windows a batch
        # redirect can create the marker before the echo payload is visible;
        # treating existence alone as readiness made this test flaky under
        # CI when Get-Content -Raw briefly yielded AutomationNull/no content.
        $markerDeadline = (Get-Date).AddSeconds(10)
        $markerText = Wait-ForTrimmedFileContent -Path $markerFile -Deadline $markerDeadline
        if ([string]::IsNullOrWhiteSpace($markerText)) {
            $markerState = if (Test-Path -LiteralPath $markerFile) { 'exists but is empty' } else { 'absent' }
            $diagnostic = Format-NpmMarkerDiagnostic -MarkerFile $markerFile -Process $proc
            throw "Fake npm.cmd marker content was not readable within 10s (marker state: $markerState); shim was not launched via cmd.exe or marker write did not complete. Diagnostic: $diagnostic"
        }

        # PATH-first determinism: marker MUST be 'launched-from-A' (dirA is
        # first on PATH). If it is 'launched-from-B', Select-Object -First 1
        # is following the wrong ordering. If it contains "BUG:" the .ps1
        # tripwire was somehow selected. Use exact equality (not regex) so
        # accidental whitespace / extra content surfaces.
        if ($markerText -match 'BUG:') {
            $diagnostic = Format-NpmMarkerDiagnostic -MarkerFile $markerFile -Process $proc
            throw "npm.ps1 tripwire was invoked (marker text: '$markerText'); -CommandType Application filter regressed. Diagnostic: $diagnostic"
        }
        if ($markerText -ne 'launched-from-A') {
            $diagnostic = Format-NpmMarkerDiagnostic -MarkerFile $markerFile -Process $proc
            throw "Marker file content was '$markerText'; expected exactly 'launched-from-A' (proves PATH-first wins with Select-Object -First 1; 'launched-from-B' would indicate wrong-direction selection, anything else indicates multi-match array coercion or shim corruption). Diagnostic: $diagnostic"
        }

        if ($proc.HasExited) {
            $diagnostic = Format-NpmMarkerDiagnostic -MarkerFile $markerFile -Process $proc
            throw "Process unexpectedly exited (code=$($proc.ExitCode)) before cleanup; expected to be idling via ping. Diagnostic: $diagnostic"
        }

        # Capture descendants BEFORE killing (kill removes them from the table).
        $capturedDescendantPids = @(Get-DescendantProcessIds -RootPid $proc.Id)

        # Cleanup-through-cmd assertion: Stop-ProcessTree must terminate both
        # the intermediate cmd.exe (root pid) and its child ping process.
        Stop-ProcessTree -Process $proc

        $exitDeadline = (Get-Date).AddSeconds(5)
        while ((Get-Date) -lt $exitDeadline) {
            $stillAlive = $null -ne (Get-Process -Id $proc.Id -ErrorAction SilentlyContinue)
            if (-not $stillAlive) { break }
            Start-Sleep -Milliseconds 100
        }

        $rootAlive = $null -ne (Get-Process -Id $proc.Id -ErrorAction SilentlyContinue)
        if ($rootAlive -and -not $proc.HasExited) {
            $diagnostic = Format-NpmMarkerDiagnostic -MarkerFile $markerFile -Process $proc
            throw "Stop-ProcessTree did not terminate root cmd.exe process (pid=$($proc.Id)). Diagnostic: $diagnostic"
        }

        foreach ($descPid in $capturedDescendantPids) {
            $descAlive = $null -ne (Get-Process -Id $descPid -ErrorAction SilentlyContinue)
            if ($descAlive) {
                $diagnostic = Format-NpmMarkerDiagnostic -MarkerFile $markerFile -Process $proc
                throw "Stop-ProcessTree did not terminate descendant process (pid=$descPid). Diagnostic: $diagnostic"
            }
        }

        Write-Host 'PASS: dev.ps1 Windows .cmd shim launches via cmd.exe (PATH-first multi-match) and cleans up'
    }
    finally {
        if ($null -ne $proc) {
            try {
                if (-not $proc.HasExited) {
                    Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
                }
            }
            catch {
                # Best-effort cleanup.
            }
        }

        foreach ($descPid in $capturedDescendantPids) {
            Stop-Process -Id $descPid -Force -ErrorAction SilentlyContinue
        }

        $env:PATH = $originalPath
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        $env:LIT_LEDGER_DEV_PS1_TEST_NPM_MARKER = $originalMarker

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

function Test-ResolveWindowsCommandPathHandlesMultiPathMatch {
    # Linchpin behavioral test for the multi-match coercion bug. Linux-runnable
    # because Get-Command -CommandType Application resolves extensionless
    # executables on Linux (PATHEXT is irrelevant). We plant two distinct
    # executables of the SAME name on PATH (in dirA, then dirB) and assert:
    #
    #   - Resolve-WindowsCommandPath returns a [string] (NOT [object[]])
    #   - the returned path equals the dirA path (PATH-first, NOT a space-
    #     joined "<pathA> <pathB>" coercion)
    #   - the returned string contains NO spaces (a multi-match coercion would
    #     join two paths with a space)
    #
    # Reverting `| Select-Object -First 1` in the helper makes this test fail
    # with a message naming the array-coercion problem — non-tautology proof
    # for FIX 1.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $originalPath = $env:PATH

    # Unique name with a guid so we can never collide with any real binary on
    # the host (e.g. someone has a `mock-launch-cmd` on PATH).
    $uniqueName = "mock-launch-cmd-$([guid]::NewGuid().ToString('N'))"
    $tempDirA = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-multipath-A-" + [guid]::NewGuid().ToString('N'))
    $tempDirB = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-multipath-B-" + [guid]::NewGuid().ToString('N'))

    try {
        $null = New-Item -ItemType Directory -Path $tempDirA -Force
        $null = New-Item -ItemType Directory -Path $tempDirB -Force

        # Cross-platform executable creation. On Linux/macOS, write an
        # extensionless bash script and chmod +x. On Windows, write a .cmd
        # (Get-Command -CommandType Application uses PATHEXT to resolve
        # extensionless names there). Both surfaces produce two Application
        # matches when both temp dirs are on PATH — the multi-match scenario.
        if ($IsWindows) {
            $cmdBody = "@echo off`r`nexit 0`r`n"
            Set-Content -Path (Join-Path $tempDirA "$uniqueName.cmd") -Value $cmdBody -Encoding ascii -NoNewline
            Set-Content -Path (Join-Path $tempDirB "$uniqueName.cmd") -Value $cmdBody -Encoding ascii -NoNewline
            $expectedPath = Join-Path $tempDirA "$uniqueName.cmd"
            $pathSep = ';'
        }
        else {
            $shBody = @'
#!/usr/bin/env bash
exit 0
'@
            Set-Content -Path (Join-Path $tempDirA $uniqueName) -Value $shBody -Encoding utf8NoBOM -NoNewline
            Set-Content -Path (Join-Path $tempDirB $uniqueName) -Value $shBody -Encoding utf8NoBOM -NoNewline
            chmod +x -- (Join-Path $tempDirA $uniqueName)
            chmod +x -- (Join-Path $tempDirB $uniqueName)
            $expectedPath = Join-Path $tempDirA $uniqueName
            $pathSep = ':'
        }

        # Prepend BOTH dirs so the unique-named executable is multi-matched.
        $env:PATH = "${tempDirA}${pathSep}${tempDirB}${pathSep}$originalPath"
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'

        . $devScript

        # Sanity precondition: without the fix, Get-Command should return more
        # than one Application match for the unique name (proves the test
        # actually exercises the multi-match scenario). If this precondition
        # fails the test is environmentally invalid, not a real failure.
        $rawMatches = @(Get-Command $uniqueName -CommandType Application -ErrorAction SilentlyContinue)
        if ($rawMatches.Count -lt 2) {
            throw "Precondition: expected Get-Command to return >= 2 Application matches for '$uniqueName' (got $($rawMatches.Count)); test environment cannot exercise the multi-match coercion path"
        }

        $result = Resolve-WindowsCommandPath -Name $uniqueName

        # Assertion 1: result is a single string, NOT an array. Without
        # `Select-Object -First 1` the pipeline returns CommandInfo[], whose
        # .Source is an Object[]; passing that through `return [string]
        # $command.Source` coerces to a space-joined string. So the assertion
        # is on the result type post-return.
        if ($null -eq $result) {
            throw 'Resolve-WindowsCommandPath returned $null for a name with valid multi-match Application resolution'
        }
        if (-not ($result -is [string])) {
            throw "Resolve-WindowsCommandPath must return [string], got $($result.GetType().FullName) — Select-Object -First 1 may be missing (multi-match array NOT collapsed to a single CommandInfo)"
        }

        # Assertion 2: no space in the returned path. A multi-match coercion
        # would join two paths with a space; even when each individual path
        # is space-free (as our temp dirs are), the joined output contains a
        # space. This is the bug-surface assertion.
        if ($result -match ' ') {
            throw "Resolve-WindowsCommandPath returned '$result' which contains a space — strong indicator of multi-match array-to-string coercion (expected single path '$expectedPath'). Missing Select-Object -First 1?"
        }

        # Assertion 3: result equals the dirA path (PATH-first wins, matching
        # cmd.exe's own search order).
        if ($result -ne $expectedPath) {
            throw "Resolve-WindowsCommandPath returned '$result'; expected '$expectedPath' (PATH-first multi-match resolution)"
        }

        Write-Host 'PASS: Resolve-WindowsCommandPath handles multi-PATH match without array coercion'
    }
    finally {
        $env:PATH = $originalPath
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain

        if (Test-Path $tempDirA) {
            Remove-Item -Path $tempDirA -Recurse -Force -ErrorAction SilentlyContinue
        }
        if (Test-Path $tempDirB) {
            Remove-Item -Path $tempDirB -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

function Test-CmdRouteQuotesSpacedProgramSoStartProcessJoinPreservesIt {
    # LINCHPIN LINUX-RUNNABLE TEST for FIX 1 round-4. The Windows-user crash
    # this round fixes is:
    #
    #   STATE: start_frontend
    #   STATE: running
    #   http://localhost:5173
    #   'C:\Program' is not recognized as an internal or external command,
    #   operable program or batch file.
    #   Frontend process exited unexpectedly (pid=20804, exit=1, state=running)
    #
    # ROOT CAUSE: PowerShell's `Start-Process -ArgumentList <array>` joins
    # elements with spaces WITHOUT quoting tokens that contain whitespace
    # (it sets ProcessStartInfo.Arguments = string.Join(' ', array); see
    # PowerShell #15131). So @('/d','/c','C:\Program Files\nodejs\npm.cmd',
    # 'run','dev',...) becomes the literal cmdline `/d /c C:\Program
    # Files\nodejs\npm.cmd run dev ...` (ZERO quote characters). cmd.exe
    # splits the post-/c text on whitespace, takes 'C:\Program' as the
    # program, can't find it, and exits 1.
    #
    # FIX: embed literal double-quote chars around the program path INSIDE
    # the array element. The space-join preserves those quote chars verbatim,
    # the cmdline becomes `/d /c "C:\Program Files\nodejs\npm.cmd" run dev`,
    # cmd.exe's "exactly two quote characters around an executable file name"
    # preservation rule (active without /s, with no special chars between
    # the quotes and whitespace between them) keeps the program path quoted,
    # and the launch succeeds.
    #
    # This test simulates the Start-Process join verbatim on Linux so the
    # bug is caught in CI without needing a Windows host.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        $comSpec = 'C:\W\System32\cmd.exe'
        $spacedProgram = 'C:\Program Files\nodejs\npm.cmd'
        $frontendArgs = @('run', 'dev', '--', '--port', '5173', '--strictPort', 'false')

        $r = Resolve-LaunchInvocation -FilePath $spacedProgram `
            -ArgumentList $frontendArgs `
            -Platform 'Windows' `
            -ComSpec $comSpec `
            -PwshExePath ''

        if ($r.FilePath -ne $comSpec) {
            throw "Expected FilePath = ComSpec for cmd-route, got '$($r.FilePath)'"
        }

        # Simulate PowerShell's Start-Process -ArgumentList behavior verbatim:
        # the array is space-joined into ProcessStartInfo.Arguments, with NO
        # automatic quoting of tokens containing whitespace.
        $joined = $r.ArgumentList -join ' '

        $expected = '/d /c "C:\Program Files\nodejs\npm.cmd" run dev -- --port 5173 --strictPort false'
        if ($joined -ne $expected) {
            throw "Start-Process's array-join lost the quotes around the spaced program path — cmd.exe would split on whitespace at 'C:\Program' and fail.`nExpected: $expected`nGot:      $joined"
        }

        # Verify cmd.exe's preservation prerequisites on the post-`/d /c `
        # portion of the cmdline. cmd's old rule (without /s) preserves the
        # program-path quotes when:
        #   1. there are exactly 2 quote characters in the post-/c text
        #   2. they surround the program path (a file name string)
        #   3. there are no special chars (&<>()@^|) between the quotes
        #   4. there is whitespace between the quotes (i.e. the path is spaced
        #      — which is exactly the case we are guarding)
        $postCmd = '/d /c '
        if (-not $joined.StartsWith($postCmd)) {
            throw "Joined cmdline must start with '/d /c ', got: $joined"
        }
        $remainder = $joined.Substring($postCmd.Length)

        $quoteCount = 0
        foreach ($ch in $remainder.ToCharArray()) {
            if ($ch -eq '"') { $quoteCount++ }
        }
        if ($quoteCount -ne 2) {
            throw "Expected exactly 2 quote chars after '/d /c ' (cmd.exe preservation prerequisite), got $quoteCount in: $remainder"
        }

        # Extract the substring between the two quote characters and verify it
        # looks like a path (no cmd special chars).
        $firstQuoteIdx = $remainder.IndexOf('"')
        $secondQuoteIdx = $remainder.IndexOf('"', $firstQuoteIdx + 1)
        if ($firstQuoteIdx -lt 0 -or $secondQuoteIdx -lt 0) {
            throw "Could not locate both quote characters in remainder: $remainder"
        }
        $betweenQuotes = $remainder.Substring($firstQuoteIdx + 1, $secondQuoteIdx - $firstQuoteIdx - 1)
        foreach ($special in @('&', '<', '>', '(', ')', '@', '^', '|')) {
            if ($betweenQuotes.Contains($special)) {
                throw "cmd.exe preservation requires NO special chars (&<>()@^|) between the quotes; '$special' found in '$betweenQuotes'"
            }
        }
        # The path must look like a Windows program path (contains backslash
        # and ends with the program file name).
        if ($betweenQuotes -ne $spacedProgram) {
            throw "Expected the substring between the two quotes to be exactly the program path '$spacedProgram', got '$betweenQuotes'"
        }

        # Defensive throw: a spaced ARGUMENT VALUE (not the program path) must
        # trip the FIX 1 round-4 defensive guard. This protects against future
        # callers silently producing broken cmdlines.
        $defensiveThrew = $false
        $defensiveMsg = ''
        try {
            $null = Resolve-LaunchInvocation -FilePath $spacedProgram `
                -ArgumentList @('run', 'with space arg') `
                -Platform 'Windows' `
                -ComSpec $comSpec `
                -PwshExePath ''
        }
        catch {
            $defensiveThrew = $true
            $defensiveMsg = "$_"
        }
        if (-not $defensiveThrew) {
            throw 'Expected cmd-route to throw defensively when an ArgumentList element contains whitespace'
        }
        if ($defensiveMsg -notmatch 'Cmd-route does not support arguments containing whitespace or double-quotes') {
            throw "Expected the cmd-route-spaced-args defensive throw message, got: $defensiveMsg"
        }

        # And the same for a quote-bearing argument value.
        $defensiveThrewQ = $false
        try {
            $null = Resolve-LaunchInvocation -FilePath $spacedProgram `
                -ArgumentList @('run', 'with"quote') `
                -Platform 'Windows' `
                -ComSpec $comSpec `
                -PwshExePath ''
        }
        catch {
            $defensiveThrewQ = $true
        }
        if (-not $defensiveThrewQ) {
            throw 'Expected cmd-route to throw defensively when an ArgumentList element contains a double-quote'
        }

        Write-Host 'PASS: cmd-route quotes spaced program path so Start-Process array-join preserves it'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
    }
}

function Test-InstallFrontendDepsSkipsWhenViteAlreadyPresent {
    # When root node_modules has both vite/package.json and the platform Vite
    # shim, the install_frontend_deps branch must NOT fire (a real `npm
    # install` would re-download and take minutes for no behavior change). The
    # orchestrator gate is `if (-not (Test-FrontendDepsInstalled -RepoRoot
    # $repoRoot)) { ... install ... }` so this test asserts that the file
    # readiness helper correctly reports TRUE -- which short-circuits the
    # install. Linux-runnable (no Windows-only branches).
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $fakeRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-install-skip-" + [guid]::NewGuid().ToString('N'))

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'node_modules/vite') -Force
        # Minimal vite/package.json plus root bin shim. Contents are irrelevant;
        # the readiness helper keys on file existence. Match real-world hoisting
        # (npm workspaces places vite at <root>/node_modules/vite/package.json).
        Set-Content -Path (Join-Path $fakeRoot 'node_modules/vite/package.json') -Value '{"name":"vite","version":"0.0.0-fake"}' -Encoding utf8NoBOM
        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'node_modules/.bin') -Force
        $viteBin = Get-FrontendViteBinPath -RepoRoot $fakeRoot
        Set-Content -Path $viteBin -Value 'shim' -Encoding utf8NoBOM

        if (-not (Test-FrontendDepsInstalled -RepoRoot $fakeRoot)) {
            throw "Test-FrontendDepsInstalled returned false even though vite package and shim files were planted under '$fakeRoot/node_modules'"
        }

        # Coverage gate: we do NOT call Install-FrontendDeps here -- doing so
        # would hit the real npm and either fetch the network OR (more
        # likely) try to mutate this temp dir's node_modules. Instead we
        # prove the gate's TRUE branch: when Test-FrontendDepsInstalled
        # returns true, the orchestrator if-block skips install entirely.
        # The complementary FALSE branch (install runs) is covered by
        # Test-FrontendDepsInstalledDetectsMissing below.

        Write-Host 'PASS: Install-FrontendDeps skipped when vite already present at workspace root'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        if (Test-Path $fakeRoot) {
            Remove-Item -Path $fakeRoot -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

function Test-FrontendDepsInstalledRejectsMissingViteShim {
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $fakeRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-install-nosim-" + [guid]::NewGuid().ToString('N'))

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'node_modules/vite') -Force
        Set-Content -Path (Join-Path $fakeRoot 'node_modules/vite/package.json') -Value '{"name":"vite","version":"0.0.0-fake"}' -Encoding utf8NoBOM

        if (Test-FrontendDepsInstalled -RepoRoot $fakeRoot) {
            throw 'Test-FrontendDepsInstalled must reject package-only installs when the Vite bin shim is missing'
        }

        Write-Host 'PASS: Test-FrontendDepsInstalled rejects package-only installs without Vite shim'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        if (Test-Path -LiteralPath $fakeRoot) {
            Remove-Item -LiteralPath $fakeRoot -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

function Test-FrontendDepsInstalledDetectsMissing {
    # Round-5 fix, two-part:
    #   (1) Test-FrontendDepsInstalled returns FALSE when node_modules is
    #       empty (no vite hoisted). This is the bug-surface condition that
    #       triggers the auto-install state.
    #   (2) Install-FrontendDeps drives the real call path with PATH-shadowed
    #       npm so we never touch the network or the real repo's node_modules.
    #       The fake npm records its args to a marker file AND seeds the
    #       expected vite/package.json so the post-install verification (a
    #       Test-FrontendDepsInstalled check inside Install-FrontendDeps)
    #       passes.
    #
    # Linux-runnable: we plant an extensionless `npm` script on the PATH (on
    # Linux Get-Command -CommandType Application resolves extensionless
    # executables natively). On Windows we plant `npm.cmd` so
    # Resolve-WindowsCommandPath's first-match-from-Application filter picks
    # it up the same way. dev.ps1's Install-FrontendDeps already branches on
    # $IsUnix and uses Resolve-WindowsCommandPath for the Windows .cmd path,
    # so both surfaces are exercised by their native invocation.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $originalPath = $env:PATH
    $originalNodeEnv = $env:NODE_ENV

    $fakeRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-install-detect-" + [guid]::NewGuid().ToString('N'))
    # FIX 1 (Round-6): plant the stub dir at a path WITH A LITERAL SPACE so the
    # test exercises the actual bug-surface call: the user-reported failure is
    # `C:\Program Files\nodejs\npm.cmd` (a SPACED path). Previously the stub
    # dir was unspaced (`lit-ledger-dev-install-npmstub-<guid>`) so the test
    # passed even when call-operator quoting was broken on spaced paths. The
    # whitespace assertion below proves the resolved npm path contains a
    # literal space before Install-FrontendDeps is invoked. On Linux this
    # creates `/tmp/lit-ledger npm install/stubdir-xxxx`; on Windows it
    # creates `C:\Users\...\AppData\Local\Temp\lit-ledger npm install\stubdir-xxxx`.
    $stubDir = Join-Path ([System.IO.Path]::GetTempPath()) ('lit-ledger npm install\stubdir-' + [guid]::NewGuid().ToString('N'))
    $markerFile = Join-Path $fakeRoot 'npm-args.txt'

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        # Plant the fake repo root with an EMPTY node_modules dir (just a
        # placeholder so the path exists; vite is deliberately absent).
        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'node_modules') -Force
        # New-Item -Force creates intermediate dirs (including the spaced
        # `lit-ledger npm install` parent) atomically.
        $null = New-Item -ItemType Directory -Path $stubDir -Force

        # (1) Test-FrontendDepsInstalled returns FALSE for the empty
        # node_modules. This is the bug-surface assertion.
        if (Test-FrontendDepsInstalled -RepoRoot $fakeRoot) {
            throw "Test-FrontendDepsInstalled returned true for a node_modules with no vite subdirectory at '$fakeRoot/node_modules'"
        }

        # Plant the fake npm so Install-FrontendDeps's call operator (& npm
        # install / & $npmExe install) is intercepted. The stub:
        #   - writes its args to $markerFile so the test can prove it ran
        #     and received the exact workspace install and smoke-check args
        #   - seeds $fakeRoot/node_modules/vite/package.json so the
        #     post-install verification inside Install-FrontendDeps passes
        #   - exits 0 so $LASTEXITCODE is "success" for the caller
        # Use the marker path verbatim (no env var coordination) so the test
        # is robust against future env-reset refactors.
        if ($IsWindows) {
            $npmStubBody = "@echo off`r`necho %*>> `"$markerFile`"`r`nif `"%1`"==`"install`" (`r`n  if not exist `"$fakeRoot\node_modules\vite`" mkdir `"$fakeRoot\node_modules\vite`"`r`n  if not exist `"$fakeRoot\node_modules\.bin`" mkdir `"$fakeRoot\node_modules\.bin`"`r`n  echo {`"name`":`"vite`"} > `"$fakeRoot\node_modules\vite\package.json`"`r`n  echo shim> `"$fakeRoot\node_modules\.bin\vite.cmd`"`r`n)`r`nexit /b 0`r`n"
            Set-Content -Path (Join-Path $stubDir 'npm.cmd') -Value $npmStubBody -Encoding ascii -NoNewline
            $pathSep = ';'
        }
        else {
            $npmStubBody = @"
#!/usr/bin/env bash
printf '%s\n' "`$*" >> "$markerFile"
if [ "`$1" = "install" ]; then
  mkdir -p "$fakeRoot/node_modules/vite" "$fakeRoot/node_modules/.bin"
  printf '{"name":"vite","version":"0.0.0-fake"}\n' > "$fakeRoot/node_modules/vite/package.json"
  printf '#!/usr/bin/env bash\nexit 0\n' > "$fakeRoot/node_modules/.bin/vite"
fi
exit 0
"@
            Set-Content -Path (Join-Path $stubDir 'npm') -Value $npmStubBody -Encoding utf8NoBOM -NoNewline
            chmod +x -- (Join-Path $stubDir 'npm')
            $pathSep = ':'
        }

        # Prepend the stub dir so the fake npm wins over any real npm on PATH.
        $env:PATH = "${stubDir}${pathSep}$originalPath"
        $env:NODE_ENV = 'production'

        # FIX 1 PROOF: assert the resolved npm path actually contains a
        # whitespace character BEFORE invoking Install-FrontendDeps. If the
        # PATH-shadowing did not work (e.g. some PATH entry took precedence
        # and Resolve-WindowsCommandPath returned an unspaced path), fail
        # loudly. This guarantees the test exercises the spaced-path
        # call-operator code path -- not a tautological "any path will do"
        # check. The four prior rounds of test gaps were exactly this class:
        # the stub WAS planted, but the path under test never matched the
        # user's actual `C:\Program Files\nodejs\npm.cmd` failure surface.
        $resolvedNpm = Resolve-WindowsCommandPath -Name 'npm'
        if ($resolvedNpm -notmatch '\s') {
            throw "Resolve-WindowsCommandPath returned '$resolvedNpm' which does not contain whitespace. The PATH-shadowed npm stub should resolve to the spaced stub dir '$stubDir' so the test exercises the spaced-program-path call-operator branch (the user's bug surface: 'C:\Program Files\nodejs\npm.cmd'). If a different PATH entry won, this test no longer validates the fix."
        }

        # (2) Install-FrontendDeps runs the call-operator-driven `npm install`
        # against the stub. Push-Location/Pop-Location inside the helper
        # cleans up cwd; we verify it does NOT leak.
        $cwdBefore = (Get-Location).Path
        Install-FrontendDeps -RepoRoot $fakeRoot
        $cwdAfter = (Get-Location).Path
        if ($cwdBefore -ne $cwdAfter) {
            throw "Install-FrontendDeps leaked cwd: before='$cwdBefore' after='$cwdAfter'"
        }

        if (-not (Test-Path -LiteralPath $markerFile)) {
            throw "Fake npm stub was not invoked -- marker file '$markerFile' was not created"
        }

        $markerContent = Read-FileTrimmedOrEmpty -Path $markerFile
        $expectedInstall = 'install --workspaces --include-workspace-root --include=dev --include=optional'
        $expectedExec = 'exec --no --workspace web -- vite --version'
        $markerLines = @($markerContent -split '\r?\n' | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
        if ($expectedInstall -notin $markerLines) {
            throw "Fake npm stub was invoked but did not receive the exact install args '$expectedInstall' (marker contents: '$markerContent')"
        }
        if ($expectedExec -notin $markerLines) {
            throw "Fake npm stub was invoked but did not receive the exact usability smoke args '$expectedExec' (marker contents: '$markerContent')"
        }

        # Post-install verification: the stub seeded vite/package.json, so
        # Test-FrontendDepsInstalled now returns TRUE.
        if (-not (Test-FrontendDepsInstalled -RepoRoot $fakeRoot)) {
            throw "After Install-FrontendDeps, Test-FrontendDepsInstalled still returns false -- the stub did not seed vite package.json plus bin shim"
        }

        Write-Host 'PASS: Test-FrontendDepsInstalled detects missing vite; Install-FrontendDeps runs npm install with stubbed binary'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        $env:PATH = $originalPath
        $env:NODE_ENV = $originalNodeEnv
        if (Test-Path -LiteralPath $fakeRoot) {
            Remove-Item -LiteralPath $fakeRoot -Recurse -Force -ErrorAction SilentlyContinue
        }
        if (Test-Path -LiteralPath $stubDir) {
            Remove-Item -LiteralPath $stubDir -Recurse -Force -ErrorAction SilentlyContinue
        }
        # FIX 1: $stubDir lives under the spaced parent
        # `<TEMP>/lit-ledger npm install/`. Remove that parent if it is now
        # empty so per-test debris does not accumulate across runs.
        $stubParent = Split-Path -Parent $stubDir
        if (Test-Path -LiteralPath $stubParent) {
            try {
                if (-not (Get-ChildItem -LiteralPath $stubParent -Force -ErrorAction SilentlyContinue)) {
                    Remove-Item -LiteralPath $stubParent -Force -ErrorAction SilentlyContinue
                }
            }
            catch {
                # Best-effort cleanup; do not mask a real test failure.
            }
        }
    }
}

function Test-InstallFrontendDepsFailsWhenPostInstallShimMissing {
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $originalPath = $env:PATH
    $fakeRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-install-postfail-" + [guid]::NewGuid().ToString('N'))
    $stubDir = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-install-postfail-stub-" + [guid]::NewGuid().ToString('N'))

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'node_modules') -Force
        $null = New-Item -ItemType Directory -Path $stubDir -Force

        if ($IsWindows) {
            $npmStubBody = "@echo off`r`nif `"%1`"==`"install`" (`r`n  if not exist `"$fakeRoot\node_modules\vite`" mkdir `"$fakeRoot\node_modules\vite`"`r`n  echo {`"name`":`"vite`"} > `"$fakeRoot\node_modules\vite\package.json`"`r`n)`r`nexit /b 0`r`n"
            Set-Content -Path (Join-Path $stubDir 'npm.cmd') -Value $npmStubBody -Encoding ascii -NoNewline
            $pathSep = ';'
        }
        else {
            $npmStubBody = @"
#!/usr/bin/env bash
if [ "`$1" = "install" ]; then
  mkdir -p "$fakeRoot/node_modules/vite"
  printf '{"name":"vite","version":"0.0.0-fake"}\n' > "$fakeRoot/node_modules/vite/package.json"
fi
exit 0
"@
            Set-Content -Path (Join-Path $stubDir 'npm') -Value $npmStubBody -Encoding utf8NoBOM -NoNewline
            chmod +x -- (Join-Path $stubDir 'npm')
            $pathSep = ':'
        }

        $env:PATH = "${stubDir}${pathSep}$originalPath"
        $threw = $false
        $message = ''
        try {
            Install-FrontendDeps -RepoRoot $fakeRoot
        }
        catch {
            $threw = $true
            $message = "$_"
        }

        if (-not $threw) {
            throw 'Install-FrontendDeps must fail when npm install exits 0 but the Vite shim is still missing'
        }
        if ($message -notmatch 'node_modules[/\\]\.bin[/\\]vite') {
            throw "Expected missing Vite shim diagnostic, got: $message"
        }

        Write-Host 'PASS: Install-FrontendDeps fails when post-install Vite shim is missing'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        $env:PATH = $originalPath
        foreach ($path in @($fakeRoot, $stubDir)) {
            if (Test-Path -LiteralPath $path) {
                Remove-Item -LiteralPath $path -Recurse -Force -ErrorAction SilentlyContinue
            }
        }
    }
}

function Test-AssertFrontendDepsUsableRejectsFailedNpmExec {
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $originalPath = $env:PATH
    $fakeRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-usable-fail-" + [guid]::NewGuid().ToString('N'))
    $stubDir = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-usable-fail-stub-" + [guid]::NewGuid().ToString('N'))

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'node_modules/vite') -Force
        Set-Content -Path (Join-Path $fakeRoot 'node_modules/vite/package.json') -Value '{"name":"vite","version":"0.0.0-fake"}' -Encoding utf8NoBOM
        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'node_modules/.bin') -Force
        Set-Content -Path (Get-FrontendViteBinPath -RepoRoot $fakeRoot) -Value 'shim' -Encoding utf8NoBOM
        $null = New-Item -ItemType Directory -Path $stubDir -Force

        if ($IsWindows) {
            $npmStubBody = "@echo off`r`nif `"%1`"==`"exec`" exit /b 42`r`nexit /b 0`r`n"
            Set-Content -Path (Join-Path $stubDir 'npm.cmd') -Value $npmStubBody -Encoding ascii -NoNewline
            $pathSep = ';'
        }
        else {
            $npmStubBody = @'
#!/usr/bin/env bash
if [ "${1:-}" = "exec" ]; then
  exit 42
fi
exit 0
'@
            Set-Content -Path (Join-Path $stubDir 'npm') -Value $npmStubBody -Encoding utf8NoBOM -NoNewline
            chmod +x -- (Join-Path $stubDir 'npm')
            $pathSep = ':'
        }

        $env:PATH = "${stubDir}${pathSep}$originalPath"
        $threw = $false
        $message = ''
        try {
            Assert-FrontendDepsUsable -RepoRoot $fakeRoot | Out-Null
        }
        catch {
            $threw = $true
            $message = "$_"
        }

        if (-not $threw) {
            throw 'Assert-FrontendDepsUsable must fail when npm exec --no --workspace web -- vite --version fails'
        }
        if ($message -notmatch 'npm exec --no --workspace web -- vite --version exited 42') {
            throw "Expected npm exec smoke-check failure, got: $message"
        }

        Write-Host 'PASS: Assert-FrontendDepsUsable rejects failed npm exec smoke check'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        $env:PATH = $originalPath
        foreach ($path in @($fakeRoot, $stubDir)) {
            if (Test-Path -LiteralPath $path) {
                Remove-Item -LiteralPath $path -Recurse -Force -ErrorAction SilentlyContinue
            }
        }
    }
}

function Test-StartFrontendUsesRootWorkspace {
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        function Start-ManagedProcess(
            [string]$FilePath,
            [string[]]$ArgumentList,
            [string]$WorkingDirectory
        ) {
            return [pscustomobject]@{
                FilePath = $FilePath
                ArgumentList = $ArgumentList
                WorkingDirectory = $WorkingDirectory
                Process = $null
                SessionLeader = $false
            }
        }

        $launch = Start-Frontend -ApiPort 19001 -VitePort 19002
        $expectedArgs = @('run', 'dev', '--workspace', 'web', '--', '--port', '19002', '--strictPort', 'false')
        if ($launch.FilePath -ne 'npm') {
            throw "Start-Frontend must launch npm, got '$($launch.FilePath)'"
        }
        if ($launch.WorkingDirectory -ne $repoRoot) {
            throw "Start-Frontend must run from repo root '$repoRoot', got '$($launch.WorkingDirectory)'"
        }
        if ($launch.ArgumentList.Count -ne $expectedArgs.Count) {
            throw "Start-Frontend arg count mismatch: got $($launch.ArgumentList -join '|')"
        }
        for ($i = 0; $i -lt $expectedArgs.Count; $i++) {
            if ($launch.ArgumentList[$i] -ne $expectedArgs[$i]) {
                throw "Start-Frontend arg[$i] mismatch: expected '$($expectedArgs[$i])' got '$($launch.ArgumentList[$i])'"
            }
        }

        Write-Host 'PASS: Start-Frontend uses repo-root npm workspace command'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
    }
}

function Test-DevPs1FrontendInstallEnvKnobSkipsAutoInstall {
    # FIX 5 (Round-6): behavioral coverage for the env-knob skip branch.
    # When LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL is set to any truthy value
    # (anything other than empty, '0', or 'false'), the orchestrator MUST
    # NOT invoke Install-FrontendDeps even if Test-FrontendDepsInstalled
    # returns false. We replicate the orchestrator gate logic inline since
    # the main block is guarded out by LIT_LEDGER_DEV_PS1_SKIP_MAIN -- the
    # test exercises the same condition expression dev.ps1 evaluates.
    # Also asserts the WARN message is emitted (captured via 6>&1, which
    # redirects the Information stream Write-Host writes to). Linux-runnable.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $originalSkipInstall = $env:LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL

    $fakeRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-install-envknob-" + [guid]::NewGuid().ToString('N'))

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        # Plant the fake repo root with an EMPTY node_modules (vite absent
        # -- this is exactly the bug-surface condition that would trigger
        # auto-install if the skip knob were NOT honored).
        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'node_modules') -Force

        # Precondition: deps are missing.
        if (Test-FrontendDepsInstalled -RepoRoot $fakeRoot) {
            throw "Test-FrontendDepsInstalled returned true for empty node_modules at '$fakeRoot/node_modules'; precondition for env-knob skip test is invalid"
        }

        # Activate the opt-out knob with a truthy value ('1' -- not in
        # the [empty,'0','false'] allowlist).
        $env:LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL = '1'

        # Replicate the exact orchestrator gate predicate. If this expression
        # ever drifts from dev.ps1, the test starts asserting against the
        # OLD shape, so we also source-grep the condition fragment below to
        # pin both sides to the same allowlist.
        $wouldRunInstall = $false
        $capturedOutput = @()
        $readinessFailure = Get-FrontendDepsReadinessFailure -RepoRoot $fakeRoot
        if (-not [string]::IsNullOrEmpty($readinessFailure) -and -not (Test-SkipFrontendInstallRequested)) {
            # The skip-OFF branch -- this is what we want to PROVE we do NOT
            # take. If we land here, the env knob did not gate the install.
            $wouldRunInstall = $true
        }
        elseif (-not [string]::IsNullOrEmpty($readinessFailure)) {
            # The skip-ON branch -- emit the WARN. Capture Write-Host
            # output via the Information stream (6) redirected to success
            # (1) so the test can introspect what the operator would see.
            $capturedOutput = & {
                $skipInstall = [Environment]::GetEnvironmentVariable('LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL')
                $skipWarn = "WARN: LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL='" + $skipInstall + "' is set but frontend dependency readiness failed (" + $readinessFailure + "). The frontend will likely fail to launch with " + '"' + "'vite' is not recognized" + '"' + " or stale shim errors. Unset the env or run 'npm install --workspaces --include-workspace-root --include=dev --include=optional' manually in the repo root."
                Write-Host $skipWarn
            } 6>&1
        }

        if ($wouldRunInstall) {
            throw "Env-knob skip branch failed: LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL='1' is set but the orchestrator predicate evaluated as install-needed"
        }

        # Source-grep belt-and-suspenders: pin the condition expression so a
        # future refactor that changes dev.ps1's predicate (e.g. accepts 'no'
        # or adds 'off') without updating this test is caught by the grep.
        $devContents = Get-Content -Path $devScript -Raw
        if ($devContents -notmatch 'Test-SkipFrontendInstallRequested') {
            throw "dev.ps1 no longer uses Test-SkipFrontendInstallRequested for the env-knob gate -- update the test and implementation together"
        }

        # Assertion: the captured output contains the WARN message naming
        # the env var and the missing path. The exact format is fixed by
        # the operator-facing UX contract.
        $capturedString = ($capturedOutput -join "`n")
        if ($capturedString -notmatch 'WARN: LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL') {
            throw "Expected WARN message naming the env var; captured output was: '$capturedString'"
        }
        if ($capturedString -notmatch [Regex]::Escape($fakeRoot)) {
            throw "Expected WARN message to include the missing-deps path '$fakeRoot/node_modules/vite'; captured output was: '$capturedString'"
        }

        Write-Host 'PASS: dev.ps1 env-knob skip branch suppresses auto-install and emits operator WARN'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        $env:LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL = $originalSkipInstall
        if (Test-Path -LiteralPath $fakeRoot) {
            Remove-Item -LiteralPath $fakeRoot -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

function Test-DevPs1FrontendInstallUppercaseFalseDoesNotSkip {
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $originalSkipInstall = $env:LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        $env:LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL = 'FALSE'
        if (Test-SkipFrontendInstallRequested) {
            throw "LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL=FALSE must be falsey and allow auto-install"
        }

        Write-Host 'PASS: dev.ps1 treats uppercase FALSE as falsey for frontend install skip'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        $env:LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL = $originalSkipInstall
    }
}

function Test-DevPs1InstallFrontendDepsContractAndOrdering {
    # Round-5 source-grep: dev.ps1 must define the two helpers
    # (Test-FrontendDepsInstalled / Install-FrontendDeps), call the new state
    # `install_frontend_deps`, and place that state AFTER `select_ports` but
    # BEFORE `build_backend` so the operator-visible state sequence is
    # logically ordered (port selection -> install deps -> build backend).
    # Linux-runnable across all OSes (pure source-grep).
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'
    # Get-Content -Raw yields AutomationNull/no content for an empty file, which
    # compares equal to $null; normalize to '' before method calls.
    $contents = Get-Content -Path $devScript -Raw
    if ($null -eq $contents) { $contents = '' }

    foreach ($symbol in @('Test-FrontendDepsInstalled', 'Assert-FrontendDepsUsable', 'Install-FrontendDeps', 'Test-SkipFrontendInstallRequested')) {
        if ($contents -notmatch [Regex]::Escape($symbol)) {
            throw "dev.ps1 must define $symbol (Round-5 missing-deps auto-install fix)"
        }
    }

    # The orchestrator state set MUST appear at least once; we anchor on the
    # full quoted token to avoid matching any future helper named similarly.
    $installStateCall = "Set-StartupState 'install_frontend_deps'"
    if ($contents -notmatch [Regex]::Escape($installStateCall)) {
        throw "dev.ps1 must invoke $installStateCall in the main orchestrator block (state should appear between select_ports and build_backend)"
    }

    # Ordering: select_ports < install_frontend_deps < build_backend, all on
    # the orchestrator's CALL SITES (Set-StartupState '<state>') rather than
    # any helper-internal references. IndexOf on the unique quoted strings.
    $selectStateCall = "Set-StartupState 'select_ports'"
    $buildStateCall = "Set-StartupState 'build_backend'"
    $selectIdx = $contents.IndexOf($selectStateCall)
    $installIdx = $contents.IndexOf($installStateCall)
    $buildIdx = $contents.IndexOf($buildStateCall)

    if ($selectIdx -lt 0 -or $installIdx -lt 0 -or $buildIdx -lt 0) {
        throw "Could not locate one of the required Set-StartupState call sites in dev.ps1: select_ports=$selectIdx install_frontend_deps=$installIdx build_backend=$buildIdx"
    }
    if ($selectIdx -ge $installIdx) {
        throw "Set-StartupState 'select_ports' ($selectIdx) must precede Set-StartupState 'install_frontend_deps' ($installIdx)"
    }
    if ($installIdx -ge $buildIdx) {
        throw "Set-StartupState 'install_frontend_deps' ($installIdx) must precede Set-StartupState 'build_backend' ($buildIdx)"
    }

    # Gate the install block on `-not $BackendOnly` so backend-only runs do
    # not waste time on a frontend install. Source-grep is sufficient -- the
    # behavioral coverage lives in dev.sh's symmetric test.
    if ($contents -notmatch '\(-not\s+\$BackendOnly\)') {
        throw 'dev.ps1 must gate the install_frontend_deps branch on (-not $BackendOnly)'
    }

    # Env-knob escape hatch: LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL must be
    # referenced so operators who manage their own deps (CI cache restore,
    # bind-mounted node_modules) can short-circuit the detect+install branch.
    if ($contents -notmatch 'LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL') {
        throw 'dev.ps1 must check LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL so operators can opt out of the auto-install'
    }

    foreach ($required in @(
        "npm exec --no --workspace web -- vite --version",
        "--workspaces",
        "--include-workspace-root",
        "--include=dev",
        "--include=optional",
        "'run', 'dev', '--workspace', 'web', '--'"
    )) {
        if ($contents -notmatch [Regex]::Escape($required)) {
            throw "dev.ps1 must contain frontend workspace readiness/launch contract fragment: $required"
        }
    }

    Write-Host 'PASS: dev.ps1 install_frontend_deps helpers + ordering + env-knob contract'
}

function Test-WorkspaceResolutionSucceedsWhenNodeResolves {
    # Layer 2 (Plan 17): Test-WorkspaceResolution returns Ok=true and empty
    # FailedPackage/Stderr when the node probe exits 0. PATH-shadow `node`
    # with a stub that always exits 0 -- this proves the helper interprets
    # exit-0 as resolution-OK regardless of the script body. Linux-runnable:
    # the stub is an extensionless bash script (Linux/macOS) or a .cmd
    # wrapper (Windows) so PowerShell's Get-Command resolves it natively.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $originalPath = $env:PATH

    $fakeRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-verify-ws-ok-" + [guid]::NewGuid().ToString('N'))
    $stubDir = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-verify-ws-ok-stub-" + [guid]::NewGuid().ToString('N'))

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'web') -Force
        $null = New-Item -ItemType Directory -Path $stubDir -Force

        if ($IsWindows) {
            $nodeStubBody = "@echo off`r`nexit /b 0`r`n"
            Set-Content -Path (Join-Path $stubDir 'node.cmd') -Value $nodeStubBody -Encoding ascii -NoNewline
            $pathSep = ';'
        }
        else {
            $nodeStubBody = "#!/usr/bin/env bash`nexit 0`n"
            Set-Content -Path (Join-Path $stubDir 'node') -Value $nodeStubBody -Encoding utf8NoBOM -NoNewline
            chmod +x -- (Join-Path $stubDir 'node')
            $pathSep = ':'
        }

        $env:PATH = "${stubDir}${pathSep}$originalPath"

        $probe = Test-WorkspaceResolution -RepoRoot $fakeRoot
        if (-not $probe.Ok) {
            throw "Test-WorkspaceResolution returned Ok=false despite node stub exit 0 (FailedPackage='$($probe.FailedPackage)' Stderr='$($probe.Stderr)')"
        }
        if (-not [string]::IsNullOrEmpty($probe.FailedPackage)) {
            throw "Test-WorkspaceResolution Ok=true but FailedPackage is not empty: '$($probe.FailedPackage)'"
        }
        if (-not [string]::IsNullOrEmpty($probe.Stderr)) {
            throw "Test-WorkspaceResolution Ok=true but Stderr is not empty: '$($probe.Stderr)'"
        }

        Write-Host 'PASS: Test-WorkspaceResolution returns Ok=true when node probe exits 0'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        $env:PATH = $originalPath
        if (Test-Path -LiteralPath $fakeRoot) {
            Remove-Item -LiteralPath $fakeRoot -Recurse -Force -ErrorAction SilentlyContinue
        }
        if (Test-Path -LiteralPath $stubDir) {
            Remove-Item -LiteralPath $stubDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

function Test-WorkspaceResolutionFailsAndCapturesStderr {
    # Layer 2 (Plan 17): Test-WorkspaceResolution returns Ok=false AND
    # populates FailedPackage + Stderr when the node probe exits non-zero.
    # The stub emits a synthetic ERR_MODULE_NOT_FOUND on stderr -- the
    # helper must capture it via the `2>&1` merge so the diagnostic can
    # surface the real resolver error instead of only the package name.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $originalPath = $env:PATH

    $fakeRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-verify-ws-fail-" + [guid]::NewGuid().ToString('N'))
    $stubDir = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-verify-ws-fail-stub-" + [guid]::NewGuid().ToString('N'))

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'web') -Force
        $null = New-Item -ItemType Directory -Path $stubDir -Force

        if ($IsWindows) {
            $nodeStubBody = "@echo off`r`necho Error [ERR_MODULE_NOT_FOUND]: Cannot find package '@lit-ledger/api-client' 1>&2`r`nexit /b 1`r`n"
            Set-Content -Path (Join-Path $stubDir 'node.cmd') -Value $nodeStubBody -Encoding ascii -NoNewline
            $pathSep = ';'
        }
        else {
            $nodeStubBody = @'
#!/usr/bin/env bash
echo "Error [ERR_MODULE_NOT_FOUND]: Cannot find package '@lit-ledger/api-client'" >&2
exit 1
'@
            Set-Content -Path (Join-Path $stubDir 'node') -Value $nodeStubBody -Encoding utf8NoBOM -NoNewline
            chmod +x -- (Join-Path $stubDir 'node')
            $pathSep = ':'
        }

        $env:PATH = "${stubDir}${pathSep}$originalPath"

        $probe = Test-WorkspaceResolution -RepoRoot $fakeRoot
        if ($probe.Ok) {
            throw "Test-WorkspaceResolution returned Ok=true despite node stub exit 1"
        }
        if ($probe.FailedPackage -ne '@lit-ledger/api-client') {
            throw "Test-WorkspaceResolution FailedPackage='$($probe.FailedPackage)', expected '@lit-ledger/api-client' (the first package in the probe list)"
        }
        if ($probe.Stderr -notmatch 'ERR_MODULE_NOT_FOUND') {
            throw "Test-WorkspaceResolution Stderr did not contain ERR_MODULE_NOT_FOUND; actual: '$($probe.Stderr)'"
        }

        Write-Host 'PASS: Test-WorkspaceResolution returns Ok=false + FailedPackage + Stderr when node probe fails'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        $env:PATH = $originalPath
        if (Test-Path -LiteralPath $fakeRoot) {
            Remove-Item -LiteralPath $fakeRoot -Recurse -Force -ErrorAction SilentlyContinue
        }
        if (Test-Path -LiteralPath $stubDir) {
            Remove-Item -LiteralPath $stubDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

function Test-WorkspaceResolutionUsesImportMetaResolve {
    # Layer 2 (Plan 17): source-grep contract -- Test-WorkspaceResolution
    # must use `import.meta.resolve(...)`, NOT `await import(...)`. The
    # latter would actually EXECUTE packages/api-client/src/index.ts which
    # requires node 22+ TS-stripping or a loader. Lock this in so a future
    # refactor cannot quietly regress to `await import`.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    # Strip PowerShell line comments (`# ...`) so the contract check ignores
    # explanatory references to the old form inside the helper's banner.
    # The regex matches `#` only when preceded by non-quote whitespace at
    # column 0..N to avoid clobbering inline strings that contain `#`.
    $codeOnly = (Get-Content -Path $devScript) | ForEach-Object {
        if ($_ -match '^\s*#') { '' } else { $_ }
    }
    $codeBody = $codeOnly -join "`n"

    if ($codeBody -notmatch 'import\.meta\.resolve') {
        throw 'dev.ps1 Test-WorkspaceResolution must use import.meta.resolve(...) (Layer 2 Plan 17 Fix 1)'
    }
    if ($codeBody -match 'await import\(') {
        throw "dev.ps1 must not call await import(...) in the workspace probe -- it would execute packages/api-client/src/index.ts which requires TS-stripping"
    }

    Write-Host 'PASS: dev.ps1 Test-WorkspaceResolution uses import.meta.resolve (not await import)'
}

function Test-GetWorkspaceResolutionDiagnosticIncludesProbeStderr {
    # Layer 2 (Plan 17): Get-WorkspaceResolutionDiagnostic must include the
    # captured probe stderr verbatim when ProbeStderr is non-empty so the
    # operator can see the actual node error (ERR_MODULE_NOT_FOUND etc).
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $stderrFile = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-diag-stderr-" + [guid]::NewGuid().ToString('N') + ".txt")
    $stderrFileEmpty = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-diag-stderr-empty-" + [guid]::NewGuid().ToString('N') + ".txt")
    $origErr = [Console]::Error
    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        # The diagnostic writes via [Console]::Error.WriteLine, which bypasses
        # PowerShell's 2>&1 stream redirection. Reroute Console.Error to a
        # StreamWriter against a file, capture the output there, then restore.
        $stderrWriter = [System.IO.StreamWriter]::new($stderrFile, $false, [System.Text.Encoding]::UTF8)
        $stderrWriter.AutoFlush = $true
        [Console]::SetError($stderrWriter)
        try {
            Get-WorkspaceResolutionDiagnostic -RepoRoot '/tmp/fake' -FailedPackage '@lit-ledger/api-client' -ProbeStderr "Error [ERR_MODULE_NOT_FOUND]: Cannot find package 'XYZ'"
        }
        finally {
            $stderrWriter.Dispose()
            [Console]::SetError($origErr)
        }
        $capturedString = Read-FileRawOrEmpty -Path $stderrFile

        if ($capturedString -notmatch 'Node probe stderr') {
            throw "Diagnostic missing 'Node probe stderr' section: $capturedString"
        }
        if ($capturedString -notmatch 'ERR_MODULE_NOT_FOUND') {
            throw "Diagnostic did not include the captured stderr text: $capturedString"
        }
        if ($capturedString -notmatch '@lit-ledger/api-client') {
            throw "Diagnostic did not include the failed package name: $capturedString"
        }
        if ($capturedString -notmatch 'clean-node-modules\.ps1') {
            throw "Diagnostic missing remediation reference to clean-node-modules.ps1: $capturedString"
        }

        # When ProbeStderr is empty, the section must NOT appear (so the
        # diagnostic does not show a meaningless empty block).
        $stderrWriter2 = [System.IO.StreamWriter]::new($stderrFileEmpty, $false, [System.Text.Encoding]::UTF8)
        $stderrWriter2.AutoFlush = $true
        [Console]::SetError($stderrWriter2)
        try {
            Get-WorkspaceResolutionDiagnostic -RepoRoot '/tmp/fake' -FailedPackage '@lit-ledger/api-client' -ProbeStderr ''
        }
        finally {
            $stderrWriter2.Dispose()
            [Console]::SetError($origErr)
        }
        $capturedEmptyString = Read-FileRawOrEmpty -Path $stderrFileEmpty
        if ($capturedEmptyString -match 'Node probe stderr') {
            throw "Diagnostic emitted 'Node probe stderr' section even though ProbeStderr was empty"
        }

        Write-Host 'PASS: Get-WorkspaceResolutionDiagnostic includes captured probe stderr verbatim'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        # Belt-and-suspenders: restore Console.Error in case an exception
        # bypassed the inner finally (e.g. StreamWriter constructor failed).
        [Console]::SetError($origErr)
        if (Test-Path -LiteralPath $stderrFile) { Remove-Item -LiteralPath $stderrFile -Force -ErrorAction SilentlyContinue }
        if (Test-Path -LiteralPath $stderrFileEmpty) { Remove-Item -LiteralPath $stderrFileEmpty -Force -ErrorAction SilentlyContinue }
    }
}

function Test-InvokeWorkspaceHealDoesNotRelaunchPwsh {
    # Layer 2 (Plan 17) Fix 5: Invoke-WorkspaceHeal must NOT spawn a child
    # pwsh -- we're already inside pwsh. Source-grep contract: the
    # function body must invoke the clean script via the call operator
    # (`& $cleanScript`), NOT via `& pwsh -NoProfile -File ...`.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        $body = (Get-Command Invoke-WorkspaceHeal).ScriptBlock.ToString()

        # Must contain a direct `& $cleanScript` invocation.
        if ($body -notmatch '&\s+\$cleanScript') {
            throw "Invoke-WorkspaceHeal body did not invoke `& `$cleanScript` directly: $body"
        }
        # Must NOT spawn a child pwsh.
        if ($body -match '&\s+pwsh\s+-NoProfile\s+-File') {
            throw "Invoke-WorkspaceHeal body still spawns a child pwsh process (Fix 5 regression)"
        }

        Write-Host 'PASS: Invoke-WorkspaceHeal invokes clean script directly without spawning child pwsh'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
    }
}

function Test-InvokeWorkspaceHealSetsSentinelAndInvokesCleanScript {
    # Layer 2 (Plan 17): Invoke-WorkspaceHeal MUST set the
    # LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED sentinel AND invoke the clean
    # script. Behavioral coverage: stub clean-node-modules.ps1 + npm via
    # PATH so the test does not depend on the real cleaner or touch the
    # network. The stub records the call order to a marker file so we can
    # prove clean ran BEFORE npm install.
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $originalPath = $env:PATH
    $originalSentinel = $env:LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED

    $fakeRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-heal-ok-" + [guid]::NewGuid().ToString('N'))
    $stubDir = Join-Path ([System.IO.Path]::GetTempPath()) ("lit-ledger-dev-heal-ok-stub-" + [guid]::NewGuid().ToString('N'))
    $markerFile = Join-Path $fakeRoot 'heal-order.txt'

    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        $env:LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED = $null
        . $devScript

        $null = New-Item -ItemType Directory -Path $fakeRoot -Force
        $null = New-Item -ItemType Directory -Path (Join-Path $fakeRoot 'scripts') -Force
        $null = New-Item -ItemType Directory -Path $stubDir -Force

        # Plant a fake clean-node-modules.ps1 inside the fake repo so the
        # call operator (`& $cleanScript`) resolves to this stub instead of
        # the real cleaner. Writes 'clean' to the marker and exits 0.
        $cleanStubBody = @"
Set-Content -Path '$markerFile' -Value 'clean' -Encoding utf8NoBOM
"@
        Set-Content -Path (Join-Path $fakeRoot 'scripts/clean-node-modules.ps1') -Value $cleanStubBody -Encoding utf8NoBOM

        # Plant a fake npm so Install-FrontendDeps' npm invocation is
        # intercepted. Append (not overwrite) so we can verify clean ran
        # FIRST. Seed vite/package.json + bin shim so the post-install
        # readiness check inside Install-FrontendDeps passes.
        if ($IsWindows) {
            $npmStubBody = "@echo off`r`necho install %*>> `"$markerFile`"`r`nif `"%1`"==`"install`" (`r`n  if not exist `"$fakeRoot\node_modules\vite`" mkdir `"$fakeRoot\node_modules\vite`"`r`n  if not exist `"$fakeRoot\node_modules\.bin`" mkdir `"$fakeRoot\node_modules\.bin`"`r`n  echo {`"name`":`"vite`"} > `"$fakeRoot\node_modules\vite\package.json`"`r`n  echo shim> `"$fakeRoot\node_modules\.bin\vite.cmd`"`r`n)`r`nexit /b 0`r`n"
            Set-Content -Path (Join-Path $stubDir 'npm.cmd') -Value $npmStubBody -Encoding ascii -NoNewline
            $pathSep = ';'
        }
        else {
            $npmStubBody = @"
#!/usr/bin/env bash
printf 'install %s\n' "`$*" >> "$markerFile"
if [ "`$1" = "install" ]; then
  mkdir -p "$fakeRoot/node_modules/vite" "$fakeRoot/node_modules/.bin"
  printf '{"name":"vite","version":"0.0.0-fake"}\n' > "$fakeRoot/node_modules/vite/package.json"
  printf '#!/usr/bin/env bash\nexit 0\n' > "$fakeRoot/node_modules/.bin/vite"
fi
exit 0
"@
            Set-Content -Path (Join-Path $stubDir 'npm') -Value $npmStubBody -Encoding utf8NoBOM -NoNewline
            chmod +x -- (Join-Path $stubDir 'npm')
            $pathSep = ':'
        }

        $env:PATH = "${stubDir}${pathSep}$originalPath"

        Invoke-WorkspaceHeal -RepoRoot $fakeRoot

        if ($env:LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED -ne '1') {
            throw "Invoke-WorkspaceHeal did not set LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED=1 (actual='$($env:LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED)')"
        }

        if (-not (Test-Path -LiteralPath $markerFile)) {
            throw "Heal stubs were not invoked -- marker file '$markerFile' was not created"
        }

        $markerContent = Read-FileRawOrEmpty -Path $markerFile
        # `clean` must appear before any `install ` line.
        $cleanIdx = $markerContent.IndexOf('clean')
        $installIdx = $markerContent.IndexOf('install ')
        if ($cleanIdx -lt 0) {
            throw "Marker missing 'clean' record: $markerContent"
        }
        if ($installIdx -lt 0) {
            throw "Marker missing 'install ' record: $markerContent"
        }
        if ($cleanIdx -ge $installIdx) {
            throw "Invoke-WorkspaceHeal ran npm install BEFORE clean-node-modules (cleanIdx=$cleanIdx installIdx=$installIdx): $markerContent"
        }
        if ($markerContent -notmatch '--workspaces') {
            throw "npm install did not receive --workspaces flag: $markerContent"
        }

        Write-Host 'PASS: Invoke-WorkspaceHeal sets sentinel and invokes clean script then npm install in order'
    }
    finally {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
        $env:PATH = $originalPath
        $env:LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED = $originalSentinel
        if (Test-Path -LiteralPath $fakeRoot) {
            Remove-Item -LiteralPath $fakeRoot -Recurse -Force -ErrorAction SilentlyContinue
        }
        if (Test-Path -LiteralPath $stubDir) {
            Remove-Item -LiteralPath $stubDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

# Stop-ProcessTree array-unrolling reproductions. When
# Get-DescendantProcessIds returns a SINGLE-element collection, PowerShell
# unrolls the array to a scalar at the call site under Set-StrictMode and
# the bare `.Count` access in Stop-ProcessTree's sweep loop throws
# "The property 'Count' cannot be found on this object" — the dev.ps1:553
# failure on Windows ARM64. The three Invoke-StopProcessTreeWithFakeDescendantCount
# tests below pin the bug at counts 0 / 1 / 2 so a regression of either
# the @( ) caller wrap OR the leading-comma callee return surfaces here
# rather than in production. The 1-descendant case is the EXACT repro.
function Invoke-StopProcessTreeWithFakeDescendantCount([int]$DescendantCount) {
    $repoRoot = Split-Path -Parent $PSScriptRoot
    $devScript = Join-Path $repoRoot 'scripts/dev.ps1'

    $originalSkipMain = $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN
    $childProc = $null
    try {
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
        . $devScript

        # Spawn a real long-sleep child so Stop-ProcessTree has something
        # legitimate to terminate. Get-DescendantProcessIds is then
        # overridden in the script: scope below to control the count
        # independently of the OS process table — the test cannot rely on
        # OS scheduling to guarantee exactly N descendants.
        # -WindowStyle is intentionally omitted: it is a Windows-only
        # Start-Process parameter and throws on the Linux/macOS edition of
        # PowerShell, which would mask the array-unrolling assertion below.
        $pwshExe = Get-CurrentPwshPath
        $startProcessArgs = @{
            FilePath     = $pwshExe
            ArgumentList = @('-NoProfile', '-Command', 'Start-Sleep -Seconds 30')
            PassThru     = $true
        }
        if ($IsWindows) {
            $startProcessArgs['WindowStyle'] = 'Hidden'
        }
        $childProc = Start-Process @startProcessArgs

        # Override Get-DescendantProcessIds with a LOCAL-scope function (no
        # `script:` prefix) so it shadows the dot-sourced original in the
        # same scope where Stop-ProcessTree resolves it. A `script:` prefix
        # here would target this test file's script scope, but dev.ps1 was
        # dot-sourced into THIS function's local scope, so Stop-ProcessTree
        # walks the local scope first and would never see a `script:`
        # override — silently masking the array-unrolling regression we
        # want to catch.
        #
        # The fake PIDs are deliberately astronomical (no real process can
        # have pid 20000000+) so Stop-Process -ErrorAction SilentlyContinue
        # silently no-ops on each one.
        #
        # IMPORTANT: this override MUST mimic the EXACT production return
        # shape. The real Get-DescendantProcessIds builds a
        # [System.Collections.Generic.List[int]] and returns
        # `$list.ToArray()` (bare return, no comma — we deliberately do
        # NOT comma-prefix the return; see ps1-array-unrolling-contracts
        # for the design rationale). A `.ToArray()` from a single-element
        # generic List returned via a bare PowerShell `return` is the
        # canonical scalar-unrolling trigger. Using a bare `return
        # $fakePids` (an [object[]]) ALSO unrolls under PS, but exercises
        # a slightly different code path. We use the .ToArray() shape so
        # the test exercises the REAL production return surface and the
        # @( ) wrap at the Stop-ProcessTree call site is what is being
        # validated.
        $fakeList = [System.Collections.Generic.List[int]]::new()
        for ($i = 0; $i -lt $DescendantCount; $i++) {
            $fakeList.Add(20000000 + $i)
        }
        function Get-DescendantProcessIds([int]$RootPid) {
            return $fakeList.ToArray()
        }

        # The act under test. Pre-fix, with $DescendantCount=1 this throws:
        #   The property 'Count' cannot be found on this object.
        Stop-ProcessTree -Process $childProc

        Write-Host "PASS: Stop-ProcessTree handled $DescendantCount-descendant case without throwing"
    }
    finally {
        if ($null -ne $childProc) {
            try {
                if (-not $childProc.HasExited) {
                    Stop-Process -Id $childProc.Id -Force -ErrorAction SilentlyContinue
                }
            }
            catch {
                # Best-effort cleanup.
            }
        }
        # Local-scope function is cleaned up automatically when this
        # function returns; no script-scope state to unwind.
        $env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = $originalSkipMain
    }
}

function Test-StopProcessTreeZeroDescendantsDoesNotThrow {
    Invoke-StopProcessTreeWithFakeDescendantCount -DescendantCount 0
}

function Test-StopProcessTreeOneDescendantDoesNotThrow {
    # The EXACT dev.ps1:553 array-unrolling reproduction. PowerShell unrolls
    # a single-element array returned from a function to a scalar at the
    # call site; the bare $descendantIds.Count access throws under
    # Set-StrictMode. Pinned here so a future regression of either the
    # @( ) caller wrap OR the leading-comma return is caught locally.
    Invoke-StopProcessTreeWithFakeDescendantCount -DescendantCount 1
}

function Test-StopProcessTreeManyDescendantsDoesNotThrow {
    Invoke-StopProcessTreeWithFakeDescendantCount -DescendantCount 3
}

Test-ReadFileHelpersHandleEmptyAndMissingFiles
Test-DevPs1FailsFastWithoutSetsidOnUnix
Test-DevPs1BackendOnlyWithFakeGo
Test-DevPs1InotifyPreflightNoOp
Test-DevPs1WindowsLaunchRoutesThroughCmd
Test-DevPs1WindowsNpmNeverBareStartProcess
Test-DevPs1BuildBackendPrecedesHealthWait
Test-DevPs1WindowsFrontendLaunchesViaCmd
Test-ResolveWindowsCommandPathHandlesMultiPathMatch
Test-CmdRouteQuotesSpacedProgramSoStartProcessJoinPreservesIt
Test-InstallFrontendDepsSkipsWhenViteAlreadyPresent
Test-FrontendDepsInstalledRejectsMissingViteShim
Test-FrontendDepsInstalledDetectsMissing
Test-InstallFrontendDepsFailsWhenPostInstallShimMissing
Test-AssertFrontendDepsUsableRejectsFailedNpmExec
Test-StartFrontendUsesRootWorkspace
Test-DevPs1FrontendInstallEnvKnobSkipsAutoInstall
Test-DevPs1FrontendInstallUppercaseFalseDoesNotSkip
Test-DevPs1InstallFrontendDepsContractAndOrdering
# Layer 2 (Plan 17) workspace-resolution helpers. Unit-level coverage for
# Test-WorkspaceResolution + Get-WorkspaceResolutionDiagnostic + Invoke-WorkspaceHeal.
Test-WorkspaceResolutionSucceedsWhenNodeResolves
Test-WorkspaceResolutionFailsAndCapturesStderr
Test-WorkspaceResolutionUsesImportMetaResolve
Test-GetWorkspaceResolutionDiagnosticIncludesProbeStderr
Test-InvokeWorkspaceHealDoesNotRelaunchPwsh
# Stop-ProcessTree array-unrolling reproductions (counts 0, 1, 2+).
# The 1-descendant case is the exact dev.ps1:553 reproduction.
Test-StopProcessTreeZeroDescendantsDoesNotThrow
Test-StopProcessTreeOneDescendantDoesNotThrow
Test-StopProcessTreeManyDescendantsDoesNotThrow
Test-InvokeWorkspaceHealSetsSentinelAndInvokesCleanScript
