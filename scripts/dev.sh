#!/usr/bin/env bash
set -euo pipefail

readonly DEFAULT_FD_SOFT_TARGET=8192
readonly DEFAULT_HEALTH_TIMEOUT_COLD_SEC=60
readonly DEFAULT_HEALTH_TIMEOUT_WARM_SEC=20
readonly DEFAULT_STARTUP_MODE="cold"
readonly DEFAULT_INOTIFY_INSTANCES_TARGET=256
readonly DEFAULT_INOTIFY_WATCHES_TARGET=16384
readonly DEFAULT_INOTIFY_INSTANCES_PATH="/proc/sys/fs/inotify/max_user_instances"
readonly DEFAULT_INOTIFY_WATCHES_PATH="/proc/sys/fs/inotify/max_user_watches"

CHILD_PIDS=()
STARTUP_STATE="init"
STARTUP_PROFILE="cold"
HEALTH_TIMEOUT_SEC=""
LAST_STARTED_PID=""
INOTIFY_CONSTRAINED=0
INOTIFY_REASON=""
FRONTEND_LOG=""
FRONTEND_RESTARTS_USED=0

set_state() {
  STARTUP_STATE="$1"
  echo "STATE: $STARTUP_STATE"
}

is_positive_int() {
  [[ "$1" =~ ^[0-9]+$ ]] && [ "$1" -gt 0 ]
}

require_positive_int() {
  local value="$1"
  local name="$2"
  if ! is_positive_int "$value"; then
    echo "ERROR: $name must be a positive integer (received: '$value')" >&2
    return 1
  fi
}

resolve_health_timeout() {
  local mode_raw="${LIT_LEDGER_DEV_STARTUP_MODE:-$DEFAULT_STARTUP_MODE}"
  local mode
  mode="$(printf '%s' "$mode_raw" | tr '[:upper:]' '[:lower:]')"
  local cold_timeout="${LIT_LEDGER_DEV_HEALTH_TIMEOUT_COLD_SEC:-$DEFAULT_HEALTH_TIMEOUT_COLD_SEC}"
  local warm_timeout="${LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC:-$DEFAULT_HEALTH_TIMEOUT_WARM_SEC}"

  require_positive_int "$cold_timeout" "LIT_LEDGER_DEV_HEALTH_TIMEOUT_COLD_SEC"
  require_positive_int "$warm_timeout" "LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC"

  case "$mode" in
    cold)
      STARTUP_PROFILE="cold"
      HEALTH_TIMEOUT_SEC="$cold_timeout"
      ;;
    warm)
      STARTUP_PROFILE="warm"
      HEALTH_TIMEOUT_SEC="$warm_timeout"
      ;;
    *)
      echo "ERROR: LIT_LEDGER_DEV_STARTUP_MODE must be 'cold' or 'warm' (received: '$mode_raw')" >&2
      return 1
      ;;
  esac
}

ensure_required_commands() {
  local backend_only="${1:?backend_only required}"
  local required=(go curl)
  if [ "$backend_only" = false ]; then
    required+=(npm)
  fi

  local cmd
  for cmd in "${required[@]}"; do
    if ! command -v "$cmd" >/dev/null 2>&1; then
      echo "ERROR: required command not found: $cmd" >&2
      return 1
    fi
  done
}

