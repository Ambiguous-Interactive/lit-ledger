#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

readonly CONTRACT_SCRIPT="scripts/exec-bit-contracts.test.sh"
readonly CONTRACT_LIB="scripts/lib/contract-assertions.sh"
readonly REPO_ROOT

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

write_case_file() {
    local repo="$1"
    local path="$2"
    local kind="$3"

    mkdir -p "$repo/$(dirname "$path")"
    case "$kind" in
        shebang)
            cat >"$repo/$path" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
            ;;
        plain)
            cat >"$repo/$path" <<'EOF'
plain text without a shebang
EOF
            ;;
        markdown_shebang)
            cat >"$repo/$path" <<'EOF'
# Example

```bash
#!/usr/bin/env bash
echo ignored
```
EOF
            ;;
        plain_after_stage)
            cat >"$repo/$path" <<'EOF'
not a shebang in the worktree
EOF
            ;;
        *)
            fail "unknown fixture kind: $kind"
            ;;
    esac
}

copy_contract_under_test() {
    local repo="$1"
    mkdir -p "$repo/scripts/lib"
    cp "$REPO_ROOT/$CONTRACT_SCRIPT" "$repo/$CONTRACT_SCRIPT"
    cp "$REPO_ROOT/$CONTRACT_LIB" "$repo/$CONTRACT_LIB"
    chmod +x "$repo/$CONTRACT_SCRIPT"
}

run_contract_case() {
    local name="$1"
    local mode_arg="$2"
    local path="$3"
    local kind="$4"
    local index_mode="$5"
    local mutation="$6"
    local expected="$7"
    local expected_needle="$8"

    local tmpdir repo output repo_path rc=0
    tmpdir="$(mktemp -d "${TMPDIR:-/tmp}/exec-bit-contract-XXXXXX")"
    repo="$tmpdir/repo"
    mkdir -p "$repo"

    (
        set -euo pipefail
        cd "$repo"
        git init --initial-branch=main >/dev/null 2>&1
        git config user.email "exec-bit-contract@example.invalid"
        git config user.name "Exec Bit Contract"
        copy_contract_under_test "$repo"

        write_case_file "$repo" "$path" "$kind"
        chmod 0644 "$path"
        repo_path="./$path"
        git add -- "$repo_path"
        case "$index_mode" in
            +x) git update-index --chmod=+x -- "$repo_path" ;;
            -x) git update-index --chmod=-x -- "$repo_path" ;;
            *) fail "unknown index mode fixture: $index_mode" ;;
        esac

        if [[ "$mutation" == "plain_after_stage" ]]; then
            write_case_file "$repo" "$path" plain_after_stage
        fi
    )

    if [[ -n "$mode_arg" ]]; then
        if output="$(cd "$repo" && bash scripts/exec-bit-contracts.test.sh "$mode_arg" 2>&1)"; then
            rc=0
        else
            rc=$?
        fi
    elif output="$(cd "$repo" && bash scripts/exec-bit-contracts.test.sh 2>&1)"; then
        rc=0
    else
        rc=$?
    fi

    case "$expected" in
        pass)
            if [[ "$rc" -ne 0 ]]; then
                printf '%s\n' "$output" | sed 's/^/    /' >&2
                rm -rf "$tmpdir"
                fail "$name expected pass but failed with rc=$rc"
            fi
            ;;
        fail)
            if [[ "$rc" -eq 0 ]]; then
                printf '%s\n' "$output" | sed 's/^/    /' >&2
                rm -rf "$tmpdir"
                fail "$name expected failure but passed"
            fi
            ;;
        *)
            rm -rf "$tmpdir"
            fail "unknown expectation: $expected"
            ;;
    esac

    if [[ -n "$expected_needle" && "$output" != *"$expected_needle"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "$name missing expected output: $expected_needle"
    fi

    rm -rf "$tmpdir"
}

contract_init "exec-bit contract behavior"
contract_assert_file_exists "$CONTRACT_SCRIPT" "exec-bit contract script must exist"
contract_assert_file_exists "$CONTRACT_LIB" "contract assertions lib must exist"
if (( ${#CONTRACT_FAILURES[@]} > 0 )); then
    contract_finish
fi

cases=(
    "executable-shebang full||scripts/run-me.sh|shebang|+x|none|pass|PASS: exec-bit invariants on shebang-bearing scripts"
    "non-executable-shebang full||scripts/run-me.sh|shebang|-x|none|fail|git-index-mode (currently 100644"
    "non-executable-shebang staged|--staged|scripts/run-me.sh|shebang|-x|none|fail|exec-bit invariants on staged shebang-bearing scripts"
    "source-only-lib skipped||scripts/lib/helper.sh|shebang|-x|none|pass|skipped-source-only=1"
    "markdown-code-block ignored||docs/example.md|markdown_shebang|-x|none|pass|shebangs=0"
    "plain-staged-file passes|--staged|docs/plain.txt|plain|-x|none|pass|Exec-bit diagnostics: mode=staged"
    "path-with-spaces remediation quoted||scripts/path with space.sh|shebang|-x|none|fail|git update-index --chmod=+x -- ./scripts/path\\ with\\ space.sh"
    "pathspec-magic-filename checked|--staged|:(top)evil.sh|shebang|-x|none|fail|git-index-mode (currently 100644"
    "staged-mode-uses-index-content|--staged|scripts/index-only.sh|shebang|-x|plain_after_stage|fail|worktree-executable="
)

for case_spec in "${cases[@]}"; do
    IFS='|' read -r name mode_arg path kind index_mode mutation expected expected_needle <<<"$case_spec"
    run_contract_case "$name" "$mode_arg" "$path" "$kind" "$index_mode" "$mutation" "$expected" "$expected_needle"
done

contract_finish
