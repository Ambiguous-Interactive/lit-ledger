#!/usr/bin/env bash
set -euo pipefail

readonly PRE_COMMIT=".githooks/pre-commit"
readonly PRE_PUSH=".githooks/pre-push"
readonly CATEGORY_SCRIPT="scripts/hook-change-categories.sh"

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

first_line_number() {
    local file="$1"
    local pattern="$2"
    local line
    line=$(grep -n -m1 -E "$pattern" "$file" | cut -d: -f1 || true)
    if [[ -z "$line" ]]; then
        fail "missing pattern '$pattern' in $file"
    fi
    printf '%s\n' "$line"
}

[[ -f "$PRE_COMMIT" ]] || fail "missing $PRE_COMMIT"
[[ -f "$PRE_PUSH" ]] || fail "missing $PRE_PUSH"
[[ -f "$CATEGORY_SCRIPT" ]] || fail "missing $CATEGORY_SCRIPT"

assert_contains "$CATEGORY_SCRIPT" 'classify_hook_files\(\)' "hook category classifier function missing"
assert_contains "$CATEGORY_SCRIPT" '\.github/workflows/\*\|\.github/dependabot\.yml\|\.yamllint' "workflow category patterns missing"
assert_contains "$CATEGORY_SCRIPT" '\.llm/\*\|scripts/lint-llm-instructions\.ps1' "LLM category patterns missing"
assert_contains "$CATEGORY_SCRIPT" 'scripts/\*\.sh\|scripts/dev\.ps1\|scripts/dev\.ps1\.test\.ps1\|web/vite\.config\.ts\|\.githooks/pre-commit' "dev reliability category patterns missing"

assert_contains "$PRE_COMMIT" 'source "[$]REPO_ROOT/scripts/hook-change-categories\.sh"' "pre-commit must source shared hook category classifier"
assert_contains "$PRE_PUSH" 'source "[$]REPO_ROOT/scripts/hook-change-categories\.sh"' "pre-push must source shared hook category classifier"

assert_contains "$PRE_COMMIT" 'Step 0: Preflighting dev startup reliability dependencies' "pre-commit missing Step 0 dev reliability preflight"
assert_contains "$PRE_COMMIT" 'Step 0b: Preflighting LLM lint dependencies' "pre-commit missing Step 0b LLM preflight"
assert_contains "$PRE_COMMIT" 'Step 0c: Preflighting workflow lint dependencies' "pre-commit missing Step 0c workflow preflight"
assert_contains "$PRE_COMMIT" 'Step 0d: Enforcing changelog policy for staged changes' "pre-commit missing Step 0d changelog preflight"
assert_contains "$PRE_COMMIT" 'make check-workflow-lint-deps' "pre-commit must run workflow preflight dependency check"
assert_contains "$PRE_COMMIT" 'bash scripts/lint-shell-files\.sh' "pre-commit must lint staged shell files via shared shell lint helper"
assert_contains "$PRE_COMMIT" 'make dev-reliability-after-preflight' "pre-commit Step 10 must use post-preflight dev reliability target"
assert_not_contains "$PRE_COMMIT" 'make dev-reliability([[:space:]]|$)' "pre-commit must not call make dev-reliability directly after introducing post-preflight target"

assert_contains "$PRE_PUSH" 'Preflighting dev startup reliability dependencies' "pre-push missing Step 0 dev reliability preflight"
assert_contains "$PRE_PUSH" 'Preflighting LLM lint dependencies' "pre-push missing Step 0b LLM preflight"
assert_contains "$PRE_PUSH" 'Preflighting workflow lint dependencies' "pre-push missing Step 0c workflow preflight"
assert_contains "$PRE_PUSH" '0d: Backend test dependency preflight' "pre-push missing Step 0d backend test dependency preflight"
assert_contains "$PRE_PUSH" '0e: Backend lint dependency preflight' "pre-push missing Step 0e backend lint dependency preflight"
assert_contains "$PRE_PUSH" 'make check-backend-test-deps' "pre-push must run backend test dependency preflight"
assert_contains "$PRE_PUSH" 'make check-backend-lint-deps' "pre-push must run backend lint dependency preflight"
assert_contains "$PRE_PUSH" 'make test-backend-after-preflight' "pre-push must run backend tests through after-preflight target"
assert_contains "$PRE_PUSH" 'make lint-backend-after-preflight' "pre-push must run backend lint through after-preflight target"
assert_not_contains "$PRE_PUSH" 'make test-backend 2>&1' "pre-push must not rerun backend test dependency preflight after Step 0d"
assert_not_contains "$PRE_PUSH" 'make lint-backend 2>&1' "pre-push must not rerun backend lint dependency preflight after Step 0e"
assert_contains "$PRE_PUSH" 'make check-workflow-lint-deps' "pre-push must run workflow preflight dependency check"
assert_contains "$PRE_PUSH" 'make dev-reliability-after-preflight' "pre-push reliability check must use post-preflight dev reliability target"
assert_not_contains "$PRE_PUSH" 'make dev-reliability([[:space:]]|$)' "pre-push must not call make dev-reliability directly after introducing post-preflight target"

