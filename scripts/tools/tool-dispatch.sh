#!/usr/bin/env bash
# Cross-platform tool dispatcher (bash front-end).
#
# Uses the bash implementation by default on POSIX hosts. On Windows
# (Git Bash/MSYS/MINGW/Cygwin), delegates to the PowerShell implementation
# when a usable pwsh runtime exists. The bash implementation handles both
# registry kinds:
#   - python-module: invoke as `<python> -m <module>` to bypass fragile
#     PATH-based binary discovery (the root cause of the Windows hook
#     failure we are fixing).
#   - github-binary: download the pinned release tarball into a repo-local
#     cache, verify SHA256, extract, and exec by absolute path.
#
# Exit codes match the .ps1 implementation:
#   0  success
#   1  missing tool / unrecoverable resolution failure
#   2  checksum verification failed
#   3  network error
#   4  registry parse / configuration error

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
readonly REPO_ROOT
REGISTRY_PATH="$SCRIPT_DIR/registry.json"
readonly REGISTRY_PATH

td_info() {
    # Diagnostics go to stderr so callers that capture stdout via $() to
    # receive resolved tool paths (e.g. `path "$(td_resolve ...)"`) do not
    # silently swallow drift/install progress messages. Matches the
    # PowerShell backend's Write-Host (which writes to the host stream).
    printf 'tool-dispatch: %s\n' "$*" >&2
}

td_err() {
    printf 'tool-dispatch: ERROR: %s\n' "$*" >&2
}

# registry_validate: confirm registry.json exists and parses as JSON before
# any subcommand dispatch. Without this probe a corrupt/missing registry.json
# surfaces as "tool 'X' is not registered" from registry_field, which masks
# the real cause. The PowerShell backend already reports a clean parse error
# with exit code 4; this restores parity.
#
# Use python3 (already a hard dependency for the rest of the toolchain) when
# available so the diagnostic message is precise. Fall back to a heuristic
# brace check only when neither python3 nor python is on PATH.
registry_validate() {
    if [[ ! -f "$REGISTRY_PATH" ]]; then
        td_err "registry not found at $REGISTRY_PATH"
        exit 4
    fi
    local err
    if command -v python3 >/dev/null 2>&1; then
        if ! err="$(python3 -c "import json,sys; json.load(open(sys.argv[1]))" "$REGISTRY_PATH" 2>&1)"; then
            td_err "failed to parse registry.json: $err"
            exit 4
        fi
    elif command -v python >/dev/null 2>&1; then
        if ! err="$(python -c "import json,sys; json.load(open(sys.argv[1]))" "$REGISTRY_PATH" 2>&1)"; then
            td_err "failed to parse registry.json: $err"
            exit 4
        fi
    else
        # Heuristic fallback: assert the file starts with `{` and ends with
        # `}` after trimming whitespace. Catches the common "empty/truncated
        # file" and "trailing garbage" failures without a JSON parser.
        local content
        content="$(tr -d '[:space:]' <"$REGISTRY_PATH")"
        if [[ -z "$content" ]] || [[ "${content:0:1}" != "{" ]] || [[ "${content: -1}" != "}" ]]; then
            td_err "failed to parse registry.json: file is not a JSON object (no python interpreter available for precise diagnostics)"
            exit 4
        fi
    fi
}

td_windows_host=false
case "$(uname -s 2>/dev/null || echo unknown)" in
    MINGW*|MSYS*|CYGWIN*) td_windows_host=true ;;
esac

if [[ "$td_windows_host" == true && -z "${TOOL_DISPATCH_PWSH_OK:-}" ]]; then
    if bash "$REPO_ROOT/scripts/run-pwsh.sh" --check >/dev/null 2>&1; then
        TOOL_DISPATCH_PWSH_OK=1
    else
        TOOL_DISPATCH_PWSH_OK=0
    fi
    export TOOL_DISPATCH_PWSH_OK
fi

if [[ "$td_windows_host" == true && "${TOOL_DISPATCH_FORCE_BASH:-0}" != "1" && "${TOOL_DISPATCH_PWSH_OK:-0}" == "1" ]]; then
    exec bash "$REPO_ROOT/scripts/run-pwsh.sh" \
        -NoProfile -NonInteractive \
        -File "$SCRIPT_DIR/tool-dispatch.ps1" \
        "$@"
