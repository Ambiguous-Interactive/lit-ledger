#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly PRE_COMMIT=".githooks/pre-commit"
readonly GITIGNORE=".gitignore"
readonly MAKEFILE="Makefile"
readonly PACKAGE_JSON="package.json"
readonly LINT_HELPER="scripts/lint-shell-files.sh"
readonly PREFLIGHT_SHELL_LINT="scripts/preflight-shell-lint.sh"
readonly SOURCE_DIRECTIVE_FIXTURE="scripts/hook-change-categories.test.sh"

# fail() is retained for the stateful functional fixtures later in this file
# (temporary git repos, untracked-file sandboxes) where short-circuit aborting
# on a fixture invariant is still the correct behavior.
fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assign_shell_lint_temp_file() {
    local out_var="$1"
    local description="$2"
    local template="${3:-}"
    if ! contract_assign_temp_file "$out_var" "$description" "$0" "tempfile" "$template"; then
        contract_finish
    fi
}

assign_shell_lint_temp_dir() {
    local out_var="$1"
    local description="$2"
    local template="${3:-}"
    if ! contract_assign_temp_dir "$out_var" "$description" "$0" "tempdir" "$template"; then
        contract_finish
    fi
}

contract_init "shell lint contracts"

contract_assert_file_exists "$PRE_COMMIT" "pre-commit hook must exist"
contract_assert_file_exists "$GITIGNORE" "gitignore must exist"
contract_assert_file_exists "$MAKEFILE" "Makefile must exist"
contract_assert_file_exists "$PACKAGE_JSON" "package.json must exist"
contract_assert_file_exists "$LINT_HELPER" "lint-shell-files helper must exist"
contract_assert_file_exists "$PREFLIGHT_SHELL_LINT" "preflight-shell-lint script must exist"
contract_assert_file_exists "$SOURCE_DIRECTIVE_FIXTURE" "source-directive fixture must exist"

make_lint_log=""
bad_file=""
glob_dir=""
missing_file=""
volatile_missing_log=""
glob_log=""
subdir_log=""
untracked_shell=""
untracked_shell_dir=""
untracked_dir_log=""
directive_contract_dir=""
adjacency_skipped_log=""
paired_directive_log=""
paired_with_others_log=""
inline_trap_log=""
tmp_repo=""
preflight_log=""
vanishing_log=""