ensure_fd_limit() {
  local os_name
  os_name="$(uname -s 2>/dev/null || echo unknown)"
  case "$os_name" in
    Linux|Darwin) ;;
    *)
      echo "Skipping FD preflight on unsupported OS: $os_name"
      return 0
      ;;
  esac

  local target="${LIT_LEDGER_DEV_FD_SOFT_TARGET:-$DEFAULT_FD_SOFT_TARGET}"
  require_positive_int "$target" "LIT_LEDGER_DEV_FD_SOFT_TARGET"

  local soft hard
  soft="$(ulimit -Sn 2>/dev/null || true)"
  hard="$(ulimit -Hn 2>/dev/null || true)"

  if [ -z "$soft" ] || [ -z "$hard" ]; then
    echo "ERROR: unable to read open-file limits via ulimit" >&2
    return 1
  fi

  if [ "$soft" = "unlimited" ]; then
    echo "FD preflight: soft limit already unlimited"
    return 0
  fi

  if ! is_positive_int "$soft"; then
    echo "ERROR: unsupported soft FD limit value from ulimit: '$soft'" >&2
    return 1
  fi

  if [ "$hard" != "unlimited" ] && ! is_positive_int "$hard"; then
    echo "ERROR: unsupported hard FD limit value from ulimit: '$hard'" >&2
    return 1
  fi

  if [ "$soft" -ge "$target" ]; then
    echo "FD preflight: soft limit $soft satisfies target $target"
    return 0
  fi

  local desired="$target"
  if [ "$hard" != "unlimited" ] && [ "$hard" -lt "$desired" ]; then
    desired="$hard"
  fi

  if [ "$desired" -gt "$soft" ]; then
    if ulimit -Sn "$desired" 2>/dev/null; then
      echo "FD preflight: raised soft limit from $soft to $desired"
      soft="$desired"
    else
      echo "FD preflight: unable to raise soft limit automatically (soft=$soft hard=$hard target=$target)" >&2
    fi
  fi

  soft="$(ulimit -Sn 2>/dev/null || true)"
  if [ "$soft" = "unlimited" ]; then
    echo "FD preflight: soft limit is unlimited after adjustment"
    return 0
  fi

  if ! is_positive_int "$soft"; then
    echo "ERROR: soft FD limit became unparsable after adjustment: '$soft'" >&2
    return 1
  fi

  if [ "$soft" -lt "$target" ]; then
    echo "ERROR: open-file soft limit ($soft) is below required target ($target)." >&2
    echo "Remediation:" >&2
    echo "  1) Current hard limit: $hard" >&2
    echo "  2) Try current shell: ulimit -n $target" >&2
    echo "  3) Linux (persistent): update /etc/security/limits.conf and ensure pam_limits is enabled" >&2
    echo "  4) macOS (persistent): use launchctl to raise maxfiles soft/hard limits" >&2
    echo "  5) Re-run this script after increasing limits" >&2
    return 1
  fi
}

# _is_truthy_env <varname>
# Generalized version of vite_polling_user_truthy: returns 0 (true) iff the
# named env var (looked up indirectly) lowercases to one of the literals
# web/vite.config.ts:6 treats as truthy: ["1","true","yes"]. Any other
# value, including unset/empty, returns non-zero. This is the single
# source-of-truth helper for every "is this knob enabled?" gate in the
# script -- so a user who exports `LIT_LEDGER_DEV_AUTO_POLLING=true` or
# `LIT_LEDGER_DEV_EMFILE_RESTART=yes` gets the obvious behavior instead of
# silently disabling the feature (the previous `=1`-only check made
# `=true` parse as falsy, which is the opposite of any sane reading).
# MUST agree byte-for-byte with vite_polling_user_truthy and with
# vite.config.ts so the truthy table is unified across the script.
#
# H1 (round-10): lowercase via parameter expansion `${raw,,}` instead of
# `$(printf '%s' "$raw" | tr ...)`. Bash's command substitution strips
# trailing newlines, so the prior `$( )` form would fold $'yes\n' into
# "yes" and return truthy -- but JS does NOT trim and does NOT strip
# trailing newlines (`"yes\n".toLowerCase()` = `"yes\n"` which is NOT in
# the truthy set). The parameter-expansion form preserves every byte of
# $raw so Bash and JS agree on $'yes\n', $' yes ', $'\nyes', etc. (all
# falsy). Requires bash >= 4.0; the repo already requires >= 3.2 via
# `printf -v` and >= 4 via process substitution `>(tee ...)`, and the
# devcontainer ships 5.2.
_is_truthy_env() {
  local name="${1:?env var name required}"
  local raw="${!name-}"
  if [ -z "$raw" ]; then
    return 1
  fi
  # Pure parameter expansion: no command substitution, no whitespace
  # stripping. Preserves leading/trailing/embedded whitespace and any
  # other bytes verbatim, then performs case-insensitive lowering.
  local lowered="${raw,,}"
  case "$lowered" in
    1|true|yes) return 0 ;;
    *) return 1 ;;
  esac
}

# _is_truthy_env_default_on <varname>
# Companion to _is_truthy_env for "default-enabled" knobs (the feature is
# on unless the user explicitly disables it). Returns 0 (enabled) when
# the env var is unset/empty OR when its lowercased value is one of
# 1|true|yes; returns non-zero (disabled) on any explicit falsy literal
# (0|false|no|off|...). Used for LIT_LEDGER_DEV_AUTO_POLLING and
# LIT_LEDGER_DEV_EMFILE_RESTART so `=true` / `=yes` enable the feature instead
# of silently disabling it (the previous `=1`-only check was a sharp
# foot-gun for users who reasonably expected `=true` to mean "on").
#
# H1 (round-10): same parameter-expansion fix as _is_truthy_env -- a
# value like $'yes\n' must NOT pass through a `$( )` newline-stripping
# substitution and falsely register as truthy. Even though this helper
# defaults to ON for unset/empty (so the practical hazard is narrower),
# the contract still must agree byte-for-byte with vite.config.ts so a
# value like $'1\r' is treated as the foreign-string disabling literal
# (return 1), matching what JS would do.
_is_truthy_env_default_on() {
  local name="${1:?env var name required}"
  local raw="${!name-}"
  if [ -z "$raw" ]; then
    return 0
  fi
  local lowered="${raw,,}"
  case "$lowered" in
    1|true|yes) return 0 ;;
    *) return 1 ;;
  esac
}