fi

# Bash 3.2-compatible fallback implementation. No associative arrays, no
# mapfile, no namerefs. We parse registry.json with grep/sed because the
# repo policy forbids new dependencies (no jq).

detect_os() {
    case "$(uname -s 2>/dev/null || echo unknown)" in
        Linux*) printf 'linux\n' ;;
        Darwin*) printf 'darwin\n' ;;
        MINGW*|MSYS*|CYGWIN*) printf 'windows\n' ;;
        *)
            td_err "unsupported uname: $(uname -s 2>/dev/null || echo unknown)"
            return 1
            ;;
    esac
}

detect_arch() {
    local m
    m="$(uname -m 2>/dev/null || echo unknown)"
    case "$m" in
        x86_64|amd64) printf 'amd64\n' ;;
        arm64|aarch64) printf 'arm64\n' ;;
        armv6l|armv7l) printf 'armv6\n' ;;
        i386|i686) printf '386\n' ;;
        *)
            td_err "unsupported arch: $m"
            return 1
            ;;
    esac
}

# registry_field <tool> <field>
# Returns the scalar value of a top-level field for <tool> in registry.json.
# The registry is small, hand-authored, and follows a strict 2-space indent;
# this targeted extractor avoids pulling in jq. The regex anchors on the
# tool block heading then matches the field key at depth 2 (6 leading
# spaces).
registry_field() {
    local tool="$1"
    local field="$2"
    # `tool` and `field` are concatenated into regexes below ($0 ~ "..."
    # tool "...", $0 ~ "..." field "..."), so they are passed via ENVIRON
    # (not `-v`): gawk strips unrecognised backslash escapes from `-v`
    # assignments, which would corrupt a regex operand.
    __CONTRACT_AWK_TOOL="$tool" __CONTRACT_AWK_FIELD="$field" awk '
        BEGIN {
            in_tool = 0; depth = 0
            tool = ENVIRON["__CONTRACT_AWK_TOOL"]
            field = ENVIRON["__CONTRACT_AWK_FIELD"]
        }
        # Track when we enter the named tool block: a line like `"<tool>": {`
        # at depth 2 (4 leading spaces under "tools": { at depth 1).
        $0 ~ "^[[:space:]]+\"" tool "\"[[:space:]]*:[[:space:]]*\\{" {
            in_tool = 1
            next
        }
        in_tool == 1 {
            # End of tool block when we see a line that starts the next
            # sibling: `},` at depth 2 or anything with 4 or fewer leading
            # spaces that closes the block.
            if ($0 ~ "^[[:space:]]+\\}[[:space:]]*,?[[:space:]]*$") {
                # Heuristic: a closing brace at any column <= 4 ends the
                # tool block.
                indent = match($0, /[^[:space:]]/) - 1
                if (indent <= 4) {
                    in_tool = 0
                    next
                }
            }
            # Match the named scalar field. Accept string OR number scalar.
            if ($0 ~ "^[[:space:]]+\"" field "\"[[:space:]]*:") {
                v = $0
                sub(/^[^:]*:[[:space:]]*/, "", v)
                sub(/[[:space:]]*,?[[:space:]]*$/, "", v)
                # Strip surrounding quotes for string values.
                if (substr(v, 1, 1) == "\"" && substr(v, length(v), 1) == "\"") {
                    v = substr(v, 2, length(v) - 2)
                }
                print v
                exit 0
            }
        }
    ' "$REGISTRY_PATH"
}

