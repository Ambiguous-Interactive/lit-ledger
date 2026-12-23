#!/usr/bin/env bash
set -euo pipefail

# Sourced helper exposes is_truthy_bool / is_falsy_bool with a
# truthy/falsy alias set kept in lockstep with the Go-side parser at
# internal/observability/otel.go::parseLitLedgerBool. Centralised so a
# wrapper-vs-runtime divergence (shell skips collector but Go defaults
# to true) cannot recur.
# shellcheck source=scripts/lib/otel-bundled-env.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib/otel-bundled-env.sh"
# shellcheck source=scripts/lib/dev-deps-runtime.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib/dev-deps-runtime.sh"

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
# Layer-2 workspace-resolution probe globals. Declared at file scope so any
# call site (including future ones) can read them under `set -u` without
# tripping an unbound-variable error. verify_workspace_packages assigns
# WORKSPACE_PROBE_FAILED_PKG to the first @lit-ledger/* package whose
# `import.meta.resolve` probe exited non-zero, and WORKSPACE_PROBE_LAST_STDERR
# to the captured node stderr (e.g. ERR_MODULE_NOT_FOUND or
# ERR_PACKAGE_PATH_NOT_EXPORTED) so workspace_resolution_diagnostic can
# surface the actual node error to the operator instead of just the package
# name. Both are reset to empty on a successful probe.
# shellcheck disable=SC2034  # Read by workspace_resolution_diagnostic / main()'s verify branch.
WORKSPACE_PROBE_FAILED_PKG=""
# shellcheck disable=SC2034  # Read by workspace_resolution_diagnostic / main()'s verify branch.
WORKSPACE_PROBE_LAST_STDERR=""
# Path to the compiled backend binary. Resolved by resolve_backend_binary_path
# (honors LIT_LEDGER_DEV_BACKEND_BIN, else a unique mktemp path) and built by
# build_backend BEFORE the timed health wait so a cold compile of native deps
# (modernc.org/libc) cannot exceed wait_healthy's readiness timeout. Read by
# start_backend (launch target) and cleanup() (temp-file removal).
# shellcheck disable=SC2034  # Assigned in resolve_backend_binary_path; read by start_backend/cleanup.
BACKEND_BIN=""
# Globals consumed by start_deps_stack / stop_deps_stack / cleanup. Declared
# at file scope so the trap-invoked cleanup() can read them after main()
# returns.
# shellcheck disable=SC2034  # Read by start_deps_stack/main; assignments live in main.
DEPS_MODE="off"
# shellcheck disable=SC2034  # Read by run_dev_deps_doctor to avoid duplicate dumps.
DEV_DEPS_DOCTOR_RAN=0
# shellcheck disable=SC2034  # Read by cleanup() to gate stop_deps_stack.
DEPS_STACK_STARTED=0
# shellcheck disable=SC2034  # Used by start_deps_stack/stop_deps_stack helpers.
DEPS_COMPOSE_FILE="docker/docker-compose.dev-deps.yml"
# shellcheck disable=SC2034  # Resolved by main(); consumed by start_deps_stack/stop_deps_stack.
DEV_REPO_ROOT=""
# shellcheck disable=SC2034  # Read by cleanup() to gate stop_bundled_otel.
OTEL_STACK_STARTED=0
# shellcheck disable=SC2034  # Used by ensure_bundled_otel/stop_bundled_otel helpers.
OTEL_COMPOSE_FILE="docker/docker-compose.yml"
# shellcheck disable=SC2034  # Used by ensure_bundled_otel/stop_bundled_otel helpers.
OTEL_SERVICE_NAME="lit-ledger-otel"

set_state() {
  STARTUP_STATE="$1"
  echo "STATE: $STARTUP_STATE"
}

is_positive_int() {
  [[ "$1" =~ ^[0-9]+$ ]] && [ "$1" -gt 0 ]
}

is_tcp_port() {
  is_positive_int "$1" && [ "$1" -le 65535 ]
}

require_positive_int() {
  local value="$1"
  local name="$2"
  if ! is_positive_int "$value"; then
    echo "ERROR: $name must be a positive integer (received: '$value')" >&2
    return 1
  fi
}

require_tcp_port() {
  local value="$1"
  local name="$2"
  if ! is_tcp_port "$value"; then
    echo "ERROR: $name must be a TCP port between 1 and 65535 (received: '$value')" >&2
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
    # `node` is required in addition to `npm` because the post-install
    # workspace-resolution probe (verify_workspace_packages) shells out to
    # `node --input-type=module -e ...`. A toolchain with `npm` but no
    # `node` on PATH would otherwise fail downstream with a generic
    # `command not found` instead of this targeted pre-flight error.
    required+=(npm node)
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
  local host="${2:-127.0.0.1}"
  local port="$start"
  local attempts=0
  local loopback=false
  if [ "$host" = "127.0.0.1" ] || [ "$host" = "localhost" ]; then
    loopback=true
  fi

  while [ "$attempts" -lt 100 ]; do
    if [ "$port" -gt 65535 ]; then
      echo "ERROR: port search exceeded valid range (65535)" >&2
      return 1
    fi
    if [ "$loopback" = true ] && (echo >/dev/tcp/"$host"/"$port") 2>/dev/null; then
      port=$((port + 1))
      attempts=$((attempts + 1))
      continue
    fi

    if ! command -v python3 >/dev/null 2>&1; then
      if [ "$loopback" = false ]; then
        echo "ERROR: port probing for non-loopback host '$host' requires python3; refusing to guess when python3 is unavailable" >&2
        return 1
      fi
      echo "$port"
      return 0
    fi

    if [ "$loopback" = true ]; then
      if python3 -c "
import socket, sys
host = sys.argv[1]
port = int(sys.argv[2])
for family, socktype, proto, _, sockaddr in socket.getaddrinfo(host, port, type=socket.SOCK_STREAM):
    s = socket.socket(family, socktype, proto)
    try:
        s.bind(sockaddr)
        sys.exit(0)
    except OSError:
        pass
    finally:
        s.close()
sys.exit(1)
" "$host" "$port" 2>/dev/null; then
        echo "$port"
        return 0
      else
        port=$((port + 1))
        attempts=$((attempts + 1))
        continue
      fi
    fi
    if python3 -c "
import socket, sys
host = sys.argv[1]
port = int(sys.argv[2])
occupied = False
for family, socktype, proto, _, sockaddr in socket.getaddrinfo(host, port, type=socket.SOCK_STREAM):
    s = socket.socket(family, socktype, proto)
    s.settimeout(0.2)
    try:
        if s.connect_ex(sockaddr) == 0:
            occupied = True
            break
    except OSError:
        pass
    finally:
        s.close()
sys.exit(1 if occupied else 0)
" "$host" "$port" 2>/dev/null; then
      echo "$port"
      return 0
    else
      port=$((port + 1))
      attempts=$((attempts + 1))
      continue
    fi
  done

  echo "ERROR: could not find a free port after 100 attempts starting at $start" >&2
  return 1
}

format_url_host() {
  local host="${1:?host required}"
  case "$host" in
    \[*\]) printf '%s\n' "$host" ;;
    *:*) printf '[%s]\n' "$host" ;;
    *) printf '%s\n' "$host" ;;
  esac
}

select_free_port_env() {
  local env_name="${1:?env name required}"
  local default_port="${2:?default port required}"
  local label="${3:-$env_name}"
  local probe_host="${4:-127.0.0.1}"
  local existing_value="${!env_name:-}"

  require_tcp_port "$default_port" "$label default port" || return 1

  if [ -n "$existing_value" ]; then
    require_tcp_port "$existing_value" "$env_name" || return 1
    return 0
  fi

  local selected
  selected="$(find_free_port "$default_port" "$probe_host")" || return 1
  export "$env_name=$selected"
  if [ "$selected" != "$default_port" ]; then
    echo "[dev.sh] $label default port $default_port is unavailable on $probe_host; using $selected" >&2
  fi
}

select_dev_dep_host_ports() {
  local probe_host="${SUPERVISOR_ENDPOINT_HOST:-127.0.0.1}"
  select_free_port_env SUPERVISOR_CALIBRE_HOST_PORT 8181 "Calibre" "$probe_host" || return 1
  select_free_port_env SUPERVISOR_OLLAMA_HOST_PORT 11434 "Ollama" "$probe_host" || return 1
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
      if [ "${DEPS_MODE:-off}" = "on" ]; then
        run_dev_deps_doctor "backend-exited-before-healthy"
      fi
      return 1
    fi

    if curl -sf "http://localhost:${api_port}/api/health" >/dev/null 2>&1; then
      printf " ready!\n"
      return 0
    fi

    if [ $((SECONDS - started_at)) -ge "$timeout_sec" ]; then
      printf " TIMEOUT\n" >&2
      echo "ERROR: API server did not become healthy within ${timeout_sec}s (profile=$STARTUP_PROFILE, state=$STARTUP_STATE)" >&2
      if [ "${DEPS_MODE:-off}" = "on" ]; then
        run_dev_deps_doctor "backend-health-timeout"
      fi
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
  # Remove the temp backend binary we compiled in build_backend, but ONLY when
  # we allocated it ourselves (mktemp path). When the operator pinned the path
  # via LIT_LEDGER_DEV_BACKEND_BIN we leave it untouched -- it may be a checked-
  # out artifact they want to keep. Guard every read for `set -u`.
  if [ -z "${LIT_LEDGER_DEV_BACKEND_BIN:-}" ] && [ -n "${BACKEND_BIN:-}" ]; then
    rm -f "$BACKEND_BIN"
  fi
  # Tear down script-owned compose services. stop_deps_stack and
  # stop_bundled_otel short-circuit when this process didn't start them,
  # so calling both unconditionally is safe.
  stop_deps_stack
  stop_bundled_otel
}

