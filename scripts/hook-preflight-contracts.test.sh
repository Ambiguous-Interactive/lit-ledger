#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly PRE_COMMIT=".githooks/pre-commit"
readonly PRE_PUSH=".githooks/pre-push"
readonly CATEGORY_SCRIPT="scripts/hook-change-categories.sh"
readonly HOOK_FAST_BUDGET_MS=1000
readonly HOOK_BULK_EXEC_BIT_REPAIR_BUDGET_MS=2000

# fail() is retained for the stateful fixtures (ordering checks that depend
# on prior patterns already matching, Makefile SKIP short-circuit check) where
# abort-on-first-fail is still the correct behavior.
fail() {
    echo "FAIL: $1" >&2
    exit 1
}

now_ns() {
    if [[ -n "${EPOCHREALTIME:-}" ]]; then
        local seconds="${EPOCHREALTIME%.*}"
        local micros="${EPOCHREALTIME#*.}000000"
        micros="${micros:0:6}"
        printf '%s%s000\n' "$seconds" "$micros"
        return 0
    fi
    if ! command -v node >/dev/null 2>&1; then
        fail "node must be available for hook-fast runtime budget measurement"
    fi
    node -e 'process.stdout.write(process.hrtime.bigint().toString())'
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
    if ! contract_assign_temp_file \
        grep_stderr \
        "first_line_number grep stderr temp file must be creatable" \
        "$file" \
        "tempfile"; then
        contract_finish
    fi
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
assert_pattern_in_file '\.github/workflows/\*\|\.github/dependabot\.yml\|\.yamllint\|scripts/check-workflows\.sh\|scripts/check-workflow-lint-deps\.sh\|scripts/check-workflow-lint-deps\.ps1\|scripts/check-ci-workflow-guards\.mjs\|scripts/check-ci-workflow-guards\.test\.mjs\|scripts/check-live-required-check\.mjs\|scripts/check-live-required-check\.test\.mjs\|Makefile' "workflow category patterns missing" "$CATEGORY_SCRIPT"
assert_pattern_in_file '\.llm/\*\|scripts/lint-llm-instructions\.ps1' "LLM category patterns missing" "$CATEGORY_SCRIPT"
assert_pattern_in_file 'scripts/\*\.sh\|\.devcontainer/\*\|scripts/dev\.ps1\|scripts/dev\.ps1\.test\.ps1\|web/vite\.config\.ts\|\.githooks/pre-commit' "dev reliability category patterns missing" "$CATEGORY_SCRIPT"

assert_pattern_in_file 'source "[$]REPO_ROOT/scripts/hook-change-categories\.sh"' "pre-commit must source shared hook category classifier" "$PRE_COMMIT"
assert_pattern_in_file 'source "[$]REPO_ROOT/scripts/hook-change-categories\.sh"' "pre-push must source shared hook category classifier" "$PRE_PUSH"
assert_pattern_in_file 'diff --cached --name-only -z --diff-filter=ACMRD' "pre-commit must inspect staged renames/deletions so metadata-only commits do not bypass hooks" "$PRE_COMMIT"
assert_pattern_in_file 'staged_existing_files=\(\)' "pre-commit must separate existing staged files before file-format/lint commands" "$PRE_COMMIT"
assert_pattern_in_file 'Step 0: Staged shebang executable-bit guard' "pre-commit must label the staged exec-bit guard" "$PRE_COMMIT"
assert_pattern_in_file 'bash scripts/exec-bit-contracts\.test\.sh --staged --fix' "pre-commit must run the fast staged exec-bit repair guard" "$PRE_COMMIT"

assert_pattern_in_file '\.github/workflows/\*\.yml\|\.github/workflows/\*\.yaml' "actionlint install contract hook matcher must include both workflow extensions" "$CATEGORY_SCRIPT"
assert_pattern_in_file 'Step 3: Source guardrails deferred to preflight' "pre-commit must defer source guardrails to explicit preflights" "$PRE_COMMIT"
assert_absent_pattern_in_file 'hook_run_parallel_guards' "pre-commit must not run source guardrail scripts in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'scripts/private-dir-permissions\.test\.sh' "pre-commit must not run private-dir guard in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'scripts/byte-size-units\.test\.sh' "pre-commit must not run byte-size guard in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'scripts/sqlite-driver-registration-contract\.test\.sh' "pre-commit must not run sqlite driver guard in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'scripts/pgx-driver-registration-contract\.test\.sh' "pre-commit must not run pgx driver guard in the fast default hook" "$PRE_COMMIT"
assert_pattern_in_file 'git -C "[$]REPO_ROOT" diff --quiet -- ":\(literal\)[$]f"' "pre-commit must use literal pathspecs for partial-staging checks" "$PRE_COMMIT"
assert_pattern_in_file 'run_shell_syntax_check\(\)' "pre-commit must route shell syntax checks through a per-file helper" "$PRE_COMMIT"
assert_pattern_in_file 'bash -n -- "[$]REPO_ROOT/[$]f"' "pre-commit must run shell syntax checks with -- and absolute paths" "$PRE_COMMIT"
assert_absent_pattern_in_file 'bash scripts/lint-shell-files\.sh' "pre-commit must not run full ShellCheck in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'npm exec --workspace web -- eslint' "pre-commit must not run type-aware frontend ESLint in the fast default hook" "$PRE_COMMIT"
assert_absent_fixed_string_in_file 'web/node_modules/.bin/eslint' "pre-commit must not require web-local node_modules eslint" "$PRE_COMMIT"
assert_absent_fixed_string_in_file 'npm --prefix web ci' "pre-commit must not suggest web-local npm install" "$PRE_COMMIT"
assert_pattern_in_file 'assert_no_partial_hook_targets' "pre-commit must block partially staged hook targets before worktree validation or mutation" "$PRE_COMMIT"
assert_pattern_in_file 'Prettier formatting deferred to preflight' "pre-commit must defer Prettier to explicit preflights" "$PRE_COMMIT"
assert_absent_pattern_in_file 'prettier\.cjs --write' "pre-commit must not run Prettier in the fast default hook" "$PRE_COMMIT"
# Step 4b: Postgres contract-step mirror checks are full-gate work, not
# default-hook Go compiler work. The fast hook may detect the trigger and
# print explicit full-gate guidance, but it must not run the Go generator.
assert_pattern_in_file 'hook_should_run_postgres_contract_step' "pre-commit must compute the Postgres contract-step guidance trigger via the shared classifier" "$PRE_COMMIT"
assert_pattern_in_file 'Step 4b: Postgres contract step mirror check deferred to full gates' "pre-commit must label deferred Postgres contract-step mirror guidance" "$PRE_COMMIT"
assert_pattern_in_file 'Step 4b: Postgres contract step mirror guidance not triggered' "pre-commit must label disabled Postgres contract-step mirror guidance" "$PRE_COMMIT"
assert_absent_pattern_in_file 'go run \./cmd/generate-postgres-contract-step' "pre-commit must not run the Postgres contract-step Go generator" "$PRE_COMMIT"
assert_absent_pattern_in_file 'git -C "[$]REPO_ROOT" add -- \.github/workflows/ci\.yml' "pre-commit must not re-stage ci.yml through hook-time generator work" "$PRE_COMMIT"
assert_pattern_in_file 'hook_should_run_postgres_contract_step\(\)' "shared classifier must define the Postgres contract-step trigger predicate" "$CATEGORY_SCRIPT"
assert_pattern_in_file 'internal/db/\*_test\.go' "Postgres contract-step trigger must fire for internal/db test changes" "$CATEGORY_SCRIPT"
assert_absent_fixed_string_in_file '|| true' "pre-commit must fail closed on formatter/linter failures" "$PRE_COMMIT"
assert_absent_fixed_string_in_file 'make dev-reliability-after-preflight' "pre-commit must not run full dev reliability by default" "$PRE_COMMIT"
assert_absent_pattern_in_file 'make dev-reliability([[:space:]]|$)' "pre-commit must not call make dev-reliability directly after introducing post-preflight target" "$PRE_COMMIT"
assert_absent_pattern_in_file 'go vet([[:space:]]|$)' "pre-commit must not run go vet in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'go test([[:space:]]|$)' "pre-commit must not run Go tests in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'go list[[:space:]].*\./\.\.\.' "pre-commit must not run broad go list ./... in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'make lint-llm-instructions' "pre-commit must not run full LLM lint in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'make lint-workflows' "pre-commit must not run full workflow lint in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'make lint-skill-sizes' "pre-commit must not run full skill-size lint in the fast default hook" "$PRE_COMMIT"
assert_pattern_in_file 'run_staged_skill_size_check' "pre-commit must use a fast staged-blob skill size check" "$PRE_COMMIT"
assert_absent_pattern_in_file 'scripts/workflow-contracts\.test\.sh' "pre-commit must not run workflow contracts in the fast default hook" "$PRE_COMMIT"
assert_absent_pattern_in_file 'scripts/webhook-auth-order\.test\.sh' "pre-commit must not run Go-test-backed webhook behavior contracts" "$PRE_COMMIT"
assert_absent_pattern_in_file 'scripts/api-logger-usage\.test\.sh' "pre-commit must not run Go-test-backed API logger contracts" "$PRE_COMMIT"
assert_absent_pattern_in_file 'scripts/error-format-pointer-contract\.test\.sh' "pre-commit must not run Go-test-backed pointer-format contracts" "$PRE_COMMIT"

assert_hook_fast_warm_budget() {
    local hook_path="$1"
    local path_root="$2"
    local output_path="$3"
    local start_ns end_ns elapsed_ms

    if ! PATH="$path_root/bin:$PATH" "$hook_path" >"$output_path" 2>&1; then
        sed 's/^/    /' "$output_path" >&2
        fail "pre-commit warm-up run must pass before runtime budget measurement"
    fi

    start_ns="$(now_ns)"
    if ! PATH="$path_root/bin:$PATH" "$hook_path" >"$output_path" 2>&1; then
        sed 's/^/    /' "$output_path" >&2
        fail "pre-commit measured warm run must pass"
    fi
    end_ns="$(now_ns)"
    elapsed_ms=$(((end_ns - start_ns) / 1000000))

    if (( elapsed_ms > HOOK_FAST_BUDGET_MS )); then
        sed 's/^/    /' "$output_path" >&2
        fail "pre-commit hook-fast warm run exceeded ${HOOK_FAST_BUDGET_MS}ms budget (${elapsed_ms}ms)"
    fi
}

assert_hook_fast_repair_budget() {
    local hook_path="$1"
    local path_root="$2"
    local output_path="$3"
    local start_ns end_ns elapsed_ms budget_ms label
    budget_ms="${4:-$HOOK_FAST_BUDGET_MS}"
    label="${5:-pre-commit repair-path run}"

    start_ns="$(now_ns)"
    if ! PATH="$path_root/bin:$PATH" "$hook_path" >"$output_path" 2>&1; then
        sed 's/^/    /' "$output_path" >&2
        fail "pre-commit repair-path measured run must pass"
    fi
    end_ns="$(now_ns)"
    elapsed_ms=$(((end_ns - start_ns) / 1000000))

    if (( elapsed_ms > budget_ms )); then
        sed 's/^/    /' "$output_path" >&2
        fail "$label exceeded ${budget_ms}ms budget (${elapsed_ms}ms)"
    fi
}

assert_hook_fast_file_has_no_expensive_commands() {
    local hook_fast_file="$1"

    contract_assert_file_exists "$hook_fast_file" "hook-fast reachable file must exist: $hook_fast_file"
    assert_absent_pattern_in_file 'go[[:space:]]+run([[:space:]]|$)' \
        "hook-fast reachable file $hook_fast_file must not run Go generators or programs" "$hook_fast_file"
    assert_absent_pattern_in_file 'go(\.exe)?[[:space:]]+run([[:space:]]|$)' \
        "hook-fast reachable file $hook_fast_file must not run Go generators or programs through PowerShell-compatible command forms" "$hook_fast_file"
    assert_absent_pattern_in_file 'go[[:space:]]+test([[:space:]]|$)' \
        "hook-fast reachable file $hook_fast_file must not run Go tests" "$hook_fast_file"
    assert_absent_pattern_in_file 'go(\.exe)?[[:space:]]+test([[:space:]]|$)' \
        "hook-fast reachable file $hook_fast_file must not run Go tests through PowerShell-compatible command forms" "$hook_fast_file"
    assert_absent_pattern_in_file 'go[[:space:]]+vet([[:space:]]|$)' \
        "hook-fast reachable file $hook_fast_file must not run Go vet" "$hook_fast_file"
    assert_absent_pattern_in_file 'go(\.exe)?[[:space:]]+vet([[:space:]]|$)' \
        "hook-fast reachable file $hook_fast_file must not run Go vet through PowerShell-compatible command forms" "$hook_fast_file"
    assert_absent_pattern_in_file 'go[[:space:]]+list[[:space:]].*\./\.\.\.' \
        "hook-fast reachable file $hook_fast_file must not run broad go list ./..." "$hook_fast_file"
    assert_absent_pattern_in_file 'go(\.exe)?[[:space:]]+list[[:space:]].*\./\.\.\.' \
        "hook-fast reachable file $hook_fast_file must not run broad go list ./... through PowerShell-compatible command forms" "$hook_fast_file"
    assert_absent_pattern_in_file 'npm[[:space:]].*eslint|eslint([[:space:]]|$)' \
        "hook-fast reachable file $hook_fast_file must not run ESLint" "$hook_fast_file"
    assert_absent_pattern_in_file 'scripts/workflow-contracts\.test\.sh' \
        "hook-fast reachable file $hook_fast_file must not run workflow contracts" "$hook_fast_file"
    assert_absent_pattern_in_file 'make[[:space:]]+lint-llm-instructions|[$][(]MAKE[)][[:space:]]+lint-llm-instructions' \
        "hook-fast reachable file $hook_fast_file must not run full LLM lint" "$hook_fast_file"
}

hook_fast_reachable_files=(
    "$PRE_COMMIT"
    "$PRE_PUSH"
    "$CATEGORY_SCRIPT"
    scripts/go-mod-version.test.sh
    scripts/lint-shell-files.sh
    scripts/lint-path-inputs.sh
    scripts/lint-runtime-gid-shared.sh
)
for hook_fast_file in "${hook_fast_reachable_files[@]}"; do
    assert_hook_fast_file_has_no_expensive_commands "$hook_fast_file"
done

hook_fast_make_targets=(
    lint-path-inputs
    lint-runtime-gid-shared
)
make_dry_run_file=""
if ! contract_assign_temp_file \
    make_dry_run_file \
    "hook-fast make dry-run temp file must be creatable" \
    "Makefile" \
    "tempfile"; then
    contract_finish
fi
for hook_fast_target in "${hook_fast_make_targets[@]}"; do
    if ! make -n "$hook_fast_target" >"$make_dry_run_file" 2>&1; then
        sed 's/^/    /' "$make_dry_run_file" >&2
        fail "make -n $hook_fast_target must succeed for hook-fast transitive command inspection"
    fi
    assert_absent_pattern_in_file 'go[[:space:]]+run([[:space:]]|$)' \
        "hook-fast make target $hook_fast_target must not run Go generators or programs transitively" "$make_dry_run_file"
    assert_absent_pattern_in_file 'go[[:space:]]+test([[:space:]]|$)' \
        "hook-fast make target $hook_fast_target must not run Go tests transitively" "$make_dry_run_file"
    assert_absent_pattern_in_file 'go[[:space:]]+vet([[:space:]]|$)' \
        "hook-fast make target $hook_fast_target must not run Go vet transitively" "$make_dry_run_file"
    assert_absent_pattern_in_file 'go[[:space:]]+list[[:space:]].*\./\.\.\.' \
        "hook-fast make target $hook_fast_target must not run broad go list ./... transitively" "$make_dry_run_file"
    assert_absent_pattern_in_file 'npm[[:space:]].*eslint|eslint([[:space:]]|$)' \
        "hook-fast make target $hook_fast_target must not run ESLint transitively" "$make_dry_run_file"
    assert_absent_pattern_in_file 'scripts/workflow-contracts\.test\.sh' \
        "hook-fast make target $hook_fast_target must not run workflow contracts transitively" "$make_dry_run_file"
    assert_absent_pattern_in_file 'make[[:space:]]+lint-llm-instructions|[$][(]MAKE[)][[:space:]]+lint-llm-instructions' \
        "hook-fast make target $hook_fast_target must not run full LLM lint transitively" "$make_dry_run_file"
done
rm -f "$make_dry_run_file"

# ASCII marker policy: both hooks must use the [OK]/[FAIL]/-->/[!] markers
# and must NOT contain the OLD multi-byte unicode glyphs. Windows console
# CP1252 silently corrupts the UTF-8 forms; the ASCII forms render
# everywhere. Pairs with scripts/hook-output-encoding-contracts.test.sh
# (which does a byte-class scan); these literal assertions keep the
# pin in the canonical hook-preflight surface so a regression here trips
# both contract tests in lockstep.
for __hook_path in "$PRE_COMMIT" "$PRE_PUSH"; do
    assert_fixed_string_in_file '[OK]' \
        "$__hook_path must use the ASCII [OK] success marker" "$__hook_path"
    assert_fixed_string_in_file '[FAIL]' \
        "$__hook_path must use the ASCII [FAIL] failure marker" "$__hook_path"
    assert_fixed_string_in_file '-->' \
        "$__hook_path must use the ASCII --> info marker" "$__hook_path"
    assert_fixed_string_in_file '[!]' \
        "$__hook_path must use the ASCII [!] warning marker" "$__hook_path"
    assert_absent_fixed_string_in_file $'\xe2\x9c\x93' \
        "$__hook_path must not use the unicode check-mark glyph (was: U+2713)" "$__hook_path"
    assert_absent_fixed_string_in_file $'\xe2\x9c\x97' \
        "$__hook_path must not use the unicode ballot-x glyph (was: U+2717)" "$__hook_path"
    assert_absent_fixed_string_in_file $'\xe2\x86\x92' \
        "$__hook_path must not use the unicode rightwards-arrow glyph (was: U+2192)" "$__hook_path"
    assert_absent_fixed_string_in_file $'\xe2\x9a\xa0' \
        "$__hook_path must not use the unicode warning-sign glyph (was: U+26A0)" "$__hook_path"
done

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
assert_absent_pattern_in_file 'run_make_guard "lint-source-coverage"' "pre-push must not run compiler-backed source coverage lint in the fast default hook" "$PRE_PUSH"
assert_absent_pattern_in_file 'run_make_guard "lint-settings-registry-mirror"' "pre-push must not run Go-generator-backed settings mirror lint in the fast default hook" "$PRE_PUSH"
assert_pattern_in_file 'Media-source coverage guard deferred to full gates' "pre-push must defer source coverage lint with guidance" "$PRE_PUSH"
assert_pattern_in_file 'Settings-registry mirror guard deferred to full gates' "pre-push must defer settings mirror lint with guidance" "$PRE_PUSH"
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
        scripts/exec-bit-contracts.test.sh \
        scripts/sqlite-driver-registration-contract.test.sh \
        scripts/pgx-driver-registration-contract.test.sh \
        scripts/actionlint-install-contracts.test.sh \
        scripts/lint-shell-files.sh; do
        write_executable_stub "$repo/$guard" '#!/usr/bin/env bash
set -euo pipefail
exit 0'
    done
    # The exec-bit guard runs on every commit in pre-commit Step 0. Keep it
    # observable in fixture tests so rename-only commits cannot bypass it.
    # shellcheck disable=SC2016 # Generated stub must preserve HOOK_EXEC_BIT_* for runtime expansion.
    write_executable_stub "$repo/scripts/exec-bit-contracts.test.sh" '#!/usr/bin/env bash
set -euo pipefail
if [[ -n "${HOOK_EXEC_BIT_LOG:-}" ]]; then
    printf "%s\n" "$*" >>"$HOOK_EXEC_BIT_LOG"
fi
if [[ "${HOOK_EXEC_BIT_FAIL:-0}" == "1" ]]; then
    exit 1
fi
exit 0'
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

fixture_output_must_contain() {
    local needle="$1"
    local label="$2"
    local path="$3"
    if ! grep -Fq -- "$needle" "$path"; then
        echo "--- output missing expected text for $label ---" >&2
        sed 's/^/    /' "$path" >&2
        echo "--- end ---" >&2
        fail "$label missing expected text: $needle"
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

run_real_exec_bit_budget_fixture() {
    local tmpdir fixture output_path i attempt start_ns end_ns elapsed_ms
    if ! contract_assign_temp_dir \
        tmpdir \
        "real exec-bit budget fixture temp dir must be creatable" \
        "$PRE_COMMIT" \
        "tempdir"; then
        contract_finish
    fi
    fixture="$tmpdir/repo"
    mkdir -p "$fixture/.githooks" "$fixture/scripts/lib"
    trap 'rm -rf "$tmpdir"' RETURN

    cp "$PRE_COMMIT" "$fixture/.githooks/pre-commit"
    cp "$CATEGORY_SCRIPT" "$fixture/scripts/hook-change-categories.sh"
    cp scripts/exec-bit-contracts.test.sh "$fixture/scripts/exec-bit-contracts.test.sh"
    cp scripts/lib/contract-assertions.sh "$fixture/scripts/lib/contract-assertions.sh"
    chmod +x "$fixture/.githooks/pre-commit"

    (
        set -euo pipefail
        cd "$fixture"
        git init --initial-branch=main >/dev/null 2>&1
        printf '# Fixture\n' >README.md
        commit_all_in_fixture "$fixture" "initial"

        for ((i = 1; i <= 30; i++)); do
            printf '#!/usr/bin/env node\nconsole.log("tool-%s");\n' "$i" >"scripts/tool-$i.mjs"
            git add "scripts/tool-$i.mjs"
            git update-index --chmod=-x -- "scripts/tool-$i.mjs"
        done

        output_path="$tmpdir/hook-real-exec-bit-budget.out"
        for attempt in 1 2; do
            start_ns="$(now_ns)"
            if ! bash scripts/exec-bit-contracts.test.sh --staged --fix >"$output_path" 2>&1; then
                sed 's/^/    /' "$output_path" >&2
                fail "real staged exec-bit guard must pass during budget measurement"
            fi
            end_ns="$(now_ns)"
            elapsed_ms=$(((end_ns - start_ns) / 1000000))

            if (( elapsed_ms <= HOOK_BULK_EXEC_BIT_REPAIR_BUDGET_MS )); then
                break
            fi
            if (( attempt == 2 )); then
                sed 's/^/    /' "$output_path" >&2
                fail "real staged exec-bit bulk repair exceeded ${HOOK_BULK_EXEC_BIT_REPAIR_BUDGET_MS}ms budget after retry (${elapsed_ms}ms)"
            fi

            for ((i = 1; i <= 30; i++)); do
                git update-index --chmod=-x -- "scripts/tool-$i.mjs"
            done
        done

        for ((i = 1; i <= 30; i++)); do
            git update-index --chmod=-x -- "scripts/tool-$i.mjs"
        done
        assert_hook_fast_repair_budget \
            ".githooks/pre-commit" \
            "$fixture" \
            "$output_path" \
            "$HOOK_BULK_EXEC_BIT_REPAIR_BUDGET_MS" \
            "pre-commit bulk repair-path run"

        for ((i = 1; i <= 30; i++)); do
            git update-index --chmod=-x -- "scripts/tool-$i.mjs"
        done
        assert_hook_fast_warm_budget ".githooks/pre-commit" "$fixture" "$output_path"
    )
}

run_hook_dispatch_fixture() {
    local tmpdir
    if ! contract_assign_temp_dir \
        tmpdir \
        "hook dispatch fixture temp dir must be creatable" \
        "$PRE_COMMIT" \
        "tempdir"; then
        contract_finish
    fi
    local fixture="$tmpdir/repo"
    mkdir -p "$fixture/.githooks" "$fixture/scripts" "$fixture/bin" "$fixture/web/src" "$fixture/node_modules/prettier/bin"
    trap 'rm -rf "$tmpdir"' RETURN

    cp "$PRE_COMMIT" "$fixture/.githooks/pre-commit"
    cp "$PRE_PUSH" "$fixture/.githooks/pre-push"
    cp "$CATEGORY_SCRIPT" "$fixture/scripts/hook-change-categories.sh"
    printf 'prettier fixture\n' >"$fixture/node_modules/prettier/bin/prettier.cjs"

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
    write_executable_stub "$fixture/bin/node" '#!/usr/bin/env bash
set -euo pipefail
exit 0'
    write_executable_stub "$fixture/bin/shellcheck" '#!/usr/bin/env bash
set -euo pipefail
exit 0'
    # shellcheck disable=SC2016 # Generated stub must preserve HOOK_GO_FORMAT_LOG for runtime expansion.
    write_executable_stub "$fixture/bin/gofmt" '#!/usr/bin/env bash
set -euo pipefail
printf "gofmt %s\n" "$*" >>"${HOOK_GO_FORMAT_LOG:?HOOK_GO_FORMAT_LOG is required}"
exit 0'
    # shellcheck disable=SC2016 # Generated stub must preserve HOOK_GO_FORMAT_LOG for runtime expansion.
    write_executable_stub "$fixture/bin/goimports" '#!/usr/bin/env bash
set -euo pipefail
printf "goimports %s\n" "$*" >>"${HOOK_GO_FORMAT_LOG:?HOOK_GO_FORMAT_LOG is required}"
exit 0'
    # shellcheck disable=SC2016 # Generated stub must preserve HOOK_NPM_LOG for runtime expansion.
    write_executable_stub "$fixture/bin/npm" '#!/usr/bin/env bash
set -euo pipefail
printf "%s\n" "$*" >>"${HOOK_NPM_LOG:?HOOK_NPM_LOG is required}"
exit 0'
    # Stub `go` so the fixture fails if hook-fast workflow paths invoke Go
    # compiler/generator work. The hook should only print mirror guidance.
    # shellcheck disable=SC2016 # Generated stub must preserve HOOK_GO_LOG/HOOK_GO_WRITE for runtime expansion.
    write_executable_stub "$fixture/bin/go" '#!/usr/bin/env bash
set -euo pipefail
printf "%s\n" "$*" >>"${HOOK_GO_LOG:?HOOK_GO_LOG is required}"
if [[ "$*" == *"generate-postgres-contract-step -write"* && "${HOOK_GO_WRITE:-0}" == "1" ]]; then
    printf "# regenerated\n" >>.github/workflows/ci.yml
fi
exit 0'

    (
        set -euo pipefail
        cd "$fixture"
        git init --initial-branch=main >/dev/null 2>&1
        printf '# Fixture\n' >README.md
        commit_all_in_fixture "$fixture" "initial"

        local make_log="$tmpdir/make.log"
        local npx_log="$tmpdir/npx.log"
        local go_log="$tmpdir/go.log"
        local go_format_log="$tmpdir/go-format.log"
        local npm_log="$tmpdir/npm.log"
        : >"$make_log"
        : >"$npx_log"
        printf '\nREADME only\n' >>README.md
        git add README.md
        local pre_commit_readme_output="$tmpdir/hook-pre-commit-readme.out"
        if ! PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-commit >"$pre_commit_readme_output" 2>&1; then
            sed 's/^/    /' "$pre_commit_readme_output" >&2
            fail "pre-commit dispatch fixture must pass for README-only changes"
        fi
        assert_hook_fast_warm_budget ".githooks/pre-commit" "$fixture" "$tmpdir/hook-pre-commit-readme-warm.out"
        assert_file_absent_or_empty "$make_log" "pre-commit README-only make dispatch"
        assert_file_absent_or_empty "$npx_log" "pre-commit README-only npx dispatch"
        commit_all_in_fixture "$fixture" "readme"

        : >"$make_log"
        : >"$npx_log"
        : >"$go_log"
        : >"$go_format_log"
        mkdir -p internal
        printf 'package internal\n\nfunc Example() {}\n' >internal/example.go
        git add internal/example.go
        local pre_commit_go_output="$tmpdir/hook-pre-commit-go.out"
        if ! PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" HOOK_GO_LOG="$go_log" HOOK_GO_FORMAT_LOG="$go_format_log" .githooks/pre-commit >"$pre_commit_go_output" 2>&1; then
            sed 's/^/    /' "$pre_commit_go_output" >&2
            fail "pre-commit dispatch fixture must pass for Go-file changes"
        fi
        assert_file_absent_or_empty "$go_format_log" "pre-commit Go formatter dispatch"
        fixture_output_must_contain "Go formatting deferred to preflight" "pre-commit Go-file formatting guidance" "$pre_commit_go_output"
        assert_file_absent_or_empty "$go_log" "pre-commit Go-file go command dispatch"
        assert_file_absent_or_empty "$make_log" "pre-commit Go-file make dispatch"
        assert_file_absent_or_empty "$npx_log" "pre-commit Go-file npx dispatch"
        commit_all_in_fixture "$fixture" "go"

        : >"$make_log"
        : >"$npx_log"
        : >"$npm_log"
        printf 'export function FastWidget() { return null; }\n' >web/src/FastWidget.tsx
        git add web/src/FastWidget.tsx
        local pre_commit_frontend_output="$tmpdir/hook-pre-commit-frontend.out"
        if ! PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" HOOK_NPM_LOG="$npm_log" .githooks/pre-commit >"$pre_commit_frontend_output" 2>&1; then
            sed 's/^/    /' "$pre_commit_frontend_output" >&2
            fail "pre-commit dispatch fixture must pass for frontend-file changes"
        fi
        assert_file_absent_or_empty "$npm_log" "pre-commit frontend-file npm dispatch"
        assert_file_absent_or_empty "$make_log" "pre-commit frontend-file make dispatch"
        assert_file_absent_or_empty "$npx_log" "pre-commit frontend-file npx dispatch"
        commit_all_in_fixture "$fixture" "frontend precommit"

        : >"$make_log"
        : >"$npx_log"
        mkdir -p .llm/skills/test-skill
        printf '# Test Skill\n' >.llm/skills/test-skill/SKILL.md
        git add .llm/skills/test-skill/SKILL.md
        local pre_commit_llm_output="$tmpdir/hook-pre-commit-llm.out"
        if ! PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-commit >"$pre_commit_llm_output" 2>&1; then
            sed 's/^/    /' "$pre_commit_llm_output" >&2
            fail "pre-commit dispatch fixture must pass for .llm skill changes"
        fi
        assert_file_absent_or_empty "$make_log" "pre-commit .llm skill make dispatch"
        assert_file_absent_or_empty "$npx_log" "pre-commit .llm skill npx dispatch"
        fixture_output_must_contain "[skill-size] .llm/skills/test-skill/SKILL.md: 1 lines" "pre-commit .llm skill fast size check output" "$pre_commit_llm_output"
        commit_all_in_fixture "$fixture" "llm"

        : >"$make_log"
        : >"$npx_log"
        printf '\nstaged docs change\n' >>README.md
        git add README.md
        printf '\nunstaged docs change\n' >>README.md
        local pre_commit_partial_output="$tmpdir/hook-pre-commit-partial.out"
        if ! PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-commit >"$pre_commit_partial_output" 2>&1; then
            sed 's/^/    /' "$pre_commit_partial_output" >&2
            fail "pre-commit must allow partially staged non-mutated docs targets"
        fi
        fixture_output_must_contain "Prettier formatting deferred to preflight" "pre-commit docs formatting guidance" "$pre_commit_partial_output"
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
        printf '#!/usr/bin/env bash\nprintf "fixture-one\\n"\n' >scripts/one.sh
        printf '#!/usr/bin/env bash\nif\n' >scripts/two.sh
        printf '#!/usr/bin/env bash\nprintf "dash\\n"\n' >-hook.sh
        git add scripts/one.sh scripts/two.sh -- -hook.sh
        local pre_commit_many_shell_output="$tmpdir/hook-pre-commit-many-shell.out"
        if PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-commit >"$pre_commit_many_shell_output" 2>&1; then
            fail "pre-commit must fail when any staged shell file has invalid syntax"
        fi
        printf '#!/usr/bin/env bash\nprintf "fixture-two\\n"\n' >scripts/two.sh
        git add scripts/two.sh
        if ! PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" .githooks/pre-commit >"$pre_commit_many_shell_output" 2>&1; then
            sed 's/^/    /' "$pre_commit_many_shell_output" >&2
            fail "pre-commit must syntax-check multiple shell files and option-like names"
        fi
        assert_file_absent_or_empty "$make_log" "pre-commit many shell make dispatch"
        assert_file_absent_or_empty "$npx_log" "pre-commit many shell npx dispatch"
        commit_all_in_fixture "$fixture" "many shell scripts"

        : >"$make_log"
        : >"$npx_log"
        local exec_bit_log="$tmpdir/exec-bit.log"
        : >"$exec_bit_log"
        mkdir -p scripts/lib
        printf '#!/usr/bin/env bash\nexit 0\n' >scripts/lib/source-only.sh
        git add scripts/lib/source-only.sh
        commit_all_in_fixture "$fixture" "source-only script"
        git mv scripts/lib/source-only.sh scripts/promoted.sh
        local pre_commit_rename_output="$tmpdir/hook-pre-commit-rename.out"
        if PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" HOOK_EXEC_BIT_LOG="$exec_bit_log" HOOK_EXEC_BIT_FAIL=1 .githooks/pre-commit >"$pre_commit_rename_output" 2>&1; then
            fail "pre-commit must run staged exec-bit guard for rename-only commits"
        fi
        assert_file_equals "$exec_bit_log" "--staged --fix" "pre-commit rename-only exec-bit dispatch"
        assert_file_absent_or_empty "$make_log" "pre-commit exec-bit failure make dispatch"
        assert_file_absent_or_empty "$npx_log" "pre-commit exec-bit failure npx dispatch"
        if grep -Fq "No staged files" "$pre_commit_rename_output"; then
            sed 's/^/    /' "$pre_commit_rename_output" >&2
            fail "pre-commit must not treat rename-only commits as empty"
        fi
        git reset --hard HEAD >/dev/null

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

        # ---------------------------------------------------------------
        # Workflow changes stay inside the fast hook budget. They may run the
        # workflow linter, but must not invoke the Go generator or workflow
        # contract suite from the default hook.
        # ---------------------------------------------------------------
        mkdir -p "$fixture/.github/workflows"
        printf 'name: CI\n' >.github/workflows/ci.yml
        commit_all_in_fixture "$fixture" "seed ci.yml"

        : >"$make_log"
        : >"$npx_log"
        : >"$go_log"
        printf '# staged workflow edit\n' >>.github/workflows/ci.yml
        git add .github/workflows/ci.yml
        local pre_commit_mirror_output="$tmpdir/hook-pre-commit-mirror.out"
        if ! PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" HOOK_GO_LOG="$go_log" HOOK_GO_WRITE=1 .githooks/pre-commit >"$pre_commit_mirror_output" 2>&1; then
            sed 's/^/    /' "$pre_commit_mirror_output" >&2
            fail "pre-commit workflow fixture must pass for workflow changes"
        fi
        if [[ -s "$go_log" ]]; then
            sed 's/^/    /' "$go_log" >&2
            fail "pre-commit must not invoke Go for workflow-only changes"
        fi
        assert_file_absent_or_empty "$make_log" "pre-commit workflow-file make dispatch"
        fixture_output_must_contain "Workflow YAML and GitHub Actions lint deferred to preflight" "pre-commit workflow-file lint guidance" "$pre_commit_mirror_output"
        git reset --hard HEAD >/dev/null

        # Partially staged workflow files are allowed because the fast hook no
        # longer mutates or lints workflow contents.
        printf '# pre-existing edit\n' >>.github/workflows/ci.yml
        git add .github/workflows/ci.yml
        printf '# unstaged edit\n' >>.github/workflows/ci.yml
        : >"$go_log"
        local pre_commit_partial_ci_output="$tmpdir/hook-pre-commit-partial-ci.out"
        if ! PATH="$fixture/bin:$PATH" HOOK_MAKE_LOG="$make_log" HOOK_NPX_LOG="$npx_log" HOOK_GO_LOG="$go_log" HOOK_GO_WRITE=1 .githooks/pre-commit >"$pre_commit_partial_ci_output" 2>&1; then
            sed 's/^/    /' "$pre_commit_partial_ci_output" >&2
            fail "pre-commit must allow partially staged non-mutated workflow targets"
        fi
        assert_file_absent_or_empty "$go_log" "pre-commit must not run the generator when ci.yml is partially staged"
        git reset --hard HEAD >/dev/null
        rm -f "$fixture/.github/workflows/ci.yml"
        commit_all_in_fixture "$fixture" "cleanup mirror fixture"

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
        assert_file_equals "$make_log" $'lint-path-inputs\nlint-runtime-gid-shared' "pre-push unknown-scope make dispatch"
        fixture_output_must_contain "Media-source coverage guard deferred to full gates" "pre-push unknown scope should defer source coverage lint" "$pre_push_unknown_output"
        fixture_output_must_contain "Settings-registry mirror guard deferred to full gates" "pre-push unknown scope should defer settings mirror lint" "$pre_push_unknown_output"
    )
}

run_real_exec_bit_budget_fixture
run_hook_dispatch_fixture

__CONTRACT_DRAINED=1
contract_finish