# registry_map_field <tool> <map_name> <map_key>
# Reads a nested object map (e.g. checksums.linux_amd64).
registry_map_field() {
    local tool="$1"
    local map_name="$2"
    local map_key="$3"
    # `tool`, `map_name`, and `map_key` are concatenated into regexes
    # below ($0 ~ "..." <var> "..."), so they are passed via ENVIRON (not
    # `-v`): gawk strips unrecognised backslash escapes from `-v`
    # assignments, which would corrupt a regex operand.
    __CONTRACT_AWK_TOOL="$tool" __CONTRACT_AWK_MAP_NAME="$map_name" __CONTRACT_AWK_MAP_KEY="$map_key" awk '
        BEGIN {
            in_tool = 0; in_map = 0
            tool = ENVIRON["__CONTRACT_AWK_TOOL"]
            map_name = ENVIRON["__CONTRACT_AWK_MAP_NAME"]
            map_key = ENVIRON["__CONTRACT_AWK_MAP_KEY"]
        }
        $0 ~ "^[[:space:]]+\"" tool "\"[[:space:]]*:[[:space:]]*\\{" {
            in_tool = 1
            next
        }
        # Stop at the end of the tool block (a closing brace at depth 2 or
        # shallower), so a map the tool lacks is not read from the next
        # tool in the registry.
        in_tool == 1 && in_map == 0 && $0 ~ "^[[:space:]]*\\}[[:space:]]*,?[[:space:]]*$" {
            if (match($0, /[^[:space:]]/) - 1 <= 4) {
                exit 0
            }
        }
        in_tool == 1 && $0 ~ "^[[:space:]]+\"" map_name "\"[[:space:]]*:[[:space:]]*\\{" {
            in_map = 1
            next
        }
        in_map == 1 {
            if ($0 ~ "^[[:space:]]+\\}[[:space:]]*,?[[:space:]]*$") {
                in_map = 0
                next
            }
            if ($0 ~ "^[[:space:]]+\"" map_key "\"[[:space:]]*:") {
                v = $0
                sub(/^[^:]*:[[:space:]]*/, "", v)
                sub(/[[:space:]]*,?[[:space:]]*$/, "", v)
                if (substr(v, 1, 1) == "\"" && substr(v, length(v), 1) == "\"") {
                    v = substr(v, 2, length(v) - 2)
                }
                print v
                exit 0
            }
        }
    ' "$REGISTRY_PATH"
}

# registry_tool_kind <tool>
registry_tool_kind() {
    registry_field "$1" 'kind'
}

# registry_list_tools
# Single grep+sed path: previous awk implementation relied on the GNU 3-arg
# `match()` extension which mawk/POSIX awk reject — and a third variant that
# silently returns 0 with no output would have masked the fallback path. The
# simpler grep form is enough for the strict 2-space indent registry.
registry_list_tools() {
    grep -E '^[[:space:]]{4}"[A-Za-z0-9_-]+"[[:space:]]*:[[:space:]]*\{' "$REGISTRY_PATH" \
        | sed -E 's/^[[:space:]]+"([^"]+)".*/\1/'
}

# pick_python: return the first usable python interpreter command.
#
# On Windows the `py` launcher may be the Microsoft Store stub when no Python
# is installed: invoking it opens the Store install dialog and may hang. We
# probe each candidate by actually running `--version` and requiring a
# successful exit; the Store stub typically prints to stderr and either
# blocks or exits non-zero, so this guards against the dialog hang.
pick_python() {
    local candidate
    for candidate in python3 python py; do
        if ! command -v "$candidate" >/dev/null 2>&1; then
            continue
        fi
        if [[ "$candidate" == "py" ]]; then
            # `py -3 --version` exits non-zero (or hangs the Store stub
            # short-circuits to a non-stdout response) when no Python 3 is
            # installed. Combined with the candidate ordering below
            # (python3 -> python -> py), this means we only ever fall
            # through to `py` when nothing else is available, and even then
            # only when `py -3` actually responds with a version.
            if py -3 --version >/dev/null 2>&1; then
                printf 'py\n'
                return 0
            fi
            continue
        fi
        if "$candidate" --version >/dev/null 2>&1; then
            printf '%s\n' "$candidate"
            return 0
        fi
    done
    return 1
}

# python_invoke <python> [args...]
python_invoke() {
    local py="$1"
    shift
    if [[ "$py" == "py" ]]; then
        py -3 "$@"
    else
        "$py" "$@"
    fi
}

# python_module_version <python> <module>
# Parses `--version` output and prints the first whitespace-separated token
# that looks like a dotted version. yamllint prints `yamllint 1.37.1`; the
# scheme also tolerates `Module X.Y.Z` and `X.Y.Z` shapes.
python_module_version() {
    local py="$1"
    local module="$2"
    local raw
    if ! raw="$(python_invoke "$py" -m "$module" --version 2>&1)"; then
        return 1
    fi
    # Match the FIRST version-like token (digits and dots) anywhere in the
    # output. Use word-boundary anchors so a leading prefix (`yamllint
    # 1.37.1`) is fine and build suffixes (`1.37.1+abc`, `1.37.1-dev`) are
    # tolerated by stopping at the first non-version character. Mirrors the
    # PowerShell backend's `\b\d+(\.\d+)+\b` regex.
    printf '%s\n' "$raw" | grep -oE '\b[0-9]+(\.[0-9]+)+\b' | head -1
}