# vite_polling_user_truthy
# Returns 0 (true) iff $LIT_LEDGER_VITE_USE_POLLING (lowercased) is one of
# the values that web/vite.config.ts:6 treats as truthy:
#   ["1", "true", "yes"].includes(value.toLowerCase())
# An unset/empty value or any other string returns non-zero (false).
# This MUST mirror the JS check character-for-character so Bash gates
# (auto-fallback skip / EMFILE-restart skip) agree with what Vite will
# actually do at runtime. Otherwise a falsy value like "0" or "false"
# tricks Bash into honoring "user opted in" while Vite proceeds to
# native watching and crashes. Implemented as a thin alias over
# _is_truthy_env so the truthy table lives in exactly one place.
vite_polling_user_truthy() {
  _is_truthy_env LIT_LEDGER_VITE_USE_POLLING
}

# read_proc_int <path>
# Three-state contract:
#   - file missing/unreadable: return 1, silent (caller decides how to treat absence)
#   - file present but contents are not a positive integer (e.g. "0", negative,
#     empty, non-numeric, or intra-line whitespace like "5 6 7"): return 0 with
#     stdout set to literal "0" AND emit a loud WARN to stderr naming the raw
#     contents -- callers treat this as "constrained, value unknowable from
#     kernel knobs"
#   - file with positive integer: return 0 with that integer
#
# Robustness:
#   - Multi-line files (e.g. corrupted "5\n0\n0\n") use ONLY the first line --
#     bash arithmetic on a concatenated "500" would silently mis-classify as
#     unconstrained when the true first-line value 5 is constrained.
#   - Intra-line whitespace ("5 6 7\n") MUST NOT be silently collapsed into
#     "567" via `tr -d`. We trim ONLY leading and trailing whitespace from the
#     first line, then validate. Real proc files never embed spaces, but the
#     public test-hook envs make this user-reachable, and the documented
#     contract says "single positive integer".
#   - Absurdly long values (>18 digits, beyond int64) are treated as
#     unconstrained (return the raw value as the loud-warn output is reserved
#     for non-positive). We bypass the is_positive_int check and emit a
#     specific overflow note rather than letting `[ "$x" -gt N ]` print
#     "integer expression expected" to stderr from a downstream caller.
read_proc_int() {
  local path="${1:?path required}"
  if [ ! -r "$path" ]; then
    return 1
  fi
  local raw first value
  raw="$(cat -- "$path" 2>/dev/null || true)"
  first="$(printf '%s' "$raw" | head -n 1)"
  # Trim leading whitespace, then trailing whitespace. Embedded whitespace
  # (e.g. "5 6 7") is preserved so the validation regex below rejects it.
  value="${first#"${first%%[![:space:]]*}"}"
  value="${value%"${value##*[![:space:]]}"}"
  # Overflow guard: cap at 18 digits (max int64 is 19 digits, signed int64
  # is also 19 with leading '9'). 18 keeps us comfortably inside int64
  # without risking sign-bit edge cases on `[ ]` arithmetic.
  if [ "${#value}" -gt 18 ] && [[ "$value" =~ ^[0-9]+$ ]]; then
    echo "WARN: proc file '$path' contains absurdly large value (${#value} digits); treating as unconstrained" >&2
    printf '999999999999999999\n'
    return 0
  fi
  if [[ "$value" =~ ^[0-9]+$ ]] && is_positive_int "$value"; then
    printf '%s\n' "$value"
    return 0
  fi
  echo "WARN: proc file '$path' contents non-positive-integer (raw='$raw'); treating as constrained=0" >&2
  printf '0\n'
  return 0
}

# _proc_raw_snippet <path>
# Reads up to the first 64 bytes of a proc-style file and emits a single-line
# repr suitable for embedding in a diagnostic message: newlines become \n,
# carriage returns become \r, tabs become \t. Used to disambiguate the literal
# "0" sentinel value reported by read_proc_int -- without the snippet, the
# operator cannot tell whether the kernel knob said `0`, `-5`, `abc`, or empty.
#
# L2 (round-10): when the file is larger than 64 bytes, append a literal
# "..." marker so operators see truncation explicitly instead of mistaking
# the snippet for the file's full contents. We probe by reading 65 bytes
# (one past the snippet boundary) and comparing length against the 64-byte
# snippet -- if the 65-byte read is strictly longer, more data exists.
_proc_raw_snippet() {
  local path="${1:?path required}"
  if [ ! -r "$path" ]; then
    printf '<unreadable>\n'
    return 0
  fi
  local raw probe suffix=""
  raw="$(head -c 64 -- "$path" 2>/dev/null || true)"
  probe="$(head -c 65 -- "$path" 2>/dev/null || true)"
  if [ "${#probe}" -gt "${#raw}" ]; then
    suffix="..."
  fi
  raw="${raw//$'\n'/\\n}"
  raw="${raw//$'\r'/\\r}"
  raw="${raw//$'\t'/\\t}"
  printf '%s%s\n' "$raw" "$suffix"
}

ensure_inotify_capacity() {
  INOTIFY_CONSTRAINED=0
  INOTIFY_REASON=""

  local os_name
  os_name="$(uname -s 2>/dev/null || echo unknown)"
  if [ "$os_name" != "Linux" ]; then
    return 0
  fi

  local instances_target="${LIT_LEDGER_DEV_INOTIFY_INSTANCES_TARGET:-$DEFAULT_INOTIFY_INSTANCES_TARGET}"
  local watches_target="${LIT_LEDGER_DEV_INOTIFY_WATCHES_TARGET:-$DEFAULT_INOTIFY_WATCHES_TARGET}"
  require_positive_int "$instances_target" "LIT_LEDGER_DEV_INOTIFY_INSTANCES_TARGET"
  require_positive_int "$watches_target" "LIT_LEDGER_DEV_INOTIFY_WATCHES_TARGET"

  local instances_path="${LIT_LEDGER_DEV_INOTIFY_INSTANCES_PATH:-$DEFAULT_INOTIFY_INSTANCES_PATH}"
  local watches_path="${LIT_LEDGER_DEV_INOTIFY_WATCHES_PATH:-$DEFAULT_INOTIFY_WATCHES_PATH}"

  local instances_value watches_value
  instances_value="$(read_proc_int "$instances_path" || true)"
  watches_value="$(read_proc_int "$watches_path" || true)"

  # L1: when read_proc_int returned its sentinel "0" (file unreadable yields
  # an empty string and no constraint flagged), fold the raw on-disk snippet
  # into the reason so operators can distinguish `0`, `-5`, `abc`, empty.
  local instances_reason watches_reason
  instances_reason="max_user_instances=${instances_value} (target ${instances_target})"
  if [ "${instances_value:-}" = "0" ]; then
    instances_reason="max_user_instances=0 (raw='$(_proc_raw_snippet "$instances_path")') < target=${instances_target}"
  fi
  watches_reason="max_user_watches=${watches_value} (target ${watches_target})"
  if [ "${watches_value:-}" = "0" ]; then
    watches_reason="max_user_watches=0 (raw='$(_proc_raw_snippet "$watches_path")') < target=${watches_target}"
  fi

  if [ -n "$instances_value" ] && [ "$instances_value" -lt "$instances_target" ]; then
    INOTIFY_CONSTRAINED=1
    INOTIFY_REASON="$instances_reason"
    echo "WARN: inotify $instances_reason" >&2
    echo "      Remediation: sudo sysctl -w fs.inotify.max_user_instances=512" >&2
  fi

  if [ -n "$watches_value" ] && [ "$watches_value" -lt "$watches_target" ]; then
    INOTIFY_CONSTRAINED=1
    if [ -n "$INOTIFY_REASON" ]; then
      INOTIFY_REASON="$INOTIFY_REASON; $watches_reason"
    else
      INOTIFY_REASON="$watches_reason"
    fi
    echo "WARN: inotify $watches_reason" >&2
    echo "      Remediation: sudo sysctl -w fs.inotify.max_user_watches=524288" >&2
  fi

  return 0
}

apply_watcher_fallback() {
  if [ "${INOTIFY_CONSTRAINED:-0}" != "1" ]; then
    return 0
  fi
  # L1: LIT_LEDGER_DEV_AUTO_POLLING uses the unified truthy table. Default is
  # ON (auto-fallback engaged when constrained); any of 1|true|yes keeps
  # it on; any explicit falsy literal (0|false|no|off|anything-else)
  # disables it. This unifies the byte-for-byte truthy semantics with
  # vite.config.ts:6 so users get the obvious behavior from `=true`.
  if ! _is_truthy_env_default_on LIT_LEDGER_DEV_AUTO_POLLING; then
    return 0
  fi
  # C2: only honor user-set values that Vite itself will treat as truthy.
  # A falsy literal (e.g. "0", "false", "off") on a constrained kernel
  # would silently bypass auto-fallback and let Vite crash with EMFILE.
  # The script's job is reliability, not stubborn obedience that crashes.
  if vite_polling_user_truthy; then
    return 0
  fi
  local old="${LIT_LEDGER_VITE_USE_POLLING:-}"
  export LIT_LEDGER_VITE_USE_POLLING=1
  # L3: WARN: prefix matches the prevailing diagnostic voice in dev.sh
  # (every other warn-level message in this file uses `WARN:`; the prior
  # `Watcher fallback:` prefix was the only outlier). Operators grep for
  # WARN| ERROR in CI logs; keeping the prefix uniform avoids missed
  # signal. The original "Watcher fallback:" wording survives as the
  # message body so the log line remains self-describing.
  if [ -n "$old" ]; then
    # L3 (round-10): name the operator escape hatch in the override line
    # so the operator who truly wants their falsy value honored knows the
    # one-flag remediation without needing to read the docs.
    echo "WARN: watcher fallback overriding LIT_LEDGER_VITE_USE_POLLING='$old' (interpreted as falsy by Vite) -> '1' due to constrained inotify ($INOTIFY_REASON) (set LIT_LEDGER_DEV_AUTO_POLLING=0 to disable this override)" >&2
  else
    echo "WARN: watcher fallback -- inotify constrained, auto-enabling LIT_LEDGER_VITE_USE_POLLING=1 ($INOTIFY_REASON)" >&2
  fi
}

# frontend_log_has_emfile <log_path>
# Returns 0 iff the log contains the exact Vite watcher-error shape on a
# single line: `EMFILE: ...watch ` or `ENOSPC: ...watch `. The literal `: `
# after the errno and the trailing whitespace after `watch` are required so
# we don't false-match substrings like "stopwatcher", "rewatch", or
# "EMFILE encountered while opening fd" (which embed `EMFILE` / `watch` but
# never form Vite's actual error line). Vite always emits e.g.:
#   `Error: EMFILE: too many open files, watch '/path'`
#   `Error: ENOSPC: System limit for number of file watchers reached, watch '/path'`
# Discriminates grep runtime errors (exit >=2) from "no match" (exit 1) per
# repo _contract_run_grep_presence.
frontend_log_has_emfile() {
  local log_path="${1:?log_path required}"
  if [ ! -f "$log_path" ]; then
    return 1
  fi
  # M1: state-preserving errexit guard. Unconditionally `set -e` at the end
  # would leak errexit ON to a caller who sourced dev.sh with errexit OFF
  # (e.g. an interactive shell or test harness). Snapshot $- (which contains
  # 'e' iff errexit is currently on), suppress errexit only for the grep
  # whose non-zero exit is informational (1=no match), then restore the
  # original state byte-for-byte.
  local _saved_e=$-
  set +e
  grep -E -q '(EMFILE|ENOSPC):.*[[:space:]]watch[[:space:]]' "$log_path"
  local rc=$?
  case "$_saved_e" in *e*) set -e ;; esac
  case "$rc" in
    0) return 0 ;;
    1) return 1 ;;
    *)
      echo "ERROR: frontend_log_has_emfile: grep failed (exit=$rc) on $log_path" >&2
      return 1
      ;;
  esac
}

