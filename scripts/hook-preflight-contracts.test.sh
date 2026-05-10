#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly PRE_COMMIT=".githooks/pre-commit"
readonly PRE_PUSH=".githooks/pre-push"
readonly CATEGORY_SCRIPT="scripts/hook-change-categories.sh"

# fail() is retained for the stateful fixtures (ordering checks that depend
# on prior patterns already matching, Makefile SKIP short-circuit check) where
# abort-on-first-fail is still the correct behavior.
fail() {
    echo "FAIL: $1" >&2
    exit 1
}

# Drain trap: if the script exits non-zero (either via `fail()` or any
# other unhandled error under `set -e`) BEFORE `contract_finish` has
# run, any failures already accumulated in CONTRACT_FAILURES would be
# silently dropped. Print them to stderr on exit so no failure is ever
# lost. Made idempotent by checking a sentinel set immediately before
# `contract_finish` runs — so the clean contract_finish 0 path at the
# end of the script still works without stacking a duplicate drain.
__CONTRACT_DRAINED=0
_contract_drain_on_exit() {
    local rc="$?"
    if (( __CONTRACT_DRAINED == 1 )); then
        return 0
    fi
    if (( rc == 0 )); then
        return 0
    fi
    local count="${#CONTRACT_FAILURES[@]}"
    if (( count == 0 )); then
        return 0
    fi
    {
        echo "Drained ${count} CONTRACT_FAILURES entries that did not reach contract_finish (rc=${rc}):"
        local entry
        for entry in "${CONTRACT_FAILURES[@]+"${CONTRACT_FAILURES[@]}"}"; do
            echo "$entry"
        done
    } >&2
}
# shellcheck disable=SC2317,SC2329  # called via EXIT trap
trap _contract_drain_on_exit EXIT

first_line_number() {
    local file="$1"
    local pattern="$2"
    local grep_stderr grep_out rc=0
    grep_stderr="$(mktemp)"
    # Run grep explicitly (not in a pipeline that masks its exit via the
    # trailing `cut`). Distinguish exit 0 (match), exit 1 (no match), and
    # exit 2+ (error: invalid regex, I/O, etc). Conflating exit 2 with
    # "no match" would produce a misleading "missing pattern" diagnostic
    # when the real cause is an invalid regex passed by the caller.
    grep_out="$(grep -n -m1 -E -- "$pattern" "$file" 2>"$grep_stderr")" || rc=$?
    local stderr_output
    stderr_output="$(cat "$grep_stderr")"
    rm -f "$grep_stderr"
    case "$rc" in
        0) ;;
        1)
            fail "missing pattern '$pattern' in $file"
            ;;
        *)
            local stderr_first_line="${stderr_output%%$'\n'*}"
            fail "grep error while searching for '$pattern' in $file (exit=$rc stderr=${stderr_first_line})"
            ;;
    esac
    local line="${grep_out%%:*}"
    if [[ -z "$line" ]]; then
        fail "grep matched '$pattern' in $file but produced empty line number"
    fi
    printf '%s\n' "$line"
}

contract_init "hook preflight contracts"

contract_assert_file_exists "$PRE_COMMIT" "pre-commit hook must exist"
contract_assert_file_exists "$PRE_PUSH" "pre-push hook must exist"
contract_assert_file_exists "$CATEGORY_SCRIPT" "hook-change-categories script must exist"

assert_pattern_in_file 'classify_hook_files\(\)' "hook category classifier function missing" "$CATEGORY_SCRIPT"
assert_pattern_in_file '\.github/workflows/\*\|\.github/dependabot\.yml\|\.yamllint' "workflow category patterns missing" "$CATEGORY_SCRIPT"
assert_pattern_in_file '\.llm/\*\|scripts/lint-llm-instructions\.ps1' "LLM category patterns missing" "$CATEGORY_SCRIPT"
assert_pattern_in_file 'scripts/\*\.sh\|\.devcontainer/\*\|scripts/dev\.ps1\|scripts/dev\.ps1\.test\.ps1\|web/vite\.config\.ts\|\.githooks/pre-commit' "dev reliability category patterns missing" "$CATEGORY_SCRIPT"

assert_pattern_in_file 'source "[$]REPO_ROOT/scripts/hook-change-categories\.sh"' "pre-commit must source shared hook category classifier" "$PRE_COMMIT"
assert_pattern_in_file 'source "[$]REPO_ROOT/scripts/hook-change-categories\.sh"' "pre-push must source shared hook category classifier" "$PRE_PUSH"
assert_pattern_in_file 'diff --cached --name-only -z --diff-filter=ACMD' "pre-commit must inspect staged deletions so deletion-only commits do not bypass hooks" "$PRE_COMMIT"
assert_pattern_in_file 'staged_existing_files=\(\)' "pre-commit must separate existing staged files before file-format/lint commands" "$PRE_COMMIT"

