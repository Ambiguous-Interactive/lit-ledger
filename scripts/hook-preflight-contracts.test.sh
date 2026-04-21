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
assert_contains "$CATEGORY_SCRIPT" 'scripts/\*\.sh\|\.devcontainer/\*\.sh\|scripts/dev\.ps1\|scripts/dev\.ps1\.test\.ps1\|web/vite\.config\.ts\|\.githooks/pre-commit' "dev reliability category patterns missing"

assert_contains "$PRE_COMMIT" 'source "[$]REPO_ROOT/scripts/hook-change-categories\.sh"' "pre-commit must source shared hook category classifier"
assert_contains "$PRE_PUSH" 'source "[$]REPO_ROOT/scripts/hook-change-categories\.sh"' "pre-push must source shared hook category classifier"

assert_contains "$PRE_COMMIT" 'Step 0: Preflighting dev startup reliability dependencies' "pre-commit missing Step 0 dev reliability preflight"
assert_contains "$PRE_COMMIT" 'Step 0b: Preflighting LLM lint dependencies' "pre-commit missing Step 0b LLM preflight"
assert_contains "$PRE_COMMIT" 'Step 0c: Preflighting workflow lint dependencies' "pre-commit missing Step 0c workflow preflight"
assert_contains "$PRE_COMMIT" 'Step 3e: Checking API logger usage' "pre-commit missing Step 3e API logger guard"
assert_contains "$PRE_COMMIT" 'bash scripts/api-logger-usage\.test\.sh' "pre-commit Step 3e must run scripts/api-logger-usage.test.sh"
assert_contains "$PRE_COMMIT" 'make check-workflow-lint-deps' "pre-commit must run workflow preflight dependency check"
assert_contains "$PRE_COMMIT" 'bash scripts/lint-shell-files\.sh' "pre-commit must lint staged shell files via shared shell lint helper"
assert_contains "$PRE_COMMIT" 'make dev-reliability-after-preflight' "pre-commit Step 10 must use post-preflight dev reliability target"
assert_not_contains "$PRE_COMMIT" 'make dev-reliability([[:space:]]|$)' "pre-commit must not call make dev-reliability directly after introducing post-preflight target"

assert_contains "$PRE_PUSH" 'Analyzing push diff to scope checks' "pre-push must analyze push diff before scoped checks"
assert_contains "$PRE_PUSH" "npm run check:agent-workflow" "pre-push must remind users to run agent-workflow checks for sensitive changes"
assert_not_contains "$PRE_PUSH" 'make test-backend-after-preflight' "pre-push must not run backend tests directly"
assert_not_contains "$PRE_PUSH" 'make lint-backend-after-preflight' "pre-push must not run backend lint directly"
assert_not_contains "$PRE_PUSH" 'make check-backend-test-deps' "pre-push must not run backend dependency preflight directly"
assert_not_contains "$PRE_PUSH" 'make check-backend-lint-deps' "pre-push must not run backend lint dependency preflight directly"
assert_not_contains "$PRE_PUSH" 'make check-workflow-lint-deps' "pre-push must not run workflow dependency preflight directly"
assert_not_contains "$PRE_PUSH" 'make lint-workflows' "pre-push must not run workflow lint directly"
assert_not_contains "$PRE_PUSH" 'make lint-llm-instructions' "pre-push must not run LLM lint directly"
assert_not_contains "$PRE_PUSH" 'make lint-skill-sizes' "pre-push must not run skill-size lint directly"
assert_not_contains "$PRE_PUSH" 'make dev-reliability-after-preflight' "pre-push must not run dev reliability checks directly"
assert_not_contains "$PRE_PUSH" 'make dev-reliability([[:space:]]|$)' "pre-push must not call make dev-reliability directly"
assert_contains "$PRE_PUSH" 'cmd/\*' "pre-push backend-sensitive matcher must include cmd/* paths"
assert_contains "$PRE_PUSH" 'internal/\*' "pre-push backend-sensitive matcher must include internal/* paths"

