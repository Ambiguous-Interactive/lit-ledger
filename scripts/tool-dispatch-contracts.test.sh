#!/usr/bin/env bash
set -euo pipefail

# Contract tests for the cross-platform tool-dispatch subsystem.
#
# Validates static invariants of scripts/tools/registry.json,
# scripts/tools/tool-dispatch.sh, scripts/tools/tool-dispatch.ps1 and the
# call sites in scripts/check-workflows.sh /
# scripts/check-workflow-lint-deps.sh. Also runs end-to-end behavioral
# checks that exercise the dispatcher's `warm` and `run` paths, including
# the bash-only fallback (TOOL_DISPATCH_FORCE_BASH=1), so a future
# refactor cannot silently disable a code path on one OS.
#
# Behavioral tests warm the .cache/tools/ directory the first time and
# then run subsequent invocations against the populated cache so the
# total wall time stays in the single-digit seconds even on a cold
# clone. Network is exercised at most once per tool per test run.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

readonly REGISTRY_JSON="scripts/tools/registry.json"
readonly TD_SH="scripts/tools/tool-dispatch.sh"
readonly TD_PS1="scripts/tools/tool-dispatch.ps1"
readonly CHECK_WORKFLOWS="scripts/check-workflows.sh"
readonly CHECK_WORKFLOW_LINT_DEPS_SH="scripts/check-workflow-lint-deps.sh"

contract_init "tool-dispatch contracts"

# ---------------------------------------------------------------------------
# Static file existence
# ---------------------------------------------------------------------------
contract_assert_file_exists "$REGISTRY_JSON" "tool registry must exist at $REGISTRY_JSON"
contract_assert_file_exists "$TD_SH" "tool-dispatch bash entry must exist"
contract_assert_file_exists "$TD_PS1" "tool-dispatch PowerShell entry must exist"
contract_assert_file_exists "$CHECK_WORKFLOWS" "$CHECK_WORKFLOWS must exist"
contract_assert_file_exists "$CHECK_WORKFLOW_LINT_DEPS_SH" "$CHECK_WORKFLOW_LINT_DEPS_SH must exist"

# Executable bits on both dispatchers. PowerShell entry must be executable
# even on Linux so a contributor running the PS path through pwsh (or our
# scripts/run-pwsh.sh shim) does not get a permission-denied surprise.
for path in "$REPO_ROOT/$TD_SH" "$REPO_ROOT/$TD_PS1"; do
    if [[ -f "$path" && ! -x "$path" ]]; then
        contract_record_failure \
            "$path must be executable (the dispatchers are invoked directly)" \
            "$path" \
            "mode" \
            "expected +x, got non-executable"
    fi
done

# ---------------------------------------------------------------------------
# JSON validity + structural invariants
# ---------------------------------------------------------------------------
if [[ -f "$REGISTRY_JSON" ]]; then
    if ! python3 - "$REGISTRY_JSON" <<'PY' >/dev/null 2>&1; then
import json
import sys

with open(sys.argv[1], "r", encoding="utf-8") as f:
    json.load(f)
PY
        contract_record_failure \
            "$REGISTRY_JSON must be valid JSON (python3 -c 'json.load(...)' failed)" \
            "$REGISTRY_JSON" \
            "json-parse" \
            "json.load(open(registry_path)) raised"
    fi

    # yamllint entry
    yamllint_check="$(python3 - "$REGISTRY_JSON" <<'PY'
import json, sys
with open(sys.argv[1], 'r', encoding='utf-8') as f:
    reg = json.load(f)
tools = reg.get('tools', {})
y = tools.get('yamllint')
if not isinstance(y, dict):
    print('MISSING'); sys.exit(0)
if y.get('kind') != 'python-module':
    print('KIND:' + str(y.get('kind'))); sys.exit(0)
if y.get('version') != '1.38.0':
    print('VERSION:' + str(y.get('version'))); sys.exit(0)
print('OK')
PY
)"
    if [[ "$yamllint_check" != "OK" ]]; then
        contract_record_failure \
            "registry.json yamllint entry must be kind=python-module version=1.38.0" \
            "$REGISTRY_JSON" \
            "registry-shape" \
            "yamllint: $yamllint_check"
    fi

    # actionlint entry
    actionlint_check="$(python3 - "$REGISTRY_JSON" <<'PY'
