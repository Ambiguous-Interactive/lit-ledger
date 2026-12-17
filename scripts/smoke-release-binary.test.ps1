#Requires -Version 7.4

$ErrorActionPreference = 'Stop'
$script = Join-Path $PSScriptRoot 'smoke-release-binary.ps1'
$fixture = [System.IO.Directory]::CreateTempSubdirectory('lit-ledger-smoke-test-').FullName

function Assert-ArchiveFailure {
    param([string]$Directory, [string]$ExpectedMessage)

    try {
        & $script -ArchiveDirectory $Directory
    }
    catch {
        if ($_.Exception.Message.Contains($ExpectedMessage)) { return }
        throw
    }
    throw "Expected the archive smoke test to fail with: $ExpectedMessage"
}

try {
    $archives = Join-Path $fixture 'release [fixture]'
    $contents = Join-Path $fixture 'contents'
    New-Item -ItemType Directory -Path $archives, $contents | Out-Null
    Set-Content -LiteralPath (Join-Path $contents 'README.txt') -Value 'Fixture without an executable'

    Assert-ArchiveFailure $archives 'found 0'

    $archive = Join-Path $archives 'lit-ledger_windows_arm64.zip'
    [System.IO.Compression.ZipFile]::CreateFromDirectory($contents, $archive)
    Assert-ArchiveFailure $archives 'does not contain lit-ledger.exe'

    Copy-Item -LiteralPath $archive -Destination (Join-Path $archives 'second_windows_arm64.zip')
    Assert-ArchiveFailure $archives 'found 2'

    $literalTemp = Join-Path $fixture 'temp [fixture]'
    $null = [System.IO.Directory]::CreateDirectory($literalTemp)
    $invalidBinary = Join-Path $fixture 'invalid [fixture].exe'
    Set-Content -LiteralPath $invalidBinary -Value 'Invalid executable'
    $savedEnvironment = [Environment]::GetEnvironmentVariables()
    $tempVariables = @('TMPDIR', 'TEMP', 'TMP')
    try {
        foreach ($name in $tempVariables) { [Environment]::SetEnvironmentVariable($name, $literalTemp) }
        if ([System.IO.Path]::GetTempPath().TrimEnd([System.IO.Path]::DirectorySeparatorChar) -ne $literalTemp) {
            throw 'The smoke test fixture did not change the temporary path'
        }
        try {
            & $script $invalidBinary
            throw 'Expected the operating system to reject the invalid executable'
        }
        catch {
            if ($_.Exception.InnerException -isnot [System.ComponentModel.Win32Exception]) { throw }
        }
        if (@(Get-ChildItem -LiteralPath $literalTemp -Force).Count -ne 0) {
            throw 'The smoke test left files in its temporary path'
        }
    }
    finally {
        foreach ($name in $tempVariables) { [Environment]::SetEnvironmentVariable($name, $savedEnvironment[$name]) }
    }

    Write-Host 'PASS: release archive smoke input checks'
}
finally {
    Remove-Item -LiteralPath $fixture -Recurse -Force
}