find_free_port() {
  local start="${1:?start port required}"
  local port="$start"
  local attempts=0

  while [ "$attempts" -lt 100 ]; do
    if [ "$port" -gt 65535 ]; then
      echo "ERROR: port search exceeded valid range (65535)" >&2
      return 1
    fi
    if (echo >/dev/tcp/127.0.0.1/"$port") 2>/dev/null; then
      port=$((port + 1))
      attempts=$((attempts + 1))
      continue
    fi

    if command -v python3 >/dev/null 2>&1; then
      if python3 -c "
import socket, sys
s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
try:
    s.bind(('127.0.0.1', int(sys.argv[1])))
    s.close()
    sys.exit(0)
except OSError:
    s.close()
    sys.exit(1)
" "$port" 2>/dev/null; then
        echo "$port"
        return 0
      else
        port=$((port + 1))
        attempts=$((attempts + 1))
        continue
      fi
    fi

    echo "$port"
    return 0
  done

  echo "ERROR: could not find a free port after 100 attempts starting at $start" >&2
  return 1
}

wait_healthy() {
  local api_port="${1:?api_port required}"
  local backend_pid="${2:?backend_pid required}"
  local timeout_sec="${3:?timeout_sec required}"

  require_positive_int "$timeout_sec" "health timeout"

  if ! command -v curl >/dev/null 2>&1; then
    echo "ERROR: curl is required but not installed" >&2
    return 1
  fi

  local started_at=$SECONDS

  printf "Waiting for API server to be healthy"
  while true; do
    if ! kill -0 "$backend_pid" 2>/dev/null; then
      local backend_exit
      # M1: state-preserving errexit guard around the `wait` whose non-zero
      # status is the very thing we want to capture. Restoring the prior
      # errexit state (instead of unconditional `set -e`) keeps the caller's
      # contract intact when wait_healthy is sourced under `set +e`.
      local _saved_e=$-
      set +e
      wait "$backend_pid"
      backend_exit=$?
      case "$_saved_e" in *e*) set -e ;; esac

      printf " FAILED\n" >&2
      echo "ERROR: backend process exited before becoming healthy (pid=$backend_pid, exit=$backend_exit, state=$STARTUP_STATE)" >&2
      return 1
    fi

    if curl -sf "http://localhost:${api_port}/api/health" >/dev/null 2>&1; then
      printf " ready!\n"
      return 0
    fi

    if [ $((SECONDS - started_at)) -ge "$timeout_sec" ]; then
      printf " TIMEOUT\n" >&2
      echo "ERROR: API server did not become healthy within ${timeout_sec}s (profile=$STARTUP_PROFILE, state=$STARTUP_STATE)" >&2
      return 1
    fi

    printf "."
    sleep 0.5
  done
}

