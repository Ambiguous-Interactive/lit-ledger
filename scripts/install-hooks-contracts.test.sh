#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly INSTALL_HOOKS_SCRIPT="scripts/install-hooks.sh"
readonly INSTALL_HOOKS_PS1="scripts/install-hooks.ps1"
readonly INSTALL_HOOKS_DISPATCHER="scripts/install-hooks.mjs"

# fail() is retained for the stateful functional test body below (git repo
# fixtures, subshell assertions) where short-circuit aborting is the correct
# behavior — the fixtures are sequential and not independent contract checks.
fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assign_install_hooks_temp_file() {
    local out_var="$1"
    local description="$2"
    if ! contract_assign_temp_file "$out_var" "$description" "$0" "tempfile"; then
        contract_finish
    fi
}

assign_install_hooks_temp_dir() {
    local out_var="$1"
    local description="$2"
    if ! contract_assign_temp_dir "$out_var" "$description" "$0" "tempdir"; then
        contract_finish
    fi
}

contract_init "install hooks contracts"
contract_assert_file_exists "$INSTALL_HOOKS_SCRIPT" "install-hooks script must exist"
contract_assert_file_exists "$INSTALL_HOOKS_PS1" \
    "install-hooks.ps1 (Windows-native installer) must exist alongside install-hooks.sh"
contract_assert_file_exists "$INSTALL_HOOKS_DISPATCHER" \
    "install-hooks.mjs (cross-platform npm dispatcher) must exist"

tmpdir=""
install_log=""
stage_safe_single_log=""
stage_safe_multi_log=""
install_log2=""

assert_pattern_in_file 'HOOKS_PATH="\.githooks"' \
    "install-hooks must define a relative hooks path" "$INSTALL_HOOKS_SCRIPT"
assert_pattern_in_file 'git config core\.hooksPath "[$]HOOKS_PATH"' \
    "install-hooks must configure core.hooksPath to the relative .githooks path" "$INSTALL_HOOKS_SCRIPT"
assert_pattern_in_file 'stage_safe_alias=.*git rev-parse --show-toplevel' \
    "install-hooks must define stage-safe alias with repo-root discovery" "$INSTALL_HOOKS_SCRIPT"
assert_pattern_in_file 'stage_safe_alias=.*scripts/stage-safe\.sh' \
    "install-hooks must define stage-safe alias to invoke scripts/stage-safe.sh" "$INSTALL_HOOKS_SCRIPT"
assert_pattern_in_file 'git config alias\.stage-safe "[$]stage_safe_alias"' \
    "install-hooks must configure git alias.stage-safe from stage_safe_alias" "$INSTALL_HOOKS_SCRIPT"

# Windows-native installer must keep the stage-safe alias body byte-identical
# to the bash installer so `git stage-safe` behaves the same regardless of
# which installer wrote the alias.
assert_pattern_in_file "\\\$stageSafeAlias = .*git rev-parse --show-toplevel" \
    "install-hooks.ps1 must define stage-safe alias with repo-root discovery" "$INSTALL_HOOKS_PS1"
assert_pattern_in_file "\\\$hooksPath = '\\.githooks'" \
    "install-hooks.ps1 must define a relative hooks path" "$INSTALL_HOOKS_PS1"
assert_pattern_in_file "git config core\\.hooksPath \"\\\$hooksPath\"" \
    "install-hooks.ps1 must configure core.hooksPath to the relative .githooks path" "$INSTALL_HOOKS_PS1"
assert_pattern_in_file "\\\$stageSafeAlias = .*scripts/stage-safe\\.sh" \
    "install-hooks.ps1 must define stage-safe alias to invoke scripts/stage-safe.sh" "$INSTALL_HOOKS_PS1"
assert_pattern_in_file "git config alias\\.stage-safe \"\\\$stageSafeAlias\"" \
    "install-hooks.ps1 must configure git alias.stage-safe from \$stageSafeAlias" "$INSTALL_HOOKS_PS1"
assert_pattern_in_file 'check-dev-reliability-deps\.sh' \
    "install-hooks.ps1 must invoke the extracted scripts/check-dev-reliability-deps.sh preflight (bypassing make on Windows)" "$INSTALL_HOOKS_PS1"
assert_pattern_in_file 'Find-NativeBash' \
    "install-hooks.ps1 must define a non-WSL bash finder to avoid the WSL launcher" "$INSTALL_HOOKS_PS1"

# Cross-platform dispatcher contract: package.json invokes Node, Node selects
# pwsh on Windows and bash elsewhere. Regressions here would re-introduce the
# original WSL-bash-cannot-see-scoop-make failure on Windows.
assert_pattern_in_file "install-hooks\\.ps1" \
    "install-hooks.mjs must reference install-hooks.ps1 for the Windows path" "$INSTALL_HOOKS_DISPATCHER"
assert_pattern_in_file "install-hooks\\.sh" \
    "install-hooks.mjs must reference install-hooks.sh for the non-Windows path" "$INSTALL_HOOKS_DISPATCHER"
assert_pattern_in_file "process\\.platform === 'win32'" \
    "install-hooks.mjs must branch on process.platform === 'win32'" "$INSTALL_HOOKS_DISPATCHER"

