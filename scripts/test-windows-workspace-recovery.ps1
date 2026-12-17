#Requires -Version 7.0
param(
    [switch]$Full,
    [string]$FixtureParent = [System.IO.Path]::GetTempPath()
)

$ErrorActionPreference = 'Stop'
$fixtureParentDirectory = Get-Item -Force -LiteralPath $FixtureParent
if ($fixtureParentDirectory.PSProvider.Name -ne 'FileSystem' -or -not $fixtureParentDirectory.PSIsContainer) {
    throw "Fixture parent must be an existing filesystem directory: $FixtureParent"
}
$sourceRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).ProviderPath
$env:LIT_LEDGER_DEV_PS1_SKIP_MAIN = '1'
$env:npm_config_audit = 'false'
$env:npm_config_fund = 'false'
$env:npm_config_prefer_offline = 'true'
. (Join-Path $PSScriptRoot 'dev.ps1')

# Both modes deliberately break workspace links. Use a disposable repository
# so the production cleaner resolves the fixture root even on a developer PC.
$testRoot = Join-Path $fixtureParentDirectory.FullName ("lit-workspace-recovery-" + [guid]::NewGuid())
$null = New-Item -ItemType Directory -Path $testRoot
Push-Location -LiteralPath $testRoot
try {
    if ($Full) {
        $revision = & git -C $sourceRoot rev-parse HEAD
        if ($LASTEXITCODE -ne 0) { throw 'Cannot resolve the checkout revision' }
        & git clone --quiet --local --no-hardlinks --no-checkout -- $sourceRoot .
        if ($LASTEXITCODE -ne 0) { throw 'Cannot clone the checkout' }
        & git checkout --quiet --detach $revision
        if ($LASTEXITCODE -ne 0) { throw "Cannot check out $revision" }
    }
    else {
        & git init --quiet
        if ($LASTEXITCODE -ne 0) { throw 'Cannot initialize the fixture repository' }
        $null = New-Item -ItemType Directory -Path 'web', 'scripts'
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'clean-node-modules.ps1') -Destination 'scripts'
        Set-Content -LiteralPath 'package.json' -Value '{"name":"recovery-fixture","private":true,"workspaces":["web","packages/*"]}'
        Set-Content -LiteralPath 'web/package.json' -Value '{"name":"web","version":"1.0.0","private":true,"dependencies":{"@lit-ledger/domain":"*","@lit-ledger/api-client":"*"}}'
        foreach ($member in @('domain', 'api-client')) {
            $dir = New-Item -ItemType Directory -Path "packages/$member" -Force
            Set-Content -LiteralPath (Join-Path $dir 'package.json') -Value "{`"name`":`"@lit-ledger/$member`",`"version`":`"1.0.0`",`"exports`":`"./index.js`"}"
            Set-Content -LiteralPath (Join-Path $dir 'index.js') -Value 'export {};'
        }
        & npm install --package-lock-only --offline
        if ($LASTEXITCODE -ne 0) { throw 'Could not generate the fixture lockfile' }
    }

    & npm ci
    if ($LASTEXITCODE -ne 0) { throw 'npm ci failed' }
    $probe = Test-WorkspaceResolution -RepoRoot $testRoot
    if (-not $probe.Ok) { throw "Initial resolution failed: $($probe.Stderr)" }
    Remove-Item -LiteralPath 'node_modules/@lit-ledger/api-client' -Force
    $probe = Test-WorkspaceResolution -RepoRoot $testRoot
    if ($probe.Ok -or $probe.FailedPackage -ne '@lit-ledger/api-client') {
        throw 'Removing the workspace link did not break API client resolution'
    }

    Invoke-WorkspaceHeal -RepoRoot $testRoot
    $probe = Test-WorkspaceResolution -RepoRoot $testRoot
    if (-not $probe.Ok) { throw "Resolution after recovery failed: $($probe.Stderr)" }
    if ($Full) { $null = Assert-FrontendDepsUsable -RepoRoot $testRoot }
    Write-Host "Workspace recovery passed (full repository: $Full)"
}
finally {
    Pop-Location
    Remove-Item -LiteralPath $testRoot -Recurse -Force
}