pre_commit_step0c_line=$(first_line_number "$PRE_COMMIT" 'Step 0c: Preflighting workflow lint dependencies')
pre_commit_step4c_line=$(first_line_number "$PRE_COMMIT" 'Step 4c: Linting workflow YAML and GitHub Actions files')
if (( pre_commit_step0c_line >= pre_commit_step4c_line )); then
    fail "pre-commit workflow dependency preflight must execute before Step 4c lint"
fi

pre_commit_step0d_line=$(first_line_number "$PRE_COMMIT" 'Step 0d: Enforcing changelog policy for staged changes')
pre_commit_step1_line=$(first_line_number "$PRE_COMMIT" 'Step 1: Formatting Go files \(gofmt/goimports\)')
if (( pre_commit_step0d_line >= pre_commit_step1_line )); then
    fail "pre-commit changelog preflight must execute before formatting/lint stages"
fi

pre_commit_step0_line=$(first_line_number "$PRE_COMMIT" 'Step 0: Preflighting dev startup reliability dependencies')
pre_commit_step10_line=$(first_line_number "$PRE_COMMIT" 'Step 10: Running dev startup reliability checks')
if (( pre_commit_step0_line >= pre_commit_step10_line )); then
    fail "pre-commit Step 0 preflight must execute before Step 10 reliability checks"
fi

pre_push_step0c_line=$(first_line_number "$PRE_PUSH" 'Preflighting workflow lint dependencies')
pre_push_workflow_lint_line=$(first_line_number "$PRE_PUSH" 'Running workflow lint checks')
if (( pre_push_step0c_line >= pre_push_workflow_lint_line )); then
    fail "pre-push workflow dependency preflight must execute before workflow lint checks"
fi

pre_push_step0d_line=$(first_line_number "$PRE_PUSH" '0d: Backend test dependency preflight')
pre_push_step1_line=$(first_line_number "$PRE_PUSH" '1: Go tests')
if (( pre_push_step0d_line >= pre_push_step1_line )); then
    fail "pre-push backend test dependency preflight must execute before Step 1 tests"
fi

pre_push_step0e_line=$(first_line_number "$PRE_PUSH" '0e: Backend lint dependency preflight')
pre_push_step1b_line=$(first_line_number "$PRE_PUSH" '1b: Backend lint checks')
if (( pre_push_step0e_line >= pre_push_step1b_line )); then
    fail "pre-push backend lint dependency preflight must execute before Step 1b lint checks"
fi

assert_contains "Makefile" '^dev-reliability-after-preflight:' "Makefile must define dev-reliability-after-preflight target"
assert_contains "Makefile" '^dev-reliability-after-preflight:[[:space:]]*SKIP_DEV_RELIABILITY_DEPS=1' "dev-reliability-after-preflight target must pin SKIP_DEV_RELIABILITY_DEPS=1"

skip_output="$(make check-dev-reliability-deps SKIP_DEV_RELIABILITY_DEPS=1 2>&1 || true)"
if [[ "$skip_output" != *"Dev startup reliability dependency preflight skipped (SKIP_DEV_RELIABILITY_DEPS=1)"* ]]; then
    fail "SKIP_DEV_RELIABILITY_DEPS=1 must short-circuit check-dev-reliability-deps"
fi
if [[ "$skip_output" == *"Dev startup reliability dependencies are present"* ]]; then
    fail "SKIP_DEV_RELIABILITY_DEPS=1 must not continue to run dependency checks"
fi

echo "hook preflight contracts passed"
