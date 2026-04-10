<#
.SYNOPSIS
    Generates the skills index for .llm/skills-index.md.

.DESCRIPTION
    Scans all .llm/skills/*.md files, parses trigger comments, and generates
    a categorized Markdown table in a dedicated skills-index.md file.

    Writes to .llm/skills-index.md by default. Use -Check to validate that the
    existing file is up to date.

.PARAMETER OutputPath
    Output path for generated skills index. Relative paths are resolved from
    repository root.

.PARAMETER Check
    If specified, validates that OutputPath already matches generated output.
    Exits with code 1 if missing or out of date.

.PARAMETER VerboseOutput
    If specified, outputs detailed information during generation.

.EXAMPLE
    pwsh -NoProfile -File scripts/generate-skills-index.ps1
    pwsh -NoProfile -File scripts/generate-skills-index.ps1 -VerboseOutput
    pwsh -NoProfile -File scripts/generate-skills-index.ps1 -Check
#>

Param(
    [switch]$VerboseOutput,
    [string]$OutputPath = '.llm/skills-index.md',
    [switch]$Check
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Write-Info($msg) {
    if ($VerboseOutput) {
        Write-Host "[skills-index] $msg" -ForegroundColor Cyan
    }
}

function Write-WarningMsg($msg) {
    Write-Host "[skills-index] WARNING: $msg" -ForegroundColor Yellow
}

function Write-ErrorMsg($msg) {
    Write-Host "[skills-index] ERROR: $msg" -ForegroundColor Red
}

function Write-SuccessMsg($msg) {
    Write-Host "[skills-index] $msg" -ForegroundColor Green
}

function Resolve-OutputPath {
    Param(
        [string]$BasePath,
        [string]$Path
    )

    if ([System.IO.Path]::IsPathRooted($Path)) {
        return $Path
    }

    return Join-Path -Path $BasePath -ChildPath $Path
}

function Add-SkillsSection {
    Param(
        [ref]$Output,
        [string]$Heading,
        [array]$SectionSkills
    )

    if ($SectionSkills.Count -eq 0) {
        return
    }

    $Output.Value += "## $Heading"
    $Output.Value += ""
    $Output.Value += "| Skill | When to Use |"
    $Output.Value += "| ----- | ----------- |"

    foreach ($skill in $SectionSkills | Sort-Object { $_.Filename }) {
        $link = "[$($skill.Filename)]($($skill.FilePath))"
        $Output.Value += "| $link | $($skill.Description) |"
    }

    $Output.Value += ""
}

function Normalize-FileText {
    Param(
        [AllowNull()][string]$Text
    )

    return Normalize-SkillsIndexContent $Text
}

try {
    Write-Info "Starting skills index generation..."

    $repoRoot = (Get-Item $PSScriptRoot).Parent.FullName
    $normalizationScript = Join-Path -Path $repoRoot -ChildPath 'scripts/llm-index-normalization.ps1'
    $skillsDir = Join-Path -Path $repoRoot -ChildPath '.llm/skills'
    $resolvedOutputPath = Resolve-OutputPath -BasePath $repoRoot -Path $OutputPath

    if (-not (Test-Path $normalizationScript)) {
        Write-ErrorMsg "Normalization helper not found at: $normalizationScript"
        exit 1
    }

    . $normalizationScript

    if (-not (Test-Path $skillsDir)) {
        Write-ErrorMsg "Skills directory not found at: $skillsDir"
        exit 1
    }

    Write-Info "Found skills directory at: $skillsDir"

    $skillFiles = Get-ChildItem -Path $skillsDir -Filter '*.md' | Sort-Object Name
    Write-Info "Found $($skillFiles.Count) skill files"

    $skills = @()
    $warnings = @()

    foreach ($file in $skillFiles) {
        $filename = $file.BaseName
        $content = Get-Content -Path $file.FullName -Raw
        $lines = Get-Content -Path $file.FullName

        Write-Info "Processing: $filename"

        $description = $null
        $category = 'Feature'

        $triggerMatch = [regex]::Match($content, '<!--\s*trigger:\s*([^|]+)\|\s*([^|>]+?)(?:\|\s*([^|>]+?))?\s*-->')
        if ($triggerMatch.Success) {
            $description = $triggerMatch.Groups[2].Value.Trim()

            if ($triggerMatch.Groups.Count -gt 3 -and $triggerMatch.Groups[3].Success) {
                $categoryCandidate = $triggerMatch.Groups[3].Value.Trim()
                if ($categoryCandidate -in @('Core', 'Performance', 'Feature')) {
                    $category = $categoryCandidate
                }
                else {
                    $warnings += "Unknown category '$categoryCandidate' in: $filename.md (defaulting to Feature)"
                    Write-WarningMsg "Unknown category '$categoryCandidate' in: $filename.md (defaulting to Feature)"
                }
            }

            Write-Info "  Found trigger comment: desc=[$description], cat=[$category]"
        }
        else {
            $warnings += "No trigger comment in: $filename.md"
            Write-WarningMsg "No trigger comment in: $filename.md"

            foreach ($line in $lines) {
                if ($line -match '^\*\*Trigger\*\*:\s*(.+)$') {
                    $description = $Matches[1].Trim()
                    $description = $description -replace '\*\*', ''
                    if ($description.Length -gt 80) {
                        $description = $description.Substring(0, 77) + '...'
                    }
                    Write-Info "  Fallback: extracted description from **Trigger** line"
                    break
                }
            }

            if (-not $description) {
                $description = '(No description)'
            }
        }

        $skills += @{
            Filename    = $filename
            Description = $description
            Category    = $category
            FilePath    = "./skills/$filename.md"
        }
    }

    $coreSkills = @($skills | Where-Object { $_.Category -eq 'Core' })
    $perfSkills = @($skills | Where-Object { $_.Category -eq 'Performance' })
    $featureSkills = @($skills | Where-Object { $_.Category -eq 'Feature' })

    $output = @()
    $output += "# Skills Index"
    $output += ""
    $output += "This file is generated by scripts/generate-skills-index.ps1."
    $output += ""

    Add-SkillsSection -Output ([ref]$output) -Heading 'Core Skills (Always Consider)' -SectionSkills $coreSkills
    Add-SkillsSection -Output ([ref]$output) -Heading 'Performance Skills' -SectionSkills $perfSkills
    Add-SkillsSection -Output ([ref]$output) -Heading 'Feature Skills' -SectionSkills $featureSkills

    $generatedText = ((Normalize-FileText ($output -join "`n")) + "`n")

    if ($Check) {
        if (-not (Test-Path $resolvedOutputPath)) {
            Write-ErrorMsg "Skills index file is missing: $resolvedOutputPath"
            exit 1
        }

        $existingText = Get-Content -Path $resolvedOutputPath -Raw
        if ((Normalize-FileText $existingText) -ne (Normalize-FileText $generatedText)) {
            Write-ErrorMsg "Skills index is out of date: $resolvedOutputPath"
            exit 1
        }

        Write-SuccessMsg "Skills index is up to date"
    }
    else {
        $outputDir = Split-Path -Path $resolvedOutputPath -Parent
        if (-not (Test-Path $outputDir)) {
            New-Item -Path $outputDir -ItemType Directory -Force | Out-Null
        }

        Set-Content -Path $resolvedOutputPath -Value $generatedText -NoNewline -Encoding UTF8
        Write-SuccessMsg "Wrote skills index to: $resolvedOutputPath"
    }

    [Console]::Error.WriteLine("=" * 60)
    if ($warnings.Count -gt 0) {
        [Console]::Error.WriteLine("")
        [Console]::Error.WriteLine("[skills-index] WARNING: Found $($warnings.Count) issue(s):")
        foreach ($w in $warnings) {
            [Console]::Error.WriteLine("  - $w")
        }
    }
    [Console]::Error.WriteLine("")
    [Console]::Error.WriteLine("[skills-index] Generated skills index:")
    [Console]::Error.WriteLine("  Core skills: $($coreSkills.Count)")
    [Console]::Error.WriteLine("  Performance skills: $($perfSkills.Count)")
    [Console]::Error.WriteLine("  Feature skills: $($featureSkills.Count)")
    [Console]::Error.WriteLine("  Total: $($skills.Count)")
    [Console]::Error.WriteLine("=" * 60)

    exit 0
}
catch {
    Write-ErrorMsg "Failed to generate skills index: $($_.Exception.Message)"
    exit 1
}