import json, sys
with open(sys.argv[1], 'r', encoding='utf-8') as f:
    reg = json.load(f)
tools = reg.get('tools', {})
a = tools.get('actionlint')
if not isinstance(a, dict):
    print('MISSING'); sys.exit(0)
if a.get('kind') != 'github-binary':
    print('KIND:' + str(a.get('kind'))); sys.exit(0)
if a.get('version') != '1.7.12':
    print('VERSION:' + str(a.get('version'))); sys.exit(0)
print('OK')
PY
)"
    if [[ "$actionlint_check" != "OK" ]]; then
        contract_record_failure \
            "registry.json actionlint entry must be kind=github-binary version=1.7.12" \
            "$REGISTRY_JSON" \
            "registry-shape" \
            "actionlint: $actionlint_check"
    fi

    # Required checksum platforms. Each value must match the canonical
    # 64-char lowercase hex SHA256 form.
    required_platforms=("linux_amd64" "linux_arm64" "darwin_amd64" "darwin_arm64" "windows_amd64")
    for plat in "${required_platforms[@]}"; do
        sha_out="$(python3 - "$REGISTRY_JSON" "$plat" <<'PY'
import json, re, sys
registry_path = sys.argv[1]
plat = sys.argv[2]
with open(registry_path, 'r', encoding='utf-8') as f:
    reg = json.load(f)
sums = reg.get('tools', {}).get('actionlint', {}).get('checksums', {})
val = sums.get(plat)
if val is None:
    print('MISSING')
elif not isinstance(val, str):
    print('NONSTR:' + repr(val))
elif not re.match(r'^[a-f0-9]{64}$', val):
    print('BAD:' + val)
else:
    print('OK:' + val)
PY
)"
        if [[ "$sha_out" != OK:* ]]; then
            contract_record_failure \
                "actionlint checksums must include $plat as 64-char lowercase hex SHA256" \
                "$REGISTRY_JSON" \
                "registry-checksum" \
                "$plat: $sha_out"
        fi
    done
fi

# ---------------------------------------------------------------------------
# Security policy on the bash entry: same posture as
# scripts/actionlint-install-contracts.test.sh — no curl-piped shell.
# ---------------------------------------------------------------------------
assert_absent_pattern_in_file 'curl.*[|].*(bash|sh)' \
    "$TD_SH must not pipe curl output into bash/sh" "$TD_SH"
assert_absent_pattern_in_file 'curl.*(&&|;).*(bash|sh)' \
    "$TD_SH must not chain curl into bash/sh execution" "$TD_SH"
assert_absent_pattern_in_file 'download-actionlint\.bash' \
    "$TD_SH must not invoke the upstream download-actionlint.bash installer" "$TD_SH"

# Hardening invariants on the bash entry.
assert_pattern_in_file '^set -euo pipefail' \
    "$TD_SH must declare set -euo pipefail at the top" "$TD_SH"
assert_pattern_in_file 'detect_os' \
    "$TD_SH must define an OS detector function (detect_os)" "$TD_SH"
assert_pattern_in_file 'detect_arch' \
    "$TD_SH must define an architecture detector function (detect_arch)" "$TD_SH"
assert_fixed_string_in_file 'td_windows_host=false' \
    "$TD_SH must default to the bash implementation unless it detects a Windows shell host" "$TD_SH"
# shellcheck disable=SC2016 # Literal source text assertion; variables must not expand.
assert_fixed_string_in_file 'if [[ "$td_windows_host" == true && -z "${TOOL_DISPATCH_PWSH_OK:-}" ]]; then' \
    "$TD_SH must only probe pwsh on Windows shell hosts" "$TD_SH"
# shellcheck disable=SC2016 # Literal source text assertion; variables must not expand.
assert_fixed_string_in_file 'if [[ "$td_windows_host" == true && "${TOOL_DISPATCH_FORCE_BASH:-0}" != "1" && "${TOOL_DISPATCH_PWSH_OK:-0}" == "1" ]]; then' \
    "$TD_SH must only delegate to PowerShell on Windows shell hosts" "$TD_SH"