# resolve_deps_mode
# Resolves the deps mode given the parsed CLI flag preference and the
# LIT_LEDGER_DEV_WITH_DEPS env var. Resolution precedence (highest first):
#   1. Explicit CLI flag (--with-deps / --no-deps): always wins.
#   2. LIT_LEDGER_DEV_WITH_DEPS env var: honored as a fallback when no CLI
#      flag was passed. Truthy (1|true|yes, case-insensitive) means on;
#      any other value means off.
#   3. Auto-detect: if `docker info` succeeds, mode=on; otherwise off.
#
# Sets the global DEPS_MODE to "on" or "off". Caller is expected to act
# on DEPS_MODE next.
resolve_deps_mode() {
  local cli_pref="${1:-}"
  if [ "$cli_pref" = "on" ] || [ "$cli_pref" = "off" ]; then
    DEPS_MODE="$cli_pref"
    return 0
  fi
  if [ -n "${LIT_LEDGER_DEV_WITH_DEPS:-}" ]; then
    if _is_truthy_env LIT_LEDGER_DEV_WITH_DEPS; then
      DEPS_MODE="on"
    else
      DEPS_MODE="off"
    fi
    return 0
  fi
  # Auto-detect: only pick "on" when Docker is both installed AND reachable.
  # `docker info` exits non-zero when the daemon socket is unreachable
  # (rootless misconfig, daemon down, no perms), so it is the right two-step
  # check. Both stdout and stderr go to /dev/null because operators see the
  # resolved mode line below.
  if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
    DEPS_MODE="on"
  else
    # shellcheck disable=SC2034  # Read by main() after resolve_deps_mode returns.
    DEPS_MODE="off"
  fi
}

# ensure_bundled_otel
# Bootstraps the bundled OTLP collector for host-native dev runs. When
# Docker is reachable and the bundled collector service isn't already
# running, starts `lit-ledger-otel` from docker/docker-compose.yml before
# backend launch.
#
# Failure semantics are fail-loud by default: a `docker compose up`
# failure is fatal because silently disabling exporters at backend startup
# produces a single warn line and then weeks of missing telemetry. The
# only recovery path is a narrow false-negative check: compose reported
# unhealthy, the container is running, and `/tmp/ready` exists.
# Operators who legitimately want to run dev.sh without the collector pass
# --no-otel (sets OTEL_OPT_OUT=1) OR export LIT_LEDGER_OTEL_BUNDLED=false
# (matches the in-process default toggle in NewConfigFromEnv), either of
# which short-circuits this function to a silent no-op. The "no Docker on
# host" branch stays a soft return because dev.sh on a laptop without
# Docker is a normal workflow; there is no compose stack to fail.
ensure_bundled_otel() {
  # Opt-out precedence: OTEL_OPT_OUT (set by --no-otel) is checked BEFORE
  # LIT_LEDGER_OTEL_BUNDLED so the flag wins outright -- an operator who
  # passed --no-otel does NOT need to also unset a stale env. Either
  # signal alone is sufficient to skip the collector; conjunction
  # behaviour is "skip" (any opt-out wins).
  if [ "${OTEL_OPT_OUT:-0}" = "1" ]; then
    return 0
  fi
  # LIT_LEDGER_OTEL_BUNDLED=false (or any falsy alias) is the documented
  # in-process opt-out env var; the truthy/falsy alias set is shared with
  # the Go-side parser via scripts/lib/otel-bundled-env.sh so the
  # launcher contract stays aligned with the runtime.
  if is_falsy_bool "${LIT_LEDGER_OTEL_BUNDLED-}"; then
    echo "[dev.sh] LIT_LEDGER_OTEL_BUNDLED opt-out detected (=${LIT_LEDGER_OTEL_BUNDLED-}); skipping bundled OTEL bring-up"
    return 0
  fi
  if ! command -v docker >/dev/null 2>&1; then
    return 0
  fi
  if ! docker info >/dev/null 2>&1; then
    echo "[dev.sh] WARN: docker daemon unreachable; skipping bundled OTEL bring-up (re-run with --no-otel to acknowledge)" >&2
    return 0
  fi

  local repo_root="${DEV_REPO_ROOT:-}"
  if [ -z "$repo_root" ]; then
    return 0
  fi
  local compose_file="$repo_root/$OTEL_COMPOSE_FILE"
  if [ ! -f "$compose_file" ]; then
    echo "[dev.sh] WARN: bundled OTEL compose file missing: $compose_file (continuing without auto-start)" >&2
    return 0
  fi

  local running
  running="$(docker compose -f "$compose_file" ps --status=running --quiet "$OTEL_SERVICE_NAME" 2>/dev/null || true)"
  if [ -n "$running" ]; then
    echo "[dev.sh] bundled OTEL already running; keeping existing ownership"
    OTEL_STACK_STARTED=0
    return 0
  fi

  echo "[dev.sh] starting bundled OTEL collector ($OTEL_SERVICE_NAME)"
  # Capture the docker compose exit code in a local that survives the
  # if-branch — `$?` after `if cmd; then ...; fi` reflects the if
  # construct's exit, not cmd's, so a literal `$?` here would always
  # report 0 when the up call failed (regression caught by
  # test_ensure_bundled_otel_failloud_when_compose_fails).
  local rc=0 otel_wait_output_file otel_wait_output had_errexit=0
  if [[ $- == *e* ]]; then
    had_errexit=1
  fi
  otel_wait_output_file="$(mktemp)"
  set +e
  docker compose -f "$compose_file" up -d --wait "$OTEL_SERVICE_NAME" >"$otel_wait_output_file" 2>&1
  rc=$?
  if [ "$had_errexit" -eq 1 ]; then
    set -e
  fi
  otel_wait_output="$(cat "$otel_wait_output_file")"
  rm -f "$otel_wait_output_file"
  if [ "$rc" -eq 0 ]; then
    OTEL_STACK_STARTED=1
    return 0
  fi
  # docker compose --wait can occasionally return `unhealthy` even after
  # grafana/otel-lgtm has completed startup. Recover only when the
  # container is definitely running, health reports unhealthy, the wait
  # output confirms that unhealthy state, and the upstream readiness marker
  # exists.
  local otel_state otel_health
  otel_state="$(docker inspect --format '{{.State.Status}}' "$OTEL_SERVICE_NAME" 2>/dev/null || true)"
  otel_health="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$OTEL_SERVICE_NAME" 2>/dev/null || true)"
  if [ "$otel_state" = "running" ] \
    && [ "$otel_health" = "unhealthy" ] \
    && [[ "$otel_wait_output" == *"unhealthy"* ]] \
    && docker exec "$OTEL_SERVICE_NAME" test -f /tmp/ready >/dev/null 2>&1; then
    echo "[dev.sh] WARN: bundled OTEL collector reported unhealthy (docker compose exited $rc), but container is running and /tmp/ready exists; continuing" >&2
    if [[ -n "$otel_wait_output" ]]; then
      echo "       --- compose wait output (last 30 lines) ---" >&2
      printf '%s\n' "$otel_wait_output" | tail -n 30 >&2 || true
      echo "       --- end compose wait output ---" >&2
    fi
    echo "       --- otel container diagnostics ---" >&2
    echo "       compose ps:" >&2
    docker compose -f "$compose_file" ps "$OTEL_SERVICE_NAME" >&2 2>&1 || true
    echo "       inspect status/health:" >&2
    docker inspect --format 'status={{.State.Status}} health={{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}} started={{.State.StartedAt}}' "$OTEL_SERVICE_NAME" >&2 2>&1 || true
    echo "       healthcheck log (last 6):" >&2
    docker inspect --format '{{if .State.Health}}{{range .State.Health.Log}}{{println .Start " exit=" .ExitCode " output=" .Output}}{{end}}{{else}}<no healthcheck data>{{end}}' "$OTEL_SERVICE_NAME" 2>&1 | tail -n 6 >&2 || true
    echo "       --- end otel container diagnostics ---" >&2
    OTEL_STACK_STARTED=1
    return 0
  fi
  # Fail-loud banner: spell out the compose file, surface the last log
  # window, and tell the operator how to acknowledge the degradation.
  # The non-zero return propagates through main() so backend startup is
  # aborted instead of silently coming up without telemetry.
  echo "ERROR: bundled OTEL collector failed to start (docker compose exited $rc)" >&2
  echo "       compose file: $compose_file" >&2
  echo "       service: $OTEL_SERVICE_NAME" >&2
  if [[ -n "$otel_wait_output" ]]; then
    echo "       --- compose wait output (last 30 lines) ---" >&2
    printf '%s\n' "$otel_wait_output" | tail -n 30 >&2 || true
    echo "       --- end compose wait output ---" >&2
  fi
  echo "       --- otel container diagnostics ---" >&2
  echo "       compose ps:" >&2
  docker compose -f "$compose_file" ps "$OTEL_SERVICE_NAME" >&2 2>&1 || true
  echo "       inspect status/health:" >&2
  docker inspect --format 'status={{.State.Status}} health={{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}} started={{.State.StartedAt}}' "$OTEL_SERVICE_NAME" >&2 2>&1 || true
  echo "       healthcheck log (last 6):" >&2
  docker inspect --format '{{if .State.Health}}{{range .State.Health.Log}}{{println .Start " exit=" .ExitCode " output=" .Output}}{{end}}{{else}}<no healthcheck data>{{end}}' "$OTEL_SERVICE_NAME" 2>&1 | tail -n 6 >&2 || true
  echo "       --- end otel container diagnostics ---" >&2
  echo "       --- last 50 log lines ---" >&2
  docker compose -f "$compose_file" logs --no-color --tail=50 "$OTEL_SERVICE_NAME" >&2 2>&1 || true
  echo "       --- end log lines ---" >&2
  echo "       Remediation: investigate the log lines above; rerun with --no-otel (or export LIT_LEDGER_OTEL_BUNDLED=false) to acknowledge degraded observability and continue." >&2
  OTEL_STACK_STARTED=0
  return 1
}