resolve_python_module() {
    local tool="$1"
    local module package pinned_version
    module="$(registry_field "$tool" 'module')"
    package="$(registry_field "$tool" 'package')"
    pinned_version="$(registry_field "$tool" 'version')"
    if [[ -z "$module" ]] || [[ -z "$package" ]]; then
        td_err "$tool: missing module/package entry in registry.json"
        return 4
    fi

    local py
    if ! py="$(pick_python)"; then
        td_err "no Python interpreter found for $tool (tried python3, python, py)"
        return 1
    fi

    # First, check importability. If absent, install at the pinned pin.
    if ! python_invoke "$py" -m "$module" --version >/dev/null 2>&1; then
        td_info "installing $package via $py -m pip --user"
        if ! python_invoke "$py" -m pip install --user --disable-pip-version-check --upgrade "$package" >/dev/null; then
            td_err "pip install failed for $package"
            return 1
        fi
        if ! python_invoke "$py" -m "$module" --version >/dev/null 2>&1; then
            td_err "$package installed but module '$module' still fails verification"
            return 1
        fi
    fi

    # Enforce the pinned version. If the module is importable but at a
    # different version (e.g. a contributor has the system package
    # installed at 1.40 while we pin 1.37.1), upgrade/downgrade to the
    # pinned version so workflow-lint output is identical across
    # contributors.
    if [[ -n "$pinned_version" ]]; then
        local installed_version
        installed_version="$(python_module_version "$py" "$module" || true)"
        if [[ "$installed_version" != "$pinned_version" ]]; then
            td_info "$tool version drift: installed=$installed_version pinned=$pinned_version; reinstalling at pin"
            if ! python_invoke "$py" -m pip install --user --disable-pip-version-check --upgrade "$package" >/dev/null; then
                td_err "pip install failed for $package (pinned $pinned_version)"
                return 1
            fi
            installed_version="$(python_module_version "$py" "$module" || true)"
            if [[ "$installed_version" != "$pinned_version" ]]; then
                td_err "$tool: pinned version is $pinned_version but installed is '$installed_version' even after pip install --upgrade. Recover with: $py -m pip install --user $package"
                return 1
            fi
        fi
    fi

    printf '%s\t%s\n' "$py" "$module"
}

# pick_sha256: select the available SHA256 utility (sha256sum on Linux/MSYS,
# shasum on macOS). Echoes a command name + space-separated argv prefix.
pick_sha256() {
    if command -v sha256sum >/dev/null 2>&1; then
        printf 'sha256sum\n'
        return 0
    fi
    if command -v shasum >/dev/null 2>&1; then
        printf 'shasum -a 256\n'
        return 0
    fi
    return 1
}

compute_sha256() {
    local file="$1"
    local sha_cmd
    if ! sha_cmd="$(pick_sha256)"; then
        td_err "no SHA256 utility available (sha256sum or shasum)"
        return 1
    fi
    # shellcheck disable=SC2086 # sha_cmd may include args
    $sha_cmd "$file" | awk '{ print tolower($1) }'
}

# extract_archive <archive> <dest_dir> <ext>
extract_archive() {
    local archive="$1"
    local dest="$2"
    local ext="$3"
    case "$ext" in
        tar.gz|tgz)
            tar -xzf "$archive" -C "$dest"
            ;;
        zip)
            if command -v unzip >/dev/null 2>&1; then
                unzip -q "$archive" -d "$dest"
            else
                # bsdtar (default on macOS and recent Linux) accepts zip.
                tar -xf "$archive" -C "$dest"
            fi
            ;;
        *)
            td_err "unsupported archive extension: $ext"
            return 4
            ;;
    esac
}