# OS detection must list at least the three supported families. These are
# matched as `uname -s` patterns inside the case body.
assert_pattern_in_file 'Linux\*' \
    "$TD_SH detect_os must recognize Linux uname" "$TD_SH"
assert_pattern_in_file 'Darwin\*' \
    "$TD_SH detect_os must recognize Darwin uname" "$TD_SH"
assert_pattern_in_file 'MINGW\*|MSYS\*|CYGWIN\*' \
    "$TD_SH detect_os must recognize Windows MSYS/MINGW/CYGWIN uname" "$TD_SH"

# ---------------------------------------------------------------------------
# Call-site delegation. The repo policy is: workflow lint goes through the
# dispatcher (no direct actionlint / yamllint invocations from these
# scripts).
# ---------------------------------------------------------------------------
# The pattern is matched as an extended regex against the actual call shape
# `bash "$REPO_ROOT/scripts/tools/tool-dispatch.sh" run <tool>` so the
# intermediate quote between `tool-dispatch.sh` and `run` is captured.
assert_pattern_in_file 'tool-dispatch\.sh"[[:space:]]+run[[:space:]]+actionlint' \
    "$CHECK_WORKFLOWS must invoke actionlint via tool-dispatch.sh run" "$CHECK_WORKFLOWS"
assert_pattern_in_file 'tool-dispatch\.sh"[[:space:]]+run[[:space:]]+yamllint' \
    "$CHECK_WORKFLOWS must invoke yamllint via tool-dispatch.sh run" "$CHECK_WORKFLOWS"
assert_pattern_in_file 'MINGW\*|MSYS\*|CYGWIN\*' \
    "$CHECK_WORKFLOWS must detect Windows shell hosts before repeated tool-dispatch run calls" "$CHECK_WORKFLOWS"
assert_fixed_string_in_file 'export TOOL_DISPATCH_PWSH_OK' \
    "$CHECK_WORKFLOWS must export the pwsh probe result so actionlint/yamllint dispatch calls reuse it" "$CHECK_WORKFLOWS"
assert_pattern_in_file 'tool-dispatch\.sh"[[:space:]]+warm' \
    "$CHECK_WORKFLOW_LINT_DEPS_SH must delegate dep warm-up to tool-dispatch.sh warm" \
    "$CHECK_WORKFLOW_LINT_DEPS_SH"

# ---------------------------------------------------------------------------
# Cache directory must be gitignored. Use git check-ignore on a probe path
# so we don't depend on the .gitignore literal — equally valid expressions
# (e.g. `.cache/`, `.cache/tools/`, `.cache/**`) all satisfy the contract.
# ---------------------------------------------------------------------------
if ! (cd "$REPO_ROOT" && git check-ignore -q .cache/tools/something 2>/dev/null); then
    contract_record_failure \
        ".cache/tools/ must be gitignored so cached downloads are never committed" \
        ".gitignore" \
        "gitignore-probe" \
        "git check-ignore .cache/tools/something did not match"
fi

# ---------------------------------------------------------------------------
# Behavioral end-to-end tests. These exercise the actual download + extract
# + SHA256-verify flow on first run; subsequent runs hit the cache. To keep
# the contract test idempotent and reasonably fast we warm the cache up
# front via the dispatcher itself (this is the very call site under test,
# so we'd hit the network here regardless).
# ---------------------------------------------------------------------------
behavioral_failures=()

if ! version_out="$(bash "$REPO_ROOT/$TD_SH" run yamllint --version 2>&1)"; then
    behavioral_failures+=("tool-dispatch.sh run yamllint --version exited non-zero")
    behavioral_failures+=("  output: $version_out")
elif [[ "$version_out" != *"1.38.0"* ]]; then
    behavioral_failures+=("tool-dispatch.sh run yamllint --version did not contain literal 1.38.0")
    behavioral_failures+=("  output: $version_out")
fi

if ! version_out="$(bash "$REPO_ROOT/$TD_SH" run actionlint --version 2>&1)"; then
    behavioral_failures+=("tool-dispatch.sh run actionlint --version exited non-zero")
    behavioral_failures+=("  output: $version_out")
