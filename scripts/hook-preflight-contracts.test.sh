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

assert_hook_executable_mode() {
    local path="$1"
    local mode_line mode
    if [[ ! -x "$path" ]]; then
        fail "$path must be executable in the working tree"
    fi
    mode_line="$(git ls-files -s -- "$path")"
    mode="${mode_line%% *}"
    if [[ "$mode" != "100755" ]]; then
        fail "$path must be tracked with executable mode 100755, got ${mode:-missing}"
    fi
}

assert_hook_executable_mode "$PRE_COMMIT"
assert_hook_executable_mode "$PRE_PUSH"

assert_pattern_in_file 'classify_hook_files\(\)' "hook category classifier function missing" "$CATEGORY_SCRIPT"
assert_pattern_in_file '\.github/workflows/\*\|\.github/dependabot\.yml\|\.yamllint\|scripts/check-workflows\.sh\|scripts/check-ci-workflow-guards\.mjs\|scripts/check-ci-workflow-guards\.test\.mjs\|scripts/check-live-required-check\.mjs\|scripts/check-live-required-check\.test\.mjs\|Makefile' "workflow category patterns missing" "$CATEGORY_SCRIPT"
assert_pattern_in_file '\.llm/\*\|scripts/lint-llm-instructions\.ps1' "LLM category patterns missing" "$CATEGORY_SCRIPT"
assert_pattern_in_file 'scripts/\*\.sh\|\.devcontainer/\*\|scripts/dev\.ps1\|scripts/dev\.ps1\.test\.ps1\|web/vite\.config\.ts\|\.githooks/pre-commit' "dev reliability category patterns missing" "$CATEGORY_SCRIPT"

assert_pattern_in_file 'source "[$]REPO_ROOT/scripts/hook-change-categories\.sh"' "pre-commit must source shared hook category classifier" "$PRE_COMMIT"
assert_pattern_in_file 'source "[$]REPO_ROOT/scripts/hook-change-categories\.sh"' "pre-push must source shared hook category classifier" "$PRE_PUSH"
assert_pattern_in_file 'diff --cached --name-only -z --diff-filter=ACMD' "pre-commit must inspect staged deletions so deletion-only commits do not bypass hooks" "$PRE_COMMIT"
assert_pattern_in_file 'staged_existing_files=\(\)' "pre-commit must separate existing staged files before file-format/lint commands" "$PRE_COMMIT"

assert_pattern_in_file 'hook_should_run_private_dir_permissions' "pre-commit must gate runtime permission guard by changed paths" "$PRE_COMMIT"
assert_pattern_in_file 'hook_should_run_webhook_auth_order' "pre-commit must gate webhook auth guard by changed paths" "$PRE_COMMIT"
assert_pattern_in_file 'hook_should_run_api_logger_usage' "pre-commit must gate API logger guard by changed paths" "$PRE_COMMIT"
assert_pattern_in_file 'hook_should_run_api_response_write_errors' "pre-commit must gate API write-error guard by changed paths" "$PRE_COMMIT"
assert_pattern_in_file 'Step 3e: API logger usage guard' "pre-commit missing Step 3e API logger guard" "$PRE_COMMIT"
assert_pattern_in_file 'bash scripts/api-logger-usage\.test\.sh' "pre-commit Step 3e must run scripts/api-logger-usage.test.sh" "$PRE_COMMIT"
assert_pattern_in_file '\.github/workflows/\*\.yml\|\.github/workflows/\*\.yaml' "actionlint install contract hook matcher must include both workflow extensions" "$CATEGORY_SCRIPT"
# Step 3i sub-labels: distinct SQLite (3i) and pgx (3i1) guards, and a
# category-name else branch. Pins the corrected shape so a future
# contributor cannot silently regress to the misleading "Step 3i: SQLite"
# double-labeled form that conflated both contracts.
assert_pattern_in_file 'Step 3i: SQLite driver registration contract guard' "pre-commit missing Step 3i SQLite driver registration guard label" "$PRE_COMMIT"
assert_pattern_in_file 'Step 3i1: pgx driver registration contract guard' "pre-commit missing Step 3i1 pgx driver registration guard label" "$PRE_COMMIT"
assert_pattern_in_file 'Step 3i: Database driver registration contract guards not triggered' "pre-commit missing Step 3i not-triggered else-branch label" "$PRE_COMMIT"
assert_pattern_in_file 'bash scripts/lint-shell-files\.sh' "pre-commit must lint staged shell files via shared shell lint helper" "$PRE_COMMIT"
assert_pattern_in_file 'npm exec --workspace web -- eslint "[$]\{frontend_files\[@\]\}"' "pre-commit frontend lint must execute eslint from the root workspace" "$PRE_COMMIT"
assert_pattern_in_file 'Run: npm ci' "pre-commit frontend dependency remediation must use root workspace install" "$PRE_COMMIT"
assert_absent_fixed_string_in_file 'web/node_modules/.bin/eslint' "pre-commit must not require web-local node_modules eslint" "$PRE_COMMIT"
assert_absent_fixed_string_in_file 'npm --prefix web ci' "pre-commit must not suggest web-local npm install" "$PRE_COMMIT"
assert_pattern_in_file 'assert_no_partial_hook_targets' "pre-commit must block partially staged hook targets before worktree validation or mutation" "$PRE_COMMIT"
assert_pattern_in_file 'npx --no-install prettier --write -- "[$]\{prettier_files\[@\]\}"' "pre-commit must batch Prettier once for staged files" "$PRE_COMMIT"
assert_absent_fixed_string_in_file '|| true' "pre-commit must fail closed on formatter/linter failures" "$PRE_COMMIT"
assert_absent_fixed_string_in_file 'make dev-reliability-after-preflight' "pre-commit must not run full dev reliability by default" "$PRE_COMMIT"
assert_absent_pattern_in_file 'make dev-reliability([[:space:]]|$)' "pre-commit must not call make dev-reliability directly after introducing post-preflight target" "$PRE_COMMIT"