# resolve_github_binary <tool>
# Executes inside a subshell so the EXIT trap used to clean the staging
# directory is scoped to this function only — it cannot shadow an outer
# trap installed by a caller.
resolve_github_binary() (
    set -euo pipefail
    local tool="$1"
    local version repo template os_key arch_key
    version="$(registry_field "$tool" 'version')"
    repo="$(registry_field "$tool" 'repo')"
    template="$(registry_field "$tool" 'asset_template')"
    if ! os_key="$(detect_os)"; then
        return 1
    fi
    if ! arch_key="$(detect_arch)"; then
        return 1
    fi

    local ext binary_name expected_sha
    ext="$(registry_map_field "$tool" 'archive_kind_per_os' "$os_key")"
    binary_name="$(registry_map_field "$tool" 'binary_name_per_os' "$os_key")"
    expected_sha="$(registry_map_field "$tool" 'checksums' "${os_key}_${arch_key}")"

    if [[ -z "$version" ]] || [[ -z "$repo" ]] || [[ -z "$template" ]]; then
        td_err "$tool: missing version/repo/asset_template in registry.json"
        return 4
    fi
    if [[ -z "$ext" ]]; then
        td_err "$tool: archive_kind_per_os has no entry for OS '$os_key'"
        return 4
    fi
    if [[ -z "$binary_name" ]]; then
        td_err "$tool: binary_name_per_os has no entry for OS '$os_key'"
        return 4
    fi
    if [[ -z "$expected_sha" ]]; then
        td_err "$tool: no SHA256 checksum registered for platform '${os_key}_${arch_key}'"
        return 4
    fi

    expected_sha="$(printf '%s' "$expected_sha" | awk '{ print tolower($0) }')"

    local cache_dir cache_path
    cache_dir="$REPO_ROOT/.cache/tools/$tool/$version/${os_key}_${arch_key}"
    cache_path="$cache_dir/$binary_name"

    # A cached binary is valid only if:
    #   1) it has nonzero size — a 0-byte file at $cache_path satisfies
    #      `[[ -x ]]` (the executable bit is a filesystem attribute that
    #      survives truncation) and `bash empty-file` exits 0, so without
    #      a size check Ctrl-C / disk-full / kill-9 mid-download leaves a
    #      stub the dispatcher treats as "working".
    #   2) the executable bit is set.
    #   3) `--version` exits 0 AND writes nothing to stderr — a
    #      partially-extracted binary or a wrapper shim can exit 0 while
    #      printing a warning ("could not locate runtime config" etc.);
    #      requiring an empty stderr matches the pwsh Test-BinaryWorks
    #      behavior and forces those edge cases through the re-download
    #      path.
    local cache_stderr
    cache_stderr="$(mktemp)"
    if [[ -s "$cache_path" ]] \
        && [[ -x "$cache_path" ]] \
        && "$cache_path" --version >/dev/null 2>"$cache_stderr" \
        && [[ ! -s "$cache_stderr" ]]; then
        rm -f "$cache_stderr"
        printf '%s\n' "$cache_path"
        return 0
    fi
    rm -f "$cache_stderr"

    mkdir -p "$cache_dir"

    # Some projects spell architectures differently in release asset names
    # (gitleaks ships x64/x32, not amd64/386). The optional asset_arch map
    # renames the arch for the asset only; the cache path and checksum key
    # keep the canonical name.
    local asset_arch
    asset_arch="$(registry_map_field "$tool" 'asset_arch' "$arch_key")"
    if [[ -z "$asset_arch" ]]; then
        asset_arch="$arch_key"
    fi

    local asset
    asset="$template"
    asset="${asset//\$\{version\}/$version}"
    asset="${asset//\$\{os\}/$os_key}"
    asset="${asset//\$\{arch\}/$asset_arch}"
    asset="${asset//\$\{ext\}/$ext}"

    local url="https://github.com/$repo/releases/download/v$version/$asset"

    # Fail-early curl probe: if curl is missing there is no point telling
    # the user we are about to download anything. Emit the diagnostic
    # only after we have confirmed the download is actually feasible.
    if ! command -v curl >/dev/null 2>&1; then
        td_err "curl is required for github-binary downloads"
        return 1
    fi

    td_info "downloading $asset from $url"

    local staging_root staging_dir
    staging_root="$REPO_ROOT/.cache/tools/.staging"
    mkdir -p "$staging_root"
    staging_dir="$(mktemp -d "$staging_root/${tool}.XXXXXXXX")"
    # shellcheck disable=SC2064  # expand staging_dir now, not at trap time
    trap "rm -rf '$staging_dir'" EXIT INT TERM

    local archive="$staging_dir/$asset"

    if ! curl -fsSL --retry 2 --retry-delay 1 -o "$archive" "$url"; then
        td_err "network error downloading $url"
        rm -f "$archive"
        return 3
    fi
    if [[ ! -s "$archive" ]]; then
        td_err "downloaded archive missing or empty: $archive"
        return 3
    fi

    local actual_sha
    actual_sha="$(compute_sha256 "$archive")"
    if [[ "$actual_sha" != "$expected_sha" ]]; then
        td_err "$tool: SHA256 mismatch for $asset (expected $expected_sha, got $actual_sha)"
        return 2
    fi
    td_info "SHA256 verified for $asset"

    local extract_dir="$staging_dir/extracted"
    mkdir -p "$extract_dir"
    if ! extract_archive "$archive" "$extract_dir" "$ext"; then
        return 1
    fi

    local found
    found="$(find "$extract_dir" -type f -name "$binary_name" -print -quit 2>/dev/null || true)"
    if [[ -z "$found" ]]; then
        td_err "$tool: extracted archive does not contain '$binary_name'"
        return 1
    fi

    local temp_binary="$staging_dir/$binary_name.staging"
    cp "$found" "$temp_binary"
    chmod +x "$temp_binary"

    # Near-atomic publish: mv onto the same filesystem replaces $cache_path.
    # On POSIX rename() is fully atomic when source/dest live on the same
    # mount; on Windows the equivalent is delete-then-rename which is
    # atomic *when nothing else has the destination open*, but a concurrent
    # reader holding $cache_path can momentarily block the rename. The
    # window is small enough in practice that we accept it.
    mv -f "$temp_binary" "$cache_path"

    # macOS quarantine: downloaded binaries acquire com.apple.quarantine
    # which triggers a Gatekeeper dialog the first time the binary runs.
    # Strip it so the verify call below — and every subsequent invocation
    # — runs without an interactive prompt.
    if [[ "$os_key" == "darwin" ]] && command -v xattr >/dev/null 2>&1; then
        xattr -d com.apple.quarantine "$cache_path" 2>/dev/null || true
    fi

    if ! "$cache_path" --version >/dev/null 2>&1; then
        td_err "$tool: installed binary at $cache_path failed verification"
        return 1
    fi

    td_info "cached $tool $version at $cache_path"
    printf '%s\n' "$cache_path"
)

