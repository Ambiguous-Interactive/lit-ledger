Set-StrictMode -Version Latest

function Normalize-SkillsIndexContent {
    param(
        [AllowNull()][string]$Content
    )

    if ($null -eq $Content) {
        return $null
    }

    $normalized = $Content -replace "`r`n", "`n" -replace "`r", "`n"
    $normalizedLines = foreach ($line in ($normalized -split "`n")) {
        $trimmedRight = $line.TrimEnd()

        if ($trimmedRight -match '^\|[^|]+\|[^|]+\|$') {
            $parts = $trimmedRight -split '\|'
            $cells = @()
            for ($i = 1; $i -lt ($parts.Count - 1); $i++) {
                $cell = ($parts[$i] -replace '\s+', ' ').Trim()

                if ($cell -match '^:?-+:?$') {
                    $hasLeadingColon = $cell.StartsWith(':')
                    $hasTrailingColon = $cell.EndsWith(':')
                    $cell = '---'
                    if ($hasLeadingColon) {
                        $cell = ":$cell"
                    }
                    if ($hasTrailingColon) {
                        $cell = "${cell}:"
                    }
                }

                $cells += $cell
            }

            "| $($cells -join ' | ') |"
        }
        else {
            $trimmedRight
        }
    }

    return ($normalizedLines -join "`n").TrimEnd("`n")
}
