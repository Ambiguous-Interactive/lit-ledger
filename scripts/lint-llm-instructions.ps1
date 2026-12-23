<#
.SYNOPSIS
    Validates LLM instruction files (.llm/) are correct and up-to-date.

.DESCRIPTION
    This script validates:
    1. Skills directory exists
    2. context.md exists
    3. All SKILL.md files have valid agentskills.io frontmatter
       (name == directory, name regex, description 1-1024,
       metadata.trigger, metadata.category)
    4. .llm/skills-index.md exists and is up-to-date
    5. All referenced skill files exist (no orphans or dangling refs)

.PARAMETER Fix
    If specified, regenerates .llm/skills-index.md to fix out-of-date issues.

.PARAMETER VerboseOutput
    If specified, outputs detailed information during validation.

.EXAMPLE
    pwsh -NoProfile -File scripts/lint-llm-instructions.ps1
    pwsh -NoProfile -File scripts/lint-llm-instructions.ps1 -Fix
#>

Param(
    [switch]$Fix,
    [switch]$VerboseOutput
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Write-Info($msg) {
    if ($VerboseOutput) { Write-Host "[llm-lint] $msg" -ForegroundColor Cyan }
}

function Write-WarningMsg($msg) {
    Write-Host "[llm-lint] WARNING: $msg" -ForegroundColor Yellow
}

function Write-ErrorMsg($msg) {
    Write-Host "[llm-lint] ERROR: $msg" -ForegroundColor Red
}

function Write-SuccessMsg($msg) {
    Write-Host "[llm-lint] $msg" -ForegroundColor Green
}

$repoRoot = (Get-Item $PSScriptRoot).Parent.FullName
$skillsDir = Join-Path -Path $repoRoot -ChildPath '.llm/skills'
$contextFile = Join-Path -Path $repoRoot -ChildPath '.llm/context.md'
$skillsIndexFile = Join-Path -Path $repoRoot -ChildPath '.llm/skills-index.md'
$changelogPolicyFile = Join-Path -Path $repoRoot -ChildPath '.llm/changelog-policy.md'
$agentsFile = Join-Path -Path $repoRoot -ChildPath 'AGENTS.md'
$copilotInstructionsFile = Join-Path -Path $repoRoot -ChildPath '.github/copilot-instructions.md'
$mandatoryGatesFile = Join-Path -Path $repoRoot -ChildPath '.llm/skills/mandatory-gates/SKILL.md'
$reviewSkillFile = Join-Path -Path $repoRoot -ChildPath '.llm/skills/review-code-changes/SKILL.md'
$validateSkillFile = Join-Path -Path $repoRoot -ChildPath '.llm/skills/validate-before-commit/SKILL.md'
$normalizationScript = Join-Path -Path $repoRoot -ChildPath 'scripts/llm-index-normalization.ps1'

if (-not (Test-Path $normalizationScript)) {
    Write-ErrorMsg "Normalization helper not found at: $normalizationScript"
    exit 1
}

. $normalizationScript

$exitCode = 0

# =============================================================================
# 1. Validate skills directory exists
# =============================================================================
Write-Info "Checking skills directory..."
if (-not (Test-Path $skillsDir)) {
    Write-ErrorMsg "Skills directory not found at: $skillsDir"
    exit 1
}

# =============================================================================
# 2. Validate context.md exists
# =============================================================================
Write-Info "Checking context.md..."
if (-not (Test-Path $contextFile)) {
    Write-ErrorMsg "context.md not found at: $contextFile"
    exit 1
}

# =============================================================================
# 2c. Validate changelog + guardrail command references in LLM instructions
# =============================================================================
Write-Host ""
Write-Host "Validating changelog and guardrail command references..." -ForegroundColor Blue

if (-not (Test-Path $changelogPolicyFile)) {
    Write-ErrorMsg "changelog policy file not found at: $changelogPolicyFile"
    $exitCode = 1
}

if (-not (Test-Path $agentsFile)) {
    Write-ErrorMsg "AGENTS.md not found at: $agentsFile"
    $exitCode = 1
}

if (-not (Test-Path $copilotInstructionsFile)) {
    Write-ErrorMsg "copilot instructions file not found at: $copilotInstructionsFile"
    $exitCode = 1
}

if (-not (Test-Path $mandatoryGatesFile)) {
    Write-ErrorMsg "mandatory gates skill not found at: $mandatoryGatesFile"
    $exitCode = 1
}

if (-not (Test-Path $reviewSkillFile)) {
    Write-ErrorMsg "review skill not found at: $reviewSkillFile"
    $exitCode = 1
}

if (-not (Test-Path $validateSkillFile)) {
    Write-ErrorMsg "validate-before-commit skill not found at: $validateSkillFile"
    $exitCode = 1
}
$contextContent = Get-Content -Path $contextFile -Raw
if (
    $contextContent -notmatch 'Changelog Rules' -or
    $contextContent -notmatch 'npm run stage:safe -- <paths>' -or
    $contextContent -notmatch 'npm run preflight:all-early' -or
    $contextContent -notmatch 'npm run preflight:changelog' -or
    $contextContent -notmatch 'make changelog-check' -or
    $contextContent -notmatch 'Required first staging action for agents'
) {
    Write-ErrorMsg "context.md must define changelog rules and required shift-left commands"
    $exitCode = 1
}

if (Test-Path $mandatoryGatesFile) {
    $mandatoryContent = Get-Content -Path $mandatoryGatesFile -Raw
    if (
        $mandatoryContent -notmatch 'npm run stage:safe -- <paths>' -or
        $mandatoryContent -notmatch 'npm run preflight:all-early' -or
        $mandatoryContent -notmatch 'npm run preflight:changelog' -or
        $mandatoryContent -notmatch 'make changelog-check' -or
        $mandatoryContent -notmatch 'Required first staging action for agents'
    ) {
        Write-ErrorMsg "mandatory-gates/SKILL.md must keep required changelog and stage-safe gate references"
        $exitCode = 1
    }

    if ($mandatoryContent -match 'Prefer `npm run stage:safe -- <paths>` for first staging action') {
        Write-ErrorMsg "mandatory-gates/SKILL.md must not frame stage-safe as optional before first staging action"
        $exitCode = 1
    }
}

if (Test-Path $reviewSkillFile) {
    $reviewContent = Get-Content -Path $reviewSkillFile -Raw
    if (
        $reviewContent -notmatch 'CHANGELOG / README updated if user-facing behavior changed' -or
        $reviewContent -notmatch 'make changelog-check'
    ) {
        Write-ErrorMsg "review-code-changes/SKILL.md must keep changelog completion checklist guidance"
        $exitCode = 1
    }
}

if (Test-Path $validateSkillFile) {
    $validateContent = Get-Content -Path $validateSkillFile -Raw
    if (
        $validateContent -notmatch 'Required first staging action for agents' -or
        $validateContent -notmatch 'npm run stage:safe -- <paths>' -or
        $validateContent -notmatch 'npm run preflight:all-early' -or
        $validateContent -notmatch 'npm run preflight:changelog' -or
        $validateContent -notmatch 'make changelog-check'
    ) {
        Write-ErrorMsg "validate-before-commit/SKILL.md must keep required changelog and stage-safe gate references"
        $exitCode = 1
    }
}

if (Test-Path $changelogPolicyFile) {
    $changelogPolicyContent = Get-Content -Path $changelogPolicyFile -Raw
    if (
        $changelogPolicyContent -notmatch 'Required first staging action for agents' -or
        $changelogPolicyContent -notmatch 'npm run preflight:all-early' -or
        $changelogPolicyContent -notmatch 'npm run preflight:changelog' -or
        $changelogPolicyContent -notmatch 'make changelog-check'
    ) {
        Write-ErrorMsg "changelog-policy.md must keep required stage-safe and changelog command references"
        $exitCode = 1
    }
}

if ($exitCode -eq 0) {
    Write-SuccessMsg "Changelog and guardrail command references validated"
}

function Normalize-Index($indexContent) {
    return Normalize-SkillsIndexContent $indexContent
}

function Test-NormalizationContract {
    $testCases = @(
        @{
            Name     = 'Aligned table markdown collapses to canonical spacing'
            Input    = "| Skill                                                                | When to Use                                                                                     |`n| -------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |`n| [apply-completeness](./skills/apply-completeness/SKILL.md)           | Always do the complete thing when cost is near-zero                                             |"
            Expected = "| Skill | When to Use |`n| --- | --- |`n| [apply-completeness](./skills/apply-completeness/SKILL.md) | Always do the complete thing when cost is near-zero |"
        }
        @{
            Name     = 'CRLF and trailing newlines normalize deterministically'
            Input    = "# Skills Index`r`n`r`nThis file is generated by scripts/generate-skills-index.ps1.`r`n`r`n"
            Expected = "# Skills Index`n`nThis file is generated by scripts/generate-skills-index.ps1."
        }
    )

    $failedCases = 0
    foreach ($testCase in $testCases) {
        $actual = Normalize-Index $testCase.Input
        if ($actual -ne $testCase.Expected) {
            Write-ErrorMsg "Normalization contract failed: $($testCase.Name)"
            Write-Host "  Expected: $($testCase.Expected)" -ForegroundColor Green
            Write-Host "  Current:  $actual" -ForegroundColor Red
            $failedCases++
            continue
        }

        $idempotent = Normalize-Index $actual
        if ($idempotent -ne $actual) {
            Write-ErrorMsg "Normalization idempotence failed: $($testCase.Name)"
            $failedCases++
        }
    }

    if ($failedCases -gt 0) {
        return $false
    }

    Write-SuccessMsg "Normalization contract passed ($($testCases.Count) cases)"
    return $true
}

# =============================================================================
# 2b. Validate normalization helper contract
# =============================================================================
Write-Host ""
Write-Host "Validating normalization contract..." -ForegroundColor Blue
if (-not (Test-NormalizationContract)) {
    $exitCode = 1
}

# =============================================================================
# 3. Validate all SKILL.md files have valid agentskills.io frontmatter
# =============================================================================
Write-Host ""
Write-Host "Validating SKILL.md frontmatter..." -ForegroundColor Blue

# Parses the frontmatter block of a SKILL.md file. Mirrors the parser in
# scripts/generate-skills-index.ps1 (kept standalone because dot-sourcing the
# generator would execute it).
function ConvertTo-FrontmatterValue {
    Param(
        [AllowNull()][string]$Raw
    )

    $value = $Raw.Trim()
    if ($value.Length -ge 2 -and $value.StartsWith('"') -and $value.EndsWith('"')) {
        $value = $value.Substring(1, $value.Length - 2)
        # Strings are JSON-style double quoted; undo the common escapes.
        $value = $value -replace '\\(["\\])', '$1'
    }
    elseif ($value.Length -ge 2 -and $value.StartsWith("'") -and $value.EndsWith("'")) {
        $value = $value.Substring(1, $value.Length - 2)
        $value = $value -replace "''", "'"
    }

    return $value
}

function Read-SkillFrontmatter {
    Param(
        [string]$Content
    )

    $result = @{
        Name        = $null
        Description = $null
        Trigger     = $null
        Category    = $null
        Error       = $null
    }

    $lines = $Content -split "`r?`n"
    if ($lines.Count -eq 0 -or $lines[0].Trim() -ne '---') {
        $result.Error = 'frontmatter block missing (file must start with ---)'
        return $result
    }

    $closingIndex = -1
    for ($i = 1; $i -lt $lines.Count; $i++) {
        if ($lines[$i].Trim() -eq '---') {
            $closingIndex = $i
            break
        }
    }

    if ($closingIndex -eq -1) {
        $result.Error = 'frontmatter block not closed (missing second ---)'
        return $result
    }

    $inMetadata = $false
    for ($i = 1; $i -lt $closingIndex; $i++) {
        $line = $lines[$i]
        if ($line -match '^name:\s*(.*)$') {
            $result.Name = ConvertTo-FrontmatterValue $Matches[1]
        }
        elseif ($line -match '^description:\s*(.*)$') {
            $result.Description = ConvertTo-FrontmatterValue $Matches[1]
        }
        elseif ($line -match '^metadata:\s*$') {
            $inMetadata = $true
        }
        elseif ($inMetadata -and $line -match '^\s+trigger:\s*(.*)$') {
            $result.Trigger = ConvertTo-FrontmatterValue $Matches[1]
        }
        elseif ($inMetadata -and $line -match '^\s+category:\s*(.*)$') {
            $result.Category = ConvertTo-FrontmatterValue $Matches[1]
        }
    }

    return $result
}

$skillFiles = Get-ChildItem -Path $skillsDir -Recurse -Filter 'SKILL.md' | Sort-Object FullName
$frontmatterErrors = @()
$skillNameRegex = '^[a-z0-9]+(-[a-z0-9]+)*$'

foreach ($file in $skillFiles) {
    # The skill name MUST equal the parent directory name.
    $skillDirectory = $file.Directory.Name
    $content = Get-Content -Path $file.FullName -Raw
    $frontmatter = Read-SkillFrontmatter $content
    $fileErrors = @()

    if ($frontmatter.Error) {
        $fileErrors += $frontmatter.Error
    }
    else {
        if (-not $frontmatter.Name) {
            $fileErrors += 'missing name'
        }
        elseif ($frontmatter.Name -ne $skillDirectory) {
            $fileErrors += "name '$($frontmatter.Name)' does not match directory '$skillDirectory'"
        }
        elseif ($frontmatter.Name.Length -gt 64 -or $frontmatter.Name -notmatch $skillNameRegex) {
            $fileErrors += "name '$($frontmatter.Name)' must be 1-64 chars matching ^[a-z0-9]+(-[a-z0-9]+)*$"
        }

        if (-not $frontmatter.Description) {
            $fileErrors += 'missing description'
        }
        elseif ($frontmatter.Description.Length -gt 1024) {
            $fileErrors += 'description exceeds 1024 characters'
        }

        if (-not $frontmatter.Trigger) {
            $fileErrors += 'missing metadata.trigger'
        }

        if (-not $frontmatter.Category) {
            $fileErrors += 'missing metadata.category'
        }
        elseif ($frontmatter.Category -notin @('core', 'performance', 'feature')) {
            $fileErrors += "metadata.category '$($frontmatter.Category)' must be core, performance, or feature"
        }
    }

    if ($fileErrors.Count -gt 0) {
        $relativeSkillPath = $file.FullName.Substring($skillsDir.Length + 1).Replace('\', '/')
        $frontmatterErrors += "${relativeSkillPath}: $($fileErrors -join '; ')"
    }
}

if ($frontmatterErrors.Count -gt 0) {
    Write-ErrorMsg "The following SKILL.md files have invalid frontmatter:"
    foreach ($frontmatterError in $frontmatterErrors) {
        Write-Host "  - $frontmatterError" -ForegroundColor Red
    }
    Write-Host ""
    Write-Host "Required frontmatter format:" -ForegroundColor Yellow
    Write-Host '---' -ForegroundColor Yellow
    Write-Host 'name: "<skill-name>"' -ForegroundColor Yellow
    Write-Host 'description: "<1-1024 character skill description>"' -ForegroundColor Yellow
    Write-Host 'metadata:' -ForegroundColor Yellow
    Write-Host '  trigger: "comma-separated trigger keywords"' -ForegroundColor Yellow
    Write-Host '  category: "core|performance|feature"' -ForegroundColor Yellow
    Write-Host '---' -ForegroundColor Yellow
    Write-Host "name must equal the skill's parent directory name (1-64 chars, ^[a-z0-9]+(-[a-z0-9]+)*$)" -ForegroundColor Yellow
    $exitCode = 1
}
else {
    Write-SuccessMsg "All $($skillFiles.Count) SKILL.md files have valid frontmatter"
}

# =============================================================================
# 4. Validate skills index is up-to-date
# =============================================================================
Write-Host ""
Write-Host "Validating skills index..." -ForegroundColor Blue

$generateScript = Join-Path -Path $repoRoot -ChildPath 'scripts/generate-skills-index.ps1'
if (-not (Test-Path $generateScript)) {
    Write-ErrorMsg "generate-skills-index.ps1 not found at: $generateScript"
    exit 1
}

$expectedIndex = $null
$currentIndex = $null
$tempIndexPath = Join-Path -Path ([System.IO.Path]::GetTempPath()) -ChildPath ("skills-index-{0}.md" -f [Guid]::NewGuid())

try {
    # Generate expected skills index into a temp file to avoid mutating repository state.
    & $generateScript -OutputPath $tempIndexPath
    if ($LASTEXITCODE -ne 0) {
        Write-ErrorMsg "Generator script failed with exit code $LASTEXITCODE"
        exit 1
    }

    if (-not (Test-Path $tempIndexPath)) {
        Write-ErrorMsg "Generator did not produce output at: $tempIndexPath"
        exit 1
    }

    $expectedIndex = Get-Content -Path $tempIndexPath -Raw
    if (Test-Path $skillsIndexFile) {
        $currentIndex = Get-Content -Path $skillsIndexFile -Raw
    }

    $normalizedExpected = Normalize-Index $expectedIndex
    $normalizedCurrent = Normalize-Index $currentIndex

    if ($normalizedExpected -ne $normalizedCurrent) {
        if (-not (Test-Path $skillsIndexFile)) {
            Write-ErrorMsg "Skills index file is missing: .llm/skills-index.md"
        }
        else {
            Write-ErrorMsg "Skills index in .llm/skills-index.md is out of date!"
        }
        Write-Host ""

        # Show first few differences
        $expectedLines = $normalizedExpected -split "`n"
        $currentLines = if ($null -eq $normalizedCurrent) { @() } else { $normalizedCurrent -split "`n" }
        $maxLines = [Math]::Max($expectedLines.Count, $currentLines.Count)
        $diffCount = 0
        for ($i = 0; $i -lt $maxLines -and $diffCount -lt 5; $i++) {
            $exp = if ($i -lt $expectedLines.Count) { $expectedLines[$i] } else { "(missing)" }
            $cur = if ($i -lt $currentLines.Count) { $currentLines[$i] } else { "(missing)" }
            if ($exp -ne $cur) {
                Write-Host "  Line $($i+1):" -ForegroundColor Yellow
                Write-Host "    Expected: $exp" -ForegroundColor Green
                Write-Host "    Current:  $cur" -ForegroundColor Red
                $diffCount++
            }
        }

        if ($Fix) {
            Write-Host "Regenerating .llm/skills-index.md..." -ForegroundColor Yellow
            Set-Content -Path $skillsIndexFile -Value ((Normalize-Index $expectedIndex) + "`n") -NoNewline -Encoding UTF8
            $currentIndex = Get-Content -Path $skillsIndexFile -Raw
            Write-SuccessMsg "Skills index has been regenerated in .llm/skills-index.md"
        }
        else {
            Write-Host "Run with -Fix to regenerate, or manually run:" -ForegroundColor Yellow
            Write-Host "  pwsh -NoProfile -File scripts/generate-skills-index.ps1" -ForegroundColor Cyan
            $exitCode = 1
        }
    }
    else {
        Write-SuccessMsg "Skills index is up to date"
    }
}
finally {
    if (Test-Path $tempIndexPath) {
        Remove-Item -Path $tempIndexPath -Force -ErrorAction SilentlyContinue
    }
}

# =============================================================================
# 5. Validate all skills in index exist as files
# =============================================================================
Write-Host ""
Write-Host "Validating skill file references..." -ForegroundColor Blue

$skillFileNames = $skillFiles | ForEach-Object { $_.Directory.Name } | Sort-Object -Unique
$missingFiles = @()
$orphanedFiles = @()

# Extract skill names from the current index
$indexSkillPattern = '\[([a-z0-9-]+)\]\(\./skills/([a-z0-9-]+)/SKILL\.md\)'
$indexContentForValidation = if ($null -ne $currentIndex) { $currentIndex } else { $expectedIndex }
$indexMatches = [regex]::Matches($indexContentForValidation, $indexSkillPattern)
$indexedSkills = $indexMatches | ForEach-Object { $_.Groups[2].Value } | Sort-Object -Unique

# Check for missing files (referenced in index but don't exist)
foreach ($skill in $indexedSkills) {
    if ($skill -notin $skillFileNames) {
        $missingFiles += $skill
    }
}

# Check for orphaned files (exist but not in index)
foreach ($skillFile in $skillFileNames) {
    if ($skillFile -notin $indexedSkills) {
        $orphanedFiles += $skillFile
    }
}

if ($missingFiles.Count -gt 0) {
    Write-ErrorMsg "Skills referenced in index but files don't exist:"
    foreach ($skill in $missingFiles) {
        Write-Host "  - $skill/SKILL.md" -ForegroundColor Red
    }
    $exitCode = 1
}

if ($orphanedFiles.Count -gt 0) {
    Write-WarningMsg "Skill files exist but not in index (may need valid frontmatter):"
    foreach ($skill in $orphanedFiles) {
        Write-Host "  - $skill/SKILL.md" -ForegroundColor Yellow
    }
}

if ($missingFiles.Count -eq 0 -and $orphanedFiles.Count -eq 0) {
    Write-SuccessMsg "All skill references are valid"
}

# =============================================================================
# Summary
# =============================================================================
Write-Host ""
Write-Host ("=" * 60)
if ($exitCode -eq 0) {
    Write-SuccessMsg "LLM instructions validation passed!"
}
else {
    Write-ErrorMsg "LLM instructions validation failed!"
}
Write-Host ("=" * 60)

exit $exitCode