elif [[ "$version_out" != *"1.7.12"* ]]; then
    behavioral_failures+=("tool-dispatch.sh run actionlint --version did not contain literal 1.7.12")
    behavioral_failures+=("  output: $version_out")
fi

# Idempotence: a second warm must be a cache hit. We assert by absence of
# the literal "downloading" diagnostic the dispatcher prints on a fresh
# fetch. First call may or may not download (depends on whether the cache
# was already populated by the version probes above); the SECOND call must
# definitely be a cache hit.
if ! warm_one="$(bash "$REPO_ROOT/$TD_SH" warm actionlint yamllint 2>&1)"; then
    behavioral_failures+=("tool-dispatch.sh warm (first call) exited non-zero")
    behavioral_failures+=("  output: $warm_one")
fi
if ! warm_two="$(bash "$REPO_ROOT/$TD_SH" warm actionlint yamllint 2>&1)"; then
    behavioral_failures+=("tool-dispatch.sh warm (second call) exited non-zero")
    behavioral_failures+=("  output: $warm_two")
elif printf '%s\n' "$warm_two" | grep -q 'downloading'; then
    behavioral_failures+=("tool-dispatch.sh warm (second call) re-downloaded; cache hit expected")
    behavioral_failures+=("  output: $warm_two")
fi

# Bash-fallback parity: the same warm command must succeed with the
# pwsh path forcibly disabled (TOOL_DISPATCH_FORCE_BASH=1). This is the
# only path Windows-without-pwsh ever exercises, so silent regression
# would only surface on that platform.
if ! warm_force_bash="$(TOOL_DISPATCH_FORCE_BASH=1 bash "$REPO_ROOT/$TD_SH" warm actionlint yamllint 2>&1)"; then
    behavioral_failures+=("TOOL_DISPATCH_FORCE_BASH=1 warm exited non-zero")
    behavioral_failures+=("  output: $warm_force_bash")
fi

# ---------------------------------------------------------------------------
# Truncated-cache detection. A 0-byte file at the cache path used to slip
# past the `[[ -x ]] && cache_path --version` probe — the filesystem
# preserves the executable bit through `truncate -s 0` and `bash empty-file`
# exits 0. Real-world trigger: Ctrl-C mid-extract, disk-full, kill-9 of a
# download in flight. The dispatcher MUST re-download in that scenario; if
# the size check ever regresses, every contributor with a corrupt cache
# silently runs an empty stub instead of actionlint.
#
# We exercise the bash backend explicitly (TOOL_DISPATCH_FORCE_BASH=1) so
# the test surfaces on every OS regardless of pwsh availability.
td_detect_platform() {
    local os arch
    case "$(uname -s 2>/dev/null || echo unknown)" in
        Linux*) os=linux ;;
        Darwin*) os=darwin ;;
        MINGW*|MSYS*|CYGWIN*) os=windows ;;
        *) printf '\n'; return 0 ;;
    esac
    case "$(uname -m 2>/dev/null || echo unknown)" in
        x86_64|amd64) arch=amd64 ;;
        arm64|aarch64) arch=arm64 ;;
        *) printf '\n'; return 0 ;;
    esac
    printf '%s_%s\n' "$os" "$arch"
}

td_platform="$(td_detect_platform)"
if [[ -n "$td_platform" ]]; then
    actionlint_version="$(python3 - "$REGISTRY_JSON" <<'PY'
import json, sys
with open(sys.argv[1], 'r', encoding='utf-8') as f:
    reg = json.load(f)
print(reg.get('tools', {}).get('actionlint', {}).get('version', ''))
PY
)"
    actionlint_binary="$(python3 - "$REGISTRY_JSON" "$td_platform" <<'PY'
import json, sys
registry_path = sys.argv[1]
plat = sys.argv[2]
os_key = plat.split('_', 1)[0]
with open(registry_path, 'r', encoding='utf-8') as f:
    reg = json.load(f)
