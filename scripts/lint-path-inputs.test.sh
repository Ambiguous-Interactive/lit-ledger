#!/usr/bin/env bash
# =============================================================================
# lint-path-inputs.test.sh
#
# Self-test for scripts/lint-path-inputs.sh. Creates temporary fixture trees
# that mirror the real web/src layout, runs the lint script against them
# (via an injected WEB_SRC_OVERRIDE — see below), and asserts the expected
# exit code and messages.
#
# The production script searches web/src via git ls-files. For isolation,
# this test runs the linter inside a throwaway git repository where
# web/src/ contains only the fixture file under test.
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
LINT_SCRIPT="$SCRIPT_DIR/lint-path-inputs.sh"

if [[ ! -x "$LINT_SCRIPT" ]]; then
    echo "FATAL: $LINT_SCRIPT is not executable" >&2
    exit 1
fi

PASS=0
FAIL=0

pass() { echo "PASS: $1"; PASS=$((PASS + 1)); }
fail() { echo "FAIL: $1"; FAIL=$((FAIL + 1)); }

# run_lint runs the linter inside $1, captures combined output to a
# mktemp log, and — when the resulting rc does NOT match $2
# (the expected rc) — prints the log to stderr so a CI investigator
# sees the underlying diagnostic instead of an opaque mismatch line.
# Returns the rc on stdout. When $2 is omitted, no surfacing occurs.
#
# The log is written to $(mktemp) rather than "$dir/lint.log" so a caller
# that passes $REPO_ROOT as $dir (test_real_repo_clean) does not leak the
# tmpfile into the working tree. Every exit path explicitly removes the
# tmpfile instead of using a RETURN trap, which bash scopes to the nearest
# function frame with `set -o functrace` and can otherwise leak into the
# caller's context.
run_lint() {
    local dir="$1"
    local want_rc="${2:-}"
    local log rc=0
    log="$(mktemp)"
    (cd "$dir" && bash scripts/lint-path-inputs.sh) >"$log" 2>&1 || rc=$?
    if [[ -n "$want_rc" && "$rc" != "$want_rc" ]]; then
        echo "--- lint output (rc=$rc, want=$want_rc) ---" >&2
        sed 's/^/    /' "$log" >&2
        echo "--- end ---" >&2
    fi
    rm -f "$log"
    echo "$rc"
}

make_fixture_repo() {
    # Creates a temp git repo with the given file contents under web/src.
    # Args: <file_relpath_under_web_src> <file_contents>
    local relpath="$1"
    local contents="$2"
    local tmp
    tmp="$(mktemp -d)"
    (
        cd "$tmp"
        git init -q
        git config user.email "test@example.com"
        git config user.name "Test"
        mkdir -p "web/src/$(dirname "$relpath")"
        printf '%s' "$contents" > "web/src/$relpath"
        # Also copy the lint script in so relative paths work; the script
        # resolves REPO_ROOT from its own location.
        mkdir -p scripts
        cp "$LINT_SCRIPT" scripts/lint-path-inputs.sh
        chmod +x scripts/lint-path-inputs.sh
        git add -A
        git commit -q -m "fixture"
    )
    printf '%s' "$tmp"
}

cleanup_repo() {
    local dir="$1"
    [[ -n "$dir" && -d "$dir" ]] && rm -rf "$dir"
}