print_clickable_url() {
  local url="${1:?url required}"
  printf '\e]8;;%s\e\\%s\e]8;;\e\\\n' "$url" "$url"
}

# _reap_pid_or_group <pid>
# Best-effort terminate <pid> and any siblings in its process group.
# Tries the process-group kill first (works when start_backend/start_frontend
# created the group via setsid) and ALWAYS attempts the direct-PID kill as
# a fallback so the dead child is reaped even on hosts that lack `setsid`
# (older macOS toolchains, BusyBox-only minimal containers). Returns 0
# unconditionally because the only valid post-condition is "we tried";
# callers verify reapness via `kill -0` or `wait`. Mirrors the chain used
# by cleanup(); the EMFILE-restart path in monitor_children calls this
# helper to keep the two reap sites byte-for-byte equivalent (M2).
# shellcheck disable=SC2317,SC2329  # Invoked from trap-cleanup and EMFILE branch.
_reap_pid_or_group() {
  local pid="${1:?pid required}"
  kill -- -"$pid" 2>/dev/null || true
  kill "$pid" 2>/dev/null || true
  return 0
}

# shellcheck disable=SC2317,SC2329  # Invoked indirectly via trap in main.
cleanup() {
  local pid
  for pid in "${CHILD_PIDS[@]}"; do
    if kill -0 "$pid" 2>/dev/null; then
      # Group-kill first (when setsid created a group), direct-kill fallback.
      _reap_pid_or_group "$pid"
    fi
  done
  if [ -n "$FRONTEND_LOG" ] && [ -f "$FRONTEND_LOG" ]; then
    rm -f "$FRONTEND_LOG"
  fi
}