dev_running_in_container() {
  case "${LIT_LEDGER_DEV_DOCKER_TOPOLOGY:-}" in
    container) return 0 ;;
    native) return 1 ;;
    "") ;;
    *) return 1 ;;
  esac
  if [ -f "/.dockerenv" ] || [ -f "/run/.containerenv" ]; then
    return 0
  fi
  if [ -r "/proc/1/cgroup" ] && grep -Eq '(docker|containerd|kubepods|libpod)' /proc/1/cgroup 2>/dev/null; then
    return 0
  fi
  return 1
}

dev_default_host_gateway() {
  local gateway=""
  if command -v ip >/dev/null 2>&1; then
    gateway="$(ip route show default 2>/dev/null | awk 'NR == 1 { print $3 }' || true)"
  fi
  if [ -n "$gateway" ]; then
    printf '%s\n' "$gateway"
    return 0
  fi
  printf 'host.docker.internal\n'
}

dev_host_bind_ip_for_endpoint() {
  local endpoint_host="$1"
  if command -v python3 >/dev/null 2>&1; then
    python3 -c "import ipaddress, sys; ipaddress.ip_address(sys.argv[1])" "$endpoint_host" >/dev/null 2>&1 || return 1
    printf '%s\n' "$endpoint_host"
    return 0
  fi
  case "$endpoint_host" in
    *[!0-9.]*)
      # Docker HostIP bindings must be IP literals. A DNS-shaped endpoint
      # host is not enough to choose a safe bind address.
      return 1
      ;;
    *)
      printf '%s\n' "$endpoint_host"
      ;;
  esac
}

run_dev_deps_doctor() {
  local reason="${1:-unspecified}"
  if [ "${DEV_DEPS_DOCTOR_RAN:-0}" = "1" ]; then
    return 0
  fi
  DEV_DEPS_DOCTOR_RAN=1

  local repo_root="${DEV_REPO_ROOT:-}"
  if [ -z "$repo_root" ]; then
    repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
  fi
  local doctor_script="${LIT_LEDGER_DEV_DEPS_DOCTOR_SCRIPT:-$repo_root/scripts/dev-deps-doctor.sh}"
  if [ ! -f "$doctor_script" ]; then
    echo "[dev.sh] WARN: dev deps doctor script missing: $doctor_script" >&2
    return 0
  fi

  echo "[dev.sh] dev deps doctor follows (reason=$reason)" >&2
  local had_errexit=0 rc=0
  if [[ $- == *e* ]]; then
    had_errexit=1
  fi
  set +e
  LIT_LEDGER_DEV_DEPS_DOCTOR_REASON="$reason" \
    LIT_LEDGER_DEV_DEP_STATE_AUTOHEAL_PATH="${DEV_DEP_STATE_PREFLIGHT_PATH:-}" \
    bash "$doctor_script" >&2
  rc=$?
  if [ "$had_errexit" -eq 1 ]; then
    set -e
  fi
  if [ "$rc" -ne 0 ]; then
    echo "[dev.sh] WARN: dev deps doctor exited non-zero (exit=$rc)" >&2
  fi
  echo "[dev.sh] end dev deps doctor" >&2
  return 0
}

supervisor_socket_ready() {
  local socket_path="${1:?socket path required}"
  [ -S "$socket_path" ] || return 1
  if ! command -v curl >/dev/null 2>&1; then
    echo "ERROR: curl is required to verify supervisor readiness over $socket_path" >&2
    return 1
  fi
  curl --silent --show-error --fail --max-time 1 \
    --unix-socket "$socket_path" \
    http://supervisor/health >/dev/null 2>&1
}

