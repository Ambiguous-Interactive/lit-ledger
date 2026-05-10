#!/usr/bin/env bash
# otel-bundled-env.sh -- Shared truthy/falsy parser for the bundled-OTEL
# launcher wrappers (scripts/dev.sh, scripts/dev-deps-up.sh).
#
# Sourced (not executed) by both wrappers so the truthy/falsy alias set
# matches the in-process Go parser at internal/observability/otel.go::
# parseLitLedgerBool. A divergence between the shell wrappers and the Go
# runtime caused a silent regression where shell skipped collector
# startup but the Go runtime fell back to default true and tried to
# export to a never-started collector. The Go-side bool-env contract
# test pins both sides to the same canonical alias set.
#
# Whitespace-trimmed, case-insensitive. Empty input is treated as
# "unset"; both helpers return non-zero for empty so the caller picks
# its own default.
#
# Usage:
#   source "$REPO_ROOT/scripts/lib/otel-bundled-env.sh"
#   if is_falsy_bool "${LIT_LEDGER_OTEL_BUNDLED-}"; then
#     # opt-out
#   fi

# Truthy alias set kept in lockstep with litLedgerBoolTruthy in
# internal/observability/otel.go.
__OTEL_BUNDLED_ENV_TRUTHY=("1" "true" "t" "yes" "y" "on")

# Falsy alias set kept in lockstep with litLedgerBoolFalsy in
# internal/observability/otel.go.
__OTEL_BUNDLED_ENV_FALSY=("0" "false" "f" "no" "n" "off")

__otel_bundled_env_normalize() {
  # Trim ALL whitespace (leading, trailing, embedded) before lowercasing
  # so values like " false " and "FALSE\n" both match the falsy set —
  # the Go side trims via strings.TrimSpace; bash here uses parameter
  # expansion + tr to avoid an `xargs` fork on every read.
  local raw="${1-}"
  raw="${raw//[[:space:]]/}"
  printf '%s' "$raw" | tr '[:upper:]' '[:lower:]'
}

is_truthy_bool() {
  local v
  v="$(__otel_bundled_env_normalize "${1-}")"
  [ -n "$v" ] || return 1
  local candidate
  for candidate in "${__OTEL_BUNDLED_ENV_TRUTHY[@]}"; do
    if [ "$v" = "$candidate" ]; then
      return 0
    fi
  done
  return 1
}

is_falsy_bool() {
  local v
  v="$(__otel_bundled_env_normalize "${1-}")"
  [ -n "$v" ] || return 1
  local candidate
  for candidate in "${__OTEL_BUNDLED_ENV_FALSY[@]}"; do
    if [ "$v" = "$candidate" ]; then
      return 0
    fi
  done
  return 1
}