print(reg.get('tools', {}).get('actionlint', {}).get('binary_name_per_os', {}).get(os_key, ''))
PY
)"
    truncate_cache_path="$REPO_ROOT/.cache/tools/actionlint/$actionlint_version/$td_platform/$actionlint_binary"

    if [[ -z "$actionlint_version" ]] || [[ -z "$actionlint_binary" ]]; then
        contract_record_failure \
            "registry lookup for actionlint version/binary failed; cannot exercise truncated-cache test" \
            "$REGISTRY_JSON" \
            "behavioral" \
            "platform=$td_platform version='$actionlint_version' binary='$actionlint_binary'"
    else
        # Case 1: a previously-warmed cache, truncated to 0 bytes, must
        # trigger a re-download on the next warm.
        pre_seed_warm=""
        pre_seed_rc=0
        pre_seed_warm="$(TOOL_DISPATCH_FORCE_BASH=1 bash "$REPO_ROOT/$TD_SH" warm actionlint 2>&1)" || pre_seed_rc=$?
        if (( pre_seed_rc != 0 )); then
            contract_record_failure \
                "tool-dispatch warm actionlint failed (pre-truncate seed)" \
                "$TD_SH" \
                "behavioral" \
                "rc=$pre_seed_rc output: $pre_seed_warm"
        elif [[ ! -s "$truncate_cache_path" ]]; then
            contract_record_failure \
                "expected cached actionlint at $truncate_cache_path after warm; got missing/empty" \
                "$TD_SH" \
                "behavioral" \
                "ls -la $truncate_cache_path -> $(ls -la "$truncate_cache_path" 2>&1)"
        else
            # Publish the zero-byte cache file with mv instead of
            # truncating in place: the same path may still be held busy
            # (ETXTBSY) by the verify exec inside the warm above — the
            # in-export gate suite warms and probes back-to-back — and
            # truncate(1) cannot write to a executing inode, while mv
            # replaces it atomically and lands in the same 0-byte state
            # the case needs.
            zero_probe="$truncate_cache_path.zero-probe"
            : >"$zero_probe"
            chmod +x "$zero_probe"
            mv -f "$zero_probe" "$truncate_cache_path"
            if [[ -s "$truncate_cache_path" ]]; then
                contract_record_failure \
                    "zero-probe publish did not zero $truncate_cache_path; cannot exercise truncated-cache test" \
                    "$TD_SH" \
                    "behavioral" \
                    "size $(wc -c <"$truncate_cache_path" 2>/dev/null || echo 'unknown')"
            else
                truncated_warm=""
                truncated_rc=0
                truncated_warm="$(TOOL_DISPATCH_FORCE_BASH=1 bash "$REPO_ROOT/$TD_SH" warm actionlint 2>&1)" || truncated_rc=$?
                if (( truncated_rc != 0 )); then
                    contract_record_failure \
                        "tool-dispatch warm actionlint with truncated cache exited non-zero" \
                        "$TD_SH" \
                        "behavioral" \
                        "rc=$truncated_rc output: $truncated_warm"
                fi
                if ! printf '%s\n' "$truncated_warm" | grep -q 'downloading'; then
                    contract_record_failure \
                        "tool-dispatch failed to re-download truncated cached binary" \
                        "$TD_SH" \
                        "behavioral" \
                        "expected 'downloading' line; got: $truncated_warm"
                fi
                if [[ ! -s "$truncate_cache_path" ]]; then
                    contract_record_failure \
                        "tool-dispatch did not restore non-empty $truncate_cache_path" \
                        "$TD_SH" \
                        "behavioral" \
                        "size $(wc -c <"$truncate_cache_path" 2>/dev/null || echo 'unknown')"
                fi
            fi
        fi

        # Case 2: a fresh 0-byte file dropped into the cache directly
        # (no prior warm in this test step) must also trigger re-download.
        # This catches a regression where a successful warm masks the
        # post-truncate detection (e.g. by relying on stale stat data).
        rm -f "$truncate_cache_path"
        mkdir -p "$(dirname "$truncate_cache_path")"
        : >"$truncate_cache_path"
        chmod +x "$truncate_cache_path"
        if [[ -s "$truncate_cache_path" ]]; then
            contract_record_failure \
                "test setup error: $truncate_cache_path should be 0 bytes" \
                "$TD_SH" \
                "behavioral" \
                "size $(wc -c <"$truncate_cache_path" 2>/dev/null || echo 'unknown')"
        else
            fresh_zero_warm=""
            fresh_zero_rc=0
            fresh_zero_warm="$(TOOL_DISPATCH_FORCE_BASH=1 bash "$REPO_ROOT/$TD_SH" warm actionlint 2>&1)" || fresh_zero_rc=$?
            if (( fresh_zero_rc != 0 )); then
                contract_record_failure \
                    "tool-dispatch warm with 0-byte fresh cache exited non-zero" \
                    "$TD_SH" \
                    "behavioral" \
                    "rc=$fresh_zero_rc output: $fresh_zero_warm"
            fi
            if ! printf '%s\n' "$fresh_zero_warm" | grep -q 'downloading'; then
                contract_record_failure \
                    "tool-dispatch failed to re-download 0-byte cached binary placed directly" \
                    "$TD_SH" \
                    "behavioral" \
                    "expected 'downloading' line; got: $fresh_zero_warm"
            fi
            if [[ ! -s "$truncate_cache_path" ]]; then
                contract_record_failure \
                    "tool-dispatch did not restore non-empty $truncate_cache_path after 0-byte seed" \
                    "$TD_SH" \
                    "behavioral" \
                    "size $(wc -c <"$truncate_cache_path" 2>/dev/null || echo 'unknown')"
            fi
        fi
    fi
