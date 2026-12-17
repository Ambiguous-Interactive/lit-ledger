#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat <<'EOF'
Usage:
  PWSH_PROBE_TIMEOUT_SECONDS=<seconds> bash scripts/run-pwsh.sh --check
  bash scripts/run-pwsh.sh --check
  bash scripts/run-pwsh.sh <pwsh arguments>

Examples:
  PWSH_PROBE_TIMEOUT_SECONDS=30 bash scripts/run-pwsh.sh --check
  bash scripts/run-pwsh.sh --check
  bash scripts/run-pwsh.sh -NoProfile -File scripts/lint-llm-instructions.ps1
EOF
}

find_usable_pwsh() {
  local candidate
  local -a candidates=()

  probe_candidate() {
    local binary="$1"
    local timeout_seconds="${PWSH_PROBE_TIMEOUT_SECONDS:-15}"
    local tmp_script=""

    run_probe() {
      if command -v timeout >/dev/null 2>&1; then
        timeout "$timeout_seconds" "$binary" "$@" >/dev/null 2>&1
        return $?
      fi

      "$binary" "$@" >/dev/null 2>&1
    }

    # Basic startup sanity.
    run_probe -NoProfile -NonInteractive -Command 'exit 0' || return 1

    # Parser API availability is required by check-dev-ps1 lint gates.
    # shellcheck disable=SC2016 # PowerShell variables must remain literal in single-quoted command text.
    run_probe -NoProfile -NonInteractive -Command '$tokens = $null; $errors = $null; [void][System.Management.Automation.Language.Parser]::ParseInput("Write-Output ok", [ref]$tokens, [ref]$errors); if ($errors.Count -gt 0) { exit 1 }' || return 1

    # Script execution is required by dev.ps1 behavioral checks.
    tmp_script="$(mktemp "${TMPDIR:-/tmp}/pwsh-probe.XXXXXX.ps1")" || return 1
    cat >"$tmp_script" <<'EOF'
$ErrorActionPreference = 'Stop'
Write-Output 'pwsh probe ok' | Out-Null
exit 0
EOF

    if ! run_probe -NoProfile -NonInteractive -File "$tmp_script"; then
      rm -f "$tmp_script"
      return 1
    fi

    rm -f "$tmp_script"
  }

  while IFS= read -r candidate; do
    [[ -n "$candidate" ]] || continue
    candidates+=("$candidate")
  done < <(type -aP pwsh 2>/dev/null || command -v pwsh 2>/dev/null || true)

  # Include common locations in case PATH resolution is customized.
  candidates+=("/usr/bin/pwsh" "/usr/local/bin/pwsh")

  local seen=""
  for candidate in "${candidates[@]}"; do
    [[ -x "$candidate" ]] || continue

    # Deduplicate simple repeated paths without external tooling.
    if [[ " $seen " == *" $candidate "* ]]; then
      continue
    fi
    seen+=" $candidate"

    if probe_candidate "$candidate"; then
      printf '%s\n' "$candidate"
      return 0
    fi
  done

  return 1
}

if [[ ${1:-} == "--help" || ${1:-} == "-h" ]]; then
  usage
  exit 0
fi

if [[ ${1:-} == "--check" ]]; then
  if pwsh_bin="$(find_usable_pwsh)"; then
    printf 'usable pwsh: %s (parse+script probes passed)\n' "$pwsh_bin"
    exit 0
  fi

  cat >&2 <<'EOF'
No usable pwsh runtime found.
- Ensure PowerShell is installed and runnable.
- In dev containers, rebuild/reopen to apply devcontainer features.
- If multiple pwsh binaries exist, remove or fix broken ones that crash at startup.
- On slow systems, increase probe timeout (example: PWSH_PROBE_TIMEOUT_SECONDS=30).
EOF
  exit 1
fi

if [[ $# -eq 0 ]]; then
  usage >&2
  exit 2
fi

if ! pwsh_bin="$(find_usable_pwsh)"; then
  cat >&2 <<'EOF'
No usable pwsh runtime found.
Cannot execute PowerShell script.
Try: PWSH_PROBE_TIMEOUT_SECONDS=30 bash scripts/run-pwsh.sh --check
EOF
  exit 1
fi

exec "$pwsh_bin" "$@"