assert_pattern_in_file 'hook_collect_pre_push_changed_files' "pre-push must parse stdin ref updates through shared collector" "$PRE_PUSH"
assert_pattern_in_file 'Analyzing push ref updates to scope checks' "pre-push must analyze push ref updates before scoped checks" "$PRE_PUSH"
assert_pattern_in_file 'hook_collect_null_diff_output' "pre-push collector must use a parent-shell helper for diff output collection" "$CATEGORY_SCRIPT"
assert_pattern_in_file 'git diff-tree --root --no-commit-id --name-only -z -r' "pre-push rev-list fallback must include root commit files" "$CATEGORY_SCRIPT"
assert_absent_fixed_string_in_file '|| unknown=true)' "pre-push collector must not set unknown from process-substitution subshells" "$CATEGORY_SCRIPT"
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

pre_commit_step3d_line=$(first_line_number "$PRE_COMMIT" 'Step 3d: Docker compose image pinning guard')
pre_commit_step3e_line=$(first_line_number "$PRE_COMMIT" 'Step 3e: API logger usage guard')
pre_commit_step3f_line=$(first_line_number "$PRE_COMMIT" 'Step 3f: API response write-error guard')
if (( pre_commit_step3d_line >= pre_commit_step3e_line )); then
    fail "pre-commit Step 3e API logger guard must execute after Step 3d"
fi
if (( pre_commit_step3e_line >= pre_commit_step3f_line )); then
    fail "pre-commit Step 3e API logger guard must execute before Step 3f"
fi

assert_pattern_in_file '^dev-reliability-after-preflight:' "Makefile must define dev-reliability-after-preflight target" "Makefile"
assert_pattern_in_file '^dev-reliability-after-preflight:[[:space:]]*SKIP_DEV_RELIABILITY_DEPS=1' "dev-reliability-after-preflight target must pin SKIP_DEV_RELIABILITY_DEPS=1" "Makefile"
assert_pattern_in_file '^check-agent-contracts-early:' "Makefile must define check-agent-contracts-early target" "Makefile"
assert_pattern_in_file '^check-agent-shell-guardrails-early:' "Makefile must define check-agent-shell-guardrails-early target" "Makefile"
assert_pattern_in_file '^check-agent-workflow-preflights:.*check-agent-contracts-early' "check-agent-workflow-preflights must include check-agent-contracts-early" "Makefile"
assert_pattern_in_file '^check-agent-workflow-preflights:.*check-agent-shell-guardrails-early' "check-agent-workflow-preflights must include check-agent-shell-guardrails-early" "Makefile"
assert_pattern_in_file '^agent-workflow-checks:.*lint-backend-after-preflight' "agent-workflow-checks must include lint-backend-after-preflight" "Makefile"
assert_pattern_in_file '^agent-workflow-checks:.*test-backend-after-preflight' "agent-workflow-checks must include test-backend-after-preflight" "Makefile"
assert_pattern_in_file '^agent-workflow-checks:.*test-live-required-check' "agent-workflow-checks must include test-live-required-check" "Makefile"