# start_deps_stack
# Brings up the dev dependency supervisor stack via docker compose. The
# stack uses a host-bind volume at $REPO_ROOT/.dev/run so the natively-
# running Go server can dial the supervisor unix socket. Polls for the
# socket to appear (the compose --wait flag does not gate on socket
# creation, only container readiness). On success exports
# SUPERVISOR_SOCKET_PATH so the backend wiring picks up the dev path; on
# failure (compose errored, socket never appeared) returns non-zero so
# main() can fail-fast.
#
# DEPS_STACK_STARTED is set to 1 BEFORE the compose call so cleanup can
# attempt teardown even when the up step partially succeeds and leaves
# containers behind.
#
# UID/GID-matching rationale (paired with the docker-compose.dev-deps.yml
# x-runtime-args anchor):
#   - The supervisor container user is created with uid `RUNTIME_UID`
#     and primary group `runtime` at gid `RUNTIME_GID` at image build time.
#     In dev-deps mode we pass host values (`id -u`, `id -g`) so writes
#     into the bind-mounted $REPO/.dev/run directory do not trip host
#     ownership mismatches.
#   - The supervisor inside the container chowns /run/lit-ledger to
#     `supervisor:runtime` mode 0o770, where `runtime` is created with
#     gid `RUNTIME_GID` at image build time.
#   - The natively-running Go server outside the container needs to dial
#     the host-bound socket. With `chmod 0775` on the host bind dir AND
#     `RUNTIME_GID=$(id -g)` baked into the supervisor image, the host
#     operator's primary gid IS the runtime group, so the dial succeeds
#     regardless of which uid the supervisor runs as inside the container.
#   - DOCKER_GID similarly defaults to the host docker group's gid so the
#     supervisor can talk to /var/run/docker.sock without sudo.
#   - We export all three as env vars before invoking compose; the YAML's
#     x-runtime-args anchor pipes them into both `build.args` blocks so
#     the image is rebuilt with matching uid/gids on first run.
#
# REPO_ROOT rationale: every bind path in the compose file uses
# `${LIT_LEDGER_REPO_ROOT}` (NOT `${PWD}`) so the stack works regardless
# of which directory the operator invoked the launcher from. We export it
# explicitly here from the resolved $DEV_REPO_ROOT.
start_deps_stack() {
  local repo_root="${DEV_REPO_ROOT:?DEV_REPO_ROOT required}"
  local compose_file="$repo_root/$DEPS_COMPOSE_FILE"
  local socket_dir="$repo_root/.dev/run"
  local socket_path="$socket_dir/supervisor.sock"
  local container_topology=0
  local host_repo_root="$repo_root"

  if [ ! -f "$compose_file" ]; then
    echo "ERROR: dev deps compose file missing: $compose_file" >&2
    return 1
  fi

  if dev_running_in_container; then
    container_topology=1
    host_repo_root="${LIT_LEDGER_DOCKER_HOST_REPO_ROOT:-}"
    if [ -z "$host_repo_root" ]; then
      echo "ERROR: container dev dependency startup requires LIT_LEDGER_DOCKER_HOST_REPO_ROOT" >&2
      echo "       The supervisor talks to the host Docker daemon, so compose bind sources must be host filesystem paths, not this container's $repo_root path." >&2
      echo "       Remediation: set LIT_LEDGER_DOCKER_HOST_REPO_ROOT to the host path that is mounted at $repo_root in this container." >&2
      return 1
    fi
  fi

  if [ "$container_topology" -eq 0 ]; then
    # Pre-create every native-dev bind target so docker does NOT auto-create
    # them as root-owned (which would lock the host operator out of writing
    # into data/calibre-config / .dev/state/ollama on the next manual cleanup).
    mkdir -p \
      "$socket_dir" \
      "$repo_root/data/calibre-config"
    if dev_dep_state_should_prepare_native_repo_ollama_bind_path "$repo_root"; then
      mkdir -p "$repo_root/.dev/state/ollama"
    fi
    # 0775 (group write) so the in-container supervisor running as gid
    # RUNTIME_GID can create the socket file regardless of its uid.
    if ! chmod 0775 "$socket_dir"; then
      echo "WARN: unable to chmod 0775 $socket_dir (continuing with existing permissions)" >&2
      echo "      Remediation: if ownership drifted, run: chown $(id -u):$(id -g) \"$socket_dir\" && chmod 0775 \"$socket_dir\"" >&2
    fi
  fi

  # Export the runtime uid/gids and host repo root so docker compose
  # substitutes them into the YAML. Preserve caller overrides when
  # provided (mirrors scripts/dev-deps-up.sh); otherwise default to host
  # operator uid/gid so bind-mounted socket-dir writes align on host and
  # in-container identities.
  # RUNTIME_GID = host operator's primary gid so the
  # supervisor's `runtime` group inside the container is the same numeric
  # group as the host process; DOCKER_GID = host docker group so the
  # supervisor can talk to /var/run/docker.sock.
  export LIT_LEDGER_REPO_ROOT="$host_repo_root"
  export RUNTIME_UID="${RUNTIME_UID:-$(id -u)}"
  export RUNTIME_GID="${RUNTIME_GID:-$(id -g)}"
  # Resolve the docker-socket gid via the shared stat-first chain (socket
  # owner → getent group docker → 999). Stat-first because the compose file
  # hard-mounts /var/run/docker.sock and the supervisor's only socket access
  # is via the baked `docker` group; honoring a stale getent/999 gid on a
  # host where the socket gid differs re-introduces the EACCES crash-loop.
  DOCKER_GID="$(resolve_docker_gid)"
  export DOCKER_GID
  # Host filesystem paths the supervisor forwards to the host docker
  # daemon as bind sources for the calibre and ollama dep containers.
  # In native-dev they match the pre-created repo paths above; in
  # containerized-dev they resolve to the mounted host checkout path.
  # Pre-exporting them removes the "did the operator set this in their
  # shell?" guesswork and lets the post-compose-config drift check below
  # assert the YAML resolved to the expected host paths.
  export SUPERVISOR_CALIBRE_CONFIG_HOST_PATH="${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-$host_repo_root/data/calibre-config}"
  export SUPERVISOR_OLLAMA_STORAGE_MODE="${SUPERVISOR_OLLAMA_STORAGE_MODE:-bind}"
  export SUPERVISOR_OLLAMA_DATA_HOST_PATH="${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-$host_repo_root/.dev/state/ollama}"
  export SUPERVISOR_ENDPOINT_MODE="${SUPERVISOR_ENDPOINT_MODE:-host}"
  case "${LIT_LEDGER_DEV_DOCKER_TOPOLOGY:-}" in
    ""|native|container) ;;
    *)
      echo "ERROR: LIT_LEDGER_DEV_DOCKER_TOPOLOGY must be 'native' or 'container' when set" >&2
      return 1
      ;;
  esac
  if [ "$container_topology" -eq 1 ]; then
    local endpoint_host
    endpoint_host="$(dev_default_host_gateway)"
    export SUPERVISOR_ENDPOINT_HOST="${SUPERVISOR_ENDPOINT_HOST:-$endpoint_host}"
    if [ -z "${SUPERVISOR_HOST_BIND_IP:-}" ]; then
      local bind_ip=""
      if ! bind_ip="$(dev_host_bind_ip_for_endpoint "$SUPERVISOR_ENDPOINT_HOST")"; then
        echo "ERROR: container dev dependency endpoint host '$SUPERVISOR_ENDPOINT_HOST' is not an IP literal, so scripts/dev.sh cannot derive a safe Docker HostIP binding" >&2
        echo "       Remediation: set SUPERVISOR_HOST_BIND_IP to the Docker host-gateway IP reachable from this container." >&2
        return 1
      fi
      export SUPERVISOR_HOST_BIND_IP="$bind_ip"
    fi
    if [ "$SUPERVISOR_HOST_BIND_IP" = "0.0.0.0" ]; then
      echo "WARN: container dev dependency ports are bound on all host interfaces because SUPERVISOR_HOST_BIND_IP=0.0.0.0 was set explicitly" >&2
      echo "      Remediation: set SUPERVISOR_HOST_BIND_IP to the Docker host-gateway IP to narrow exposure." >&2
    fi
  else
    export SUPERVISOR_HOST_BIND_IP="${SUPERVISOR_HOST_BIND_IP:-127.0.0.1}"
    export SUPERVISOR_ENDPOINT_HOST="${SUPERVISOR_ENDPOINT_HOST:-127.0.0.1}"
  fi
  select_dev_dep_host_ports || return 1
  local endpoint_url_host
  endpoint_url_host="$(format_url_host "$SUPERVISOR_ENDPOINT_HOST")"
  export OLLAMA_URL="${OLLAMA_URL:-http://${endpoint_url_host}:${SUPERVISOR_OLLAMA_HOST_PORT:-11434}}"
  echo "[dev.sh] dev deps endpoints: calibre=https://${endpoint_url_host}:${SUPERVISOR_CALIBRE_HOST_PORT} ollama=${OLLAMA_URL}"
  if ! remove_stale_managed_dev_dep_containers "dev launch preflight"; then
    run_dev_deps_doctor "stale-managed-dep-cleanup-failed"
    return 1
  fi
  if ! run_dev_dep_state_preflight "$repo_root" "${LIT_LEDGER_DEV_DEP_STATE_INIT_SCRIPT:-$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/dep-state-init.sh}"; then
    run_dev_deps_doctor "${DEV_DEP_STATE_PREFLIGHT_REASON:-dep-state-preflight-failed}"
    return 1
  fi

  # Native-dev only: warn when the socket bind dir no longer matches the
  # runtime uid/gid contract expected by the sidecar image build args.
  if [ "$container_topology" -eq 0 ]; then
    local socket_uid="" socket_gid="" socket_mode=""
    if socket_uid="$(stat -c '%u' "$socket_dir" 2>/dev/null)" \
      && socket_gid="$(stat -c '%g' "$socket_dir" 2>/dev/null)" \
      && socket_mode="$(stat -c '%a' "$socket_dir" 2>/dev/null)"; then
      :
    elif socket_uid="$(stat -f '%u' "$socket_dir" 2>/dev/null)" \
      && socket_gid="$(stat -f '%g' "$socket_dir" 2>/dev/null)" \
      && socket_mode="$(stat -f '%Lp' "$socket_dir" 2>/dev/null)"; then
      :
    else
      echo "WARN: unable to stat $socket_dir for pre-compose uid/gid diagnostics" >&2
    fi
    if [ -n "$socket_uid" ] && { [ "$socket_uid" != "$RUNTIME_UID" ] || [ "$socket_gid" != "$RUNTIME_GID" ] || [ "$socket_mode" != "775" ]; }; then
      echo "WARN: dev deps socket-dir mismatch before compose: path=$socket_dir actual=${socket_uid}:${socket_gid} mode=$socket_mode expected=${RUNTIME_UID}:${RUNTIME_GID} mode=775" >&2
      echo "      Remediation: chown ${RUNTIME_UID}:${RUNTIME_GID} \"$socket_dir\" && chmod 0775 \"$socket_dir\"" >&2
      echo "      If this is a shared checkout, re-run with host identity exports: RUNTIME_UID=$(id -u) RUNTIME_GID=$(id -g)" >&2
    fi
  fi

  # Drift check: render the resolved compose config and assert the
  # SUPERVISOR_*_HOST_PATH envs landed on the directories dev.sh just
  # created. If a future edit to docker-compose.dev-deps.yml drops
  # ${LIT_LEDGER_REPO_ROOT} or reverts to the legacy in-container
  # /var/lib/lit-ledger paths, the supervisor would forward bogus bind
  # sources to the host docker daemon and every dep would fail with
  # "bind source path does not exist" — exactly the failure mode the
  # *_HOST_PATH cutover exists to prevent. Catching it here turns a
  # silent late-startup misconfig into a loud refusal at the launcher.
  #
  # Tolerance: this check is intentionally tolerant of `docker compose
  # config` failing or not surfacing the SUPERVISOR_*_HOST_PATH lines at
  # all. Two cases are non-fatal:
  #
  #   (1) compose-config rendering itself errors out (compose stubs in
  #       tests, transient docker-daemon hiccup, future YAML refactors).
  #       We log a WARN and skip — the subsequent `docker compose up`
  #       call will surface any real misconfig with its own error. This
  #       keeps the drift check from blocking dev startup whenever
  #       compose tooling is flaky.
  #   (2) the rendered config does not include the SUPERVISOR_*_HOST_PATH
  #       lines (e.g. compose moves the envs into a top-level x-env
  #       anchor compose-config doesn't expand). We treat the absence as
  #       "nothing to check" rather than as drift.
  #
  # When tolerance kicks in, the user-visible failure mode of a real
  # drifted YAML degrades to: containers come up, the supervisor's
  # forwarded bind source 404s on the host docker daemon, and the dep
  # appears in /api/deps with the host-bind-missing remediation hint
  # (yellow banner, runbook link). That is still a loud failure, just
  # one round-trip later than the launcher-time refusal.
  #
  # When the rendered values ARE present, we require an EXACT match
  # against the expected host path (after whitespace trim). The previous
  # implementation used a substring "*expected*" match, which silently
  # passed when LIT_LEDGER_REPO_ROOT interpolated to the empty string
  # (so the YAML resolved to `/data/calibre-config` and the
  # substring "/data/calibre-config" matched the expected
  # "${repo_root}/data/calibre-config" inside it). The exact-match
  # form below catches every shape of misinterpolation including the
  # empty-prefix case.
  if [ -z "$repo_root" ]; then
    # Defense in depth: ${DEV_REPO_ROOT:?...} above already guarantees
    # this, but we re-assert here so a future refactor that drops the
    # parameter expansion guard does not regress the empty-interpolation
    # bypass class.
    echo "ERROR: start_deps_stack: repo_root is empty before drift check" >&2
    return 1
  fi
  local expected_calibre_host="$SUPERVISOR_CALIBRE_CONFIG_HOST_PATH"
  local expected_ollama_host="$SUPERVISOR_OLLAMA_DATA_HOST_PATH"
  local resolved_config drift_calibre_line="" drift_ollama_line=""
  local drift_calibre_value="" drift_ollama_value=""
  if resolved_config="$(docker compose -f "$compose_file" config 2>/dev/null)"; then
    # Match both compose env shapes:
    #   environment:                 (mapping form)
    #     SUPERVISOR_..._HOST_PATH: <value>
    # AND
    #   environment:                 (list form)
    #     - SUPERVISOR_..._HOST_PATH=<value>
    #     - SUPERVISOR_..._HOST_PATH: <value>
    # The leading `-` in list form is treated as whitespace by the
    # shell-style class `[[:space:]]`, so a single regex covers both.
    drift_calibre_line="$(printf '%s\n' "$resolved_config" \
      | grep -E '^[[:space:]-]*SUPERVISOR_CALIBRE_CONFIG_HOST_PATH[[:space:]]*[:=]' \
      | head -n1 || true)"
    drift_ollama_line="$(printf '%s\n' "$resolved_config" \
      | grep -E '^[[:space:]-]*SUPERVISOR_OLLAMA_DATA_HOST_PATH[[:space:]]*[:=]' \
      | head -n1 || true)"
    # Extract the value AFTER the `:` or `=` and trim leading +
    # trailing whitespace AND surrounding quotes. We compare the
    # extracted VALUE against the expected absolute path EXACTLY.
    if [ -n "$drift_calibre_line" ]; then
      drift_calibre_value="${drift_calibre_line#*[:=]}"
      drift_calibre_value="${drift_calibre_value#"${drift_calibre_value%%[![:space:]]*}"}"
      drift_calibre_value="${drift_calibre_value%"${drift_calibre_value##*[![:space:]]}"}"
      drift_calibre_value="${drift_calibre_value%\"}"
      drift_calibre_value="${drift_calibre_value#\"}"
      drift_calibre_value="${drift_calibre_value%\'}"
      drift_calibre_value="${drift_calibre_value#\'}"
    fi
    if [ -n "$drift_ollama_line" ]; then
      drift_ollama_value="${drift_ollama_line#*[:=]}"
      drift_ollama_value="${drift_ollama_value#"${drift_ollama_value%%[![:space:]]*}"}"
      drift_ollama_value="${drift_ollama_value%"${drift_ollama_value##*[![:space:]]}"}"
      drift_ollama_value="${drift_ollama_value%\"}"
      drift_ollama_value="${drift_ollama_value#\"}"
      drift_ollama_value="${drift_ollama_value%\'}"
      drift_ollama_value="${drift_ollama_value#\'}"
    fi
    local drift_failed=0
    # Empty extracted value while the line WAS present (i.e., a literal
    # empty `KEY: ""` or `KEY=` shape) is itself drift — it means
    # interpolation failed (probably because LIT_LEDGER_REPO_ROOT was
    # not exported into compose's env). Refuse loudly.
    if [ -n "$drift_calibre_line" ] && [ -z "$drift_calibre_value" ]; then
      drift_failed=1
    fi
    if [ -n "$drift_ollama_line" ] && [ -z "$drift_ollama_value" ]; then
      drift_failed=1
    fi
    # Exact-match comparison. We also reject any value that still
    # contains a literal "$" followed by "{" — that signals compose did
    # not expand the variable (rare, but possible if the YAML escaped
    # the `$` or compose's `--no-interpolate` flag was set elsewhere).
    # We build the two-character marker via printf rather than literal
    # `${` so shellcheck SC2016 (which would correctly flag the literal
    # form as a likely accidental non-expansion) stays clean.
    local unexpanded_marker
    unexpanded_marker="$(printf '%s%s' '$' '{')"
    if [ -n "$drift_calibre_value" ] && { [ "$drift_calibre_value" != "$expected_calibre_host" ] || [[ "$drift_calibre_value" == *"$unexpanded_marker"* ]]; }; then
      drift_failed=1
    fi
    if [ -n "$drift_ollama_value" ] && { [ "$drift_ollama_value" != "$expected_ollama_host" ] || [[ "$drift_ollama_value" == *"$unexpanded_marker"* ]]; }; then
      drift_failed=1
    fi
    if [ "$drift_failed" -eq 1 ]; then
      echo "ERROR: dev deps compose env drift detected before bring-up" >&2
      echo "       compose file: $compose_file" >&2
      echo "       expected SUPERVISOR_CALIBRE_CONFIG_HOST_PATH=$expected_calibre_host" >&2
      echo "       expected SUPERVISOR_OLLAMA_DATA_HOST_PATH=$expected_ollama_host" >&2
      echo "       resolved env block:" >&2
      [ -n "$drift_calibre_line" ] && echo "         $drift_calibre_line" >&2
      [ -n "$drift_ollama_line" ] && echo "         $drift_ollama_line" >&2
      echo "       Remediation: ensure docker-compose.dev-deps.yml sets each var to" >&2
      echo "                    \${LIT_LEDGER_REPO_ROOT}/data/calibre-config and" >&2
      echo "                    \${LIT_LEDGER_REPO_ROOT}/.dev/state/ollama; do NOT use the" >&2
      echo "                    in-container /var/lib/lit-ledger/* paths (those are" >&2
      echo "                    the supervisor's own view, not host filesystem)." >&2
      return 1
    fi
  else
    echo "ERROR: docker compose config rendering failed; refusing to skip host-path drift check" >&2
    echo "       Remediation: fix docker compose config rendering before retrying startup." >&2
    return 1
  fi
  if [ -z "$drift_calibre_line" ] || [ -z "$drift_ollama_line" ]; then
    echo "ERROR: docker compose config did not surface the required SUPERVISOR_* host-path env lines" >&2
    echo "       Remediation: ensure docker-compose.dev-deps.yml renders SUPERVISOR_CALIBRE_CONFIG_HOST_PATH and SUPERVISOR_OLLAMA_DATA_HOST_PATH explicitly." >&2
    return 1
  fi

  echo "[dev.sh] starting dev deps stack via $DEPS_COMPOSE_FILE (RUNTIME_UID=$RUNTIME_UID RUNTIME_GID=$RUNTIME_GID DOCKER_GID=$DOCKER_GID)"
  DEPS_STACK_STARTED=1
  # Force an image rebuild before bring-up so stale local images cannot
  # keep old supervisor chmod behavior after script/code upgrades.
  if ! docker compose -f "$compose_file" up -d --wait --build; then
    echo "ERROR: docker compose up failed for $compose_file" >&2
    docker compose -f "$compose_file" logs --no-color --tail=50 lit-ledger-dep-state-init-dev lit-ledger-supervisor-dev >&2 2>&1 || true
    run_dev_deps_doctor "compose-up-failed"
    return 1
  fi

  # Poll the socket for up to 30s. The supervisor sometimes finishes
  # listening a second or two after the container reports healthy, and
  # the Go server's first /api/deps poll happens within seconds of
  # backend boot -- a missed socket here surfaces as the same opaque
  # "dial unix" error this fix is supposed to eliminate.
  #
  # Early-exit guard: after the first 5 seconds of polling, also check
  # whether the supervisor container has already exited. If it crashed
  # (image build issue, missing env var, permission failure on the bind
  # mount) we surface its logs and bail immediately instead of stalling
  # for the full 30s timeout window.
  local attempts=0
  until supervisor_socket_ready "$socket_path" || [ "$attempts" -ge 30 ]; do
    sleep 1
    attempts=$((attempts + 1))
    if [ "$attempts" -ge 5 ]; then
      local exited
      exited="$(docker compose -f "$compose_file" ps --status=exited --quiet 2>/dev/null || true)"
      if [ -n "$exited" ]; then
        echo "ERROR: supervisor container exited before socket appeared (after ${attempts}s)" >&2
        docker compose -f "$compose_file" ps >&2 || true
        docker compose -f "$compose_file" logs --no-color --tail=50 lit-ledger-supervisor-dev >&2 2>&1 || true
        run_dev_deps_doctor "supervisor-exited-before-socket"
        return 1
      fi
    fi
  done
  if ! supervisor_socket_ready "$socket_path"; then
    echo "ERROR: supervisor socket did not become healthy at $socket_path within 30s" >&2
    docker compose -f "$compose_file" ps >&2 || true
    docker compose -f "$compose_file" logs --no-color --tail=50 lit-ledger-supervisor-dev >&2 2>&1 || true
    run_dev_deps_doctor "supervisor-socket-timeout"
    return 1
  fi

  export SUPERVISOR_SOCKET_PATH="$socket_path"
  echo "[dev.sh] supervisor socket ready: $socket_path"
}

# stop_deps_stack
# Tears down the compose stack started by start_deps_stack. Idempotent:
# only acts when DEPS_STACK_STARTED=1, so a cleanup invoked before the
# stack ever ran is a no-op. The down command is best-effort -- failures
# during shutdown surface a one-line WARN to stderr but do not propagate,
# because the trap context calls this from a path where the operator
# already has bigger problems and a teardown error would mask the original
# cause. The non-zero rc is reported (not swallowed silently) so an
# operator with leftover containers sees a hint to investigate.
# shellcheck disable=SC2317,SC2329  # Invoked from trap-cleanup chain.
stop_deps_stack() {
  if [ "${DEPS_STACK_STARTED:-0}" != "1" ]; then
    return 0
  fi
  local repo_root="${DEV_REPO_ROOT:-}"
  if [ -z "$repo_root" ]; then
    return 0
  fi
  local compose_file="$repo_root/$DEPS_COMPOSE_FILE"
  if [ ! -f "$compose_file" ]; then
    return 0
  fi
  echo "[dev.sh] stopping dev deps stack"
  remove_stale_managed_dev_dep_containers_best_effort "dev launcher cleanup" || true
  # Capture rc explicitly: a non-zero exit from `docker compose down` is
  # informational (something to investigate) but must NOT abort the rest
  # of the cleanup chain. Surface it to stderr so operators see leftover
  # state hints instead of having the failure swallowed.
  local rc=0
  docker compose -f "$compose_file" down || rc=$?
  if [ "$rc" -ne 0 ]; then
    echo "[dev.sh] WARN: docker compose down exited with $rc (containers may need manual cleanup: docker compose -f $compose_file down)" >&2
  fi
  DEPS_STACK_STARTED=0
}

# stop_bundled_otel
# Stops the bundled OTEL service only when this script started it. If OTEL
# was already running before startup, ownership stays with the pre-existing
# stack and cleanup leaves it untouched.
# shellcheck disable=SC2317,SC2329  # Invoked from trap-cleanup chain.
stop_bundled_otel() {
  if [ "${OTEL_STACK_STARTED:-0}" != "1" ]; then
    return 0
  fi
  local repo_root="${DEV_REPO_ROOT:-}"
  if [ -z "$repo_root" ]; then
    return 0
  fi
  local compose_file="$repo_root/$OTEL_COMPOSE_FILE"
  if [ ! -f "$compose_file" ]; then
    return 0
  fi

  echo "[dev.sh] stopping bundled OTEL collector"
  local rc=0
  docker compose -f "$compose_file" stop "$OTEL_SERVICE_NAME" || rc=$?
  if [ "$rc" -ne 0 ]; then
    echo "[dev.sh] WARN: docker compose stop $OTEL_SERVICE_NAME exited with $rc (service may need manual cleanup: docker compose -f $compose_file stop $OTEL_SERVICE_NAME)" >&2
  fi
  OTEL_STACK_STARTED=0
}

# resolve_backend_binary_path
# Resolves the path the compiled backend binary should live at and stores it
# in the global BACKEND_BIN. Honors LIT_LEDGER_DEV_BACKEND_BIN when set and
# non-empty (operator-pinned artifact); otherwise allocates a unique temp path
# via mktemp under $TMPDIR (default /tmp). Mirrors dev.ps1's
# Resolve-BackendBinaryPath. On mktemp failure emits a context-rich ERROR and
# returns non-zero so the existing set -e / error handling aborts startup.
resolve_backend_binary_path() {
  local override="${LIT_LEDGER_DEV_BACKEND_BIN:-}"
  if [ -n "$override" ]; then
    BACKEND_BIN="$override"
    return 0
  fi

  local tmpdir="${TMPDIR:-/tmp}"
  local path
  if ! path="$(mktemp "${tmpdir}/lit-ledger-dev-backend.XXXXXX" 2>/dev/null)"; then
    echo "ERROR: failed to create backend binary path under TMPDIR=${tmpdir} (mktemp failed; check that the directory exists and is writable)" >&2
    return 1
  fi
  BACKEND_BIN="$path"
  return 0
}

# build_backend
# Compiles the Go backend to BACKEND_BIN BEFORE the timed health wait. A cold
# compile of native dependencies (modernc.org/libc) can exceed wait_healthy's
# readiness timeout; compilation is bounded and self-terminating, so running it
# to completion untimed (output streamed, no redirection) decouples the slow,
# bounded compile from the timed, can-hang server-readiness wait. Mirrors
# dev.ps1's Build-Backend. Returns non-zero on failure so set -e aborts startup.
build_backend() {
  resolve_backend_binary_path || return 1

  echo "Building backend (cold compiles can take several minutes)..."

  # Run untimed with output streamed (no redirection). Capture go build's exit
  # code in a dedicated local: `$?` after `if cmd; then ... fi` reflects the if
  # construct, not cmd, so we run the build as a bare statement and read $?
  # immediately. set +e around it keeps a non-zero compile from aborting before
  # we can emit the diagnostic; the prior errexit state is restored afterward.
  local rc=0 _saved_e=$-
  set +e
  go build -tags fts5 -o "$BACKEND_BIN" ./cmd/server
  rc=$?
  case "$_saved_e" in *e*) set -e ;; esac
  if [ "$rc" -ne 0 ]; then
    echo "ERROR: backend build failed (go build exit=$rc)" >&2
    return 1
  fi

  if [ ! -x "$BACKEND_BIN" ]; then
    echo "ERROR: backend build did not produce an executable binary: $BACKEND_BIN" >&2
    return 1
  fi
}