# ---------------------------------------------------------------------------
# Test 1: violation — placeholder containing /path/to/
# Test 1 captures output directly to grep for the error message; bypass
# run_lint (the other tests only assert on rc, so they route through the
# shared helper).
# ---------------------------------------------------------------------------
test_violation_path_to() {
    local tmp
    tmp="$(make_fixture_repo "bad.tsx" \
'import { Input } from "@/components/ui/input";
export const X = () => <Input placeholder="/path/to/library" />;
')"
    local output
    local rc=0
    output="$(cd "$tmp" && bash scripts/lint-path-inputs.sh 2>&1)" || rc=$?
    if [[ $rc -eq 1 ]] \
        && echo "$output" | grep -q "Bare <Input> path placeholders detected" \
        && echo "$output" | grep -qE "FAIL: [0-9]+ violation"; then
        pass "violation_path_to"
    else
        fail "violation_path_to (rc=$rc output=$output)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# Test 2: violation — placeholder "/path/something"
# ---------------------------------------------------------------------------
test_violation_slash_path() {
    local tmp
    tmp="$(make_fixture_repo "bad2.tsx" \
'import { Input } from "@/components/ui/input";
export const X = () => <Input placeholder="/path/calibre-library" />;
')"
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ $rc -eq 1 ]]; then
        pass "violation_slash_path"
    else
        fail "violation_slash_path (expected exit 1, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# Test 3: clean — no path placeholder
