#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly PREFLIGHT_SCRIPT="scripts/preflight-agent-contracts.sh"
readonly PACKAGE_JSON="package.json"
readonly MAKEFILE="Makefile"

# fail() is retained for the stateful functional fixtures later in this file
# (temp git repo, dispatch-log assertions) where short-circuit aborting is
# the correct behavior — those checks run after the declarative contracts
# have already been surfaced by contract_finish().
fail() {
    echo "FAIL: $1" >&2
    exit 1
}

contract_init "preflight agent contracts"

contract_assert_file_exists "$PREFLIGHT_SCRIPT" "preflight-agent-contracts script must exist"
contract_assert_file_exists "$PACKAGE_JSON" "package.json must exist"
contract_assert_file_exists "$MAKEFILE" "Makefile must exist"

assert_pattern_in_file 'git -C "[$]REPO_ROOT" diff --name-only -z --diff-filter=ACMRD' "preflight agent contracts must inspect unstaged tracked files including deletions" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'git -C "[$]REPO_ROOT" diff --name-only -z --cached --diff-filter=ACMRD' "preflight agent contracts must inspect staged files including deletions" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'git -C "[$]REPO_ROOT" ls-files --others --exclude-standard -z' "preflight agent contracts must inspect untracked files" "$PREFLIGHT_SCRIPT"
assert_absent_pattern_in_file '\bmapfile\b' "preflight agent contracts must avoid mapfile for Bash 3.2 compatibility" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/changelog-contracts\.test\.sh' "preflight agent contracts must be able to run changelog contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/workflow-contracts\.test\.sh' "preflight agent contracts must be able to run workflow contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'make -C "[$]REPO_ROOT" "[$]target"' "preflight agent contracts must run make targets from the repository root" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'lint-workflows' "preflight agent contracts must be able to run workflow YAML/action lint" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_workflow_lint_path\(\)' "preflight agent contracts must keep workflow lint dispatch separate from workflow contract dispatch" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.github/workflows/\*\|\.github/dependabot\.yml\|\.yamllint\|scripts/check-workflows\.sh\|scripts/check-workflow-lint-deps\.sh\|scripts/check-workflow-lint-deps\.ps1\|Makefile' "preflight agent contracts must dispatch workflow lint for workflow lint inputs" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/check-ci-workflow-guards\.mjs\|scripts/check-ci-workflow-guards\.test\.mjs\|scripts/check-live-required-check\.mjs\|scripts/check-live-required-check\.test\.mjs' "preflight agent contracts must dispatch workflow contracts for CI workflow semantic guard changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/release-contracts\.test\.sh' "preflight agent contracts must be able to run release contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.github/workflows/release\.yml\|\.goreleaser\.yml\|docker/Dockerfile\|scripts/release-contracts\.test\.sh' "preflight agent contracts must dispatch release contracts for release build path changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/hook-preflight-contracts\.test\.sh' "preflight agent contracts must be able to run hook preflight contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/exec-bit-contracts\.test\.sh.*Makefile|Makefile.*scripts/exec-bit-contracts\.test\.sh' "preflight agent contracts must dispatch hook preflight contracts for exec-bit hook-step changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/dependabot-contracts\.test\.sh' "preflight agent contracts must be able to run dependabot contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/devcontainer-contracts\.test\.sh' "preflight agent contracts must be able to run devcontainer contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/docker-workspace-manifests\.test\.sh' "preflight agent contracts must be able to run Docker workspace manifest contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_db_portability_policy_path\(\)' "preflight agent contracts must define the DB portability policy dispatcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_db_portability_policy_self_test_path\(\)' "preflight agent contracts must define the DB portability policy self-test dispatcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'check-db-portability-policy' "preflight agent contracts must be able to run the DB portability policy Make target" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'test-db-portability-policy' "preflight agent contracts must be able to run the DB portability policy self-test Make target" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/contract-assertions-lib\.test\.sh' "preflight agent contracts must be able to run the contract-assertions lib self-test" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/shell-lint-contracts\.test\.sh' "preflight agent contracts must be able to run shell lint contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/dev-deps-otel-required\.test\.sh' "preflight agent contracts must be able to run the dev-deps OTEL wrapper test" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/npmrc-workspace-contracts\.test\.sh' "preflight agent contracts must be able to run npmrc workspace contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.npmrc\|\*/\.npmrc' "preflight agent contracts must dispatch npmrc workspace contracts for npmrc changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/workspace-dep-spec-contracts\.test\.sh' "preflight agent contracts must be able to run workspace dep spec contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_workspace_dep_spec_contract_path\(\)' "preflight agent contracts must define the workspace dep spec dispatcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/clean-node-modules-behavior\.test\.sh' "preflight agent contracts must reference the clean-node-modules behavioral smoke in the recovery-script dispatch matcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/dev-launcher-workspace-resolution-contracts\.test\.sh' "preflight agent contracts must be able to run dev launcher workspace resolution contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_dev_launcher_workspace_resolution_contract_path\(\)' "preflight agent contracts must define the dev-launcher workspace resolution dispatcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/dev\.sh\|scripts/dev\.ps1\|scripts/dev-launcher-workspace-resolution-contracts\.test\.sh' "preflight agent contracts must dispatch dev-launcher workspace resolution contracts for launcher/test changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.llm/skills/dev-launcher-contracts\.md\|\.llm/skills/quick-launch-dev-troubleshooting\.md' "preflight agent contracts must dispatch dev-launcher workspace resolution contracts for skill doc changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/ruleset-contracts\.test\.sh' "preflight agent contracts must be able to run ruleset contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/ruleset-status-checks\.test\.sh' "preflight agent contracts must be able to run ruleset parser tests" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/apply-rulesets\.test\.sh' "preflight agent contracts must be able to run apply-rulesets tests" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/editor-safety-contracts\.test\.sh' "preflight agent contracts must be able to run editor safety contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_editor_safety_contract_path\(\)' "preflight agent contracts must define the editor safety dispatcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.gitignore\|\.vscode/\*\|\.claude/\*\.json\|\.cursor/\*\|\.continue/\*\|\.windsurf/\*\|\.zed/\*' "preflight agent contracts must dispatch editor safety contracts for editor/AI config changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/exec-bit-contracts\.test\.sh' "preflight agent contracts must be able to run exec-bit contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/exec-bit-contracts-unit\.test\.sh' "preflight agent contracts must be able to run exec-bit behavior tests" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_exec_bit_contract_path\(\)' "preflight agent contracts must define the exec-bit dispatcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/exec-bit-contracts\.test\.sh\|scripts/exec-bit-contracts-unit\.test\.sh' "preflight agent contracts must dispatch exec-bit checks for exec-bit contract changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'EXEC_BIT_CONTRACT_SCRIPT" --staged --fix' "preflight agent contracts must auto-repair staged shebang executable modes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'LIT_LEDGER_SKIP_PREFLIGHT_EXEC_BIT_FIX' "preflight agent contracts must allow stage-safe to avoid duplicate exec-bit repair" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'test-esm-entrypoint-contracts' "preflight agent contracts must be able to run ESM entrypoint contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_esm_entrypoint_contract_path\(\)' "preflight agent contracts must define the ESM entrypoint dispatcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\*\.mjs\|Makefile' "preflight agent contracts must dispatch ESM entrypoint contracts for tracked mjs changes anywhere in the repo" "$PREFLIGHT_SCRIPT"
assert_absent_pattern_in_file 'scripts/\*\.mjs\|scripts/lib/\*\.mjs' "preflight agent contracts must avoid overlapping mjs case branches (bash case * spans /)" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/lint-settings-registry-mirror\.sh' "preflight agent contracts must be able to run the settings-registry mirror lint" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_settings_registry_mirror_path\(\)' "preflight agent contracts must define the settings-registry mirror dispatch matcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'internal/settings/\*\|cmd/generate-settings-registry/\*\|web/src/lib/settings-registry\.ts\|scripts/lint-settings-registry-mirror\.sh' "preflight agent contracts must dispatch the settings-registry mirror lint for settings mirror changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_skills_index_mirror_path\(\)' "preflight agent contracts must define the skills-index mirror dispatch matcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.llm/context\.md\|\.llm/skills-index\.md\|\.llm/skills/\*\|scripts/generate-skills-index\.ps1\|scripts/lint-llm-instructions\.ps1' "preflight agent contracts must dispatch skills-index mirror lint for LLM mirror inputs" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/lint-postgres-contract-step-mirror\.sh' "preflight agent contracts must be able to run the Postgres contract-step mirror lint" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_postgres_contract_step_path\(\)' "preflight agent contracts must define the Postgres contract-step dispatch matcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.github/workflows/\*\|internal/db/\*_test\.go\|cmd/generate-postgres-contract-step/\*\|scripts/lint-postgres-contract-step-mirror\.sh' "preflight agent contracts must dispatch the Postgres contract-step mirror lint for workflow and internal/db test changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'internal/db/\*/\*_test\.go' "preflight agent contracts must exclude nested internal/db subpackage tests from the Postgres contract-step dispatch (discovery is non-recursive)" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.devcontainer/\*\|scripts/devcontainer-contracts\.test\.sh' "preflight agent contracts must dispatch devcontainer contracts for .devcontainer and script changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'docker/Dockerfile\|package\.json\|package-lock\.json\|scripts/docker-workspace-manifests\.test\.sh' "preflight agent contracts must dispatch Docker workspace manifest contracts for Docker/npm manifest changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'web/package\.json\|packages/\*/package\.json\|apps/\*/package\.json' "preflight agent contracts must dispatch Docker workspace manifest contracts for workspace package manifest changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'internal/db/migrations/\*\.sql' "preflight agent contracts must dispatch DB portability policy checks for migration SQL changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'docs/adr/0003-database-portability-strategy\.md\|docs/db-portability/migration-rules\.md\|PLAN\.md' "preflight agent contracts must dispatch DB portability policy checks for portability docs/plan changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/check-db-portability-policy\.sh\|scripts/check-db-portability-policy\.test\.sh' "preflight agent contracts must dispatch DB portability policy checks for policy script changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/lib/contract-assertions\.sh' "preflight agent contracts must dispatch contract-assertions lib self-test when the shared library changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/lint-shell-files\.sh' "preflight agent contracts must dispatch shell lint contracts when shell lint helper wiring changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/preflight-shell-lint\.sh' "preflight agent contracts must dispatch shell lint contracts when preflight shell lint wiring changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/dev-deps-up\.sh\|scripts/dev-deps\.test\.sh\|scripts/dev-deps-otel-required\.test\.sh' "preflight agent contracts must dispatch focused dev-deps launcher tests for launcher/test changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.llm/skills/dev-launcher-contracts\.md\|\.llm/skills/quick-launch-dev\.md\|\.llm/skills/quick-launch-dev-troubleshooting\.md\|\.llm/skills/dependency-autohost\.md\|\.llm/skills/otel-first-logging\.md' "preflight agent contracts must dispatch focused dev-deps launcher tests for launcher guidance changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.github/rulesets/\*\.json\|\.github/workflows/ci\.yml' "preflight agent contracts must dispatch ruleset checks for ruleset and CI gate changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/apply-rulesets\.sh\|scripts/apply-rulesets\.test\.sh' "preflight agent contracts must dispatch ruleset checks for apply-rulesets changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/lib/ruleset-status-checks\.sh' "preflight agent contracts must dispatch ruleset checks for the shared ruleset parser" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'lint-skill-sizes' "preflight agent contracts must be able to run LLM file size checks" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.llm/\*\.md' "preflight agent contracts must recognize .llm/*.md as LLM size contract paths" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/llm-context-test-refs\.test\.sh' "preflight agent contracts must dispatch the llm-context _test.go reference check" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.llm/context\.md\|scripts/llm-context-test-refs\.test\.sh' "preflight agent contracts must recognize .llm/context.md and its reference-check self-test as triggers" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\*_test\.go' "preflight agent contracts must re-run the reference contract when any Go test file is renamed" "$PREFLIGHT_SCRIPT"
assert_absent_pattern_in_file '\.llm/\*\.md[[:space:]]*\|[[:space:]]*\.llm/skills/\*\.md' "preflight agent contracts must avoid overlapping .llm case branches that trigger SC2221/SC2222" "$PREFLIGHT_SCRIPT"