start_backend() {
  local api_port="${1:?api_port required}"

  # Launch the binary compiled by build_backend (not `go run`) so backend
  # startup is just process exec, not a fresh compile. setsid creates a new
  # process group so cleanup can kill the backend's child processes.
  if command -v setsid >/dev/null 2>&1; then
    setsid env PORT="$api_port" "$BACKEND_BIN" &
  else
    PORT="$api_port" "$BACKEND_BIN" &
  fi

  local backend_pid=$!
  CHILD_PIDS+=("$backend_pid")
  LAST_STARTED_PID="$backend_pid"
}

# frontend_vite_bin_path <repo_root>
# Prints the npm workspace-root Vite shim path for Unix launchers.
# shellcheck disable=SC2317,SC2329  # Invoked from frontend readiness helpers.
frontend_vite_bin_path() {
  local repo_root="${1:?repo_root required}"
  printf '%s\n' "$repo_root/node_modules/.bin/vite"
}

# frontend_deps_missing_checks <repo_root>
# Prints one missing readiness check per line. Empty output means package +
# shim files are present; npm exec usability is checked separately.
# shellcheck disable=SC2317,SC2329  # Invoked from frontend readiness helpers.
frontend_deps_missing_checks() {
  local repo_root="${1:?repo_root required}"
  local vite_package="$repo_root/node_modules/vite/package.json"
  local vite_bin
  vite_bin="$(frontend_vite_bin_path "$repo_root")"

  if [ ! -f "$vite_package" ]; then
    printf '%s\n' "$vite_package"
  fi
  if [ ! -f "$vite_bin" ]; then
    printf '%s\n' "$vite_bin"
  fi
}