skip_output="$(make check-dev-reliability-deps SKIP_DEV_RELIABILITY_DEPS=1 2>&1 || true)"
if [[ "$skip_output" != *"Dev startup reliability dependency preflight skipped (SKIP_DEV_RELIABILITY_DEPS=1)"* ]]; then
    fail "SKIP_DEV_RELIABILITY_DEPS=1 must short-circuit check-dev-reliability-deps"
fi
if [[ "$skip_output" == *"Dev startup reliability dependencies are present"* ]]; then
    fail "SKIP_DEV_RELIABILITY_DEPS=1 must not continue to run dependency checks"
fi

write_executable_stub() {
    local path="$1"
    local body="$2"
    mkdir -p "$(dirname "$path")"
    printf '%s\n' "$body" >"$path"
    chmod +x "$path"
}

write_hook_guard_stubs() {
    local repo="$1"
    local guard
    for guard in \
        scripts/private-dir-permissions.test.sh \
        scripts/webhook-auth-order.test.sh \
        scripts/byte-size-units.test.sh \
        scripts/docker-compose.test.sh \
        scripts/api-logger-usage.test.sh \
        scripts/api-response-write-errors.test.sh \
        scripts/go-format-scope.test.sh \
        scripts/error-format-pointer-contract.test.sh \
        scripts/sqlite-driver-registration-contract.test.sh \
        scripts/pgx-driver-registration-contract.test.sh \
        scripts/actionlint-install-contracts.test.sh \
        scripts/lint-shell-files.sh; do
        write_executable_stub "$repo/$guard" '#!/usr/bin/env bash
set -euo pipefail
exit 0'
    done
}

assert_file_absent_or_empty() {
    local path="$1"
    local label="$2"
    if [[ -s "$path" ]]; then
        echo "--- $label ---" >&2
        sed 's/^/    /' "$path" >&2
        echo "--- end ---" >&2
        fail "$label must be empty"
    fi
}

assert_file_equals() {
    local path="$1"
    local expected="$2"
    local label="$3"
    local actual=""
    if [[ -f "$path" ]]; then
        actual="$(cat "$path")"
    fi
    if [[ "$actual" != "$expected" ]]; then
        echo "--- expected $label ---" >&2
        printf '%s\n' "$expected" | sed 's/^/    /' >&2
        echo "--- actual $label ---" >&2
        printf '%s\n' "$actual" | sed 's/^/    /' >&2
        echo "--- end ---" >&2
        fail "$label mismatch"
    fi
}

commit_all_in_fixture() {
    local repo="$1"
    local message="$2"
    (
        cd "$repo"
        git add -A
        GIT_AUTHOR_NAME="Hook Contract" \
            GIT_AUTHOR_EMAIL="hook-contract@example.invalid" \
            GIT_COMMITTER_NAME="Hook Contract" \
            GIT_COMMITTER_EMAIL="hook-contract@example.invalid" \
            git commit --no-verify -m "$message" >/dev/null
    )
}