resolve_tool() {
    local tool="$1"
    local kind
    kind="$(registry_tool_kind "$tool")"
    if [[ -z "$kind" ]]; then
        td_err "tool '$tool' is not registered in registry.json"
        return 1
    fi
    case "$kind" in
        python-module)
            local result rc=0
            result="$(resolve_python_module "$tool")" || rc=$?
            if (( rc != 0 )); then
                return "$rc"
            fi
            printf 'python-module\t%s\n' "$result"
            ;;
        github-binary)
            local path rc=0
            path="$(resolve_github_binary "$tool")" || rc=$?
            if (( rc != 0 )); then
                return "$rc"
            fi
            printf 'github-binary\t%s\n' "$path"
            ;;
        *)
            td_err "$tool: unknown kind '$kind'"
            return 4
            ;;
    esac
}

cmd_run() {
    if [[ $# -lt 1 ]]; then
        td_err "usage: tool-dispatch run <tool> [args...]"
        exit 1
    fi
    local tool="$1"
    shift
    local resolved rc=0
    resolved="$(resolve_tool "$tool")" || rc=$?
    if (( rc != 0 )); then
        exit "$rc"
    fi
    local kind="${resolved%%	*}"
    local rest="${resolved#*	}"
    case "$kind" in
        python-module)
            local py module
            py="${rest%%	*}"
            module="${rest#*	}"
            exec_python_invoke "$py" -m "$module" "$@"
            ;;
        github-binary)
            exec "$rest" "$@"
            ;;
    esac
}

# exec_python_invoke replaces the current process with the python interpreter
# call. Needed because `exec python_invoke ...` would exec the bash function
# wrapper, not the underlying binary.
exec_python_invoke() {
    local py="$1"
    shift
    if [[ "$py" == "py" ]]; then
        exec py -3 "$@"
    else
        exec "$py" "$@"
    fi
}