# frontend_deps_installed
# Returns 0 if vite's package.json and npm bin shim are present under the
# workspace ROOT node_modules; 1 otherwise. Mirrors
# dev.ps1::Test-FrontendDepsInstalled. The checks avoid plain node_modules
# because operators sometimes have an empty/partial node_modules from a
# half-completed previous install.
# shellcheck disable=SC2317,SC2329  # Invoked from main() install branch.
frontend_deps_installed() {
  local repo_root="${1:?repo_root required}"
  [ -z "$(frontend_deps_missing_checks "$repo_root")" ]
}

# frontend_deps_usable
# Verifies file readiness plus a no-install npm exec smoke check from the repo
# root. This catches stale or architecture-mismatched bin shims before the
# frontend process is launched.
# shellcheck disable=SC2317,SC2329  # Invoked from main() install branch.
frontend_deps_usable() {
  local repo_root="${1:?repo_root required}"
  frontend_deps_installed "$repo_root" || return 1
  ( cd "$repo_root" && npm exec --no --workspace web -- vite --version >/dev/null 2>&1 )
}

# frontend_readiness_failure <repo_root>
# Prints a one-line reason when frontend deps are not ready/usable; prints
# nothing when the full readiness contract passes. Always returns 0 so callers
# can use command substitution under set -e.
# shellcheck disable=SC2317,SC2329  # Invoked from main() install branch.
frontend_readiness_failure() {
  local repo_root="${1:?repo_root required}"
  local missing
  missing="$(frontend_deps_missing_checks "$repo_root")"
  if [ -n "$missing" ]; then
    printf 'missing %s\n' "$(printf '%s\n' "$missing" | paste -sd ', ' -)"
    return 0
  fi
  if ! ( cd "$repo_root" && npm exec --no --workspace web -- vite --version >/dev/null 2>&1 ); then
    printf 'npm exec --no --workspace web -- vite --version failed\n'
  fi
  return 0
}

# frontend_skip_install_requested
# LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL falsey values are exactly empty, 0,
# and false (case-insensitive). Any other non-empty value requests skip.
# shellcheck disable=SC2317,SC2329  # Invoked from main() install branch.
frontend_skip_install_requested() {
  local raw="${LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL-}"
  if [ -z "$raw" ]; then
    return 1
  fi
  local lowered="${raw,,}"
  case "$lowered" in
    0|false) return 1 ;;
    *) return 0 ;;
  esac
}