run_hook_dispatch_fixture() {
    local tmpdir
    tmpdir="$(mktemp -d)"
    local fixture="$tmpdir/repo"
    mkdir -p "$fixture/.githooks" "$fixture/scripts" "$fixture/bin" "$fixture/web/src"
    trap 'rm -rf "$tmpdir"' RETURN

    cp "$PRE_COMMIT" "$fixture/.githooks/pre-commit"
    cp "$PRE_PUSH" "$fixture/.githooks/pre-push"
    cp "$CATEGORY_SCRIPT" "$fixture/scripts/hook-change-categories.sh"

    write_hook_guard_stubs "$fixture"

    # shellcheck disable=SC2016 # Generated stub must preserve HOOK_MAKE_LOG for runtime expansion.
    write_executable_stub "$fixture/bin/make" '#!/usr/bin/env bash
set -euo pipefail
printf "%s\n" "$*" >>"${HOOK_MAKE_LOG:?HOOK_MAKE_LOG is required}"
exit 0'
    # shellcheck disable=SC2016 # Generated stub must preserve HOOK_NPX_LOG for runtime expansion.
    write_executable_stub "$fixture/bin/npx" '#!/usr/bin/env bash
set -euo pipefail
printf "%s\n" "$*" >>"${HOOK_NPX_LOG:?HOOK_NPX_LOG is required}"
exit 0'
    write_executable_stub "$fixture/bin/shellcheck" '#!/usr/bin/env bash
set -euo pipefail
exit 0'

    (
        set -euo pipefail
        cd "$fixture"
        git init --initial-branch=main >/dev/null 2>&1
        printf '# Fixture\n' >README.md
        commit_all_in_fixture "$fixture" "initial"

        local make_log="$tmpdir/make.log"
        local npx_log="$tmpdir/npx.log"
        : >"$make_log"
        : >"$npx_log"
        printf '\nREADME only\n' >>README.md
        git add README.md
        local pre_commit_readme_output="$tmpdir/hook-pre-commit-readme.out"
        if ! PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-commit >"$pre_commit_readme_output" 2>&1; then
            sed 's/^/    /' "$pre_commit_readme_output" >&2
            fail "pre-commit dispatch fixture must pass for README-only changes"
        fi
        assert_file_absent_or_empty "$make_log" "pre-commit README-only make dispatch"
        assert_file_equals "$npx_log" "--no-install prettier --write -- README.md" "pre-commit README-only npx dispatch"
        commit_all_in_fixture "$fixture" "readme"

        : >"$make_log"
        : >"$npx_log"
        printf '\nstaged formatter change\n' >>README.md
        git add README.md
        printf '\nunstaged formatter change\n' >>README.md
        local pre_commit_partial_output="$tmpdir/hook-pre-commit-partial.out"
        if PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-commit >"$pre_commit_partial_output" 2>&1; then
            fail "pre-commit must block partially staged formatter targets"
        fi
        if ! grep -Fq "Hook target has unstaged changes: README.md" "$pre_commit_partial_output"; then
            sed 's/^/    /' "$pre_commit_partial_output" >&2
            fail "pre-commit partial-staging failure must name the formatter target"
        fi
        assert_file_absent_or_empty "$npx_log" "pre-commit partial-staging npx dispatch"
        git reset --hard HEAD >/dev/null

        : >"$make_log"
        : >"$npx_log"
        mkdir -p scripts
        printf '#!/usr/bin/env bash\nprintf "fixture\\n"\n' >scripts/example.sh
        git add scripts/example.sh
        local pre_commit_script_output="$tmpdir/hook-pre-commit-script.out"
        if ! PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-commit >"$pre_commit_script_output" 2>&1; then
            sed 's/^/    /' "$pre_commit_script_output" >&2
            fail "pre-commit dispatch fixture must pass for scripts/*.sh changes"
        fi
        assert_file_absent_or_empty "$make_log" "pre-commit scripts/*.sh make dispatch"
        assert_file_absent_or_empty "$npx_log" "pre-commit scripts/*.sh npx dispatch"
        commit_all_in_fixture "$fixture" "script"

        : >"$make_log"
        : >"$npx_log"
        printf '\nstaged shell change\n' >>scripts/example.sh
        git add scripts/example.sh
        printf '\nunstaged shell change\n' >>scripts/example.sh
        local pre_commit_partial_shell_output="$tmpdir/hook-pre-commit-partial-shell.out"
        if PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-commit >"$pre_commit_partial_shell_output" 2>&1; then
            fail "pre-commit must block partially staged lint/guardrail targets"
        fi
        if ! grep -Fq "Hook target has unstaged changes: scripts/example.sh" "$pre_commit_partial_shell_output"; then
            sed 's/^/    /' "$pre_commit_partial_shell_output" >&2
            fail "pre-commit partial-staging failure must name the lint/guardrail target"
        fi
        assert_file_absent_or_empty "$make_log" "pre-commit partial shell make dispatch"
        assert_file_absent_or_empty "$npx_log" "pre-commit partial shell npx dispatch"
        git reset --hard HEAD >/dev/null

        : >"$make_log"
        : >"$npx_log"
        printf '\npre-push readme\n' >>README.md
        local readme_remote_sha
        readme_remote_sha="$(git rev-parse HEAD)"
        commit_all_in_fixture "$fixture" "pre-push readme"
        local readme_local_sha
        readme_local_sha="$(git rev-parse HEAD)"
        local pre_push_readme_output="$tmpdir/hook-pre-push-readme.out"
        if ! {
            printf 'refs/heads/delete 0000000000000000000000000000000000000000 refs/heads/delete %s\n' "$readme_remote_sha"
            printf 'refs/heads/main %s refs/heads/main %s\n' "$readme_local_sha" "$readme_remote_sha"
        } | PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-push >"$pre_push_readme_output" 2>&1; then
            sed 's/^/    /' "$pre_push_readme_output" >&2
            fail "pre-push dispatch fixture must pass for README-only changes"
        fi
        assert_file_absent_or_empty "$make_log" "pre-push README-only make dispatch"

        : >"$make_log"
        : >"$npx_log"
        printf 'export function Widget() { return null; }\n' >web/src/Widget.tsx
        local frontend_remote_sha
        frontend_remote_sha="$(git rev-parse HEAD)"
        commit_all_in_fixture "$fixture" "frontend"
        local frontend_local_sha
        frontend_local_sha="$(git rev-parse HEAD)"
        local pre_push_frontend_output="$tmpdir/hook-pre-push-frontend.out"
        if ! printf 'refs/heads/main %s refs/heads/main %s\n' "$frontend_local_sha" "$frontend_remote_sha" | PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-push >"$pre_push_frontend_output" 2>&1; then
            sed 's/^/    /' "$pre_push_frontend_output" >&2
            fail "pre-push dispatch fixture must pass for web/src TSX changes"
        fi
        assert_file_equals "$make_log" "lint-path-inputs" "pre-push web/src TSX make dispatch"

        : >"$make_log"
        : >"$npx_log"
        git switch -c feature/new-branch >/dev/null 2>&1
        printf 'export function OtherWidget() { return null; }\n' >web/src/OtherWidget.tsx
        commit_all_in_fixture "$fixture" "frontend new branch"
        local new_branch_sha
        new_branch_sha="$(git rev-parse HEAD)"
        local pre_push_new_branch_output="$tmpdir/hook-pre-push-new-branch.out"
        if ! {
            printf 'refs/heads/delete 0000000000000000000000000000000000000000 refs/heads/delete %s\n' "$frontend_local_sha"
            printf 'refs/heads/feature/new-branch %s refs/heads/feature/new-branch 0000000000000000000000000000000000000000\n' "$new_branch_sha"
        } | PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-push >"$pre_push_new_branch_output" 2>&1; then
            sed 's/^/    /' "$pre_push_new_branch_output" >&2
            fail "pre-push dispatch fixture must pass for new branches and delete refs"
        fi
        assert_file_equals "$make_log" "lint-path-inputs" "pre-push new branch make dispatch"

        : >"$make_log"
        : >"$npx_log"
        local orphan_repo="$tmpdir/orphan"
        mkdir -p "$orphan_repo/.githooks" "$orphan_repo/scripts" "$orphan_repo/bin" "$orphan_repo/web/src"
        cp "$PRE_PUSH" "$orphan_repo/.githooks/pre-push"
        cp "$CATEGORY_SCRIPT" "$orphan_repo/scripts/hook-change-categories.sh"
        cp "$fixture/bin/make" "$orphan_repo/bin/make"
        chmod +x "$orphan_repo/.githooks/pre-push" "$orphan_repo/bin/make"
        (
            cd "$orphan_repo"
            git init --initial-branch=main >/dev/null 2>&1
            printf 'export function RootWidget() { return null; }\n' >web/src/RootWidget.tsx
            commit_all_in_fixture "$orphan_repo" "root frontend"
            local root_sha
            root_sha="$(git rev-parse HEAD)"
            local pre_push_root_output="$tmpdir/hook-pre-push-root.out"
            if ! printf 'refs/heads/main %s refs/heads/main 0000000000000000000000000000000000000000\n' "$root_sha" | PATH="$orphan_repo/bin:$PATH" HOOK_MAKE_LOG="$make_log" .githooks/pre-push >"$pre_push_root_output" 2>&1; then
                sed 's/^/    /' "$pre_push_root_output" >&2
                fail "pre-push dispatch fixture must include root commit files for first pushes"
            fi
        )
        assert_file_equals "$make_log" "lint-path-inputs" "pre-push root commit make dispatch"

        : >"$make_log"
        : >"$npx_log"
        local pre_push_unknown_output="$tmpdir/hook-pre-push-unknown.out"
        if ! printf 'refs/heads/main badbadbadbadbadbadbadbadbadbadbadbadbadb refs/heads/main 0000000000000000000000000000000000000000\n' | PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-push >"$pre_push_unknown_output" 2>&1; then
            sed 's/^/    /' "$pre_push_unknown_output" >&2
            fail "pre-push dispatch fixture must pass while failing closed for unknown push scope"
        fi
        assert_file_equals "$make_log" $'lint-path-inputs\nlint-source-coverage\nlint-settings-registry-mirror\nlint-runtime-gid-shared' "pre-push unknown-scope make dispatch"
    )
}

run_hook_dispatch_fixture

__CONTRACT_DRAINED=1
contract_finish
