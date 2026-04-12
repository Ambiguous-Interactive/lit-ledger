#!/usr/bin/env bash
set -euo pipefail

readonly PRE_COMMIT=".githooks/pre-commit"
readonly MAKEFILE="Makefile"
readonly LINT_HELPER="scripts/lint-shell-files.sh"
readonly SOURCE_DIRECTIVE_FIXTURE="scripts/hook-change-categories.test.sh"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assert_contains() {
    local file="$1"
    local pattern="$2"
    local message="$3"
    if ! grep -Eq "$pattern" "$file"; then
        fail "$message"
    fi
}

assert_not_contains() {
    local file="$1"
    local pattern="$2"
    local message="$3"
    if grep -Eq "$pattern" "$file"; then
        fail "$message"
    fi
}

[[ -f "$PRE_COMMIT" ]] || fail "missing $PRE_COMMIT"
[[ -f "$MAKEFILE" ]] || fail "missing $MAKEFILE"
[[ -f "$LINT_HELPER" ]] || fail "missing $LINT_HELPER"
[[ -f "$SOURCE_DIRECTIVE_FIXTURE" ]] || fail "missing $SOURCE_DIRECTIVE_FIXTURE"

assert_contains "$LINT_HELPER" 'shellcheck -x --' "shared shell lint helper must run shellcheck with -x"
assert_not_contains "$LINT_HELPER" '\bmapfile\b' "shared shell lint helper must avoid mapfile for Bash 3.2 compatibility"
assert_contains "$LINT_HELPER" 'git -C "[$]REPO_ROOT" ls-files -- "[$]dir_path/\*\.sh"' "shared shell lint helper directory expansion must use tracked files from git ls-files"
assert_not_contains "$LINT_HELPER" 'find "[$]REPO_ROOT/[$]file" -maxdepth 1 -type f -name '\''\*\.sh'\''' "shared shell lint helper directory expansion must not use find over working tree"
assert_contains "$PRE_COMMIT" 'bash scripts/lint-shell-files\.sh' "pre-commit must use shared shell lint helper"
assert_contains "$PRE_COMMIT" '\.githooks/pre-commit" \|\| "[$]f" == "\.githooks/pre-push' "pre-commit staged shell lint selection must include hook files"
assert_contains "$MAKEFILE" 'bash scripts/lint-shell-files\.sh scripts \.githooks/pre-commit \.githooks/pre-push' "lint-dev-scripts target must use shared shell lint helper"
assert_contains "$MAKEFILE" '^dev-reliability:.*lint-dev-scripts' "dev-reliability target must include lint-dev-scripts"

if ! make lint-dev-scripts >/dev/null 2>&1; then
    fail "make lint-dev-scripts should succeed"
fi

if ! lint_output="$(bash "$LINT_HELPER" "$SOURCE_DIRECTIVE_FIXTURE" 2>&1)"; then
    fail "expected clean shellcheck run for $SOURCE_DIRECTIVE_FIXTURE, got: $lint_output"
fi
if printf '%s\n' "$lint_output" | grep -F 'SC1091' >/dev/null; then
    fail "source-aware shell lint helper must not emit SC1091 for $SOURCE_DIRECTIVE_FIXTURE"
fi

bad_file="$(mktemp)"
glob_dir="$(mktemp -d "$PWD/.tmp-shell-lint-XXXXXX")"
untracked_shell=""
trap 'rm -f "$bad_file"; rm -rf "$glob_dir"; [[ -n "$untracked_shell" ]] && rm -f "$untracked_shell"' EXIT INT TERM
cat > "$bad_file" <<'EOF'
#!/usr/bin/env bash
if true
  echo "broken"
fi
EOF

if bash "$LINT_HELPER" "$bad_file" >/dev/null 2>&1; then
    fail "shared shell lint helper must fail when shellcheck detects syntax errors"
fi

missing_file="$(mktemp -u)"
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

cat > "$glob_dir/ok.sh" <<'EOF'
#!/usr/bin/env bash
echo "ok"
EOF

glob_pattern="${glob_dir#"$PWD/"}/*.sh"
if ! bash "$LINT_HELPER" "$glob_pattern" >/dev/null 2>&1; then
    fail "shared shell lint helper must resolve glob patterns without mapfile"
fi

(
    cd scripts
    if ! bash ./lint-shell-files.sh ./hook-change-categories.test.sh >/dev/null 2>&1; then
        fail "shared shell lint helper must resolve cwd-relative file inputs when invoked from subdirectories"
    fi
)

untracked_shell="$(mktemp "$PWD/scripts/.tmp-shell-lint-untracked-XXXXXX.sh")"
cat > "$untracked_shell" <<'EOF'
#!/usr/bin/env bash
if true
    echo "broken"
fi
EOF
if ! bash "$LINT_HELPER" scripts >/dev/null 2>&1; then
    fail "shared shell lint helper must ignore untracked shell files when linting a directory input"
fi
rm -f "$untracked_shell"
untracked_shell=""

echo "shell lint contracts passed"