assert_pattern_in_file 'Step 0: Preflighting dev startup reliability dependencies' "pre-commit missing Step 0 dev reliability preflight" "$PRE_COMMIT"
assert_pattern_in_file 'Step 0b: Preflighting LLM lint dependencies' "pre-commit missing Step 0b LLM preflight" "$PRE_COMMIT"
assert_pattern_in_file 'Step 0c: Preflighting workflow lint dependencies' "pre-commit missing Step 0c workflow preflight" "$PRE_COMMIT"
assert_pattern_in_file 'Step 3e: Checking API logger usage' "pre-commit missing Step 3e API logger guard" "$PRE_COMMIT"
assert_pattern_in_file 'bash scripts/api-logger-usage\.test\.sh' "pre-commit Step 3e must run scripts/api-logger-usage.test.sh" "$PRE_COMMIT"
assert_pattern_in_file 'make check-workflow-lint-deps' "pre-commit must run workflow preflight dependency check" "$PRE_COMMIT"
assert_pattern_in_file 'bash scripts/lint-shell-files\.sh' "pre-commit must lint staged shell files via shared shell lint helper" "$PRE_COMMIT"
assert_pattern_in_file 'make dev-reliability-after-preflight' "pre-commit Step 10 must use post-preflight dev reliability target" "$PRE_COMMIT"
assert_absent_pattern_in_file 'make dev-reliability([[:space:]]|$)' "pre-commit must not call make dev-reliability directly after introducing post-preflight target" "$PRE_COMMIT"

assert_pattern_in_file 'Analyzing push diff to scope checks' "pre-push must analyze push diff before scoped checks" "$PRE_PUSH"
assert_pattern_in_file "npm run check:agent-workflow" "pre-push must remind users to run agent-workflow checks for sensitive changes" "$PRE_PUSH"
assert_absent_pattern_in_file 'make test-backend-after-preflight' "pre-push must not run backend tests directly" "$PRE_PUSH"
assert_absent_pattern_in_file 'make lint-backend-after-preflight' "pre-push must not run backend lint directly" "$PRE_PUSH"
assert_absent_pattern_in_file 'make check-backend-test-deps' "pre-push must not run backend dependency preflight directly" "$PRE_PUSH"
assert_absent_pattern_in_file 'make check-backend-lint-deps' "pre-push must not run backend lint dependency preflight directly" "$PRE_PUSH"
assert_absent_pattern_in_file 'make check-workflow-lint-deps' "pre-push must not run workflow dependency preflight directly" "$PRE_PUSH"
assert_absent_pattern_in_file 'make lint-workflows' "pre-push must not run workflow lint directly" "$PRE_PUSH"
assert_absent_pattern_in_file 'make lint-llm-instructions' "pre-push must not run LLM lint directly" "$PRE_PUSH"
assert_absent_pattern_in_file 'make lint-skill-sizes' "pre-push must not run skill-size lint directly" "$PRE_PUSH"
assert_absent_pattern_in_file 'make dev-reliability-after-preflight' "pre-push must not run dev reliability checks directly" "$PRE_PUSH"
assert_absent_pattern_in_file 'make dev-reliability([[:space:]]|$)' "pre-push must not call make dev-reliability directly" "$PRE_PUSH"
assert_pattern_in_file 'cmd/\*' "pre-push backend-sensitive matcher must include cmd/* paths" "$PRE_PUSH"
assert_pattern_in_file 'internal/\*' "pre-push backend-sensitive matcher must include internal/* paths" "$PRE_PUSH"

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

# Surface any declarative contract failures before running ordering checks
# that depend on those patterns existing; first_line_number would otherwise
# abort with a misleading "missing pattern" message.
if (( ${#CONTRACT_FAILURES[@]} > 0 )); then
    __CONTRACT_DRAINED=1
    contract_finish
fi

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

assert_pattern_in_file '^dev-reliability-after-preflight:' "Makefile must define dev-reliability-after-preflight target" "Makefile"
assert_pattern_in_file '^dev-reliability-after-preflight:[[:space:]]*SKIP_DEV_RELIABILITY_DEPS=1' "dev-reliability-after-preflight target must pin SKIP_DEV_RELIABILITY_DEPS=1" "Makefile"
assert_pattern_in_file '^check-agent-contracts-early:' "Makefile must define check-agent-contracts-early target" "Makefile"
assert_pattern_in_file '^check-agent-shell-guardrails-early:' "Makefile must define check-agent-shell-guardrails-early target" "Makefile"
assert_pattern_in_file '^check-agent-workflow-preflights:.*check-agent-contracts-early' "check-agent-workflow-preflights must include check-agent-contracts-early" "Makefile"
assert_pattern_in_file '^check-agent-workflow-preflights:.*check-agent-shell-guardrails-early' "check-agent-workflow-preflights must include check-agent-shell-guardrails-early" "Makefile"
assert_pattern_in_file '^agent-workflow-checks:.*lint-backend-after-preflight' "agent-workflow-checks must include lint-backend-after-preflight" "Makefile"
assert_pattern_in_file '^agent-workflow-checks:.*test-backend-after-preflight' "agent-workflow-checks must include test-backend-after-preflight" "Makefile"

skip_output="$(make check-dev-reliability-deps SKIP_DEV_RELIABILITY_DEPS=1 2>&1 || true)"
if [[ "$skip_output" != *"Dev startup reliability dependency preflight skipped (SKIP_DEV_RELIABILITY_DEPS=1)"* ]]; then
    fail "SKIP_DEV_RELIABILITY_DEPS=1 must short-circuit check-dev-reliability-deps"
fi
if [[ "$skip_output" == *"Dev startup reliability dependencies are present"* ]]; then
    fail "SKIP_DEV_RELIABILITY_DEPS=1 must not continue to run dependency checks"
fi

__CONTRACT_DRAINED=1
contract_finish