fi

# registry_map_field must stay inside the named tool's block. Before the
# fix, a map the tool lacks (asset_arch) was read from the NEXT tool, so
# actionlint on amd64 asked for gitleaks' "x64" asset name.
map_fixture_dir=""
if contract_assign_temp_dir map_fixture_dir \
    "registry_map_field fixture directory must be creatable" "$TD_SH" "tempdir"; then
    cat >"$map_fixture_dir/registry.json" <<'JSON'
{
  "tools": {
    "first": {
      "kind": "github-binary",
      "checksums": {
        "linux_amd64": "1111111111111111111111111111111111111111111111111111111111111111"
      }
    },
    "second": {
      "kind": "github-binary",
      "asset_arch": {
        "amd64": "x64"
      },
      "checksums": {
        "linux_arm64": "2222222222222222222222222222222222222222222222222222222222222222"
      }
    }
  }
}
JSON
    map_field_probe="$(
        REGISTRY_PATH="$map_fixture_dir/registry.json" bash -c '
            set -euo pipefail
            source <(sed -n "/^registry_map_field() {/,/^}/p" "$1")
            printf "%s|%s|%s|%s\n" \
                "$(registry_map_field first asset_arch amd64)" \
                "$(registry_map_field first checksums linux_arm64)" \
                "$(registry_map_field second asset_arch amd64)" \
                "$(registry_map_field second checksums linux_arm64)"
        ' _ "$REPO_ROOT/$TD_SH" 2>&1
    )" || true
    rm -rf "$map_fixture_dir"
    if [[ "$map_field_probe" != "||x64|2222222222222222222222222222222222222222222222222222222222222222" ]]; then
        contract_record_failure \
            "registry_map_field must not read a map from the next tool's block" \
            "$TD_SH" \
            "registry_map_field" \
            "expected '||x64|2222…', got '$map_field_probe'"
    fi
fi

if ! version_out="$(bash "$REPO_ROOT/$TD_SH" run gitleaks --version 2>&1)"; then
    behavioral_failures+=("tool-dispatch.sh run gitleaks --version exited non-zero")
    behavioral_failures+=("  output: $version_out")
elif [[ "$version_out" != *"8.30.1"* ]]; then
    behavioral_failures+=("tool-dispatch.sh run gitleaks --version did not contain literal 8.30.1")
    behavioral_failures+=("  output: $version_out")
fi

if (( ${#behavioral_failures[@]} > 0 )); then
    for line in "${behavioral_failures[@]}"; do
        contract_record_failure \
            "tool-dispatch behavioral parity failed" \
            "$TD_SH" \
            "behavioral" \
            "$line"
    done
fi

contract_finish
