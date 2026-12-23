<#
.SYNOPSIS
    Generates the skills index for .llm/skills-index.md.

.DESCRIPTION
    Scans all .llm/skills/*/SKILL.md files (agentskills.io directory layout),
    parses the frontmatter (name, description, metadata.trigger,
    metadata.category), and generates a categorized Markdown table in a
    dedicated skills-index.md file.

    Validation rules:
    - name must equal the skill's parent directory name
    - name must be 1-64 chars matching ^[a-z0-9]+(-[a-z0-9]+)*$
    - description must be 1-1024 characters
    Violations are reported as errors naming the offending directory and make
    the script exit 1 without writing the index.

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

    foreach ($skill in $SectionSkills | Sort-Object { $_.Name }) {
        $link = "[$($skill.Name)]($($skill.FilePath))"
        # Escape pipes so a description containing | cannot break the table row.
        $description = $skill.Description -replace '\|', '\|'
        $Output.Value += "| $link | $description |"
    }

    $Output.Value += ""
}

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

    # Parses the agentskills.io frontmatter block of a SKILL.md file and
    # returns name, description, metadata.trigger and metadata.category.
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
            # Repo standard: descriptions are single-line double-quoted scalars.
            # YAML block scalars (>, |) would otherwise index a bare '>' and
            # silently drop the continuation lines.
            if ($line -match '^description:\s*([>|][-+]?)\s*$') {
                $result.Error = "description uses a YAML block scalar ($($Matches[1])); write it as a single double-quoted line per the repo frontmatter standard"
            }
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

    $skillFiles = Get-ChildItem -Path $skillsDir -Recurse -Filter 'SKILL.md' | Sort-Object FullName
    Write-Info "Found $($skillFiles.Count) skill files"

    $skills = @()
    $warnings = @()
    $errors = @()
    $nameRegex = '^[a-z0-9]+(-[a-z0-9]+)*$'

    foreach ($file in $skillFiles) {
        # The skill name MUST equal the parent directory name.
        $skillDirectory = $file.Directory.Name
        $relativePath = $file.FullName.Substring($skillsDir.Length + 1).Replace('\', '/')
        $content = Get-Content -Path $file.FullName -Raw

        Write-Info "Processing: $relativePath"

        $frontmatter = Read-SkillFrontmatter $content
        if ($frontmatter.Error) {
            $errors += "Invalid frontmatter in: $relativePath ($($frontmatter.Error))"
            Write-ErrorMsg "Invalid frontmatter in: $relativePath ($($frontmatter.Error))"
            continue
        }

        if (-not $frontmatter.Name) {
            $errors += "Missing name in frontmatter: $relativePath"
            Write-ErrorMsg "Missing name in frontmatter: $relativePath"
            continue
        }

        if ($frontmatter.Name -cne $skillDirectory) {
            $errors += "Frontmatter name '$($frontmatter.Name)' does not match directory '$skillDirectory' ($relativePath)"
            Write-ErrorMsg "Frontmatter name '$($frontmatter.Name)' does not match directory '$skillDirectory' ($relativePath)"
            continue
        }

        if ($frontmatter.Name.Length -gt 64 -or $frontmatter.Name -cnotmatch $nameRegex) {
            $errors += "Invalid skill name '$($frontmatter.Name)' in: $relativePath (must be 1-64 chars matching ^[a-z0-9]+(-[a-z0-9]+)*$)"
            Write-ErrorMsg "Invalid skill name '$($frontmatter.Name)' in: $relativePath (must be 1-64 chars matching ^[a-z0-9]+(-[a-z0-9]+)*$)"
            continue
        }

        if (-not $frontmatter.Description) {
            $errors += "Missing description in frontmatter: $relativePath"
            Write-ErrorMsg "Missing description in frontmatter: $relativePath"
            continue
        }

        if ($frontmatter.Description.Length -gt 1024) {
            $errors += "Description exceeds 1024 characters in: $relativePath"
            Write-ErrorMsg "Description exceeds 1024 characters in: $relativePath"
            continue
        }

        $category = 'feature'
        if ($frontmatter.Category) {
            $categoryCandidate = $frontmatter.Category
            if ($categoryCandidate -in @('core', 'performance', 'feature')) {
                $category = $categoryCandidate
            }
            else {
                $warnings += "Unknown category '$categoryCandidate' in: $relativePath (defaulting to feature)"
                Write-WarningMsg "Unknown category '$categoryCandidate' in: $relativePath (defaulting to feature)"
            }
        }
        else {
            $warnings += "Missing metadata.category in: $relativePath (defaulting to feature)"
            Write-WarningMsg "Missing metadata.category in: $relativePath (defaulting to feature)"
        }

        if (-not $frontmatter.Trigger) {
            $warnings += "Missing metadata.trigger in: $relativePath"
            Write-WarningMsg "Missing metadata.trigger in: $relativePath"
        }

        Write-Info "  Found frontmatter: name=[$($frontmatter.Name)], cat=[$category]"

        $skills += @{
            Name        = $frontmatter.Name
            Description = $frontmatter.Description
            Category    = $category
            FilePath    = "./skills/$($frontmatter.Name)/SKILL.md"
        }
    }

    $coreSkills = @($skills | Where-Object { $_.Category -eq 'core' })
    $perfSkills = @($skills | Where-Object { $_.Category -eq 'performance' })
    $featureSkills = @($skills | Where-Object { $_.Category -eq 'feature' })

    $output = @()
    $output += "# Skills Index"
    $output += ""
    $output += "This file is generated by scripts/generate-skills-index.ps1."
    $output += ""

    Add-SkillsSection -Output ([ref]$output) -Heading 'Core Skills (Always Consider)' -SectionSkills $coreSkills
    Add-SkillsSection -Output ([ref]$output) -Heading 'Performance Skills' -SectionSkills $perfSkills
    Add-SkillsSection -Output ([ref]$output) -Heading 'Feature Skills' -SectionSkills $featureSkills

    $generatedText = ((Normalize-FileText ($output -join "`n")) + "`n")

    if ($errors.Count -gt 0) {
        Write-ErrorMsg "Not writing skills index because $($errors.Count) skill file(s) failed validation"
        exit 1
    }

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
    [Console]::Error.WriteLine("")
    if ($warnings.Count -gt 0) {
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