# ---------------------------------------------------------------------------
test_clean() {
    local tmp
    tmp="$(make_fixture_repo "clean.tsx" \
'import { Input } from "@/components/ui/input";
export const X = () => <Input placeholder="search books" />;
')"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "clean"
    else
        fail "clean (expected exit 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# Test 4: escape hatch — placeholder matches, but data-pathinput-override
# ---------------------------------------------------------------------------
test_escape_hatch() {
    local tmp
    tmp="$(make_fixture_repo "override.tsx" \
'import { Input } from "@/components/ui/input";
export const X = () => <Input placeholder="/path/to/virtual" data-pathinput-override="allowed" />;
')"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "escape_hatch"
    else
        fail "escape_hatch (expected exit 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# Test 5: missing web/src — no-op, exit 0
# ---------------------------------------------------------------------------
test_missing_web_src() {
    local tmp
    tmp="$(mktemp -d)"
    (
        cd "$tmp"
        git init -q
        git config user.email "test@example.com"
        git config user.name "Test"
        mkdir -p scripts
        cp "$LINT_SCRIPT" scripts/lint-path-inputs.sh
        chmod +x scripts/lint-path-inputs.sh
        git add -A
        git commit -q -m "fixture"
    )
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "missing_web_src"
    else
        fail "missing_web_src (expected exit 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# Test 6: real repo smoke — currently clean (Workstream E migrated all six sites)
# ---------------------------------------------------------------------------
test_real_repo_clean() {
    local rc
    rc="$(run_lint "$REPO_ROOT" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "real_repo_clean"
    else
        fail "real_repo_clean (expected exit 0 on current tree, got $rc)"
    fi
}

# ---------------------------------------------------------------------------
# Test 7: violation — single-quoted JSX placeholder attribute
# (C3/M4: previously the grep script only covered double-quoted strings.)
# ---------------------------------------------------------------------------
test_violation_single_quoted() {
    local tmp
    tmp="$(make_fixture_repo "singlequote.tsx" \
"import { Input } from '@/components/ui/input';
export const X = () => <Input placeholder='/path/to/library' />;
")"
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ $rc -eq 1 ]]; then
        pass "violation_single_quoted"
    else
        fail "violation_single_quoted (expected exit 1, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# Test 8: comment-substring escape-hatch bypass MUST be rejected
# (C3/M4: a line containing `/* data-pathinput-override="allowed" */` in a
#  comment must not be treated as the escape hatch — only a real JSX
#  attribute counts.)
# ---------------------------------------------------------------------------
test_comment_substring_does_not_bypass() {
    local tmp
    tmp="$(make_fixture_repo "commentbypass.tsx" \
'import { Input } from "@/components/ui/input";
// sneaky: /* data-pathinput-override="allowed" */ just a comment, not an attr
export const X = () => <Input placeholder="/path/to/library" /* data-pathinput-override="allowed" */ />;
')"
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ $rc -eq 1 ]]; then
        pass "comment_substring_does_not_bypass"
    else
        fail "comment_substring_does_not_bypass (expected exit 1, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# Test 9: template literal — NOT covered by grep by design.
# The ESLint rule is authoritative for template literals (it walks the AST).
# The grep script only looks at string-literal shapes, so this fixture
# SHOULD pass grep (exit 0). This test pins that contract so future changes
# that regress grep coverage toward template literals are a deliberate
# decision. ESLint coverage is verified in a separate end-to-end smoke.
# ---------------------------------------------------------------------------
test_template_literal_not_flagged_by_grep() {
    local tmp
    # shellcheck disable=SC2016  # ${root} is JSX/TS source, not shell expansion
    tmp="$(make_fixture_repo "tmpl.tsx" \
'import { Input } from "@/components/ui/input";
const root = "library";
export const X = () => <Input placeholder={`/path/to/${root}`} />;
')"
    local rc
    rc="$(run_lint "$tmp" 0)"
    # Documented behavior: grep does not cover template literals; ESLint
    # catches them. Record that the grep exit code is 0 (clean) here.
    if [[ $rc -eq 0 ]]; then
        pass "template_literal_not_flagged_by_grep (grep defers to ESLint — by design)"
    else
        fail "template_literal_not_flagged_by_grep (expected exit 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# Test 10: brace-wrapped string literal — also deferred to ESLint.
# `<Input placeholder={"/path/to/..."} />` — ESLint catches; grep does not
# match because its patterns require the JSX-attribute `="..."` shape. Pin
# the contract.
# ---------------------------------------------------------------------------
test_brace_wrapped_string_not_flagged_by_grep() {
    local tmp
    tmp="$(make_fixture_repo "brace.tsx" \
'import { Input } from "@/components/ui/input";
export const X = () => <Input placeholder={"/path/to/library"} />;
')"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "brace_wrapped_string_not_flagged_by_grep (grep defers to ESLint — by design)"
    else
        fail "brace_wrapped_string_not_flagged_by_grep (expected exit 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# Test 11: escape hatch with single-quoted value also honored.
# ---------------------------------------------------------------------------
test_escape_hatch_single_quoted_marker() {
    local tmp
    tmp="$(make_fixture_repo "override-sq.tsx" \
"import { Input } from '@/components/ui/input';
export const X = () => <Input placeholder=\"/path/to/virtual\" data-pathinput-override='allowed' />;
")"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "escape_hatch_single_quoted_marker"
    else
        fail "escape_hatch_single_quoted_marker (expected exit 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

test_grep_failure_is_hard_error() {
    local tmp fakebin log rc
    tmp="$(make_fixture_repo "clean-for-grep-failure.tsx" \
'import { Input } from "@/components/ui/input";
export const X = () => <Input placeholder="search books" />;
')"
    fakebin="$(mktemp -d)"
    log="$(mktemp)"
    cat > "$fakebin/grep" <<'EOF'
#!/usr/bin/env bash
echo "fake grep failure" >&2
exit 2
EOF
    chmod +x "$fakebin/grep"

    rc=0
    (cd "$tmp" && PATH="$fakebin:$PATH" bash scripts/lint-path-inputs.sh) >"$log" 2>&1 || rc=$?
    if [[ $rc -eq 2 ]] && grep -q "grep failed while scanning path placeholders" "$log"; then
        pass "grep_failure_is_hard_error"
    else
        echo "--- lint output (rc=$rc) ---" >&2
        sed 's/^/    /' "$log" >&2
        echo "--- end ---" >&2
        fail "grep_failure_is_hard_error (expected exit 2 with diagnostic, got $rc)"
    fi
    rm -f "$log"
    rm -rf "$fakebin"
    cleanup_repo "$tmp"
}

test_violation_path_to
test_violation_slash_path
test_clean
test_escape_hatch
test_missing_web_src
test_real_repo_clean
test_violation_single_quoted
test_comment_substring_does_not_bypass
test_template_literal_not_flagged_by_grep
test_brace_wrapped_string_not_flagged_by_grep
test_escape_hatch_single_quoted_marker
test_grep_failure_is_hard_error

echo ""
echo "Results: $PASS passed, $FAIL failed"
if [[ $FAIL -gt 0 ]]; then
    exit 1
fi
exit 0