start_backend() {
  local api_port="${1:?api_port required}"

  # setsid creates a new process group so cleanup can kill go run's child processes
  if command -v setsid >/dev/null 2>&1; then
    setsid env PORT="$api_port" go run -tags fts5 ./cmd/server &
  else
    PORT="$api_port" go run -tags fts5 ./cmd/server &
  fi

  local backend_pid=$!
  CHILD_PIDS+=("$backend_pid")
  LAST_STARTED_PID="$backend_pid"
}

# _create_frontend_log
# Allocates the temp file FRONTEND_LOG points at, with explicit error
# attribution when mktemp fails (typically: $TMPDIR is read-only, full,
# or does not exist). Without this wrapper, the failure surfaces as a
# generic "mktemp: failed to create ..." line immediately followed by
# `set -e`-induced abort, with no hint that $TMPDIR is the culprit.
# Returns 0 with the new path on stdout; returns 1 with a context-rich
# WARN: message on stderr.
_create_frontend_log() {
  local tmpdir="${TMPDIR:-/tmp}"
  local path
  if ! path="$(mktemp "${tmpdir}/lit-ledger-dev-frontend.XXXXXX.log" 2>/dev/null)"; then
    echo "ERROR: failed to create FRONTEND_LOG under TMPDIR=${tmpdir} (mktemp failed; check that the directory exists and is writable)" >&2
    return 1
  fi
  printf '%s\n' "$path"
  return 0
}