assert_pattern_in_file 'shellcheck -x --' "shared shell lint helper must run shellcheck with -x" "$LINT_HELPER"
assert_pattern_in_file 'SC2317.*SC2329|SC2329.*SC2317' "shared shell lint helper must enforce paired SC2317/SC2329 suppressions" "$LINT_HELPER"
assert_absent_pattern_in_file '\bmapfile\b' "shared shell lint helper must avoid mapfile for Bash 3.2 compatibility" "$LINT_HELPER"
assert_pattern_in_file 'git -C "[$]REPO_ROOT" ls-files -- "[$]dir_path/\*\.sh" "[$]dir_path/\*\*/\*\.sh"' "shared shell lint helper directory expansion must use tracked files from git ls-files recursively" "$LINT_HELPER"
assert_absent_pattern_in_file 'find "[$]REPO_ROOT/[$]file" -maxdepth 1 -type f -name '\''\*\.sh'\''' "shared shell lint helper directory expansion must not use find over working tree" "$LINT_HELPER"
assert_pattern_in_file 'bash "[$]LINT_HELPER" "[$]{tracked_files\[@\]}"' "preflight shell lint must delegate tracked files to shared shell lint helper" "$PREFLIGHT_SHELL_LINT"
assert_pattern_in_file 'git -C "[$]REPO_ROOT" diff --name-only -z --diff-filter=ACMR' "preflight shell lint must inspect unstaged tracked files with null-delimited git diff output" "$PREFLIGHT_SHELL_LINT"
assert_pattern_in_file 'git -C "[$]REPO_ROOT" diff --name-only -z --cached --diff-filter=ACMR' "preflight shell lint must inspect staged files with null-delimited git diff output" "$PREFLIGHT_SHELL_LINT"
assert_pattern_in_file 'git -C "[$]REPO_ROOT" ls-files --others --exclude-standard -z' "preflight shell lint must inspect untracked files with null-delimited git output" "$PREFLIGHT_SHELL_LINT"
assert_pattern_in_file 'LINT_SHELL_FILES_SKIP_MISSING=1 bash "[$]LINT_HELPER" "[$]{untracked_files\[@\]}"' "preflight shell lint must treat untracked files as volatile when delegating to the helper" "$PREFLIGHT_SHELL_LINT"
assert_pattern_in_file 'LINT_SHELL_FILES_SKIP_MISSING' "shared shell lint helper must expose an explicit volatile-missing opt-in" "$LINT_HELPER"
assert_absent_pattern_in_file '\bmapfile\b' "preflight shell lint must avoid mapfile for Bash 3.2 compatibility" "$PREFLIGHT_SHELL_LINT"
assert_absent_pattern_in_file '\$\{1:-' "preflight shell lint must not parse positional arguments" "$PREFLIGHT_SHELL_LINT"
assert_absent_pattern_in_file 'getopts|getopt' "preflight shell lint must not accept options" "$PREFLIGHT_SHELL_LINT"
assert_pattern_in_file 'run_shell_syntax_check\(\)' "pre-commit must route fast shell syntax checking through a helper" "$PRE_COMMIT"
assert_pattern_in_file 'bash -n -- "[$]REPO_ROOT/[$]f"' "pre-commit shell syntax checking must use -- and absolute paths" "$PRE_COMMIT"
assert_absent_pattern_in_file 'bash scripts/lint-shell-files\.sh' "pre-commit must defer full ShellCheck to preflight" "$PRE_COMMIT"
assert_pattern_in_file 'hook_is_shell_path "[$]f"' "pre-commit staged shell lint selection must include hook files through shared classifier" "$PRE_COMMIT"
assert_pattern_in_file 'bash scripts/lint-shell-files\.sh scripts \.devcontainer \.githooks/pre-commit \.githooks/pre-push' "lint-dev-scripts target must use shared shell lint helper" "$MAKEFILE"
# This suite executes the full lint target below. Scheduling a second copy on
# any reliability runner adds the entire repository scan to each edit cycle.
assert_absent_pattern_in_file '^dev-reliability[^:]*:.*[[:space:]]lint-dev-scripts([[:space:]]|$)' "reliability groups must avoid repeating the shell contract's full lint run" "$MAKEFILE"
assert_pattern_in_file '"preflight:shell-lint"' "package.json must expose preflight:shell-lint script" "$PACKAGE_JSON"
assert_pattern_in_file '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:agent-workflow' "preflight:all-early must include agent workflow preflights that run shell lint" "$PACKAGE_JSON"
assert_pattern_in_file '^/scripts/\.tmp-shell-lint-untracked-\*/$' "gitignore must hide interrupted shell-lint untracked fixtures from changed-file preflight" "$GITIGNORE"
assert_pattern_in_file '^/\.tmp-shell-lint-\*/$' "gitignore must hide interrupted shell-lint glob fixtures from changed-file preflight" "$GITIGNORE"
assert_pattern_in_file '^/\.tmp-preflight-shell-lint-\*/$' "gitignore must hide interrupted shell-lint preflight fixture repos from changed-file preflight" "$GITIGNORE"

# PIPESTATUS snapshot invariant: scan every tracked shell file under
# scripts/, .githooks/, and .devcontainer/ for the broken consecutive-
# reads shape so a future copy-paste of the (now-fixed) CI snippet
# cannot reintroduce the silent fail-open. The H-4 heredoc fix in the
# helper means heredoc bodies are exempt from detection, so
# `scripts/contract-assertions-lib.test.sh` is still excluded — its
# fixtures embed the broken shape OUTSIDE heredocs (it writes them to
# disk via `cat > "$fixture" <<'EOF'` blocks whose BODY is the broken
# shell, and the test file itself contains those heredoc-quoted bodies
# which the helper now correctly skips — but a few fixtures emit the
# broken shape via `printf` for the `<<-` tab-strip variant, and those
# emit lines also live OUTSIDE any heredoc on the parent test-file
# perspective). The simplest and safest rule is to keep excluding the
# self-test file: it is the canonical place where broken-shape strings
# legitimately live as scanner inputs, and the exclusion makes the
# sweep robust to future fixture additions.
while IFS= read -r -d '' _ps_target; do
    if [[ "$_ps_target" == "scripts/contract-assertions-lib.test.sh" ]]; then
        continue
    fi
    assert_no_consecutive_pipestatus_reads \
        "shell file must snapshot PIPESTATUS in one statement before reading indices: $_ps_target" \
        "$_ps_target"