# install_frontend_deps
# Auto-installs the npm workspace deps when frontend_deps_installed reported
# missing. Streams output untimed (a cold `npm install` can take 5+ minutes,
# bound by the operator's network, not by us). Runs at REPO ROOT so npm
# workspaces hoists vite to node_modules/vite (the same path
# frontend_deps_installed keys on). The subshell `( cd ... && npm install )`
# guarantees the script's own cwd is not mutated even if a future caller
# reads PWD after this call. Verifies vite is present after install so a
# corrupt cache that exits 0 without placing vite cannot silently advance
# to a broken `npm run dev`.
# shellcheck disable=SC2317,SC2329  # Invoked from main() install branch.
install_frontend_deps() {
  local repo_root="${1:?repo_root required}"
  echo "Installing frontend dependencies (first run can take several minutes)..."
  if ! ( cd "$repo_root" && npm install --workspaces --include-workspace-root --include=dev --include=optional ); then
    echo "ERROR: npm install failed in $repo_root" >&2
    return 1
  fi
  if ! frontend_deps_usable "$repo_root"; then
    local failure
    failure="$(frontend_readiness_failure "$repo_root")"
    echo "ERROR: npm install reported success but frontend dependencies are not usable (${failure:-unknown readiness failure}) -- frontend cannot launch" >&2
    return 1
  fi
}

# verify_workspace_packages <repo_root>
# Probes that the workspace npm packages (@lit-ledger/api-client and
# @lit-ledger/domain) actually resolve from web/. Vite's dev server depends on
# `node_modules/@lit-ledger/api-client` being a working symlink/junction back
# to the workspace member. On Windows with stale Linux node_modules state,
# `npm install --workspaces` can exit 0 while leaving that junction broken,
# producing a silent "Failed to resolve import" once Vite boots.
#
# The probe runs `node` DIRECTLY (no cmd.exe routing) because node is a real
# PE/ELF binary, not an npm shim. Resolution is performed against `web/` -
# Vite's cwd at runtime - so probing here mirrors the actual import graph.
#
# Uses `import.meta.resolve(...)` (stable in node 20.6+, unflagged in 21+;
# project CI pins Node 26) instead of `await import(...)`. The latter would
# actually EXECUTE the target module: packages/api-client/package.json
# declares `"main": "./src/index.ts"`, and importing a .ts file requires
# node 22+ TypeScript stripping or a loader. import.meta.resolve only
# resolves the URL - it does NOT load the file - so this works on node 18+/
# 20+/22+ regardless of TS-stripping support. Semantically the probe wants
# to verify the package is *resolvable*, not *executable*.
#
# Captures node stderr (e.g. ERR_MODULE_NOT_FOUND, ERR_PACKAGE_PATH_NOT_EXPORTED)
# so workspace_resolution_diagnostic can surface the actual node error to the
# operator instead of just the package name. The redundant inline echo that
# used to fire here was removed so workspace_resolution_diagnostic owns the
# operator-visible narrative (single source of truth).
#
# Returns 0 if every package resolves; 1 on the first failure (with the
# specific package name + node's error message preserved in
# WORKSPACE_PROBE_LAST_STDERR so the heal path and the fail-fast diagnostic
# can attribute the failure).
# shellcheck disable=SC2317,SC2329  # Invoked from main() verify branch.
verify_workspace_packages() {
  local repo_root="${1:?repo_root required}"
  local -a pkgs=(@lit-ledger/api-client @lit-ledger/domain)
  local pkg probe_stderr probe_rc
  for pkg in "${pkgs[@]}"; do
    # Capture stderr into a variable while discarding stdout. The
    # `2>&1 >/dev/null` ordering swaps the descriptors so command-substitution
    # picks up stderr only, leaving the node module-resolution error text
    # intact for the diagnostic. Subshell isolates cwd / set -e.
    probe_stderr="$(
      ( cd "$repo_root/web" && node --input-type=module -e "const url = import.meta.resolve('$pkg'); if (!url) process.exit(2);" ) 2>&1 >/dev/null
    )"
    probe_rc=$?
    if [[ $probe_rc -ne 0 ]]; then
      # shellcheck disable=SC2034  # Read by workspace_resolution_diagnostic.
      WORKSPACE_PROBE_FAILED_PKG="$pkg"
      # shellcheck disable=SC2034  # Read by workspace_resolution_diagnostic.
      WORKSPACE_PROBE_LAST_STDERR="$probe_stderr"
      return 1
    fi
  done
  # shellcheck disable=SC2034  # Read by workspace_resolution_diagnostic.
  WORKSPACE_PROBE_FAILED_PKG=""
  # shellcheck disable=SC2034  # Read by workspace_resolution_diagnostic.
  WORKSPACE_PROBE_LAST_STDERR=""
  return 0
}

# workspace_resolution_diagnostic <repo_root> <failed_pkg>
# Emits the fail-fast diagnostic when the workspace probe is not recoverable
# (either the heal already ran, or the operator opted out of install
# management via LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL). Includes node/npm/OS
# versions so the support thread does not need to round-trip for them, names
# the failing package, and points at the recovery helpers and the
# troubleshooting skill (which Layer 5 will populate).
# shellcheck disable=SC2317,SC2329  # Invoked from main() verify branch.
workspace_resolution_diagnostic() {
  local repo_root="${1:?repo_root required}"
  local failed_pkg="${2:-<unknown>}"
  local node_version npm_version os_info probe_stderr
  node_version="$(node --version 2>/dev/null || echo "<node not on PATH>")"
  npm_version="$(npm --version 2>/dev/null || echo "<npm not on PATH>")"
  os_info="$(uname -srm 2>/dev/null || echo "<uname unavailable>")"
  probe_stderr="${WORKSPACE_PROBE_LAST_STDERR:-}"
  {
    echo "ERROR: workspace package resolution failed -- frontend cannot launch"
    echo "       missing/broken: $failed_pkg (probed from $repo_root/web via node --input-type=module)"
    echo "       node:  $node_version"
    echo "       npm:   $npm_version"
    echo "       os:    $os_info"
    if [ -n "$probe_stderr" ]; then
      echo ""
      echo "Node probe stderr (verbatim):"
      # Indent each captured line so it stays visually distinct from the
      # diagnostic chrome. Avoid sed -i to keep this read-only.
      printf '       %s\n' "$probe_stderr"
    fi
    echo ""
    echo "Likely cause: cross-platform node_modules state churn (e.g. switching between"
    echo "WSL/Linux and Windows-native shells in the same checkout leaves stale"
    echo "junctions that npm install cannot recreate cleanly)."
    echo ""
    echo "Remediation:"
    echo "  1. Run the clean helper to nuke every node_modules/:"
    echo "       bash scripts/clean-node-modules.sh        # Linux/macOS/WSL"
    echo "       pwsh scripts/clean-node-modules.ps1       # Windows"
    echo "  2. Reinstall: npm install --workspaces --include-workspace-root --include=dev --include=optional"
    echo "  3. Retry the launcher."
    echo ""
    echo "See .llm/skills/quick-launch-dev-troubleshooting/SKILL.md for the full playbook."
  } >&2
}