start_frontend() {
  local api_port="${1:?api_port required}"
  local vite_port="${2:?vite_port required}"
  local log_path="${3:-}"

  # Build the inner bash -c command via printf %q so paths/ports cannot break
  # quoting even if $TMPDIR or other inputs contain single quotes / spaces.
  local inner_cmd
  if [ -n "$log_path" ]; then
    local q_log q_api q_port
    printf -v q_log '%q' "$log_path"
    printf -v q_api '%q' "$api_port"
    printf -v q_port '%q' "$vite_port"
    printf -v inner_cmd 'exec > >(tee -a %s) 2>&1; cd web && LIT_LEDGER_API_PORT=%s exec npm run dev -- --port %s --strictPort false' \
      "$q_log" "$q_api" "$q_port"
  else
    local q_api q_port
    printf -v q_api '%q' "$api_port"
    printf -v q_port '%q' "$vite_port"
    printf -v inner_cmd 'cd web && LIT_LEDGER_API_PORT=%s exec npm run dev -- --port %s --strictPort false' \
      "$q_api" "$q_port"
  fi

  if command -v setsid >/dev/null 2>&1; then
    setsid bash -c "$inner_cmd" &
  else
    bash -c "$inner_cmd" &
  fi

  local frontend_pid=$!
  CHILD_PIDS+=("$frontend_pid")
  LAST_STARTED_PID="$frontend_pid"
}

monitor_children() {
  local backend_pid="${1:?backend_pid required}"
  local frontend_pid="${2:-}"
  local frontend_log="${3:-}"
  local api_port="${4:-}"
  local vite_port="${5:-}"

  while true; do
    if ! kill -0 "$backend_pid" 2>/dev/null; then
      local backend_exit
      # M1: state-preserving errexit guard. See frontend_log_has_emfile for
      # rationale. Without this, sourcing monitor_children with `set +e`
      # would silently flip errexit ON via the trailing `set -e`.
      local _saved_e=$-
      set +e
      wait "$backend_pid"
      backend_exit=$?
      case "$_saved_e" in *e*) set -e ;; esac
      echo "ERROR: backend process exited unexpectedly (pid=$backend_pid, exit=$backend_exit, state=$STARTUP_STATE)" >&2
      return 1
    fi

    if [ -n "$frontend_pid" ] && ! kill -0 "$frontend_pid" 2>/dev/null; then
      local frontend_exit
      # M1: state-preserving errexit guard around the frontend `wait`.
      local _saved_e2=$-
      set +e
      wait "$frontend_pid"
      frontend_exit=$?
      case "$_saved_e2" in *e*) set -e ;; esac

      # C2: skip restart only if user already truly opted into polling.
      # If they set a falsy value (e.g. "0") we still proceed -- they
      # cannot have polling already running, so the EMFILE is real.
      # L1: LIT_LEDGER_DEV_EMFILE_RESTART honors the unified truthy table
      # (1|true|yes enables; everything else, including unset, defaults to
      # enabled because the *feature default* is on). We test the disable
      # path by checking for an explicit-falsy value via _is_truthy_env.
      if [ "$frontend_exit" -ne 0 ] \
        && _is_truthy_env_default_on LIT_LEDGER_DEV_EMFILE_RESTART \
        && [ "$FRONTEND_RESTARTS_USED" -eq 0 ] \
        && ! vite_polling_user_truthy \
        && [ -n "$frontend_log" ] \
        && frontend_log_has_emfile "$frontend_log"; then
        local _emfile_old="${LIT_LEDGER_VITE_USE_POLLING:-}"
        if [ -n "$_emfile_old" ]; then
          echo "WARN: frontend exited with EMFILE/ENOSPC watcher error -- overriding LIT_LEDGER_VITE_USE_POLLING='$_emfile_old' (interpreted as falsy by Vite) -> '1' for one-shot restart" >&2
        else
          echo "WARN: frontend exited with EMFILE/ENOSPC watcher error -- retrying once with LIT_LEDGER_VITE_USE_POLLING=1" >&2
        fi
        export LIT_LEDGER_VITE_USE_POLLING=1
        local old_frontend_pid="$frontend_pid"
        # M2: reap the dead frontend's process group BEFORE truncating the
        # log. A buffered tee in the dead group could otherwise flush its
        # cached EMFILE bytes back into the freshly truncated log AFTER the
        # restarted frontend takes over -- producing a spurious "second
        # EMFILE detected" on the next supervisor pass. Order matters:
        # group-kill -> brief drain -> wait -> truncate -> restart.
        # M2 (round 8): use _reap_pid_or_group so the direct-PID kill
        # fallback fires when setsid is unavailable (older macOS / minimal
        # containers). Previously this site ONLY did `kill -- -PID`, which
        # is a no-op on a non-leader pid -- the dead child would never be
        # reaped on hosts that lack setsid, leaking a zombie.
        _reap_pid_or_group "$old_frontend_pid"
        # Tiny drain window so the kernel can deliver SIGTERM to tee/npm
        # and flush their buffers into the (still old) log. 50ms is ample
        # on Linux/macOS and unobservable to humans.
        sleep 0.05
        wait "$old_frontend_pid" 2>/dev/null || true
        : >"$frontend_log"
        set_state "frontend_restart_emfile"
        start_frontend "$api_port" "$vite_port" "$frontend_log"
        frontend_pid="$LAST_STARTED_PID"
        FRONTEND_RESTARTS_USED=$((FRONTEND_RESTARTS_USED + 1))
        # Prune the dead frontend pid from CHILD_PIDS so cleanup never tries to
        # kill a recycled pid on long-lived shells. set -u-safe: we rebuild
        # the array element-by-element rather than via fragile pattern subst.
        local _kept=() _p
        for _p in "${CHILD_PIDS[@]}"; do
          if [ -n "$_p" ] && [ "$_p" != "$old_frontend_pid" ]; then
            _kept+=("$_p")
          fi
        done
        CHILD_PIDS=("${_kept[@]+"${_kept[@]}"}")
        set_state "running"
        continue
      fi

      echo "ERROR: frontend process exited unexpectedly (pid=$frontend_pid, exit=$frontend_exit, state=$STARTUP_STATE)" >&2
      return 1
    fi

    sleep 1
  done
}

