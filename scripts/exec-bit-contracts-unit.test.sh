#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

readonly CONTRACT_SCRIPT="scripts/exec-bit-contracts.test.sh"
readonly CONTRACT_LIB="scripts/lib/contract-assertions.sh"
readonly REPO_ROOT

contract_init "exec-bit contract behavior"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assign_exec_bit_temp_dir() {
    local out_var="$1"
    local description="$2"
    local template="$3"
    if ! contract_assign_temp_dir "$out_var" "$description" "$CONTRACT_SCRIPT" "tempdir" "$template"; then
        contract_finish
    fi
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
    assign_exec_bit_temp_dir tmpdir "exec-bit contract fixture temp dir must be creatable" "${TMPDIR:-/tmp}/exec-bit-contract-XXXXXX"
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
        # shellcheck disable=SC2206 # Test fixtures pass fixed flag lists only.
        local mode_args=($mode_arg)
        if output="$(cd "$repo" && bash scripts/exec-bit-contracts.test.sh "${mode_args[@]}" 2>&1)"; then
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

run_usage_case() {
    local name="$1"
    local expected_needle="$2"

    local output rc=0
    if output="$(cd "$REPO_ROOT" && bash scripts/exec-bit-contracts.test.sh --fix 2>&1)"; then
        rc=0
    else
        rc=$?
    fi

    if [[ "$rc" -ne 2 ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        fail "$name expected usage failure rc=2, got rc=$rc"
    fi

    if [[ "$output" != *"$expected_needle"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        fail "$name missing expected output: $expected_needle"
    fi
}

run_fix_case() {
    local name="$1"
    local path="$2"
    local expected_needle="$3"
    local core_filemode="${4:-false}"
    local expect_worktree_exec="${5:-false}"

    local tmpdir repo output rc=0 mode_after
    assign_exec_bit_temp_dir tmpdir "exec-bit fix fixture temp dir must be creatable" "${TMPDIR:-/tmp}/exec-bit-contract-fix-XXXXXX"
    repo="$tmpdir/repo"
    mkdir -p "$repo"

    (
        set -euo pipefail
        cd "$repo"
        git init --initial-branch=main >/dev/null 2>&1
        git config user.email "exec-bit-contract@example.invalid"
        git config user.name "Exec Bit Contract"
        git config core.filemode "$core_filemode"
        copy_contract_under_test "$repo"

        write_case_file "$repo" "$path" shebang
        chmod 0644 "$path"
        git add -- "./$path"
        git update-index --chmod=-x -- "./$path"
    )

    if output="$(cd "$repo" && bash scripts/exec-bit-contracts.test.sh --staged --fix 2>&1)"; then
        rc=0
    else
        rc=$?
    fi

    if [[ "$rc" -ne 0 ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "$name expected fix mode to pass but failed with rc=$rc"
    fi

    if [[ "$output" != *"$expected_needle"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "$name missing expected output: $expected_needle"
    fi

    mode_after="$(cd "$repo" && git ls-files --stage -- "./$path" | awk 'NR == 1 {print $1}')"
    if [[ "$mode_after" != "100755" ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "$name expected fixed git mode 100755, got ${mode_after:-missing}"
    fi

    if ! (cd "$repo" && git diff --quiet -- "./$path"); then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        (cd "$repo" && git diff --summary -- "./$path") >&2 || true
        rm -rf "$tmpdir"
        fail "$name expected no unstaged mode drift after fix"
    fi

    if [[ "$expect_worktree_exec" == "true" && ! -x "$repo/$path" ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "$name expected executable worktree mode after fix"
    fi

    rm -rf "$tmpdir"
}

run_fix_chmod_failure_case() {
    local tmpdir repo fakebin output rc=0 mode_after path="scripts/chmod-fails.sh"
    assign_exec_bit_temp_dir tmpdir "exec-bit chmod-failure fixture temp dir must be creatable" "${TMPDIR:-/tmp}/exec-bit-contract-chmod-fail-XXXXXX"
    repo="$tmpdir/repo"
    fakebin="$tmpdir/fakebin"
    mkdir -p "$repo" "$fakebin"

    (
        set -euo pipefail
        cd "$repo"
        git init --initial-branch=main >/dev/null 2>&1
        git config user.email "exec-bit-contract@example.invalid"
        git config user.name "Exec Bit Contract"
        git config core.filemode true
        copy_contract_under_test "$repo"

        write_case_file "$repo" "$path" shebang
        chmod 0644 "$path"
        git add -- "./$path"
        git update-index --chmod=-x -- "./$path"
    )

    cat >"$fakebin/chmod" <<'EOF'
#!/usr/bin/env bash
exit 1
EOF
    chmod +x "$fakebin/chmod"

    if output="$(cd "$repo" && PATH="$fakebin:$PATH" bash scripts/exec-bit-contracts.test.sh --staged --fix 2>&1)"; then
        rc=0
    else
        rc=$?
    fi

    if [[ "$rc" -eq 0 ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "fix-mode with chmod failure expected non-zero exit"
    fi
    if [[ "$output" != *"cannot repair executable worktree mode: $path"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "fix-mode chmod failure missing worktree-mode diagnostic"
    fi
    if [[ "$output" != *"executable mode repair must complete without worktree or index errors"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "fix-mode chmod failure missing hard repair failure"
    fi

    mode_after="$(cd "$repo" && git ls-files --stage -- "./$path" | awk 'NR == 1 {print $1}')"
    if [[ "$mode_after" != "100755" ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "fix-mode chmod failure should still repair index mode for remaining validation, got ${mode_after:-missing}"
    fi

    rm -rf "$tmpdir"
}

run_prefilter_mktemp_failure_case() {
    local tmpdir repo fakebin output rc=0 path="scripts/prefilter-mktemp.sh"
    assign_exec_bit_temp_dir tmpdir "exec-bit prefilter mktemp-failure fixture temp dir must be creatable" "${TMPDIR:-/tmp}/exec-bit-contract-prefilter-mktemp-fail-XXXXXX"
    repo="$tmpdir/repo"
    fakebin="$tmpdir/fakebin"
    mkdir -p "$repo" "$fakebin"

    (
        set -euo pipefail
        cd "$repo"
        git init --initial-branch=main >/dev/null 2>&1
        git config user.email "exec-bit-contract@example.invalid"
        git config user.name "Exec Bit Contract"
        copy_contract_under_test "$repo"

        write_case_file "$repo" "$path" shebang
        git add -- "./$path"
    )

    cat >"$fakebin/mktemp" <<'EOF'
#!/usr/bin/env bash
echo "synthetic secret temp root" >&2
exit 1
EOF
    chmod +x "$fakebin/mktemp"

    if output="$(cd "$repo" && PATH="$fakebin:$PATH" bash scripts/exec-bit-contracts.test.sh --staged 2>&1)"; then
        rc=0
    else
        rc=$?
    fi

    if [[ "$rc" -eq 0 ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "prefilter mktemp failure expected non-zero exit"
    fi
    if [[ "$output" != *"shebang prefilter temp file must be creatable"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "prefilter mktemp failure missing structured temp diagnostic"
    fi
    if [[ "$output" != *"tempfile: mktemp failed"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "prefilter mktemp failure missing sanitized mktemp failure kind"
    fi
    if [[ "$output" == *"synthetic secret"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "prefilter mktemp failure leaked raw mktemp stderr"
    fi

    rm -rf "$tmpdir"
}

run_fix_mktemp_failure_case() {
    local tmpdir repo fakebin count_file output rc=0 path="scripts/repair-mktemp.sh"
    local real_mktemp
    real_mktemp="$(command -v mktemp)"
    assign_exec_bit_temp_dir tmpdir "exec-bit fix mktemp-failure fixture temp dir must be creatable" "${TMPDIR:-/tmp}/exec-bit-contract-fix-mktemp-fail-XXXXXX"
    repo="$tmpdir/repo"
    fakebin="$tmpdir/fakebin"
    count_file="$tmpdir/mktemp-count"
    mkdir -p "$repo" "$fakebin"

    (
        set -euo pipefail
        cd "$repo"
        git init --initial-branch=main >/dev/null 2>&1
        git config user.email "exec-bit-contract@example.invalid"
        git config user.name "Exec Bit Contract"
        copy_contract_under_test "$repo"

        write_case_file "$repo" "$path" shebang
        chmod 0644 "$path"
        git add -- "./$path"
        git update-index --chmod=-x -- "./$path"
    )

    cat >"$fakebin/mktemp" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
count=0
if [[ -f "${MKTEMP_COUNT_FILE:?}" ]]; then
    count="$(cat "$MKTEMP_COUNT_FILE")"
fi
count=$((count + 1))
printf '%s\n' "$count" >"$MKTEMP_COUNT_FILE"
if [[ "$count" -eq 2 ]]; then
    echo "synthetic secret temp root" >&2
    exit 1
fi
exec "${REAL_MKTEMP:?}" "$@"
EOF
    chmod +x "$fakebin/mktemp"

    if output="$(cd "$repo" && PATH="$fakebin:$PATH" REAL_MKTEMP="$real_mktemp" MKTEMP_COUNT_FILE="$count_file" bash scripts/exec-bit-contracts.test.sh --staged --fix 2>&1)"; then
        rc=0
    else
        rc=$?
    fi

    if [[ "$rc" -eq 0 ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "fix-mode mktemp failure expected non-zero exit"
    fi
    if [[ "$output" != *"executable mode repair index-info temp file must be creatable"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "fix-mode mktemp failure missing structured temp diagnostic"
    fi
    if [[ "$output" != *"tempfile: mktemp failed"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "fix-mode mktemp failure missing sanitized mktemp failure kind"
    fi
    if [[ "$output" == *"synthetic secret"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "fix-mode mktemp failure leaked raw mktemp stderr"
    fi

    rm -rf "$tmpdir"
}

run_fix_missing_worktree_case() {
    local name="$1"
    local path="$2"
    local expected_needle="$3"

    local tmpdir repo output rc=0 mode_after
    assign_exec_bit_temp_dir tmpdir "exec-bit missing-worktree fixture temp dir must be creatable" "${TMPDIR:-/tmp}/exec-bit-contract-missing-fix-XXXXXX"
    repo="$tmpdir/repo"
    mkdir -p "$repo"

    (
        set -euo pipefail
        cd "$repo"
        git init --initial-branch=main >/dev/null 2>&1
        git config user.email "exec-bit-contract@example.invalid"
        git config user.name "Exec Bit Contract"
        git config core.filemode true
        copy_contract_under_test "$repo"

        write_case_file "$repo" "$path" shebang
        chmod 0644 "$path"
        git add -- "./$path"
        git update-index --chmod=-x -- "./$path"
        rm -f -- "$path"
    )

    if output="$(cd "$repo" && bash scripts/exec-bit-contracts.test.sh --staged --fix 2>&1)"; then
        rc=0
    else
        rc=$?
    fi

    if [[ "$rc" -ne 0 ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "$name expected fix mode to pass but failed with rc=$rc"
    fi

    if [[ "$output" != *"$expected_needle"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "$name missing expected output: $expected_needle"
    fi

    mode_after="$(cd "$repo" && git ls-files --stage -- "./$path" | awk 'NR == 1 {print $1}')"
    if [[ "$mode_after" != "100755" ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "$name expected fixed git mode 100755, got ${mode_after:-missing}"
    fi

    rm -rf "$tmpdir"
}

run_fix_mixed_missing_worktree_case() {
    local tmpdir repo output rc=0 present_path="scripts/present.sh" missing_path="scripts/missing.sh"
    assign_exec_bit_temp_dir tmpdir "exec-bit mixed missing-worktree fixture temp dir must be creatable" "${TMPDIR:-/tmp}/exec-bit-contract-mixed-fix-XXXXXX"
    repo="$tmpdir/repo"
    mkdir -p "$repo"

    (
        set -euo pipefail
        cd "$repo"
        git init --initial-branch=main >/dev/null 2>&1
        git config user.email "exec-bit-contract@example.invalid"
        git config user.name "Exec Bit Contract"
        git config core.filemode true
        copy_contract_under_test "$repo"

        write_case_file "$repo" "$present_path" shebang
        write_case_file "$repo" "$missing_path" shebang
        chmod 0644 "$present_path" "$missing_path"
        git add -- "./$present_path" "./$missing_path"
        git update-index --chmod=-x -- "./$present_path" "./$missing_path"
        rm -f -- "$missing_path"
    )

    if output="$(cd "$repo" && bash scripts/exec-bit-contracts.test.sh --staged --fix 2>&1)"; then
        rc=0
    else
        rc=$?
    fi

    if [[ "$rc" -ne 0 ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "mixed present/missing staged fix expected pass but failed with rc=$rc"
    fi

    for path in "$present_path" "$missing_path"; do
        local mode_after
        mode_after="$(cd "$repo" && git ls-files --stage -- "./$path" | awk 'NR == 1 {print $1}')"
        if [[ "$mode_after" != "100755" ]]; then
            printf '%s\n' "$output" | sed 's/^/    /' >&2
            rm -rf "$tmpdir"
            fail "mixed present/missing staged fix expected $path mode 100755, got ${mode_after:-missing}"
        fi
        if [[ "$output" != *"Auto-repaired executable git mode: $path"* ]]; then
            printf '%s\n' "$output" | sed 's/^/    /' >&2
            rm -rf "$tmpdir"
            fail "mixed present/missing staged fix missing repair output for $path"
        fi
    done

    if [[ ! -x "$repo/$present_path" ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "mixed present/missing staged fix expected present worktree file executable"
    fi

    rm -rf "$tmpdir"
}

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

run_fix_case "fix-mode repairs filemode-blind staged script" "scripts/run-me.sh" "fixed=1"
run_fix_case "fix-mode repairs path with spaces" "scripts/path with space.sh" "Auto-repaired executable git mode: scripts/path with space.sh"
run_fix_case "fix-mode repairs pathspec-magic filename" ":(top)evil.sh" "Auto-repaired executable git mode: :(top)evil.sh"
run_fix_case "fix-mode repairs filemode-aware worktree script" "scripts/native-run-me.sh" "fixed=1" true true
run_fix_chmod_failure_case
run_prefilter_mktemp_failure_case
run_fix_mktemp_failure_case
run_fix_missing_worktree_case "fix-mode repairs staged-only missing worktree script" "scripts/missing.sh" "Auto-repaired executable git mode: scripts/missing.sh"
run_fix_mixed_missing_worktree_case
run_usage_case "fix-mode refuses tracked index repair" "--fix requires --staged"

contract_finish
