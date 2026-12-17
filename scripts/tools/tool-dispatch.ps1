#!/usr/bin/env pwsh
#Requires -Version 7.0

# Cross-platform tool dispatcher: hermetic, version-pinned tool resolution
# for workflow lint tools. Reads scripts/tools/registry.json and serves two
# install kinds:
#   - python-module: invoke as `<python> -m <module>` so PATH-based binary
#     discovery for the wrapper script (fragile on Windows) is bypassed.
#   - github-binary: download the pinned pre-built release tarball to a
#     repo-local cache at .cache/tools/<tool>/<version>/<os>_<arch>/<binary>,
#     verify SHA256, extract, and exec by absolute path (no PATH gymnastics).
#
# Exit codes:
#   0  success
#   1  missing tool or unrecoverable resolution failure
#   2  checksum verification failed
#   3  network error
#   4  registry parse / configuration error

[CmdletBinding()]
param(
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$ScriptArgs = @()
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$ScriptDir = $PSScriptRoot
$RepoRoot = (Resolve-Path (Join-Path $ScriptDir '../..')).Path
$RegistryPath = Join-Path $ScriptDir 'registry.json'

function Write-Info([string]$Message) {
    Write-Host "tool-dispatch: $Message"
}

function Write-Err([string]$Message) {
    [Console]::Error.WriteLine("tool-dispatch: ERROR: $Message")
}

# Exit-WithCode is used at the top-level dispatch only. Resolve-* and
# Install-* functions throw exceptions instead so callers (e.g. cmd_check)
# can catch and accumulate failures.
function Exit-WithCode([int]$Code) {
    [Environment]::Exit($Code)
}

# Wrapper around exceptions: a typed exit code carried through the message
# so the top-level dispatch can map "unknown kind" (4) vs. "checksum
# mismatch" (2) vs. generic "missing tool" (1).
class ToolDispatchException : System.Exception {
    [int]$DispatchExitCode
    ToolDispatchException([string]$Message, [int]$ExitCode) : base($Message) {
        $this.DispatchExitCode = $ExitCode
    }
}

function Throw-ToolDispatch([string]$Message, [int]$Code) {
    throw [ToolDispatchException]::new($Message, $Code)
}

function Read-Registry {
    if (-not (Test-Path -LiteralPath $RegistryPath -PathType Leaf)) {
        Throw-ToolDispatch "registry.json not found at $RegistryPath" 4
    }
    try {
        $raw = Get-Content -LiteralPath $RegistryPath -Raw -Encoding UTF8
        return ($raw | ConvertFrom-Json -AsHashtable)
    }
    catch {
        Throw-ToolDispatch "failed to parse registry.json: $($_.Exception.Message)" 4
    }
}

function Get-ToolEntry([hashtable]$Registry, [string]$ToolName) {
    if (-not $Registry.ContainsKey('tools')) {
        Throw-ToolDispatch "registry.json is missing 'tools' key" 4
    }
    $tools = $Registry['tools']
    if (-not $tools.ContainsKey($ToolName)) {
        Throw-ToolDispatch "tool '$ToolName' is not registered in registry.json" 1
    }
    return $tools[$ToolName]
}

function Get-OSKey {
    if ($IsWindows) { return 'windows' }
    if ($IsMacOS) { return 'darwin' }
    if ($IsLinux) { return 'linux' }
    Throw-ToolDispatch "unsupported operating system" 1
}

# Get-ArchKey returns the host's true architecture, not the current process
# arch. On Windows 11 ARM64 with x64 PowerShell installed (the default
# `pwsh` MSI ships as amd64) ProcessArchitecture returns X64, which would
# cause the dispatcher to download the windows_amd64 binary and run it
# under x64-on-ARM emulation. OSArchitecture reports the underlying host,
# so we pick the native binary instead.
function Get-ArchKey {
    $arch = [Runtime.InteropServices.RuntimeInformation]::OSArchitecture
    switch ($arch) {
        'X64' { return 'amd64' }
        'Arm64' { return 'arm64' }
        'Arm' { return 'armv6' }
        'X86' { return '386' }
        default {
            Throw-ToolDispatch "unsupported OS architecture: $arch" 1
        }
    }
}

# Get-PythonCandidate picks the first usable Python interpreter. On
# Windows, prefer `python` over `py`: an unset Python install replaces
# `py` with a Microsoft Store stub that opens an install dialog on first
# invocation, which can hang non-interactive scripts. We probe each
# candidate by actually running `--version` and only adopt one that
# responds successfully.
function Get-PythonCandidate {
    foreach ($candidate in @('python3', 'python', 'py')) {
        $cmd = Get-Command $candidate -ErrorAction SilentlyContinue
        if ($null -eq $cmd) { continue }
        if ($candidate -eq 'py' -and -not $IsWindows) { continue }
        # Skip the Store stub by requiring an actual version response.
        $probeArgs = @('--version')
        if ($candidate -eq 'py') { $probeArgs = @('-3', '--version') }
        try {
            $null = & $candidate @probeArgs *>$null
            if ($LASTEXITCODE -eq 0) {
                return $candidate
            }
        }
        catch {
            continue
        }
    }
    return $null
}

function Invoke-Python([string]$Python, [string[]]$Arguments) {
    # On Windows, `py` requires `-3` to select Python 3; on other platforms
    # `python3`/`python` is invoked directly. The caller reads $LASTEXITCODE
    # directly from the host scope (PowerShell functions emit ALL non-
    # captured output to the pipeline, so returning $LASTEXITCODE would
    # array-pollute callers that also want to surface stdout/stderr).
    if ($Python -eq 'py') {
        & py -3 @Arguments
    }
    else {
        & $Python @Arguments
    }
}

function Test-PythonModuleAvailable([string]$Python, [string]$Module, [string[]]$VerifyArgs) {
    $verify = @('-m', $Module) + $VerifyArgs
    $null = Invoke-Python -Python $Python -Arguments $verify *>$null
    return ($LASTEXITCODE -eq 0)
}

# Get-PythonModuleVersion parses `<python> -m <module> --version` and
# returns the first dotted-version token, e.g. "1.37.1" from
# "yamllint 1.37.1". Returns $null if the invocation fails or no version
# pattern is found.
function Get-PythonModuleVersion([string]$Python, [string]$Module) {
    try {
        $raw = Invoke-Python -Python $Python -Arguments @('-m', $Module, '--version') 2>&1
    }
    catch {
        return $null
    }
    if ($LASTEXITCODE -ne 0) {
        return $null
    }
    $text = ($raw | Out-String).Trim()
    $m = [regex]::Match($text, '\b\d+(\.\d+)+\b')
    if ($m.Success) {
        return $m.Value
    }
    return $null
}

function Install-PythonModule([string]$Python, [string]$Package) {
    Write-Info "installing $Package via $Python -m pip --user"
    $pipArgs = @('-m', 'pip', 'install', '--user', '--disable-pip-version-check', '--upgrade', $Package)
    Invoke-Python -Python $Python -Arguments $pipArgs
    return ($LASTEXITCODE -eq 0)
}

function Resolve-PythonModule([hashtable]$Entry, [string]$ToolName) {
    $module = $Entry['module']
    $package = $Entry['package']
    $pinnedVersion = $null
    if ($Entry.ContainsKey('version')) {
        $pinnedVersion = [string]$Entry['version']
    }
    $verifyArgs = @()
    if ($Entry.ContainsKey('verify_command') -and $null -ne $Entry['verify_command']) {
        $verifyArgs = @($Entry['verify_command'])
    }

    $python = Get-PythonCandidate
    if ($null -eq $python) {
        Throw-ToolDispatch "no Python interpreter found for $ToolName (tried python3, python, py)" 1
    }

    if (-not (Test-PythonModuleAvailable -Python $python -Module $module -VerifyArgs $verifyArgs)) {
        if (-not (Install-PythonModule -Python $python -Package $package)) {
            Throw-ToolDispatch "pip install failed for $package" 1
        }
        if (-not (Test-PythonModuleAvailable -Python $python -Module $module -VerifyArgs $verifyArgs)) {
            Throw-ToolDispatch "$package installed but module '$module' still fails verification" 1
        }
    }

    # Enforce the pinned version. If a contributor has the system package
    # installed at a different version (e.g. yamllint 1.40 via Homebrew
    # while we pin 1.37.1), --upgrade to the pin so workflow-lint output
    # is identical across contributors.
    if ($pinnedVersion) {
        $installed = Get-PythonModuleVersion -Python $python -Module $module
        if ($installed -ne $pinnedVersion) {
            Write-Info "$ToolName version drift: installed=$installed pinned=$pinnedVersion; reinstalling at pin"
            if (-not (Install-PythonModule -Python $python -Package $package)) {
                Throw-ToolDispatch "pip install failed for $package (pinned $pinnedVersion)" 1
            }
            $installed = Get-PythonModuleVersion -Python $python -Module $module
            if ($installed -ne $pinnedVersion) {
                Throw-ToolDispatch ("{0}: pinned version is {1} but installed is '{2}' even after pip install --upgrade. Recover with: {3} -m pip install --user {4}" -f $ToolName, $pinnedVersion, $installed, $python, $package) 1
            }
        }
    }

    return @{ Python = $python; Module = $module }
}

function Expand-AssetTemplate([string]$Template, [hashtable]$Vars) {
    $result = $Template
    foreach ($key in $Vars.Keys) {
        $result = $result.Replace('${' + $key + '}', $Vars[$key])
    }
    return $result
}

function Get-CachePath([string]$ToolName, [string]$Version, [string]$OSKey, [string]$ArchKey, [string]$Binary) {
    return Join-Path $RepoRoot ".cache/tools/$ToolName/$Version/${OSKey}_${ArchKey}/$Binary"
}

# Test-BinaryWorks invokes the cached binary with the verify args and
# treats a non-zero exit OR any stderr output as a failure. A corrupt /
# partially-extracted binary occasionally still exits 0 but prints a
# warning ("could not locate runtime config" etc.); requiring stderr to
# be empty forces those edge cases through the re-download path.
function Test-BinaryWorks([string]$BinaryPath, [string[]]$VerifyArgs) {
    if (-not (Test-Path -LiteralPath $BinaryPath -PathType Leaf)) {
        return $false
    }
    try {
        $stderrPath = [System.IO.Path]::GetTempFileName()
        try {
            & $BinaryPath @VerifyArgs 1>$null 2>$stderrPath
            if ($LASTEXITCODE -ne 0) {
                return $false
            }
            if ((Get-Item -LiteralPath $stderrPath).Length -ne 0) {
                return $false
            }
            return $true
        }
        finally {
            Remove-Item -LiteralPath $stderrPath -Force -ErrorAction SilentlyContinue
        }
    }
    catch {
        return $false
    }
}

function Get-FileSha256([string]$Path) {
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
}

function Install-GithubBinary([hashtable]$Entry, [string]$ToolName, [string]$OSKey, [string]$ArchKey) {
    $version = [string]$Entry['version']
    $repo = [string]$Entry['repo']
    $template = [string]$Entry['asset_template']

    $archiveKindMap = $Entry['archive_kind_per_os']
    $binaryNameMap = $Entry['binary_name_per_os']
    $checksumsMap = $Entry['checksums']

    if (-not $archiveKindMap.ContainsKey($OSKey)) {
        Throw-ToolDispatch "${ToolName}: archive_kind_per_os has no entry for OS '$OSKey'" 4
    }
    if (-not $binaryNameMap.ContainsKey($OSKey)) {
        Throw-ToolDispatch "${ToolName}: binary_name_per_os has no entry for OS '$OSKey'" 4
    }
    $platformKey = "${OSKey}_${ArchKey}"
    if (-not $checksumsMap.ContainsKey($platformKey)) {
        Throw-ToolDispatch "${ToolName}: no SHA256 checksum registered for platform '$platformKey'" 4
    }

    $ext = [string]$archiveKindMap[$OSKey]
    $binaryName = [string]$binaryNameMap[$OSKey]
    $expectedSha = [string]$checksumsMap[$platformKey]
    $expectedSha = $expectedSha.ToLowerInvariant()

    $cachePath = Get-CachePath -ToolName $ToolName -Version $version -OSKey $OSKey -ArchKey $ArchKey -Binary $binaryName
    $verifyArgs = @()
    if ($Entry.ContainsKey('verify_command') -and $null -ne $Entry['verify_command']) {
        $verifyArgs = @($Entry['verify_command'])
    }

    if (Test-BinaryWorks -BinaryPath $cachePath -VerifyArgs $verifyArgs) {
        return $cachePath
    }

    # Some projects spell architectures differently in release asset names
    # (gitleaks ships x64/x32, not amd64/386). The optional asset_arch map
    # renames the arch for the asset only; the cache path and checksum key
    # keep the canonical name.
    $assetArch = $ArchKey
    $assetArchMap = $Entry['asset_arch']
    if ($null -ne $assetArchMap -and $assetArchMap.ContainsKey($ArchKey)) {
        $assetArch = [string]$assetArchMap[$ArchKey]
    }

    $asset = Expand-AssetTemplate -Template $template -Vars @{
        version = $version
        os      = $OSKey
        arch    = $assetArch
        ext     = $ext
    }
    $url = "https://github.com/$repo/releases/download/v$version/$asset"

    Write-Info "downloading $asset from $url"

    $cacheDir = Split-Path -Parent $cachePath
    if (-not (Test-Path -LiteralPath $cacheDir -PathType Container)) {
        $null = New-Item -ItemType Directory -Path $cacheDir -Force
    }

    # Use a process-and-time-unique staging directory so two parallel hook
    # invocations cannot collide. The final move into $cachePath is
    # near-atomic on Windows (delete + rename when the destination is
    # closed) and fully atomic on POSIX (rename(2) on the same mount).
    $stagingRoot = Join-Path $RepoRoot ".cache/tools/.staging"
    if (-not (Test-Path -LiteralPath $stagingRoot -PathType Container)) {
        $null = New-Item -ItemType Directory -Path $stagingRoot -Force
    }
    $stagingDir = Join-Path $stagingRoot ("{0}-{1}-{2}" -f $ToolName, $PID, ([guid]::NewGuid().ToString('N').Substring(0, 8)))
    $null = New-Item -ItemType Directory -Path $stagingDir -Force

    try {
        $tempArchive = Join-Path $stagingDir $asset
        try {
            $ProgressPreference = 'SilentlyContinue'
            # Match the bash backend's `curl --retry 2 --retry-delay 1`
            # behavior so transient 5xx / DNS hiccups don't fail a single
            # tool warm. -TimeoutSec bounds the per-attempt wall-time so
            # the hook does not hang indefinitely on a stalled CDN.
            Invoke-WebRequest -Uri $url -OutFile $tempArchive -UseBasicParsing `
                -MaximumRetryCount 2 -RetryIntervalSec 1 -TimeoutSec 60 `
                -ErrorAction Stop | Out-Null
        }
        catch {
            Throw-ToolDispatch "network error downloading ${url}: $($_.Exception.Message)" 3
        }

        if (-not (Test-Path -LiteralPath $tempArchive -PathType Leaf)) {
            Throw-ToolDispatch "expected downloaded file missing at $tempArchive" 3
        }

        $actualSha = Get-FileSha256 -Path $tempArchive
        if ($actualSha -ne $expectedSha) {
            Throw-ToolDispatch "${ToolName}: SHA256 mismatch for $asset (expected $expectedSha, got $actualSha)" 2
        }
        Write-Info "SHA256 verified for $asset"

        $extractDir = Join-Path $stagingDir 'extracted'
        $null = New-Item -ItemType Directory -Path $extractDir -Force

        if ($ext -eq 'zip') {
            try {
                if ($IsWindows) {
                    Expand-Archive -LiteralPath $tempArchive -DestinationPath $extractDir -Force
                }
                else {
                    & tar -xf $tempArchive -C $extractDir
                    if ($LASTEXITCODE -ne 0) {
                        throw "tar exit $LASTEXITCODE"
                    }
                }
            }
            catch {
                Throw-ToolDispatch "failed to extract $tempArchive : $($_.Exception.Message)" 1
            }
        }
        elseif ($ext -eq 'tar.gz') {
            try {
                & tar -xzf $tempArchive -C $extractDir
                if ($LASTEXITCODE -ne 0) {
                    throw "tar exit $LASTEXITCODE"
                }
            }
            catch {
                Throw-ToolDispatch "failed to extract $tempArchive : $($_.Exception.Message)" 1
            }
        }
        else {
            Throw-ToolDispatch "${ToolName}: unsupported archive kind '$ext'" 4
        }

        $found = Get-ChildItem -Path $extractDir -Recurse -File -Filter $binaryName -ErrorAction SilentlyContinue | Select-Object -First 1
        if ($null -eq $found) {
            Throw-ToolDispatch "${ToolName}: extracted archive does not contain '$binaryName'" 1
        }

        $tempBinary = Join-Path $stagingDir ($binaryName + '.staging')
        Copy-Item -LiteralPath $found.FullName -Destination $tempBinary -Force
        if (-not $IsWindows) {
            & chmod +x $tempBinary
        }

        # Near-atomic publish: Move-Item -Force into the final cache
        # location. POSIX rename(2) is atomic when source and destination
        # share a mount; Windows resolves the equivalent to a delete +
        # rename which is atomic provided no other handle holds the dest.
        Move-Item -LiteralPath $tempBinary -Destination $cachePath -Force

        # macOS quarantine: downloaded binaries acquire com.apple.quarantine
        # and Gatekeeper will prompt on first invocation. Strip the attr so
        # the very next Test-BinaryWorks call below succeeds non-
        # interactively.
        if ($IsMacOS -and (Get-Command 'xattr' -ErrorAction SilentlyContinue)) {
            & xattr -d com.apple.quarantine $cachePath 2>$null
            $null = $LASTEXITCODE
        }
    }
    finally {
        if (Test-Path -LiteralPath $stagingDir) {
            Remove-Item -LiteralPath $stagingDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    }

    if (-not (Test-BinaryWorks -BinaryPath $cachePath -VerifyArgs $verifyArgs)) {
        Throw-ToolDispatch "${ToolName}: installed binary at $cachePath failed verification" 1
    }

    Write-Info "cached $ToolName $version at $cachePath"
    return $cachePath
}

function Resolve-Tool([hashtable]$Registry, [string]$ToolName) {
    $entry = Get-ToolEntry -Registry $Registry -ToolName $ToolName
    $kind = [string]$entry['kind']
    switch ($kind) {
        'python-module' {
            $resolved = Resolve-PythonModule -Entry $entry -ToolName $ToolName
            return @{ Kind = 'python-module'; Python = $resolved.Python; Module = $resolved.Module }
        }
        'github-binary' {
            $osKey = Get-OSKey
            $archKey = Get-ArchKey
            $path = Install-GithubBinary -Entry $entry -ToolName $ToolName -OSKey $osKey -ArchKey $archKey
            return @{ Kind = 'github-binary'; Path = $path }
        }
        default {
            Throw-ToolDispatch "${ToolName}: unknown kind '$kind'" 4
        }
    }
}

function Invoke-Tool([hashtable]$Registry, [string]$ToolName, [string[]]$ToolArgs) {
    $resolved = Resolve-Tool -Registry $Registry -ToolName $ToolName
    if ($resolved.Kind -eq 'python-module') {
        $pyArgs = @('-m', $resolved.Module) + $ToolArgs
        Invoke-Python -Python $resolved.Python -Arguments $pyArgs
        Exit-WithCode $LASTEXITCODE
    }
    else {
        & $resolved.Path @ToolArgs
        Exit-WithCode $LASTEXITCODE
    }
}

function Get-ToolPath([hashtable]$Registry, [string]$ToolName) {
    $resolved = Resolve-Tool -Registry $Registry -ToolName $ToolName
    if ($resolved.Kind -eq 'python-module') {
        return "$($resolved.Python) -m $($resolved.Module)"
    }
    else {
        return $resolved.Path
    }
}

function Show-ToolList([hashtable]$Registry) {
    foreach ($name in ($Registry['tools'].Keys | Sort-Object)) {
        $entry = $Registry['tools'][$name]
        $version = [string]$entry['version']
        $kind = [string]$entry['kind']
        Write-Host ("{0}`t{1}`t{2}" -f $name, $version, $kind)
    }
}

# Top-level dispatch. Wrap everything in a try/catch so a Throw-ToolDispatch
# from any inner function turns into a structured exit code + stderr line.
try {
    if ($null -eq $ScriptArgs -or $ScriptArgs.Count -eq 0) {
        Write-Err "usage: tool-dispatch <run|warm|path|--check|--list> [args...]"
        Exit-WithCode 1
    }

    $Registry = Read-Registry
    $Subcommand = $ScriptArgs[0]
    $Rest = @()
    if ($ScriptArgs.Count -gt 1) {
        $Rest = $ScriptArgs[1..($ScriptArgs.Count - 1)]
    }

    switch ($Subcommand) {
        'run' {
            if ($Rest.Count -lt 1) {
                Write-Err "usage: tool-dispatch run <tool> [args...]"
                Exit-WithCode 1
            }
            $Tool = $Rest[0]
            $ToolArgs = @()
            if ($Rest.Count -gt 1) {
                $ToolArgs = $Rest[1..($Rest.Count - 1)]
            }
            Invoke-Tool -Registry $Registry -ToolName $Tool -ToolArgs $ToolArgs
        }
        'warm' {
            $Targets = $Rest
            if ($Targets.Count -eq 0) {
                $Targets = @($Registry['tools'].Keys)
            }
            foreach ($t in $Targets) {
                $null = Resolve-Tool -Registry $Registry -ToolName $t
                Write-Info "$t ready"
            }
            Exit-WithCode 0
        }
        'path' {
            if ($Rest.Count -lt 1) {
                Write-Err "usage: tool-dispatch path <tool>"
                Exit-WithCode 1
            }
            Write-Host (Get-ToolPath -Registry $Registry -ToolName $Rest[0])
            Exit-WithCode 0
        }
        '--check' {
            # Accumulate failures across every supplied tool. The previous
            # form short-circuited on the first failure via Exit-WithCode
            # (which is non-catchable), so `--check a b c` reported only
            # the first failure. Resolve-Tool now throws, and we catch each
            # exception to record the failure and continue.
            $Targets = $Rest
            if ($Targets.Count -eq 0) {
                $Targets = @($Registry['tools'].Keys)
            }
            $Missing = @()
            foreach ($t in $Targets) {
                try {
                    $null = Resolve-Tool -Registry $Registry -ToolName $t
                    Write-Host "[OK] $t"
                }
                catch {
                    $Missing += $t
                    Write-Host "[FAIL] $t`: $($_.Exception.Message)"
                }
            }
            if ($Missing.Count -gt 0) {
                Write-Err ("tool-dispatch --check: {0} tool(s) failed: {1}" -f $Missing.Count, ($Missing -join ' '))
                Exit-WithCode 1
            }
            Exit-WithCode 0
        }
        '--list' {
            Show-ToolList -Registry $Registry
            Exit-WithCode 0
        }
        default {
            Write-Err "unknown subcommand: $Subcommand"
            Write-Err "usage: tool-dispatch <run|warm|path|--check|--list> [args...]"
            Exit-WithCode 1
        }
    }
}
catch [ToolDispatchException] {
    Write-Err $_.Exception.Message
    Exit-WithCode $_.Exception.DispatchExitCode
}
catch {
    Write-Err $_.Exception.Message
    Exit-WithCode 1
}