main() {
  local backend_only=false

  while [ $# -gt 0 ]; do
    case "$1" in
      --backend-only) backend_only=true; shift ;;
      *) echo "Unknown option: $1" >&2; exit 1 ;;
    esac
  done

  trap cleanup EXIT INT TERM

  set_state "preflight"
  ensure_required_commands "$backend_only"
  ensure_fd_limit
  ensure_inotify_capacity
  apply_watcher_fallback

  resolve_health_timeout
  local health_timeout="$HEALTH_TIMEOUT_SEC"
  echo "Startup timeout policy: profile=$STARTUP_PROFILE timeout=${health_timeout}s"

  set_state "select_ports"
  local api_port
  api_port=$(find_free_port 8080)
  echo "API port: $api_port"

  local vite_port=""
  if [ "$backend_only" = false ]; then
    vite_port=$(find_free_port 5173)
    echo "Vite port: $vite_port"
  fi

  set_state "start_backend"
  local backend_pid
  start_backend "$api_port"
  backend_pid="$LAST_STARTED_PID"

  set_state "wait_backend_healthy"
  wait_healthy "$api_port" "$backend_pid" "$health_timeout"

  local frontend_pid=""
  if [ "$backend_only" = false ]; then
    # L3: bracket form `mktemp <template>` is portable across GNU and BSD
    # mktemp -- both honor the literal template (preserving the `.log`
    # suffix). The `-t prefix` form on BSD treats `prefix` as a literal
    # prefix and appends a random suffix without preserving `.log`.
    # M3: explicit error attribution. A read-only or non-existent $TMPDIR
    # would otherwise surface as mktemp's raw stderr ("mktemp: failed to
    # create file via template ...") immediately followed by `set -e`-
    # induced abort, leaving the operator to chase a generic shell error.
    # Wrap with a context-rich message naming the env var and the path so
    # the remediation (export TMPDIR=/tmp) is one read away.
    FRONTEND_LOG="$(_create_frontend_log)" || return 1
    set_state "start_frontend"
    start_frontend "$api_port" "$vite_port" "$FRONTEND_LOG"
    frontend_pid="$LAST_STARTED_PID"
  fi

  set_state "running"
  if [ "$backend_only" = true ]; then
    print_clickable_url "http://localhost:${api_port}"
  else
    print_clickable_url "http://localhost:${vite_port}"
  fi

  monitor_children "$backend_pid" "$frontend_pid" "$FRONTEND_LOG" "$api_port" "$vite_port"
}

if [[ "${BASH_SOURCE[0]}" == "${0}" ]]; then
  main "$@"
fi
