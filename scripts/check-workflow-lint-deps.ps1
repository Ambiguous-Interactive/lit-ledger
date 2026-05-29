#!/usr/bin/env pwsh
#Requires -Version 7.0

# Workflow lint dependency preflight (PowerShell entry point).
#
# Delegates to the hermetic tool dispatcher at
# scripts/tools/tool-dispatch.ps1 so yamllint resolves as
# `<python> -m yamllint` (no PATH-based wrapper discovery — fixes the
# Windows hook failure where pip reported "Requirement already satisfied"
# yet `command -v yamllint` / `Get-Command yamllint` still failed because
# the user-base Scripts directory was not on PATH) and actionlint resolves
# from a repo-local checksum-verified cache under .cache/tools/.
#
# Pinned reference for actionlint-install-contracts.test.sh / fallback
# guidance (the contract scans for these literal strings; they remain the
# documented one-shot manual recovery when the dispatcher itself fails):
#   actionlint: go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
#   yamllint: python -m pip install --user yamllint==1.37.1

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$ScriptDir = $PSScriptRoot
$DispatcherPath = Join-Path $ScriptDir 'tools/tool-dispatch.ps1'

& $DispatcherPath warm actionlint yamllint
if ($LASTEXITCODE -ne 0) {
    [Console]::Error.WriteLine('Failed to warm workflow lint tool cache via tool-dispatch.')
    [Console]::Error.WriteLine('Manual recovery (pinned):')
    [Console]::Error.WriteLine('  actionlint: go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12')
    [Console]::Error.WriteLine('  yamllint:   python -m pip install --user yamllint==1.37.1')
    exit 1
}

Write-Host 'Workflow lint dependencies are present'