cmd_warm() {
    local targets=()
    if [[ $# -eq 0 ]]; then
        while IFS= read -r t; do
            [[ -n "$t" ]] && targets+=("$t")
        done < <(registry_list_tools)
    else
        targets=("$@")
    fi
    local t rc=0
    for t in "${targets[@]}"; do
        resolve_tool "$t" >/dev/null || rc=$?
        if (( rc != 0 )); then
            exit "$rc"
        fi
        td_info "$t ready"
    done
}

cmd_path() {
    if [[ $# -lt 1 ]]; then
        td_err "usage: tool-dispatch path <tool>"
        exit 1
    fi
    local resolved rc=0
    resolved="$(resolve_tool "$1")" || rc=$?
    if (( rc != 0 )); then
        exit "$rc"
    fi
    local kind="${resolved%%	*}"
    local rest="${resolved#*	}"
    case "$kind" in
        python-module)
            local py module
            py="${rest%%	*}"
            module="${rest#*	}"
            printf '%s -m %s\n' "$py" "$module"
            ;;
        github-binary)
            printf '%s\n' "$rest"
            ;;
    esac
}

# cmd_check accumulates failures from every supplied tool rather than
# aborting on the first miss. Before the fix, `tool-dispatch --check a b c`
# would report only the first failing tool and exit, hiding the rest. Now
# every tool is probed and only the final rc is non-zero when at least one
# failed.
cmd_check() {
    local targets=()
    if [[ $# -eq 0 ]]; then
        while IFS= read -r t; do
            [[ -n "$t" ]] && targets+=("$t")
        done < <(registry_list_tools)
    else
        targets=("$@")
    fi
    local failed=()
    local t resolve_err message
    local rc=0
    for t in "${targets[@]}"; do
        # Capture stderr so the [FAIL] line can carry the dispatcher's
        # error message in the same human-readable form as the PowerShell
        # backend (`[FAIL] tool: tool 'tool' is not registered ...`).
        # stdout (the resolved tool path) is discarded; we only care
        # whether resolve_tool exited 0.
        resolve_err="$(resolve_tool "$t" 2>&1 >/dev/null)" && rc=0 || rc=$?
        if (( rc == 0 )); then
            printf '[OK] %s\n' "$t"
        else
            # Strip the `tool-dispatch: ERROR: ` prefix that td_err
            # prepends so the [FAIL] line matches the pwsh shape exactly.
            # Use the LAST diagnostic line so multi-line errors still land
            # on one [FAIL] line (resolve_tool only emits a single
            # diagnostic per failure today, but be defensive).
            message="${resolve_err##*$'\n'}"
            message="${message#tool-dispatch: ERROR: }"
            if [[ -z "$message" ]]; then
                message="rc=$rc"
            fi
            printf '[FAIL] %s: %s\n' "$t" "$message"
            failed+=("$t")
        fi
    done
    if (( ${#failed[@]} > 0 )); then
        td_err "tool-dispatch --check: ${#failed[@]} tool(s) failed: ${failed[*]}"
        exit 1
    fi
    exit 0
}

cmd_list() {
    local t version kind
    while IFS= read -r t; do
        [[ -n "$t" ]] || continue
        version="$(registry_field "$t" 'version')"
        kind="$(registry_field "$t" 'kind')"
        printf '%s\t%s\t%s\n' "$t" "$version" "$kind"
    done < <(registry_list_tools)
}

main() {
    if [[ $# -eq 0 ]]; then
        td_err "usage: tool-dispatch <run|warm|path|--check|--list> [args...]"
        exit 1
    fi
    # Validate registry.json shape before any subcommand dispatch so a
    # corrupted file surfaces as "failed to parse registry.json: <error>"
    # (exit 4) instead of cascading into per-tool "is not registered"
    # messages from registry_field. Matches the PowerShell backend's
    # behavior. Not gated on TOOL_DISPATCH_FORCE_BASH -- it runs whenever we
    # enter the bash path (i.e. the pwsh exec above did not fire).
    registry_validate
    local sub="$1"
    shift
    case "$sub" in
        run) cmd_run "$@" ;;
        warm) cmd_warm "$@" ;;
        path) cmd_path "$@" ;;
        --check) cmd_check "$@" ;;
        --list) cmd_list "$@" ;;
        *)
            td_err "unknown subcommand: $sub"
            td_err "usage: tool-dispatch <run|warm|path|--check|--list> [args...]"
            exit 1
            ;;
    esac
}

main "$@"