assert_pattern_in_file '"preflight:agent-contracts"' "package.json must expose preflight:agent-contracts" "$PACKAGE_JSON"
assert_pattern_in_file '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:agent-workflow' "preflight:all-early must include agent workflow preflights" "$PACKAGE_JSON"
assert_absent_pattern_in_file '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:agent-contracts' "preflight:all-early must not duplicate preflight:agent-contracts outside preflight:agent-workflow" "$PACKAGE_JSON"
assert_absent_pattern_in_file '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:settings-registry' "preflight:all-early must not unconditionally run Go-generator-backed settings-registry mirror lint" "$PACKAGE_JSON"
# Shift-left for oversized .llm/**/*.md files: preflight:all-early must
# chain lint:skill-sizes so agents catch 300-line overflow before first
# `git add`, not only at pre-commit. The peer agent contract and shell-lint
# preflights run through preflight:agent-workflow; keep changelog explicit.
assert_pattern_in_file '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*lint:skill-sizes' "preflight:all-early must include lint:skill-sizes (shift-left overflow check)" "$PACKAGE_JSON"
assert_absent_pattern_in_file '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:shell-lint' "preflight:all-early must not duplicate preflight:shell-lint outside preflight:agent-workflow" "$PACKAGE_JSON"
assert_pattern_in_file '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:changelog' "preflight:all-early must include preflight:changelog" "$PACKAGE_JSON"