# Surface any static contract violations before proceeding to the stateful
# functional fixture (which materializes a real git repo). If the declarative
# contracts fail there is no point running the expensive fixture.
if (( ${#CONTRACT_FAILURES[@]} > 0 )); then
    contract_finish
fi

assign_install_hooks_temp_dir tmpdir "install-hooks fixture temp dir must be creatable"
trap 'rm -rf "$tmpdir"' EXIT INT TERM

mkdir -p "$tmpdir/scripts" "$tmpdir/.githooks" "$tmpdir/bin" "$tmpdir/internal" "$tmpdir/subdir"
cp scripts/install-hooks.sh "$tmpdir/scripts/install-hooks.sh"
cp scripts/stage-safe.sh "$tmpdir/scripts/stage-safe.sh"
chmod +x "$tmpdir/scripts/install-hooks.sh" "$tmpdir/scripts/stage-safe.sh"

cat > "$tmpdir/scripts/exec-bit-contracts.test.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

if [[ "$#" -ne 2 || "${1:-}" != "--staged" || "${2:-}" != "--fix" ]]; then
    echo "stage-safe must run exec-bit staged repair guard" >&2
    exit 64
fi

exit 0
EOF
chmod +x "$tmpdir/scripts/exec-bit-contracts.test.sh"

cat > "$tmpdir/.githooks/pre-commit" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF

cat > "$tmpdir/.githooks/pre-push" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF

chmod +x "$tmpdir/.githooks/pre-commit" "$tmpdir/.githooks/pre-push"

cat > "$tmpdir/bin/make" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

for arg in "$@"; do
    if [[ "$arg" == "check-dev-reliability-deps" ]]; then
        exit 0
    fi
done

echo "unexpected make invocation: $*" >&2
exit 64
EOF
chmod +x "$tmpdir/bin/make"

cat > "$tmpdir/bin/npm" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

if [[ "$#" -ne 2 || "${1:-}" != "run" || "${2:-}" != "preflight:all-early" ]]; then
    echo "stage-safe must run: npm run preflight:all-early" >&2
    exit 64
fi

exit 0
EOF
chmod +x "$tmpdir/bin/npm"

assign_install_hooks_temp_file install_log "install-hooks fixture log temp file must be creatable"
assign_install_hooks_temp_file stage_safe_single_log "git stage-safe single-path log temp file must be creatable"
assign_install_hooks_temp_file stage_safe_multi_log "git stage-safe multi-path log temp file must be creatable"
assign_install_hooks_temp_file install_log2 "install-hooks no-hooks fixture log temp file must be creatable"

(
    set -euo pipefail
    cd "$tmpdir"

    git init --initial-branch=main >/dev/null 2>&1

    if ! PATH="$tmpdir/bin:$PATH" bash scripts/install-hooks.sh >"$install_log" 2>&1; then
        echo "--- install-hooks output ---" >&2
        sed 's/^/    /' "$install_log" >&2
        echo "--- end ---" >&2
        rm -f "$install_log"
        fail "install-hooks must succeed when dependency preflight passes"
    fi
    rm -f "$install_log"

    hooks_path="$(git config core.hooksPath || true)"
    if [[ "$hooks_path" != ".githooks" ]]; then
        fail "install-hooks must persist relative core.hooksPath=.githooks, got ${hooks_path:-<empty>}"
    fi

    alias_value="$(git config alias.stage-safe || true)"
    if [[ "$alias_value" != *'git rev-parse --show-toplevel'* ]]; then
        fail "install-hooks must persist stage-safe alias with repo-root discovery"
    fi

    cat > internal/example.go <<'EOF'
package internal

func Example() {}
EOF

    (
        cd subdir
        if ! PATH="$tmpdir/bin:$PATH" git stage-safe -- internal/example.go >"$stage_safe_single_log" 2>&1; then
            echo "--- git stage-safe output (subdir single-path) ---" >&2
            sed 's/^/    /' "$stage_safe_single_log" >&2
            echo "--- end ---" >&2
            rm -f "$stage_safe_single_log"
            fail "git stage-safe alias must work when invoked from repository subdirectories"
        fi
        rm -f "$stage_safe_single_log"
    )

    if ! git diff --cached --name-only | grep -qx 'internal/example.go'; then
        fail "git stage-safe alias must stage requested paths"
    fi

    git reset --quiet HEAD -- internal/example.go

    cat > internal/another.go <<'EOF'
package internal

func Another() {}
EOF

    (
        cd subdir
        if ! PATH="$tmpdir/bin:$PATH" git stage-safe -- internal/example.go internal/another.go >"$stage_safe_multi_log" 2>&1; then
            echo "--- git stage-safe output (subdir multi-path) ---" >&2
            sed 's/^/    /' "$stage_safe_multi_log" >&2
            echo "--- end ---" >&2
            rm -f "$stage_safe_multi_log"
            fail "git stage-safe alias must forward all provided paths"
        fi
        rm -f "$stage_safe_multi_log"
    )

    staged_paths="$(git diff --cached --name-only | sort)"
    expected_paths=$'internal/another.go\ninternal/example.go'
    if [[ "$staged_paths" != "$expected_paths" ]]; then
        fail "git stage-safe alias must stage all requested paths"
    fi

    git reset --quiet HEAD -- internal/example.go internal/another.go
    rm -f .githooks/pre-commit .githooks/pre-push

    if ! PATH="$tmpdir/bin:$PATH" bash scripts/install-hooks.sh >"$install_log2" 2>&1; then
        echo "--- install-hooks output (no hooks fixture) ---" >&2
        sed 's/^/    /' "$install_log2" >&2
        echo "--- end ---" >&2
        rm -f "$install_log2"
        fail "install-hooks must succeed even when no hook files are present"
    fi
    rm -f "$install_log2"

    hooks_path2="$(git config core.hooksPath || true)"
    if [[ "$hooks_path2" != ".githooks" ]]; then
        fail "install-hooks without hook files must keep relative core.hooksPath=.githooks, got ${hooks_path2:-<empty>}"
    fi
)

contract_finish