sample_backend_path='internal/db/db.go'
case "$sample_backend_path" in
    *.go) ;;
    *) fail "bash case pattern '*.go' must match nested Go file paths" ;;
esac

sample_web_path='web/src/pages/Dashboard.tsx'
case "$sample_web_path" in
    web/src/*.tsx|web/src/*.ts) ;;
    *) fail "bash case path-input matcher must match nested web/src TSX files" ;;
esac

sample_migration_path='internal/db/migrations/021_test.sql'
case "$sample_migration_path" in
    internal/*) ;;
    *) fail "bash case backend matcher must include nested internal/ paths" ;;
esac

pre_commit_step0c_line=$(first_line_number "$PRE_COMMIT" 'Step 0c: Preflighting workflow lint dependencies')
pre_commit_step4c_line=$(first_line_number "$PRE_COMMIT" 'Step 4c: Linting workflow YAML and GitHub Actions files')
if (( pre_commit_step0c_line >= pre_commit_step4c_line )); then
    fail "pre-commit workflow dependency preflight must execute before Step 4c lint"
fi

pre_commit_step3d_line=$(first_line_number "$PRE_COMMIT" 'Step 3d: Checking Docker compose image pinning')
pre_commit_step3e_line=$(first_line_number "$PRE_COMMIT" 'Step 3e: Checking API logger usage')
pre_commit_step3f_line=$(first_line_number "$PRE_COMMIT" 'Step 3f: Checking API response write-error handling')
if (( pre_commit_step3d_line >= pre_commit_step3e_line )); then
    fail "pre-commit Step 3e API logger guard must execute after Step 3d"
fi
if (( pre_commit_step3e_line >= pre_commit_step3f_line )); then
    fail "pre-commit Step 3e API logger guard must execute before Step 3f"
fi

pre_commit_step0_line=$(first_line_number "$PRE_COMMIT" 'Step 0: Preflighting dev startup reliability dependencies')
pre_commit_step10_line=$(first_line_number "$PRE_COMMIT" 'Step 10: Running dev startup reliability checks')
if (( pre_commit_step0_line >= pre_commit_step10_line )); then
    fail "pre-commit Step 0 preflight must execute before Step 10 reliability checks"
fi

assert_contains "Makefile" '^dev-reliability-after-preflight:' "Makefile must define dev-reliability-after-preflight target"
assert_contains "Makefile" '^dev-reliability-after-preflight:[[:space:]]*SKIP_DEV_RELIABILITY_DEPS=1' "dev-reliability-after-preflight target must pin SKIP_DEV_RELIABILITY_DEPS=1"
assert_contains "Makefile" '^check-agent-contracts-early:' "Makefile must define check-agent-contracts-early target"
assert_contains "Makefile" '^check-agent-shell-guardrails-early:' "Makefile must define check-agent-shell-guardrails-early target"
assert_contains "Makefile" '^check-agent-workflow-preflights:.*check-agent-contracts-early' "check-agent-workflow-preflights must include check-agent-contracts-early"
assert_contains "Makefile" '^check-agent-workflow-preflights:.*check-agent-shell-guardrails-early' "check-agent-workflow-preflights must include check-agent-shell-guardrails-early"
assert_contains "Makefile" '^agent-workflow-checks:.*lint-backend-after-preflight' "agent-workflow-checks must include lint-backend-after-preflight"
assert_contains "Makefile" '^agent-workflow-checks:.*test-backend-after-preflight' "agent-workflow-checks must include test-backend-after-preflight"

skip_output="$(make check-dev-reliability-deps SKIP_DEV_RELIABILITY_DEPS=1 2>&1 || true)"
if [[ "$skip_output" != *"Dev startup reliability dependency preflight skipped (SKIP_DEV_RELIABILITY_DEPS=1)"* ]]; then
    fail "SKIP_DEV_RELIABILITY_DEPS=1 must short-circuit check-dev-reliability-deps"
fi
if [[ "$skip_output" == *"Dev startup reliability dependencies are present"* ]]; then
    fail "SKIP_DEV_RELIABILITY_DEPS=1 must not continue to run dependency checks"
fi

echo "hook preflight contracts passed"