assert_pattern_in_file '^check-agent-contracts-early:' "Makefile must define check-agent-contracts-early target" "$MAKEFILE"
assert_pattern_in_file '^check-agent-shell-guardrails-early:' "Makefile must define check-agent-shell-guardrails-early target" "$MAKEFILE"
assert_pattern_in_file '^check-agent-workflow-preflights:.*check-agent-contracts-early' "check-agent-workflow-preflights must include check-agent-contracts-early" "$MAKEFILE"
assert_pattern_in_file '^check-agent-workflow-preflights:.*check-agent-shell-guardrails-early' "check-agent-workflow-preflights must include check-agent-shell-guardrails-early" "$MAKEFILE"
assert_absent_pattern_in_file '^check-agent-workflow-preflights:.*check-runtime-contracts-early' "check-agent-workflow-preflights must not unconditionally run Go-backed runtime contracts" "$MAKEFILE"
assert_pattern_in_file '^agent-workflow-checks:.*check-runtime-contracts-early' "agent-workflow-checks must run runtime contracts in the explicit full gate" "$MAKEFILE"

# Surface declarative contract violations before running the expensive
# functional fixtures below.
if (( ${#CONTRACT_FAILURES[@]} > 0 )); then
    contract_finish
fi

preflight_lint_log="$(mktemp)"
if ! bash scripts/lint-shell-files.sh "$PREFLIGHT_SCRIPT" >"$preflight_lint_log" 2>&1; then
    echo "--- shell lint output ($PREFLIGHT_SCRIPT) ---" >&2
    sed 's/^/    /' "$preflight_lint_log" >&2
    echo "--- end ---" >&2
    rm -f "$preflight_lint_log"
    fail "$PREFLIGHT_SCRIPT must pass shell lint validation"
fi
rm -f "$preflight_lint_log"

stub_contract_script() {
    local path="$1"
    cat > "$path" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

: "${TMP_CONTRACT_LOG:?TMP_CONTRACT_LOG is required}"
echo "$(basename "$0")" >> "$TMP_CONTRACT_LOG"
EOF
    chmod +x "$path"
}

assert_log_contains() {
    local log_file="$1"
    local needle="$2"
    local message="$3"
    if ! grep -Fq "$needle" "$log_file"; then
        fail "$message"
    fi
}

# run_preflight runs the preflight script with TMP_CONTRACT_LOG set,
# captures combined output into an mktemp log, and — on non-zero rc —
# surfaces the log to stderr before calling fail. This replaces the
# opaque `>/dev/null 2>&1 || fail "..."` antipattern where a regression
# produced a plain "must pass" message with no diagnostic context.
#
# Args: <fail_message>
# Every exit path explicitly removes the tmpfile instead of using a
# RETURN trap, which bash scopes to the nearest function frame with
# `set -o functrace` and can otherwise leak into the caller's context.
run_preflight() {
    local msg="$1"
    local log rc=0
    log="$(mktemp)"
    TMP_CONTRACT_LOG="$contract_log" TOOL_DISPATCH_LOG="$tool_dispatch_log" \
        bash scripts/preflight-agent-contracts.sh >"$log" 2>&1 || rc=$?
    if [[ "$rc" -ne 0 ]]; then
        echo "--- preflight output (rc=$rc) ---" >&2
        sed 's/^/    /' "$log" >&2
        echo "--- end ---" >&2
        rm -f "$log"
        fail "$msg"
    fi
    rm -f "$log"
}

assert_log_not_contains() {
    local log_file="$1"
    local needle="$2"
    local message="$3"
    if grep -Fq "$needle" "$log_file"; then
        fail "$message"
    fi
}

tmp_repo="$(mktemp -d "${TMPDIR:-/tmp}/preflight-agent-contracts-XXXXXX")"
contract_log="$(mktemp "${TMPDIR:-/tmp}/preflight-agent-contracts-log-XXXXXX")"
tool_dispatch_log="$(mktemp "${TMPDIR:-/tmp}/preflight-agent-contracts-dispatch-XXXXXX")"
trap 'rm -rf "$tmp_repo"; rm -f "$contract_log" "$tool_dispatch_log"' EXIT INT TERM

mkdir -p "$tmp_repo/scripts" "$tmp_repo/.llm" "$tmp_repo/.githooks" "$tmp_repo/.github/workflows"
cp "$PREFLIGHT_SCRIPT" "$tmp_repo/scripts/preflight-agent-contracts.sh"
chmod +x "$tmp_repo/scripts/preflight-agent-contracts.sh"

stub_contract_script "$tmp_repo/scripts/changelog-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/workflow-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/release-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/hook-preflight-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/dependabot-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/devcontainer-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/docker-workspace-manifests.test.sh"
stub_contract_script "$tmp_repo/scripts/contract-assertions-lib.test.sh"
stub_contract_script "$tmp_repo/scripts/shell-lint-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/lint-stat-card-link.test.sh"
stub_contract_script "$tmp_repo/scripts/llm-context-test-refs.test.sh"
stub_contract_script "$tmp_repo/scripts/dev-deps-otel-required.test.sh"
stub_contract_script "$tmp_repo/scripts/npmrc-workspace-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/clean-node-modules-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/clean-node-modules-behavior.test.sh"
stub_contract_script "$tmp_repo/scripts/workspace-dep-spec-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/dev-launcher-workspace-resolution-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/ruleset-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/ruleset-status-checks.test.sh"
stub_contract_script "$tmp_repo/scripts/apply-rulesets.test.sh"
stub_contract_script "$tmp_repo/scripts/editor-safety-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/exec-bit-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/exec-bit-contracts-unit.test.sh"
stub_contract_script "$tmp_repo/scripts/lint-settings-registry-mirror.sh"
stub_contract_script "$tmp_repo/scripts/lint-postgres-contract-step-mirror.sh"
mkdir -p "$tmp_repo/scripts/lib"
cat > "$tmp_repo/scripts/lib/contract-assertions.sh" <<'LIBEOF'
#!/usr/bin/env bash
# stub contract-assertions library for preflight dispatch tests
LIBEOF
cat > "$tmp_repo/scripts/lib/ruleset-status-checks.sh" <<'EOF'
#!/usr/bin/env bash
# stub ruleset parser helper for preflight dispatch tests
EOF
cat > "$tmp_repo/scripts/lib/dev-deps-runtime.sh" <<'EOF'
#!/usr/bin/env bash
# stub dev-deps runtime helper for preflight dispatch tests
EOF
cat > "$tmp_repo/scripts/lint-shell-files.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod +x "$tmp_repo/scripts/lint-shell-files.sh"
mkdir -p "$tmp_repo/scripts/tools"
# Stub tool-dispatch.sh records its argv to TOOL_DISPATCH_LOG. The preflight
# runner should not call it directly because Makefile dependency preflights own
# workflow-tool warming; the log stays available to catch accidental duplicate
# warm calls.
# shellcheck disable=SC2016 # Generated stub must preserve TOOL_DISPATCH_LOG for runtime expansion.
cat > "$tmp_repo/scripts/tools/tool-dispatch.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
: "${TOOL_DISPATCH_LOG:?TOOL_DISPATCH_LOG is required}"
printf '%s\n' "$*" >>"$TOOL_DISPATCH_LOG"
exit 0
EOF
chmod +x "$tmp_repo/scripts/tools/tool-dispatch.sh"
# Stub run-pwsh.sh so the dispatcher's pwsh probe always returns
# "not usable" and the bash fallback path is exercised in the fixture.
cat > "$tmp_repo/scripts/run-pwsh.sh" <<'EOF'
#!/usr/bin/env bash
exit 1
EOF
chmod +x "$tmp_repo/scripts/run-pwsh.sh"
cat > "$tmp_repo/scripts/preflight-shell-lint.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod +x "$tmp_repo/scripts/preflight-shell-lint.sh"
cat > "$tmp_repo/scripts/dev-deps-up.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod +x "$tmp_repo/scripts/dev-deps-up.sh"
cat > "$tmp_repo/scripts/dep-state-init.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
cat > "$tmp_repo/scripts/dev-deps-doctor.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod +x "$tmp_repo/scripts/dep-state-init.sh" "$tmp_repo/scripts/dev-deps-doctor.sh"

cat > "$tmp_repo/Makefile" <<'MKEOF'
.PHONY: lint-skill-sizes lint-workflows lint-llm-instructions test-esm-entrypoint-contracts check-db-portability-policy test-db-portability-policy
lint-skill-sizes:
	@echo "lint-skill-sizes" >> $${TMP_CONTRACT_LOG}
lint-workflows:
	@echo "lint-workflows" >> $${TMP_CONTRACT_LOG}
lint-llm-instructions:
	@echo "lint-llm-instructions" >> $${TMP_CONTRACT_LOG}
test-esm-entrypoint-contracts:
	@echo "test-esm-entrypoint-contracts" >> $${TMP_CONTRACT_LOG}
check-db-portability-policy:
	@echo "check-db-portability-policy" >> $${TMP_CONTRACT_LOG}
test-db-portability-policy:
	@echo "test-db-portability-policy" >> $${TMP_CONTRACT_LOG}
MKEOF

cat > "$tmp_repo/.llm/context.md" <<'EOF'
# baseline
EOF
cat > "$tmp_repo/PLAN.md" <<'EOF'
# Plan
EOF
mkdir -p "$tmp_repo/.llm/skills"
cat > "$tmp_repo/.llm/skills/dev-launcher-contracts.md" <<'EOF'
# baseline
EOF
cat > "$tmp_repo/.llm/skills/otel-first-logging.md" <<'EOF'
# baseline
EOF
cat > "$tmp_repo/.githooks/pre-commit" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod +x "$tmp_repo/.githooks/pre-commit"
cat > "$tmp_repo/.githooks/pre-push" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod +x "$tmp_repo/.githooks/pre-push"
cat > "$tmp_repo/.github/workflows/ci.yml" <<'EOF'
name: CI
EOF
mkdir -p "$tmp_repo/.github/rulesets"
cat > "$tmp_repo/.github/rulesets/main.json" <<'EOF'
{"name":"main-required-checks","rules":[]}
EOF
cat > "$tmp_repo/.github/workflows/release.yml" <<'EOF'
name: Release
EOF
cat > "$tmp_repo/.yamllint" <<'EOF'
extends: default
EOF
cat > "$tmp_repo/scripts/check-workflows.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
cat > "$tmp_repo/scripts/check-db-portability-policy.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
cat > "$tmp_repo/scripts/check-db-portability-policy.test.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
cat > "$tmp_repo/scripts/check-ci-workflow-guards.mjs" <<'EOF'
#!/usr/bin/env node
process.exit(0);
EOF
cat > "$tmp_repo/scripts/check-ci-workflow-guards.test.mjs" <<'EOF'
#!/usr/bin/env node
process.exit(0);
EOF
cat > "$tmp_repo/scripts/check-live-required-check.mjs" <<'EOF'
#!/usr/bin/env node
process.exit(0);
EOF
cat > "$tmp_repo/scripts/check-live-required-check.test.mjs" <<'EOF'
#!/usr/bin/env node
process.exit(0);
EOF
mkdir -p "$tmp_repo/scripts/lib"
cat > "$tmp_repo/scripts/lib/esm-entrypoint.mjs" <<'EOF'
export const isMainModule = () => false;
EOF
chmod +x "$tmp_repo/scripts/check-workflows.sh" "$tmp_repo/scripts/check-db-portability-policy.sh" "$tmp_repo/scripts/check-db-portability-policy.test.sh"
cat > "$tmp_repo/.goreleaser.yml" <<'EOF'
version: 2
EOF
cat > "$tmp_repo/.github/dependabot.yml" <<'EOF'
version: 2
updates: []
EOF
mkdir -p "$tmp_repo/docker"
cat > "$tmp_repo/docker/Dockerfile" <<'EOF'
FROM scratch
EOF
mkdir -p "$tmp_repo/docs/adr" "$tmp_repo/docs/db-portability"
cat > "$tmp_repo/docs/adr/0003-database-portability-strategy.md" <<'EOF'
# Database Portability Strategy
EOF
cat > "$tmp_repo/docs/db-portability/migration-rules.md" <<'EOF'
# Migration Rules
EOF
cat > "$tmp_repo/docker/docker-compose.dev-deps.yml" <<'EOF'
services: {}
EOF
mkdir -p "$tmp_repo/.devcontainer"
cat > "$tmp_repo/.devcontainer/devcontainer.json" <<'EOF'
{}
EOF
cat > "$tmp_repo/.devcontainer/Dockerfile" <<'EOF'
FROM scratch
EOF
cat > "$tmp_repo/.devcontainer/on-create.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
cat > "$tmp_repo/.devcontainer/post-create.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod +x "$tmp_repo/.devcontainer/on-create.sh" "$tmp_repo/.devcontainer/post-create.sh"
mkdir -p "$tmp_repo/web"
cat > "$tmp_repo/web/package.json" <<'EOF'
{"name":"web-stub","version":"0.0.0"}
EOF
mkdir -p "$tmp_repo/web/scripts"
cat > "$tmp_repo/web/scripts/client-tool.mjs" <<'EOF'
#!/usr/bin/env node
process.exit(0);
EOF
cat > "$tmp_repo/package.json" <<'EOF'
{
  "scripts": {
    "check:mobile-unused-exports": "printf '%s\\n' check:mobile-unused-exports >> \"$TMP_CONTRACT_LOG\"",
    "test:mobile-unused-exports": "printf '%s\\n' test:mobile-unused-exports >> \"$TMP_CONTRACT_LOG\""
  }
}
EOF

(
    cd "$tmp_repo"
    git init --initial-branch=main >/dev/null 2>&1
    git config user.email "contracts@example.com"
    git config user.name "Preflight Agent Contracts"
    git add .
    git commit -m "baseline" >/dev/null 2>&1

    : > "$contract_log"
    run_preflight "preflight agent contracts must pass when no relevant files changed"
    if [[ -s "$contract_log" ]]; then
        fail "preflight agent contracts must not run contract scripts when no relevant files changed"
    fi

    echo "# changed" >> .llm/context.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for .llm changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for .llm changes"
    assert_log_contains "$contract_log" "lint-skill-sizes" "preflight agent contracts must run LLM file size checks for .llm changes"
    assert_log_contains "$contract_log" "lint-llm-instructions" "preflight agent contracts must run skills-index mirror lint for .llm changes"
    assert_log_contains "$contract_log" "llm-context-test-refs.test.sh" "preflight agent contracts must run the llm-context _test.go reference check for .llm/context.md changes"
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for .llm-only changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for .llm-only changes"
    assert_log_not_contains "$contract_log" "hook-preflight-contracts.test.sh" "preflight agent contracts should not run hook preflight contracts for .llm-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    # Any *_test.go rename/edit must re-run the llm-context reference check
    # so a renamed contract-test filename surfaces the drift at preflight time.
    mkdir -p internal/example
    echo "package example" > internal/example/placeholder_test.go
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for *_test.go changes"
    assert_log_contains "$contract_log" "llm-context-test-refs.test.sh" "preflight agent contracts must run the llm-context reference check when any *_test.go file changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf internal/example

    mkdir -p .llm/skills
    echo "# skill" > .llm/skills/test-skill.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for .llm/skills changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for .llm/skills changes"
    assert_log_contains "$contract_log" "lint-skill-sizes" "preflight agent contracts must run LLM file size checks for .llm/skills changes"
    assert_log_contains "$contract_log" "lint-llm-instructions" "preflight agent contracts must run skills-index mirror lint for .llm/skills changes"
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for .llm/skills-only changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf .llm/skills/test-skill.md

    mkdir -p .llm/skills/core
    echo "# nested skill" > .llm/skills/core/test-skill.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for nested .llm markdown paths"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for nested .llm markdown paths"
    assert_log_contains "$contract_log" "lint-skill-sizes" "preflight agent contracts must run LLM file size checks for nested .llm markdown paths"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf .llm/skills/core/test-skill.md

    echo "# ci update" >> .github/workflows/ci.yml
    : > "$contract_log"
    : > "$tool_dispatch_log"
    run_preflight "preflight agent contracts must pass for ci workflow changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for ci workflow changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for ci workflow changes"
    assert_log_contains "$contract_log" "lint-workflows" "preflight agent contracts must run workflow lint for ci workflow changes"
    assert_log_not_contains "$tool_dispatch_log" "warm actionlint yamllint" "preflight agent contracts must not duplicate Makefile workflow-tool warming"
    assert_log_contains "$contract_log" "ruleset-contracts.test.sh" "preflight agent contracts must run ruleset contracts for CI gate workflow changes"
    assert_log_contains "$contract_log" "ruleset-status-checks.test.sh" "preflight agent contracts must run ruleset parser tests for CI gate workflow changes"
    assert_log_contains "$contract_log" "apply-rulesets.test.sh" "preflight agent contracts must run apply-rulesets tests for CI gate workflow changes"
    assert_log_contains "$contract_log" "lint-postgres-contract-step-mirror.sh" "preflight agent contracts must run the Postgres contract-step mirror lint for ci workflow changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for ci-only workflow changes"
    assert_log_not_contains "$contract_log" "lint-skill-sizes" "preflight agent contracts should not run LLM file size checks for ci-only workflow changes"

    git reset --hard HEAD >/dev/null 2>&1

    # An internal/db test change must dispatch the Postgres contract-step mirror
    # lint (the canonical regex is derived from the internal/db test set) but
    # NOT the broad workflow/release/dependabot dispatchers.
    mkdir -p internal/db
    echo "package db" > internal/db/sample_contract_test.go
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for internal/db test changes"
    assert_log_contains "$contract_log" "lint-postgres-contract-step-mirror.sh" "preflight agent contracts must run the Postgres contract-step mirror lint for internal/db test changes"
    assert_log_contains "$contract_log" "llm-context-test-refs.test.sh" "preflight agent contracts must run the llm-context reference check for internal/db test changes"
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for internal/db-test-only changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for internal/db-test-only changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf internal/db

    # Migration SQL and DB portability supporting docs/plan must run the
    # Makefile-backed portability policy check during early preflight.
    mkdir -p internal/db/migrations/postgres
    cat > internal/db/migrations/postgres/999_contract.sql <<'EOF'
-- lit-ledger:db-portability portable
SELECT 1;
EOF
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for migration SQL changes"
    assert_log_contains "$contract_log" "check-db-portability-policy" "preflight agent contracts must run DB portability policy checks for migration SQL changes"
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for migration-SQL-only changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf internal/db/migrations

    echo "# portability ADR edit" >> docs/adr/0003-database-portability-strategy.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for DB portability ADR changes"
    assert_log_contains "$contract_log" "check-db-portability-policy" "preflight agent contracts must run DB portability policy checks for ADR changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# migration rules edit" >> docs/db-portability/migration-rules.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for DB portability migration-rules doc changes"
    assert_log_contains "$contract_log" "check-db-portability-policy" "preflight agent contracts must run DB portability policy checks for migration-rules doc changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# portability plan edit" >> PLAN.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for DB portability PLAN.md changes"
    assert_log_contains "$contract_log" "check-db-portability-policy" "preflight agent contracts must run DB portability policy checks for PLAN.md changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# policy script edit" >> scripts/check-db-portability-policy.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for DB portability policy script changes"
    assert_log_contains "$contract_log" "test-db-portability-policy" "preflight agent contracts must run DB portability policy self-tests for policy script changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# policy self-test edit" >> scripts/check-db-portability-policy.test.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for DB portability policy self-test changes"
    assert_log_contains "$contract_log" "test-db-portability-policy" "preflight agent contracts must run DB portability policy self-tests for policy self-test changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# portability target wiring edit" >> Makefile
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for DB portability Makefile wiring changes"
    assert_log_contains "$contract_log" "check-db-portability-policy" "preflight agent contracts must run DB portability policy checks for Makefile wiring changes"

    git reset --hard HEAD >/dev/null 2>&1

    cat > package.json <<'EOF'
{
  "scripts": {
    "check:db-portability": "bash scripts/check-db-portability-policy.sh"
  }
}
EOF
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for DB portability package.json wiring changes"
    assert_log_contains "$contract_log" "check-db-portability-policy" "preflight agent contracts must run DB portability policy checks for package.json wiring changes"

    git reset --hard HEAD >/dev/null 2>&1

    mkdir -p internal/settings
    echo "package settings" > internal/settings/sample_registry.go
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for settings registry changes"
    assert_log_contains "$contract_log" "lint-settings-registry-mirror.sh" "preflight agent contracts must run the settings-registry mirror lint for internal/settings changes"
    assert_log_not_contains "$contract_log" "lint-postgres-contract-step-mirror.sh" "preflight agent contracts should not run the Postgres mirror lint for settings-only changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf internal/settings

    # A NESTED internal/db subpackage test change must NOT dispatch the
    # Postgres contract-step mirror lint: discovery is non-recursive
    # (os.ReadDir over internal/db only), so a subpackage test is never part
    # of the canonical set. bash `case` `*` spans `/`, so this guards against
    # the unqualified internal/db/*_test.go glob over-triggering.
    mkdir -p internal/db/sub
    echo "package sub" > internal/db/sub/nested_test.go
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for nested internal/db subpackage test changes"
    assert_log_not_contains "$contract_log" "lint-postgres-contract-step-mirror.sh" "preflight agent contracts must NOT run the Postgres contract-step mirror lint for nested internal/db subpackage test changes (discovery is non-recursive)"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf internal/db

    printf '{"name":"main-required-checks","rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"CI Success"}]}}]}\n' > .github/rulesets/main.json
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for ruleset JSON changes"
    assert_log_contains "$contract_log" "ruleset-contracts.test.sh" "preflight agent contracts must run ruleset contracts for ruleset JSON changes"
    assert_log_contains "$contract_log" "ruleset-status-checks.test.sh" "preflight agent contracts must run ruleset parser tests for ruleset JSON changes"
    assert_log_contains "$contract_log" "apply-rulesets.test.sh" "preflight agent contracts must run apply-rulesets tests for ruleset JSON changes"
    assert_log_not_contains "$contract_log" "dependabot-contracts.test.sh" "preflight agent contracts should not run dependabot contracts for ruleset-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# release update" >> .github/workflows/release.yml
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for release workflow changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for release workflow changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for release workflow changes"
    assert_log_contains "$contract_log" "lint-workflows" "preflight agent contracts must run workflow lint for release workflow changes"
    assert_log_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts must run release contracts for release workflow changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# lint config update" >> .yamllint
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for yamllint config changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for yamllint config changes"
    assert_log_contains "$contract_log" "lint-workflows" "preflight agent contracts must run workflow lint for yamllint config changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for yamllint-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# workflow lint helper update" >> scripts/check-workflows.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for workflow lint helper changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for workflow lint helper changes"
    assert_log_contains "$contract_log" "lint-workflows" "preflight agent contracts must run workflow lint for workflow lint helper changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for workflow lint helper-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "// semantic guard update" >> scripts/check-ci-workflow-guards.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for CI workflow semantic guard changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for CI workflow semantic guard changes"
    assert_log_contains "$contract_log" "test-esm-entrypoint-contracts" "preflight agent contracts must run ESM entrypoint contracts for mjs script changes"
    assert_log_not_contains "$contract_log" "lint-workflows" "preflight agent contracts should not run workflow lint for CI workflow semantic guard-only changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for CI workflow semantic guard-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "// live ruleset guard update" >> scripts/check-live-required-check.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for live required-check guard changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for live required-check guard changes"
    assert_log_contains "$contract_log" "ruleset-contracts.test.sh" "preflight agent contracts must run ruleset contracts for live required-check guard changes"
    assert_log_contains "$contract_log" "test-esm-entrypoint-contracts" "preflight agent contracts must run ESM entrypoint contracts for live mjs guard changes"
    assert_log_not_contains "$contract_log" "lint-workflows" "preflight agent contracts should not run workflow lint for live required-check guard-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "// entrypoint helper update" >> scripts/lib/esm-entrypoint.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for ESM entrypoint helper changes"
    assert_log_contains "$contract_log" "test-esm-entrypoint-contracts" "preflight agent contracts must run ESM entrypoint contracts for helper changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "// web mjs update" >> web/scripts/client-tool.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for nested ESM changes outside scripts"
    assert_log_contains "$contract_log" "test-esm-entrypoint-contracts" "preflight agent contracts must run ESM entrypoint contracts for any .mjs path"

    git reset --hard HEAD >/dev/null 2>&1

    mkdir -p .vscode
    printf '{"editor.formatOnSave": true}\n' > .vscode/settings.json
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for editor config changes"
    assert_log_contains "$contract_log" "editor-safety-contracts.test.sh" "preflight agent contracts must run editor safety contracts for VS Code workspace settings changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf .vscode

    echo "# exec-bit contract update" >> scripts/exec-bit-contracts.test.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for exec-bit contract changes"
    assert_log_contains "$contract_log" "exec-bit-contracts.test.sh" "preflight agent contracts must run exec-bit contracts for exec-bit contract changes"
    assert_log_contains "$contract_log" "exec-bit-contracts-unit.test.sh" "preflight agent contracts must run exec-bit behavior tests for exec-bit contract changes"
    assert_log_contains "$contract_log" "hook-preflight-contracts.test.sh" "preflight agent contracts must run hook preflight contracts for exec-bit hook-step changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# release docker update" >> docker/Dockerfile
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for Docker release image changes"
    assert_log_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts must run release contracts for Docker release image changes"
    assert_log_contains "$contract_log" "docker-workspace-manifests.test.sh" "preflight agent contracts must run Docker workspace manifest contracts for Docker image changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# goreleaser update" >> .goreleaser.yml
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for GoReleaser config changes"
    assert_log_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts must run release contracts for GoReleaser config changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# hook update" >> .githooks/pre-commit
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for hook changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for hook changes"
    assert_log_contains "$contract_log" "hook-preflight-contracts.test.sh" "preflight agent contracts must run hook preflight contracts for hook changes"
    assert_log_contains "$contract_log" "shell-lint-contracts.test.sh" "preflight agent contracts must run shell lint contracts for hook changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# shell lint helper edit" >> scripts/lint-shell-files.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for shell lint helper changes"
    assert_log_contains "$contract_log" "shell-lint-contracts.test.sh" "preflight agent contracts must run shell lint contracts for shell-lint guardrail changes"
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for shell-lint-only guardrail changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for shell-lint-only guardrail changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# dev deps launcher edit" >> scripts/dev-deps-up.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for dev-deps launcher changes"
    assert_log_contains "$contract_log" "dev-deps-otel-required.test.sh" "preflight agent contracts must run focused dev-deps OTEL wrapper test for launcher changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# dev deps runtime edit" >> scripts/lib/dev-deps-runtime.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for dev-deps runtime changes"
    assert_log_contains "$contract_log" "dev-deps-otel-required.test.sh" "preflight agent contracts must run focused dev-deps OTEL wrapper test for shared runtime changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# dev deps compose edit" >> docker/docker-compose.dev-deps.yml
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for dev-deps compose changes"
    assert_log_contains "$contract_log" "dev-deps-otel-required.test.sh" "preflight agent contracts must run focused dev-deps OTEL wrapper test for compose changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# dep state edit" >> scripts/dep-state-init.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for dep-state preflight changes"
    assert_log_contains "$contract_log" "dev-deps-otel-required.test.sh" "preflight agent contracts must run focused dev-deps OTEL wrapper test for dep-state changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# otel guidance edit" >> .llm/skills/otel-first-logging.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for OTEL launcher guidance changes"
    assert_log_contains "$contract_log" "dev-deps-otel-required.test.sh" "preflight agent contracts must run focused dev-deps OTEL wrapper test for OTEL guidance changes"

    git reset --hard HEAD >/dev/null 2>&1

    rm scripts/dev-deps-up.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for dev-deps launcher deletions"
    assert_log_contains "$contract_log" "dev-deps-otel-required.test.sh" "preflight agent contracts must run focused dev-deps OTEL wrapper test for launcher deletions"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# dependabot update" >> .github/dependabot.yml
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for dependabot config changes"
    assert_log_contains "$contract_log" "dependabot-contracts.test.sh" "preflight agent contracts must run dependabot contracts for .github/dependabot.yml changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for .github/dependabot.yml changes"
    assert_log_contains "$contract_log" "lint-workflows" "preflight agent contracts must run workflow lint for .github/dependabot.yml changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for dependabot-only changes"
    assert_log_not_contains "$contract_log" "hook-preflight-contracts.test.sh" "preflight agent contracts should not run hook preflight contracts for dependabot-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    printf '{"name":"web-stub","version":"0.0.1"}\n' > web/package.json
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for web/package.json changes"
    assert_log_contains "$contract_log" "dependabot-contracts.test.sh" "preflight agent contracts must run dependabot contracts for web/package.json changes"
    assert_log_contains "$contract_log" "docker-workspace-manifests.test.sh" "preflight agent contracts must run Docker workspace manifest contracts for web/package.json changes"
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for web/package.json-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    mkdir -p apps/mobile
    printf '{"name":"@lit-ledger/mobile","version":"0.0.1"}\n' > apps/mobile/package.json
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for apps workspace package changes"
    assert_log_contains "$contract_log" "docker-workspace-manifests.test.sh" "preflight agent contracts must run Docker workspace manifest contracts for apps workspace package changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf apps

    mkdir -p apps/mobile/src/auth
    echo "export const mobileAuthApi = true;" > apps/mobile/src/auth/api.ts
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for mobile source changes"
    assert_log_contains "$contract_log" "check:mobile-unused-exports" "preflight agent contracts must run the mobile unused-export check for mobile source changes"
    assert_log_contains "$contract_log" "test:mobile-unused-exports" "preflight agent contracts must run the mobile unused-export guard tests for mobile source changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf apps

    echo "// devcontainer update" >> .devcontainer/devcontainer.json
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for .devcontainer changes"
    assert_log_contains "$contract_log" "devcontainer-contracts.test.sh" "preflight agent contracts must run devcontainer contracts for .devcontainer changes"
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for .devcontainer-only changes"
    assert_log_not_contains "$contract_log" "dependabot-contracts.test.sh" "preflight agent contracts should not run dependabot contracts for .devcontainer-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    # Contract-assertions lib dispatch: modifying the shared library
    # must fire its self-test (and nothing else that is not already
    # triggered by sibling matches). Use a unique fixture path — editing
    # scripts/lib/contract-assertions.sh triggers only the lib dispatcher,
    # not changelog/workflow/release/hook/dependabot.
    echo "# lib edit" >> scripts/lib/contract-assertions.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for contract-assertions lib changes"
    assert_log_contains "$contract_log" "contract-assertions-lib.test.sh" "preflight agent contracts must run contract-assertions lib self-test for scripts/lib/contract-assertions.sh changes"
    assert_log_not_contains "$contract_log" "dependabot-contracts.test.sh" "preflight agent contracts should not run dependabot contracts for lib-only changes"
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for lib-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# ruleset parser edit" >> scripts/lib/ruleset-status-checks.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for ruleset parser changes"
    assert_log_contains "$contract_log" "ruleset-contracts.test.sh" "preflight agent contracts must run ruleset contracts for ruleset parser changes"
    assert_log_contains "$contract_log" "ruleset-status-checks.test.sh" "preflight agent contracts must run ruleset parser tests for parser changes"
    assert_log_contains "$contract_log" "apply-rulesets.test.sh" "preflight agent contracts must run apply-rulesets tests for parser changes"

    git reset --hard HEAD >/dev/null 2>&1

    # Editing the self-test itself must also fire the self-test dispatcher.
    echo "# test edit" >> scripts/contract-assertions-lib.test.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for contract-assertions lib self-test changes"
    assert_log_contains "$contract_log" "contract-assertions-lib.test.sh" "preflight agent contracts must run contract-assertions lib self-test for self-test changes"

    git reset --hard HEAD >/dev/null 2>&1

    # Stat-card belt-guard dispatch: modifying the belt-guard script must
    # fire its self-test. The shell lint belt is dispatched even though
    # the ESLint / Vitest / Playwright halves run via the normal lint
    # pipelines — see the matcher comment in preflight-agent-contracts.sh.
    mkdir -p scripts
    cat > scripts/lint-stat-card-link.sh <<'STUB'
#!/usr/bin/env bash
exit 0
STUB
    chmod +x scripts/lint-stat-card-link.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for stat-card belt-guard changes"
    assert_log_contains "$contract_log" "lint-stat-card-link.test.sh" "preflight agent contracts must run stat-card belt-guard self-test for scripts/lint-stat-card-link.sh changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -f scripts/lint-stat-card-link.sh

    printf 'legacy-peer-deps=false\n' > web/.npmrc
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for workspace npmrc changes"
    assert_log_contains "$contract_log" "npmrc-workspace-contracts.test.sh" "preflight agent contracts must run npmrc workspace contracts for workspace-local .npmrc changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -f web/.npmrc

    # clean-node-modules dispatch: editing either the recovery script or
    # its contract test must fire BOTH the static contract AND the
    # behavioral smoke. The behavioral smoke is the only test that catches
    # a probe regression like the rimraf `--version` form (rimraf 5.x
    # removed it) because the static contract is source-text only.
    cat > scripts/clean-node-modules.sh <<'STUB'
#!/usr/bin/env bash
exit 0
STUB
    chmod +x scripts/clean-node-modules.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for clean-node-modules recovery script changes"
    assert_log_contains "$contract_log" "clean-node-modules-contracts.test.sh" "preflight agent contracts must run the clean-node-modules static contract for recovery script changes"
    assert_log_contains "$contract_log" "clean-node-modules-behavior.test.sh" "preflight agent contracts must run the clean-node-modules behavioral smoke for recovery script changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -f scripts/clean-node-modules.sh

    # Editing the clean-node-modules BEHAVIORAL smoke test itself must also
    # fire BOTH dispatchers (a regression in the behavior smoke must surface
    # at preflight time even when the static contract is untouched).
    echo "# behavior-smoke edit" >> scripts/clean-node-modules-behavior.test.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for clean-node-modules behavioral smoke self-test changes"
    assert_log_contains "$contract_log" "clean-node-modules-contracts.test.sh" "preflight agent contracts must run the clean-node-modules static contract for behavioral smoke self-test changes"
    assert_log_contains "$contract_log" "clean-node-modules-behavior.test.sh" "preflight agent contracts must run the clean-node-modules behavioral smoke for behavioral smoke self-test changes"

    git reset --hard HEAD >/dev/null 2>&1

    # workspace-dep-spec dispatch: editing a workspace package.json must
    # fire the workspace-dep-spec contract so a regression to `file:` /
    # `workspace:*` / version-range deps surfaces at preflight time. The
    # web/package.json edit ALSO triggers dependabot + docker-workspace-
    # manifest dispatchers (sibling matchers), so assert only the new
    # dispatcher here.
    printf '{"name":"web-stub","version":"0.0.2"}\n' > web/package.json
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for workspace package.json changes (dep-spec dispatch)"
    assert_log_contains "$contract_log" "workspace-dep-spec-contracts.test.sh" "preflight agent contracts must run workspace dep spec contracts for workspace package.json changes"

    git reset --hard HEAD >/dev/null 2>&1

    # Editing the workspace-dep-spec contract test itself must fire its
    # dispatcher (so a broken contract test is caught before staging).
    echo "# self-test edit" >> scripts/workspace-dep-spec-contracts.test.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for workspace-dep-spec contract self-test changes"
    assert_log_contains "$contract_log" "workspace-dep-spec-contracts.test.sh" "preflight agent contracts must run workspace dep spec contracts for self-test changes"

    git reset --hard HEAD >/dev/null 2>&1

    # dev-launcher workspace resolution dispatch: creating a NEW dev.sh
    # (the baseline tmp_repo does NOT have one) must fire the Layer-2
    # contract. dev.sh ALSO triggers the dev-deps-otel-required test
    # (sibling matcher); assert only the new dispatcher here.
    cat > scripts/dev.sh <<'STUB'
#!/usr/bin/env bash
exit 0
STUB
    chmod +x scripts/dev.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for dev.sh changes (workspace resolution dispatch)"
    assert_log_contains "$contract_log" "dev-launcher-workspace-resolution-contracts.test.sh" "preflight agent contracts must run dev-launcher workspace resolution contracts for dev.sh changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -f scripts/dev.sh

    # Editing the dev-launcher workspace resolution contract test itself
    # must fire its dispatcher. The baseline already has a stub committed,
    # so append a comment so the diff is non-empty.
    echo "# self-test edit" >> scripts/dev-launcher-workspace-resolution-contracts.test.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for dev-launcher workspace resolution self-test changes"
    assert_log_contains "$contract_log" "dev-launcher-workspace-resolution-contracts.test.sh" "preflight agent contracts must run dev-launcher workspace resolution contracts for self-test changes"

    git reset --hard HEAD >/dev/null 2>&1

    # Editing the troubleshooting / dev-launcher skill docs must also fire
    # the Layer-2 contract (those docs pin the diagnostic remediation
    # strings the launcher contracts reference).
    echo "# launcher contract update" >> .llm/skills/dev-launcher-contracts.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for dev-launcher skill doc changes"
    assert_log_contains "$contract_log" "dev-launcher-workspace-resolution-contracts.test.sh" "preflight agent contracts must run dev-launcher workspace resolution contracts for skill doc changes"

    git reset --hard HEAD >/dev/null 2>&1

    # Negative case: an unrelated path change must NOT fire the
    # dependabot contracts dispatcher. The changelog contracts matcher
    # is intentionally broad (Makefile, .llm/*, etc.), so pick a
    # sibling path that misses every dispatch matcher.
    mkdir -p docs
    echo "# irrelevant" > docs/unrelated-notes.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for unrelated path changes"
    assert_log_not_contains "$contract_log" "dependabot-contracts.test.sh" "preflight agent contracts must NOT run dependabot contracts for unrelated path changes"
    assert_log_not_contains "$contract_log" "contract-assertions-lib.test.sh" "preflight agent contracts must NOT run contract-assertions lib self-test for unrelated path changes"
    assert_log_not_contains "$contract_log" "workspace-dep-spec-contracts.test.sh" "preflight agent contracts must NOT run workspace dep spec contracts for unrelated path changes"
    assert_log_not_contains "$contract_log" "dev-launcher-workspace-resolution-contracts.test.sh" "preflight agent contracts must NOT run dev-launcher workspace resolution contracts for unrelated path changes"
    assert_log_not_contains "$contract_log" "editor-safety-contracts.test.sh" "preflight agent contracts must NOT run editor safety contracts for unrelated path changes"
    assert_log_not_contains "$contract_log" "test-esm-entrypoint-contracts" "preflight agent contracts must NOT run ESM entrypoint contracts for unrelated path changes"
)

contract_finish