done < <(git ls-files -z -- 'scripts/*.sh' 'scripts/**/*.sh' '.githooks/pre-commit' '.githooks/pre-push' '.devcontainer/*.sh')

# awk `-v` regex invariant: scan every tracked shell file under scripts/,
# .githooks/, and .devcontainer/ for `awk -v VAR=...` where VAR is used as
# a regex operand. gawk (Ubuntu 24.04 CI / gawk 5.2.x) strips unrecognised
# backslash escapes from `-v` assignments, silently corrupting regex
# literals (the historical `dev-launcher-workspace-resolution-contracts`
# false "call site is missing"). Regex operands MUST be passed via
# `ENVIRON`. The self-test file is included here too: its fixtures embed
# the broken shape as data WRITTEN to disk (inside `cat > "$fixture"`
# heredocs / `printf`), not as live `awk -v` invocations in the test
# file's own code, so the scanner — which only inspects real `awk ... '`
# program bodies — does not false-positive on it. scripts/tools/*.sh is
# swept because tool-dispatch.sh hosts registry-parsing awk programs.
# scripts/contract-assertions-lib.test.sh is excluded for the same reason
# the PIPESTATUS sweep above excludes it: it is the canonical home for
# deliberately-broken-shape fixtures (the Scenario 32 positive cases embed
# real `awk -v <re>` invocations inside `cat > "$fixture"` heredocs as
# scanner INPUT), and the scanner — which inspects live `awk ... '` bodies
# without distinguishing heredoc-quoted fixture text — would otherwise
# flag those intended-bad samples. Keeping the exclusion makes the sweep
# robust to future fixture additions; the self-test file drives the
# scanner against those fixtures directly instead. scripts/**/*.sh also
# keeps sourced runtime libraries under scripts/lib/ covered.
while IFS= read -r -d '' _awkv_target; do
    if [[ "$_awkv_target" == "scripts/contract-assertions-lib.test.sh" ]]; then
        continue
    fi
    assert_no_awk_dash_v_regex_pattern \
        "shell file must pass awk regex operands via ENVIRON, not -v (gawk strips backslash escapes from -v): $_awkv_target" \
        "$_awkv_target"
done < <(git ls-files -z -- 'scripts/*.sh' 'scripts/**/*.sh' '.githooks/pre-commit' '.githooks/pre-push' '.devcontainer/*.sh')

# Contract helper mutation invariant: contract helpers that mutate
# CONTRACT_FAILURES must not be called inside subshell contexts because the
# mutation is lost to the parent contract suite.
while IFS= read -r -d '' _contract_subshell_target; do
    assert_no_contract_helpers_in_command_substitution \
        "contract failure-recording helpers must not run inside command/process substitutions or explicit subshells: $_contract_subshell_target" \
        "$_contract_subshell_target"
done < <(git ls-files -z -- 'scripts/*.sh' 'scripts/**/*.sh' '.githooks/pre-commit' '.githooks/pre-push' '.devcontainer/*.sh')

# Contract temp-allocation invariant: contract suites that source the
# assertion library must allocate temp files through contract_assign_temp_* so
# mktemp failures become structured contract diagnostics. Exclude the helper
# library itself and its self-test bootstrap, where raw mktemp is the subject
# under test rather than a contract-suite allocation pattern.
while IFS= read -r -d '' _raw_mktemp_target; do
    case "$_raw_mktemp_target" in
        scripts/lib/contract-assertions.sh|scripts/contract-assertions-lib.test.sh)
            continue
            ;;
    esac
    assert_no_raw_mktemp_in_contract_script \
        "contract suites must use contract_assign_temp_file/dir instead of raw mktemp: $_raw_mktemp_target" \
        "$_raw_mktemp_target"
done < <(git ls-files -z -- 'scripts/*.sh' 'scripts/**/*.sh' '.githooks/pre-commit' '.githooks/pre-push' '.devcontainer/*.sh')