# heal_workspace_packages <repo_root>
# One-shot heal for a failing workspace_resolution probe. Sets the sentinel
# LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED=1 so a recursive failure cannot loop;
# the caller is responsible for honoring that sentinel on subsequent probes.
# Delegates the actual node_modules deletion to scripts/clean-node-modules.sh
# (the same helper users invoke manually) so the heal path and the manual
# recovery path stay byte-for-byte identical. Re-runs the standard
# `npm install --workspaces ...` afterwards so the post-install state matches
# install_frontend_deps. Returns 0 on success, non-zero on failure.
# shellcheck disable=SC2317,SC2329  # Invoked from main() verify branch.
heal_workspace_packages() {
  local repo_root="${1:?repo_root required}"
  export LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED=1
  echo "heal_workspace_packages: invoking bash scripts/clean-node-modules.sh to remove stale node_modules state"
  # clean-node-modules.sh does its own `git rev-parse --show-toplevel` + cd,
  # so an enclosing `cd "$repo_root"` is redundant. Invoke directly to keep
  # the heal path minimal and to avoid a doubled chdir if a future
  # clean-node-modules refactor inspects PWD.
  if ! bash "$repo_root/scripts/clean-node-modules.sh"; then
    echo "ERROR: heal_workspace_packages: scripts/clean-node-modules.sh failed" >&2
    return 1
  fi
  echo "heal_workspace_packages: reinstalling workspaces (this may take several minutes)..."
  # npm install MUST run from the repo root so the workspaces field is
  # honored; keep the subshell cd here.
  if ! ( cd "$repo_root" && npm install --workspaces --include-workspace-root --include=dev --include=optional ); then
    echo "ERROR: heal_workspace_packages: npm install failed after clean" >&2
    return 1
  fi
  echo "heal_workspace_packages: reinstall complete"
  return 0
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
  local repo_root="${DEV_REPO_ROOT:-}"
  if [ -z "$repo_root" ]; then
    repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
  fi

  # Build the inner bash -c command via printf %q so paths/ports cannot break
  # quoting even if $TMPDIR or other inputs contain single quotes / spaces.
  local inner_cmd
  if [ -n "$log_path" ]; then
    local q_log q_root q_api q_port
    printf -v q_log '%q' "$log_path"
    printf -v q_root '%q' "$repo_root"
    printf -v q_api '%q' "$api_port"
    printf -v q_port '%q' "$vite_port"
    printf -v inner_cmd 'exec > >(tee -a %s) 2>&1; cd %s && LIT_LEDGER_API_PORT=%s exec npm run dev --workspace web -- --port %s --strictPort false' \
      "$q_log" "$q_root" "$q_api" "$q_port"
  else
    local q_root q_api q_port
    printf -v q_root '%q' "$repo_root"
    printf -v q_api '%q' "$api_port"
    printf -v q_port '%q' "$vite_port"
    printf -v inner_cmd 'cd %s && LIT_LEDGER_API_PORT=%s exec npm run dev --workspace web -- --port %s --strictPort false' \
      "$q_root" "$q_api" "$q_port"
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
  # deps_cli_pref is "on" (--with-deps), "off" (--no-deps), or "" (no
  # explicit flag). Only the explicit flag wins over the env var; an
  # empty string means resolve_deps_mode falls through to the env var
  # then to auto-detect.
  local deps_cli_pref=""

  while [ $# -gt 0 ]; do
    case "$1" in
      --backend-only) backend_only=true; shift ;;
      --with-deps) deps_cli_pref="on"; shift ;;
      --no-deps) deps_cli_pref="off"; shift ;;
      # OTEL_OPT_OUT acknowledges the operator wants to skip the bundled
      # OTLP collector. ensure_bundled_otel short-circuits when set; the
      # backend then runs without telemetry export. Required because
      # ensure_bundled_otel is now fail-loud on compose-up errors.
      --no-otel) export OTEL_OPT_OUT=1; shift ;;
      -h|--help)
        cat <<'USAGE'
Usage: scripts/dev.sh [flags]

Launches the lit-ledger backend (and frontend, unless --backend-only) for
local development. Resolves API+Vite ports, supervises children, and
gracefully tears everything down on Ctrl-C.

Flags:
  --backend-only   Skip the Vite frontend; run only the Go backend.
  --with-deps      Force the dev deps stack (compose) to come up.
  --no-deps        Force LIT_LEDGER_DEPS_DEV_FALLBACK=1; do NOT bring up
                   the supervisor compose stack. Auto-host deps will be
                   reported as external for this process.
  --no-otel        Skip the bundled OTLP collector startup. Acknowledges
                   degraded observability (the backend still runs but
                   emits no telemetry to the bundled Grafana LGTM
                   stack). Equivalent to exporting
                   LIT_LEDGER_OTEL_BUNDLED=false. Without either, a
                   failed collector startup aborts the launcher. The
                   flag (OTEL_OPT_OUT=1) takes precedence over
                   LIT_LEDGER_OTEL_BUNDLED -- either signal alone skips
                   the collector, so passing --no-otel with a stale
                   LIT_LEDGER_OTEL_BUNDLED=true env still opts out.
  -h, --help       Print this help and exit.
USAGE
        exit 0
        ;;
      *)
        echo "Unknown option: $1" >&2
        echo "Accepted flags: --backend-only, --with-deps, --no-deps, --no-otel, -h, --help" >&2
        echo "Run 'scripts/dev.sh --help' for the full description." >&2
        exit 1
        ;;
    esac
  done

  trap cleanup EXIT INT TERM

  # Resolve repo root once and store it globally so start_deps_stack /
  # stop_deps_stack can reach it from the trap context.
  DEV_REPO_ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"

  set_state "preflight"
  ensure_required_commands "$backend_only"
  ensure_fd_limit
  ensure_inotify_capacity
  apply_watcher_fallback

  resolve_health_timeout
  local health_timeout="$HEALTH_TIMEOUT_SEC"
  echo "Startup timeout policy: profile=$STARTUP_PROFILE timeout=${health_timeout}s"

  resolve_deps_mode "$deps_cli_pref"
  if [ "$DEPS_MODE" = "on" ]; then
    echo "[dev.sh] deps mode = on (compose stack), supervisor sock = $DEV_REPO_ROOT/.dev/run/supervisor.sock"
    set_state "start_deps_stack"
    if ! start_deps_stack; then
      echo "ERROR: dev deps stack failed to start; aborting" >&2
      return 1
    fi
  else
    echo "[dev.sh] deps mode = off (LIT_LEDGER_DEPS_DEV_FALLBACK=1, calibre/ollama mode forced to external for this process)"
    export LIT_LEDGER_DEPS_DEV_FALLBACK=1
  fi

  set_state "ensure_otel"
  if ! ensure_bundled_otel; then
    echo "ERROR: bundled OTEL collector did not start; aborting (rerun with --no-otel or export LIT_LEDGER_OTEL_BUNDLED=false to acknowledge degraded observability)" >&2
    return 1
  fi

  set_state "select_ports"
  local api_port
  api_port=$(find_free_port 8080)
  echo "API port: $api_port"

  local vite_port=""
  if [ "$backend_only" = false ]; then
    vite_port=$(find_free_port 5173)
    echo "Vite port: $vite_port"
  fi

  # Symmetry with `build_backend` (cold compile): on a fresh checkout
  # node_modules does not exist, so a vanilla `npm run dev` exits with
  # `'vite' is not recognized` (Round-5 user report on Windows). Detect the
  # missing-deps state and auto-run `npm install` at the workspace ROOT (npm
  # workspaces hoists vite there) before any frontend launch. The new state
  # appears in the visible state stream ONLY when an install is actually
  # needed -- a warm checkout's state sequence is unchanged. Operators who
  # manage their own deps (CI cache restore, bind-mounted node_modules) can
  # set LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL=1 to short-circuit the
  # detect+install branch entirely.
  if [ "$backend_only" = false ]; then
    local readiness_failure
    readiness_failure="$(frontend_readiness_failure "$DEV_REPO_ROOT")"
    if [ -n "$readiness_failure" ]; then
      if ! frontend_skip_install_requested; then
        set_state "install_frontend_deps"
        install_frontend_deps "$DEV_REPO_ROOT"
      else
        local skip_install="${LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL-}"
        echo "WARN: LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL='$skip_install' is set but frontend dependency readiness failed ($readiness_failure). The frontend will likely fail to launch with \"'vite' is not recognized\" or stale shim errors. Unset the env or run \`npm install --workspaces --include-workspace-root --include=dev --include=optional\` manually in the repo root." >&2
      fi
    fi

    # Workspace-resolution probe + one-shot heal.
    # `npm install --workspaces` exit 0 is necessary but not sufficient on
    # Windows with cross-platform install state: the @lit-ledger/* junctions
    # in node_modules can be missing or unreadable even when npm reports
    # success, which surfaces later as Vite's "Failed to resolve import
    # @lit-ledger/api-client" -- AFTER the launcher already reported
    # STATE: running. Probe the resolution here, BEFORE wait_backend_healthy,
    # so the backend isn't waiting on a doomed frontend.
    set_state "verify_workspace"
    if ! verify_workspace_packages "$DEV_REPO_ROOT"; then
      local failed_pkg="${WORKSPACE_PROBE_FAILED_PKG:-<unknown>}"
      if [ "${LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED:-}" = "1" ]; then
        # The sentinel is set either by an in-process heal earlier in this
        # run (true post-heal failure) or by the operator before launch (no
        # heal actually ran). Distinguish the two cases so the diagnostic
        # is not misattributed when the env was inherited.
        echo "ERROR: workspace resolution failed and auto-heal not retried because LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED=1 is set (either the launcher already attempted heal during this run, or you set it manually). To retry heal: unset LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED and re-run scripts/dev.sh." >&2
        workspace_resolution_diagnostic "$DEV_REPO_ROOT" "$failed_pkg"
        return 1
      fi
      if frontend_skip_install_requested; then
        echo "ERROR: workspace resolution failed but LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL is set; auto-heal is skipped because the operator explicitly opted out of install management" >&2
        workspace_resolution_diagnostic "$DEV_REPO_ROOT" "$failed_pkg"
        return 1
      fi
      set_state "heal_workspace"
      if ! heal_workspace_packages "$DEV_REPO_ROOT"; then
        echo "ERROR: heal_workspace_packages failed" >&2
        workspace_resolution_diagnostic "$DEV_REPO_ROOT" "$failed_pkg"
        return 1
      fi
      if ! verify_workspace_packages "$DEV_REPO_ROOT"; then
        local reprobe_failed_pkg="${WORKSPACE_PROBE_FAILED_PKG:-<unknown>}"
        echo "ERROR: workspace resolution still failing after one-shot heal" >&2
        workspace_resolution_diagnostic "$DEV_REPO_ROOT" "$reprobe_failed_pkg"
        return 1
      fi
    fi
  fi

  # Compile to completion BEFORE the timed health wait. A cold compile of
  # native deps (modernc.org/libc) can exceed wait_healthy's readiness
  # timeout; building first decouples the bounded compile from the timed wait.
  set_state "build_backend"
  build_backend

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