# Surface declarative contract violations before running the expensive
# functional fixtures below.
if (( ${#CONTRACT_FAILURES[@]} > 0 )); then
    contract_finish
fi

assign_shell_lint_temp_file make_lint_log "make lint-dev-scripts output temp file must be creatable"
if ! make lint-dev-scripts >"$make_lint_log" 2>&1; then
    echo "--- make lint-dev-scripts output ---" >&2
    sed 's/^/    /' "$make_lint_log" >&2
    echo "--- end ---" >&2
    rm -f "$make_lint_log"
    fail "make lint-dev-scripts should succeed"
fi
rm -f "$make_lint_log"

if ! lint_output="$(bash "$LINT_HELPER" "$SOURCE_DIRECTIVE_FIXTURE" 2>&1)"; then
    fail "expected clean shellcheck run for $SOURCE_DIRECTIVE_FIXTURE, got: $lint_output"
fi
if printf '%s\n' "$lint_output" | grep -F 'SC1091' >/dev/null; then
    fail "source-aware shell lint helper must not emit SC1091 for $SOURCE_DIRECTIVE_FIXTURE"
fi

assign_shell_lint_temp_file bad_file "bad shell fixture temp file must be creatable"
assign_shell_lint_temp_dir glob_dir "glob fixture temp dir must be creatable" "$PWD/.tmp-shell-lint-XXXXXX"
trap 'rm -f "$bad_file"; rm -rf "$glob_dir" "$untracked_shell_dir"; [[ -n "$directive_contract_dir" ]] && rm -rf "$directive_contract_dir"; [[ -n "$untracked_shell" ]] && rm -f "$untracked_shell"' EXIT INT TERM
cat > "$bad_file" <<'EOF'
#!/usr/bin/env bash
if true
  echo "broken"
fi
EOF

# Expected-failure assertion: opaque >/dev/null 2>&1 is correct here —
# we want rc != 0 and the failing shellcheck output is irrelevant noise.
if bash "$LINT_HELPER" "$bad_file" >/dev/null 2>&1; then
    fail "shared shell lint helper must fail when shellcheck detects syntax errors"
fi

assign_shell_lint_temp_file missing_file "missing-file fixture temp path must be creatable"
rm -f "$missing_file"
# Expected-failure assertion: see above.
if bash "$LINT_HELPER" "$missing_file" >/dev/null 2>&1; then
    fail "shared shell lint helper must fail when input files are missing"
fi

missing_parent_path="$PWD/.tmp-shell-lint-missing-parent/does-not-exist.sh"
set +e
missing_parent_output="$(bash "$LINT_HELPER" "$missing_parent_path" 2>&1)"
missing_parent_status=$?
set -e
if [[ "$missing_parent_status" -eq 0 ]]; then
    fail "shared shell lint helper must fail when parent directories do not exist"
fi
if ! printf '%s\n' "$missing_parent_output" | grep -F 'missing file or pattern' >/dev/null; then
    fail "shared shell lint helper must emit a clear missing file message for nonexistent parent directories"
fi

volatile_missing_path="$PWD/.tmp-shell-lint-volatile-missing/does-not-exist.sh"
assign_shell_lint_temp_file volatile_missing_log "volatile missing log temp file must be creatable"
if ! LINT_SHELL_FILES_SKIP_MISSING=1 bash "$LINT_HELPER" "$volatile_missing_path" >"$volatile_missing_log" 2>&1; then
    echo "--- lint helper output (volatile missing file) ---" >&2
    sed 's/^/    /' "$volatile_missing_log" >&2
    echo "--- end ---" >&2
    rm -f "$volatile_missing_log"
    fail "shared shell lint helper must skip missing files when volatile-missing mode is explicitly enabled"
fi
if ! grep -F 'no shell files remained after skipping volatile missing files' "$volatile_missing_log" >/dev/null; then
    rm -f "$volatile_missing_log"
    fail "shared shell lint helper must explain when volatile files disappeared before linting"
fi
rm -f "$volatile_missing_log"

cat > "$glob_dir/ok.sh" <<'EOF'
#!/usr/bin/env bash
echo "ok"
EOF

glob_pattern="${glob_dir#"$PWD/"}/*.sh"
assign_shell_lint_temp_file glob_log "glob pattern log temp file must be creatable"
if ! bash "$LINT_HELPER" "$glob_pattern" >"$glob_log" 2>&1; then
    echo "--- lint helper output (glob pattern) ---" >&2
    sed 's/^/    /' "$glob_log" >&2
    echo "--- end ---" >&2
    rm -f "$glob_log"
    fail "shared shell lint helper must resolve glob patterns without mapfile"
fi
rm -f "$glob_log"

assign_shell_lint_temp_file subdir_log "cwd-relative lint log temp file must be creatable"
(
    cd scripts
    if ! bash ./lint-shell-files.sh ./hook-change-categories.test.sh >"$subdir_log" 2>&1; then
        echo "--- lint-shell-files output (cwd-relative) ---" >&2
        sed 's/^/    /' "$subdir_log" >&2
        echo "--- end ---" >&2
        rm -f "$subdir_log"
        fail "shared shell lint helper must resolve cwd-relative file inputs when invoked from subdirectories"
    fi
    rm -f "$subdir_log"
)

assign_shell_lint_temp_dir untracked_shell_dir "untracked shell fixture temp dir must be creatable" "$PWD/scripts/.tmp-shell-lint-untracked-XXXXXX"
untracked_shell="$untracked_shell_dir/untracked.sh"
cat > "$untracked_shell" <<'EOF'
#!/usr/bin/env bash
if true
    echo "broken"
fi
EOF
assign_shell_lint_temp_file untracked_dir_log "untracked directory lint log temp file must be creatable"
if ! bash "$LINT_HELPER" scripts >"$untracked_dir_log" 2>&1; then
    echo "--- lint helper output (scripts directory with untracked file) ---" >&2
    sed 's/^/    /' "$untracked_dir_log" >&2
    echo "--- end ---" >&2
    rm -f "$untracked_dir_log"
    fail "shared shell lint helper must ignore untracked shell files when linting a directory input"
fi
rm -f "$untracked_dir_log"
rm -f "$untracked_shell"
untracked_shell=""
rm -rf "$untracked_shell_dir"
untracked_shell_dir=""

assign_shell_lint_temp_dir directive_contract_dir "shellcheck directive fixture temp dir must be creatable" "$PWD/.tmp-shellcheck-disable-pair-XXXXXX"

cat > "$directive_contract_dir/lone-sc2317.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

tmp_file=""
__DIRECTIVE__
cleanup() {
    [[ -n "$tmp_file" ]] && rm -f "$tmp_file"
}
trap cleanup EXIT
tmp_file="$(mktemp)"
EOF
sed -i 's|__DIRECTIVE__|# shellcheck disable=SC2317|' "$directive_contract_dir/lone-sc2317.sh"
# Expected-failure assertion: see above.
if bash "$LINT_HELPER" "$directive_contract_dir/lone-sc2317.sh" >/dev/null 2>&1; then
    fail "shared shell lint helper must fail when SC2317 is disabled without SC2329"
fi

cat > "$directive_contract_dir/lone-sc2329.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

tmp_file=""
__DIRECTIVE__
cleanup() {
    [[ -n "$tmp_file" ]] && rm -f "$tmp_file"
}
trap cleanup EXIT
tmp_file="$(mktemp)"
EOF
sed -i 's|__DIRECTIVE__|# shellcheck disable=SC2329|' "$directive_contract_dir/lone-sc2329.sh"
# Expected-failure assertion: see above.
if bash "$LINT_HELPER" "$directive_contract_dir/lone-sc2329.sh" >/dev/null 2>&1; then
    fail "shared shell lint helper must fail when SC2329 is disabled without SC2317"
fi

cat > "$directive_contract_dir/lone-sc2317-trailing-comment-bypass.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

__DIRECTIVE__
echo "ok"
EOF
sed -i 's|__DIRECTIVE__|# shellcheck disable=SC2317 # SC2329 in trailing comment text is not a valid pair.|' "$directive_contract_dir/lone-sc2317-trailing-comment-bypass.sh"
# Expected-failure assertion: see above.
if bash "$LINT_HELPER" "$directive_contract_dir/lone-sc2317-trailing-comment-bypass.sh" >/dev/null 2>&1; then
    fail "shared shell lint helper must fail when SC2317/SC2329 pairing is satisfied only by trailing comment text"
fi

cat > "$directive_contract_dir/lone-sc2329-trailing-comment-bypass.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

__DIRECTIVE__
echo "ok"
EOF
sed -i 's|__DIRECTIVE__|# shellcheck disable=SC2329 # SC2317 in trailing comment text is not a valid pair.|' "$directive_contract_dir/lone-sc2329-trailing-comment-bypass.sh"
# Expected-failure assertion: see above.
if bash "$LINT_HELPER" "$directive_contract_dir/lone-sc2329-trailing-comment-bypass.sh" >/dev/null 2>&1; then
    fail "shared shell lint helper must fail when SC2329/SC2317 pairing is satisfied only by trailing comment text"
fi

cat > "$directive_contract_dir/lone-sc2317.test.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

__DIRECTIVE__
echo "ok"
EOF
sed -i 's|__DIRECTIVE__|# shellcheck disable=SC2317|' "$directive_contract_dir/lone-sc2317.test.sh"
# Expected-failure assertion: see above.
if bash "$LINT_HELPER" "$directive_contract_dir/lone-sc2317.test.sh" >/dev/null 2>&1; then
    fail "shared shell lint helper must enforce SC2317/SC2329 pairing for .test.sh files"
fi

cat > "$directive_contract_dir/trap-adjacency-skipped.test.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

# shellcheck disable=SC2317,SC2329
noop() {
    :
}

cleanup() {
    :
}
trap cleanup EXIT
echo "ok"
EOF
assign_shell_lint_temp_file adjacency_skipped_log "trap adjacency log temp file must be creatable"
if ! bash "$LINT_HELPER" "$directive_contract_dir/trap-adjacency-skipped.test.sh" >"$adjacency_skipped_log" 2>&1; then
    echo "--- lint helper output (test fixture trap adjacency skip) ---" >&2
    sed 's/^/    /' "$adjacency_skipped_log" >&2
    echo "--- end ---" >&2
    rm -f "$adjacency_skipped_log"
    fail "shared shell lint helper must skip trap-adjacency checks for .test.sh fixtures"
fi
rm -f "$adjacency_skipped_log"

cat > "$directive_contract_dir/missing-directive.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

tmp_file=""
cleanup() {
    [[ -n "$tmp_file" ]] && rm -f "$tmp_file"
}
trap cleanup EXIT
tmp_file="$(mktemp)"
EOF
# Expected-failure assertion: see above.
if bash "$LINT_HELPER" "$directive_contract_dir/missing-directive.sh" >/dev/null 2>&1; then
    fail "shared shell lint helper must fail when trap-invoked cleanup functions omit paired SC2317/SC2329 suppressions"
fi

cat > "$directive_contract_dir/paired-sc2317-sc2329.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

tmp_file=""
# shellcheck disable=SC2317,SC2329
cleanup() {
    [[ -n "$tmp_file" ]] && rm -f "$tmp_file"
}
trap cleanup EXIT
tmp_file="$(mktemp)"
EOF
assign_shell_lint_temp_file paired_directive_log "paired directive log temp file must be creatable"
if ! bash "$LINT_HELPER" "$directive_contract_dir/paired-sc2317-sc2329.sh" >"$paired_directive_log" 2>&1; then
    echo "--- lint helper output (paired SC2317/SC2329) ---" >&2
    sed 's/^/    /' "$paired_directive_log" >&2
    echo "--- end ---" >&2
    rm -f "$paired_directive_log"
    fail "shared shell lint helper must accept paired SC2317/SC2329 suppressions"
fi
rm -f "$paired_directive_log"

cat > "$directive_contract_dir/paired-with-other-codes.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

tmp_file=""
# shellcheck disable=SC1091,SC2329,SC2317
cleanup() {
    [[ -n "$tmp_file" ]] && rm -f "$tmp_file"
}
trap cleanup EXIT
tmp_file="$(mktemp)"
EOF
assign_shell_lint_temp_file paired_with_others_log "paired directive with other codes log temp file must be creatable"
if ! bash "$LINT_HELPER" "$directive_contract_dir/paired-with-other-codes.sh" >"$paired_with_others_log" 2>&1; then
    echo "--- lint helper output (paired SC2317/SC2329 with other codes) ---" >&2
    sed 's/^/    /' "$paired_with_others_log" >&2
    echo "--- end ---" >&2
    rm -f "$paired_with_others_log"
    fail "shared shell lint helper must accept paired SC2317/SC2329 suppressions alongside other codes"
fi
rm -f "$paired_with_others_log"

cat > "$directive_contract_dir/inline-trap.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

tmp_file="$(mktemp)"
trap 'rm -f "$tmp_file"' EXIT
echo "ok"
EOF
assign_shell_lint_temp_file inline_trap_log "inline trap log temp file must be creatable"
if ! bash "$LINT_HELPER" "$directive_contract_dir/inline-trap.sh" >"$inline_trap_log" 2>&1; then
    echo "--- lint helper output (inline trap) ---" >&2
    sed 's/^/    /' "$inline_trap_log" >&2
    echo "--- end ---" >&2
    rm -f "$inline_trap_log"
    fail "shared shell lint helper must allow inline trap handlers without SC2317/SC2329 directives"
fi
rm -f "$inline_trap_log"

rm -rf "$directive_contract_dir"
directive_contract_dir=""

assign_shell_lint_temp_dir tmp_repo "preflight shell lint fixture temp repo must be creatable" "$PWD/.tmp-preflight-shell-lint-XXXXXX"
trap 'rm -f "$bad_file"; rm -rf "$glob_dir" "$tmp_repo" "$untracked_shell_dir"; [[ -n "$directive_contract_dir" ]] && rm -rf "$directive_contract_dir"; [[ -n "$untracked_shell" ]] && rm -f "$untracked_shell"' EXIT INT TERM
mkdir -p "$tmp_repo/scripts" "$tmp_repo/.githooks"
cp "$LINT_HELPER" "$tmp_repo/scripts/lint-shell-files.sh"
cp "$PREFLIGHT_SHELL_LINT" "$tmp_repo/scripts/preflight-shell-lint.sh"
chmod +x "$tmp_repo/scripts/lint-shell-files.sh" "$tmp_repo/scripts/preflight-shell-lint.sh"

cat > "$tmp_repo/.githooks/pre-commit" <<'EOF'
#!/usr/bin/env bash
echo "ok"
EOF
chmod +x "$tmp_repo/.githooks/pre-commit"

assign_shell_lint_temp_file preflight_log "preflight clean-tree log temp file must be creatable"
assign_shell_lint_temp_file vanishing_log "preflight vanishing-file log temp file must be creatable"

(
    cd "$tmp_repo"
    git init --initial-branch=main >/dev/null 2>&1
    git config user.email "contracts@example.com"
    git config user.name "Shell Lint Contracts"
    git add .githooks/pre-commit scripts/lint-shell-files.sh scripts/preflight-shell-lint.sh
    git commit -m "baseline" >/dev/null 2>&1

    if ! bash scripts/preflight-shell-lint.sh >"$preflight_log" 2>&1; then
        echo "--- preflight-shell-lint output (clean tree) ---" >&2
        sed 's/^/    /' "$preflight_log" >&2
        echo "--- end ---" >&2
        rm -f "$preflight_log"
        fail "preflight shell lint must pass when no changed shell/hook files exist"
    fi
    rm -f "$preflight_log"

    cat > scripts/vanishing.sh <<'EOF'
#!/usr/bin/env bash
echo "gone before lint"
EOF
    mv scripts/lint-shell-files.sh scripts/lint-shell-files.real
    cat > scripts/lint-shell-files.sh <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
rm -f scripts/vanishing.sh
exec bash scripts/lint-shell-files.real "$@"
EOF
    chmod +x scripts/lint-shell-files.sh
    if ! bash scripts/preflight-shell-lint.sh >"$vanishing_log" 2>&1; then
        echo "--- preflight-shell-lint output (vanishing untracked file) ---" >&2
        sed 's/^/    /' "$vanishing_log" >&2
        echo "--- end ---" >&2
        rm -f "$vanishing_log"
        fail "preflight shell lint must tolerate untracked files that disappear between git ls-files and shellcheck"
    fi
    if ! grep -F 'skipping missing volatile file: scripts/vanishing.sh' "$vanishing_log" >/dev/null; then
        rm -f "$vanishing_log"
        fail "preflight shell lint must emit a diagnostic when an untracked file disappears before linting"
    fi
    rm -f "$vanishing_log" scripts/lint-shell-files.sh
    mv scripts/lint-shell-files.real scripts/lint-shell-files.sh

    cat > scripts/broken.sh <<'EOF'
#!/usr/bin/env bash
if true
    echo "broken"
fi
EOF
    # Expected-failure assertion: opaque >/dev/null 2>&1 is correct here —
    # we want rc != 0 and the failing shellcheck output is irrelevant noise.
    if bash scripts/preflight-shell-lint.sh >/dev/null 2>&1; then
        fail "preflight shell lint must fail on untracked shell syntax errors"
    fi
    rm -f scripts/broken.sh

    cat > .githooks/pre-commit <<'EOF'
#!/usr/bin/env bash
if true
echo "broken"
fi
EOF
    # Expected-failure assertion: see above.
    if bash scripts/preflight-shell-lint.sh >/dev/null 2>&1; then
        fail "preflight shell lint must fail on changed hook syntax errors"
    fi
)

contract_finish
