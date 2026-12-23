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

assign_preflight_agent_temp_file() {
    local out_var="$1"
    local description="$2"
    local template="${3:-}"
    if ! contract_assign_temp_file "$out_var" "$description" "$0" "tempfile" "$template"; then
        contract_finish
    fi
}

assign_preflight_agent_temp_dir() {
    local out_var="$1"
    local description="$2"
    local template="$3"
    if ! contract_assign_temp_dir "$out_var" "$description" "$0" "tempdir" "$template"; then
        contract_finish
    fi
}

contract_init "preflight agent contracts"

contract_assert_file_exists "$PREFLIGHT_SCRIPT" "preflight-agent-contracts script must exist"
contract_assert_file_exists "$PACKAGE_JSON" "package.json must exist"
contract_assert_file_exists "$MAKEFILE" "Makefile must exist"

preflight_lint_log=""
tmp_repo=""
contract_log=""
tool_dispatch_log=""

assert_pattern_in_file 'git -C "[$]REPO_ROOT" diff --name-only -z --diff-filter=ACMRDTU' "preflight agent contracts must inspect unstaged tracked files including type and unmerged states" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'git -C "[$]REPO_ROOT" diff --name-only -z --cached --diff-filter=ACMRDTU' "preflight agent contracts must inspect staged files including type and unmerged states" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'git -C "[$]REPO_ROOT" ls-files --others --exclude-standard -z' "preflight agent contracts must inspect untracked files" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'dispatch_flag_names=\("[$]{!run_@}"\)' "preflight agent contracts must derive dispatch summary from local run_ flags" "$PREFLIGHT_SCRIPT"
assert_absent_pattern_in_file '\bmapfile\b' "preflight agent contracts must avoid mapfile for Bash 3.2 compatibility" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/changelog-contracts\.test\.sh' "preflight agent contracts must be able to run changelog contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/workflow-contracts\.test\.sh' "preflight agent contracts must be able to run workflow contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'make -C "[$]REPO_ROOT" "[$]target"' "preflight agent contracts must run make targets from the repository root" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'lint-workflows' "preflight agent contracts must be able to run workflow YAML/action lint" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_workflow_lint_path\(\)' "preflight agent contracts must keep workflow lint dispatch separate from workflow contract dispatch" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.github/workflows/\*\|\.github/dependabot\.yml\|\.yamllint\|scripts/check-workflows\.sh\|scripts/check-workflow-lint-deps\.sh\|scripts/check-workflow-lint-deps\.ps1\|Makefile' "preflight agent contracts must dispatch workflow lint for workflow lint inputs" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/check-ci-workflow-guards\.mjs\|scripts/check-ci-workflow-guards\.test\.mjs\|scripts/ci-platform-scope\.mjs\|scripts/ci-platform-scope\.test\.mjs\|scripts/check-live-required-check\.mjs\|scripts/check-live-required-check\.test\.mjs' "preflight agent contracts must dispatch workflow contracts for CI workflow semantic guard and platform scope changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/release-contracts\.test\.sh' "preflight agent contracts must be able to run release contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.github/workflows/release\.yml\|\.goreleaser\.yml\|docker/Dockerfile\|scripts/release-contracts\.test\.sh' "preflight agent contracts must dispatch release contracts for release build path changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/hook-preflight-contracts\.test\.sh' "preflight agent contracts must be able to run hook preflight contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/exec-bit-contracts\.test\.sh.*Makefile|Makefile.*scripts/exec-bit-contracts\.test\.sh' "preflight agent contracts must dispatch hook preflight contracts for exec-bit hook-step changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/dependabot-contracts\.test\.sh' "preflight agent contracts must be able to run dependabot contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/devcontainer-contracts\.test\.sh' "preflight agent contracts must be able to run devcontainer contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/docker-workspace-manifests\.test\.sh' "preflight agent contracts must be able to run Docker workspace manifest contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/go-mod-version\.test\.sh' "preflight agent contracts must be able to run Go toolchain/runtime pin contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_go_mod_version_contract_path\(\)' "preflight agent contracts must define the Go toolchain/runtime pin dispatcher" "$PREFLIGHT_SCRIPT"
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
assert_pattern_in_file '\.llm/skills/dev-launcher-contracts/SKILL\.md\|\.llm/skills/quick-launch-dev-troubleshooting/SKILL\.md' "preflight agent contracts must dispatch dev-launcher workspace resolution contracts for skill doc changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/check-design-system-contracts\.mjs' "preflight agent contracts must be able to run design-system contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/check-design-system-contracts\.test\.mjs' "preflight agent contracts must be able to run design-system contract unit tests" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_design_system_contract_path\(\)' "preflight agent contracts must define the design-system contract dispatcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'design-system/\*\|web/src/\*\|apps/\*\|packages/\*\|scripts/check-design-system-contracts\.mjs\|scripts/check-design-system-contracts\.test\.mjs\|\.llm/design-system\.md\|Makefile' "preflight agent contracts must dispatch design-system contracts and unit tests for design-system/production sources and Makefile wiring changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_plan_contract_path\(\)' "preflight agent contracts must define the PLAN contract dispatcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/check-plan-aws-lowcost\.mjs|scripts/check-plan-aws-lowcost\.test\.mjs' "preflight agent contracts must dispatch PLAN contracts for low-cost AWS checker changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/check-plan-leanness\.mjs|scripts/check-plan-leanness\.test\.mjs' "preflight agent contracts must dispatch PLAN contracts for leanness checker changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'lint-plan-aws-lowcost' "preflight agent contracts must run the PLAN low-cost AWS contract target" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'test-plan-aws-lowcost' "preflight agent contracts must run the PLAN low-cost AWS contract unit tests" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'lint-plan-leanness' "preflight agent contracts must run the PLAN leanness contract target" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'test-plan-leanness' "preflight agent contracts must run the PLAN leanness contract unit tests" "$PREFLIGHT_SCRIPT"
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
assert_pattern_in_file 'scripts/public-export-contracts\.test\.sh' "preflight agent contracts must be able to run public-export contracts" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/public-export-contracts-unit\.test\.sh' "preflight agent contracts must be able to run public-export behavior tests" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'is_public_export_contract_path\(\)' "preflight agent contracts must define the public-export dispatcher" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/public-export-contracts\.test\.sh\|scripts/public-export-contracts-unit\.test\.sh' "preflight agent contracts must dispatch public-export checks for public-export contract changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'public-export\.manifest\|scripts/large-file-allowlist\.txt\|\.gitignore\|\.gitattributes' "preflight agent contracts must dispatch public-export checks for manifest, allowlist, ignore-rule, and attribute changes" "$PREFLIGHT_SCRIPT"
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
assert_pattern_in_file '\.devcontainer/\*\|scripts/devcontainer-contracts\.test\.sh\|scripts/lib/jsonc\.mjs\|scripts/lib/jsonc\.test\.mjs' "preflight agent contracts must dispatch devcontainer contracts for .devcontainer, JSONC helper, JSONC tests, and script changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'docker/Dockerfile\|package\.json\|package-lock\.json\|scripts/docker-workspace-manifests\.test\.sh' "preflight agent contracts must dispatch Docker workspace manifest contracts for Docker/npm manifest changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'web/package\.json\|packages/\*/package\.json\|apps/\*/package\.json' "preflight agent contracts must dispatch Docker workspace manifest contracts for workspace package manifest changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'go\.mod\|docker/Dockerfile\|docker/Dockerfile\.supervisor\|docker/Dockerfile\.oidc-test-issuer\|\.devcontainer/Dockerfile\|scripts/go-mod-version\.test\.sh' "preflight agent contracts must dispatch Go toolchain/runtime pin contracts for all runtime pin sources" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'internal/db/migrations/\*\.sql' "preflight agent contracts must dispatch DB portability policy checks for migration SQL changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'docs/adr/0003-database-portability-strategy\.md\|docs/db-portability/migration-rules\.md\|\.llm/skills/platform-invariants/SKILL\.md' "preflight agent contracts must dispatch DB portability policy checks for portability docs/invariant changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/check-db-portability-policy\.sh\|scripts/check-db-portability-policy\.test\.sh' "preflight agent contracts must dispatch DB portability policy checks for policy script changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/lib/contract-assertions\.sh' "preflight agent contracts must dispatch contract-assertions lib self-test when the shared library changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/lint-shell-files\.sh' "preflight agent contracts must dispatch shell lint contracts when shell lint helper wiring changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/preflight-shell-lint\.sh' "preflight agent contracts must dispatch shell lint contracts when preflight shell lint wiring changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file 'scripts/dev-deps-up\.sh\|scripts/dev-deps\.test\.sh\|scripts/dev-deps-otel-required\.test\.sh' "preflight agent contracts must dispatch focused dev-deps launcher tests for launcher/test changes" "$PREFLIGHT_SCRIPT"
assert_pattern_in_file '\.llm/skills/dev-launcher-contracts/SKILL\.md\|\.llm/skills/quick-launch-dev/SKILL\.md\|\.llm/skills/quick-launch-dev-troubleshooting/SKILL\.md\|\.llm/skills/dependency-autohost/SKILL\.md\|\.llm/skills/otel-first-logging/SKILL\.md' "preflight agent contracts must dispatch focused dev-deps launcher tests for launcher guidance changes" "$PREFLIGHT_SCRIPT"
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

assign_preflight_agent_temp_file preflight_lint_log "preflight script lint log temp file must be creatable"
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
    mkdir -p "$(dirname "$path")"

    case "$path" in
        *.mjs)
            cat > "$path" <<'EOF'
#!/usr/bin/env node
import fs from 'node:fs';
import path from 'node:path';

if (!process.env.TMP_CONTRACT_LOG) {
    console.error('TMP_CONTRACT_LOG is required');
    process.exit(1);
}

fs.appendFileSync(process.env.TMP_CONTRACT_LOG, `${path.basename(process.argv[1])}\n`);
EOF
            ;;
        *)
            cat > "$path" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

: "${TMP_CONTRACT_LOG:?TMP_CONTRACT_LOG is required}"
echo "$(basename "$0")" >> "$TMP_CONTRACT_LOG"
EOF
            ;;
    esac

    chmod +x "$path"
}

stub_preflight_contract_scripts() {
    local preflight_script="$1"
    local repo_root="$2"
    local rel_path=""
    local readonly_script_re=""
    local readonly_script_capture=""

    # shellcheck disable=SC2016
    readonly_script_re='^readonly [A-Z0-9_]+_SCRIPT="\$REPO_ROOT/scripts/[^"]+"$'
    # shellcheck disable=SC2016
    readonly_script_capture='s#^readonly [A-Z0-9_]+_SCRIPT="\$REPO_ROOT/(scripts/[^"]+)"$#\1#'

    while IFS= read -r rel_path; do
        if [[ -z "$rel_path" ]]; then
            continue
        fi

        stub_contract_script "$repo_root/$rel_path"
    done < <(
        grep -E "$readonly_script_re" "$preflight_script" \
            | sed -E "$readonly_script_capture" \
            | sort -u
    )
}

stub_preflight_make_targets() {
    local preflight_script="$1"
    local makefile_path="$2"
    local target=""
    local target_count=0
    local targets=()

    while IFS= read -r target; do
        if [[ -z "$target" ]]; then
            continue
        fi

        targets+=("$target")
        target_count=$((target_count + 1))
    done < <(
        sed -n 's/^[[:space:]]*run_make_target_if_needed[[:space:]]*"[^"]*"[[:space:]]*"\([^"]*\)".*$/\1/p' "$preflight_script" \
            | sort -u
    )

    if [[ "$target_count" -eq 0 ]]; then
        fail "preflight fixture could not extract Make targets from $preflight_script"
    fi

    # lint-skill-sizes is invoked directly (not via run_make_target_if_needed),
    # so keep it in sync here to avoid fixture drift when .llm paths are tested.
    if [[ " ${targets[*]} " != *" lint-skill-sizes "* ]]; then
        targets+=("lint-skill-sizes")
    fi

    {
        printf '.PHONY:'
        for target in "${targets[@]}"; do
            printf ' %s' "$target"
        done
        printf '\n'

        for target in "${targets[@]}"; do
            printf '%s:\n' "$target"
            # shellcheck disable=SC2016
            printf '\t@echo "%s" >> $${TMP_CONTRACT_LOG}\n' "$target"
        done
    } > "$makefile_path"
}

stub_preflight_npm_scripts() {
    local preflight_script="$1"
    local package_json_path="$2"
    local script_name=""
    local script_count=0
    local scripts=()
    local idx=0
    local total=0
    local comma=""

    while IFS= read -r script_name; do
        if [[ -z "$script_name" ]]; then
            continue
        fi

        scripts+=("$script_name")
        script_count=$((script_count + 1))
    done < <(
        sed -n 's/^[[:space:]]*run_npm_script_if_needed[[:space:]]*"[^"]*"[[:space:]]*"\([^"]*\)".*$/\1/p' "$preflight_script" \
            | sort -u
    )

    if [[ "$script_count" -eq 0 ]]; then
        fail "preflight fixture could not extract npm scripts from $preflight_script"
    fi

    total=${#scripts[@]}
    {
        printf '{\n'
        printf '  "scripts": {\n'
        for script_name in "${scripts[@]}"; do
            idx=$((idx + 1))
            comma=","
            if [[ "$idx" -eq "$total" ]]; then
                comma=""
            fi
            # shellcheck disable=SC2016
            printf '    "%s": "printf '\''%%s\\n'\'' %s >> \\"$TMP_CONTRACT_LOG\\""%s\n' "$script_name" "$script_name" "$comma"
        done
        printf '  }\n'
        printf '}\n'
    } > "$package_json_path"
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
    log=""
    assign_preflight_agent_temp_file log "preflight fixture output log temp file must be creatable"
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

assign_preflight_agent_temp_dir tmp_repo "preflight agent fixture repo temp dir must be creatable" "${TMPDIR:-/tmp}/preflight-agent-contracts-XXXXXX"
assign_preflight_agent_temp_file contract_log "preflight contract dispatch log temp file must be creatable" "${TMPDIR:-/tmp}/preflight-agent-contracts-log-XXXXXX"
assign_preflight_agent_temp_file tool_dispatch_log "preflight tool dispatch log temp file must be creatable" "${TMPDIR:-/tmp}/preflight-agent-contracts-dispatch-XXXXXX"
trap 'rm -rf "$tmp_repo"; rm -f "$contract_log" "$tool_dispatch_log"' EXIT INT TERM

mkdir -p "$tmp_repo/scripts" "$tmp_repo/.llm" "$tmp_repo/.githooks" "$tmp_repo/.github/workflows"
cp "$PREFLIGHT_SCRIPT" "$tmp_repo/scripts/preflight-agent-contracts.sh"
chmod +x "$tmp_repo/scripts/preflight-agent-contracts.sh"

stub_preflight_contract_scripts "$tmp_repo/scripts/preflight-agent-contracts.sh" "$tmp_repo"

# NOTE: The calls above generate dispatch-target stubs directly from
# readonly *_SCRIPT declarations in preflight-agent-contracts.sh.
# The files below are fixture infrastructure helpers that are intentionally
# manual because they are support dependencies, not dispatch targets.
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

stub_preflight_make_targets "$tmp_repo/scripts/preflight-agent-contracts.sh" "$tmp_repo/Makefile"

cat > "$tmp_repo/.llm/context.md" <<'EOF'
# baseline
EOF
cat > "$tmp_repo/PLAN.md" <<'EOF'
# Plan
EOF
mkdir -p "$tmp_repo/.llm/skills/dev-launcher-contracts" "$tmp_repo/.llm/skills/otel-first-logging"
cat > "$tmp_repo/.llm/skills/dev-launcher-contracts/SKILL.md" <<'EOF'
# baseline
EOF
cat > "$tmp_repo/.llm/skills/otel-first-logging/SKILL.md" <<'EOF'
# baseline
EOF
mkdir -p "$tmp_repo/.llm/skills/platform-invariants"
cat > "$tmp_repo/.llm/skills/platform-invariants/SKILL.md" <<'EOF'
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
cat > "$tmp_repo/scripts/verify-windows-release-archives.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
cat > "$tmp_repo/.yamllint" <<'EOF'
extends: default
EOF
cat > "$tmp_repo/scripts/check-workflows.sh" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
for backend_script in list-backend-packages.sh run-backend-ci-tests.sh run-backend-ci-check.sh; do
    cat > "$tmp_repo/scripts/$backend_script" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
    chmod +x "$tmp_repo/scripts/$backend_script"
done
printf '%s\n' 'export {};' > "$tmp_repo/scripts/check-expo-sdk-dependencies.mjs"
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
cat > "$tmp_repo/scripts/check-design-system-contracts.test.mjs" <<'EOF'
#!/usr/bin/env node
process.exit(0);
EOF
cat > "$tmp_repo/scripts/check-plan-aws-lowcost.mjs" <<'EOF'
#!/usr/bin/env node
process.exit(0);
EOF
cat > "$tmp_repo/scripts/check-plan-aws-lowcost.test.mjs" <<'EOF'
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
cat > "$tmp_repo/scripts/lib/jsonc.mjs" <<'EOF'
export const parseJsonc = (source) => JSON.parse(source);
EOF
cat > "$tmp_repo/scripts/lib/jsonc.test.mjs" <<'EOF'
#!/usr/bin/env node
process.exit(0);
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
cat > "$tmp_repo/docker/Dockerfile.supervisor" <<'EOF'
FROM scratch
EOF
cat > "$tmp_repo/docker/Dockerfile.oidc-test-issuer" <<'EOF'
FROM scratch
EOF
cat > "$tmp_repo/go.mod" <<'EOF'
module example.com/preflight-fixture

go 1.26
toolchain go1.26.4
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
stub_preflight_npm_scripts "$tmp_repo/scripts/preflight-agent-contracts.sh" "$tmp_repo/package.json"

pushd "$tmp_repo" >/dev/null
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

    mkdir -p .llm/skills/test-skill
    echo "# skill" > .llm/skills/test-skill/SKILL.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for .llm/skills changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for .llm/skills changes"
    assert_log_contains "$contract_log" "lint-skill-sizes" "preflight agent contracts must run LLM file size checks for .llm/skills changes"
    assert_log_contains "$contract_log" "lint-llm-instructions" "preflight agent contracts must run skills-index mirror lint for .llm/skills changes"
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for .llm/skills-only changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf .llm/skills/test-skill/SKILL.md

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

    echo "# portability invariant edit" >> .llm/skills/platform-invariants/SKILL.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for DB portability invariant changes"
    assert_log_contains "$contract_log" "check-db-portability-policy" "preflight agent contracts must run DB portability policy checks for platform-invariants SKILL.md changes"

    git reset --hard HEAD >/dev/null 2>&1

    # PLAN.md is a remaining-work backlog and no longer anchors the DB
    # portability strategy, so editing it must run the PLAN contracts without
    # dragging in the portability policy gate.
    echo "# plan edit" >> PLAN.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for PLAN.md changes"
    assert_log_contains "$contract_log" "lint-plan-aws-lowcost" "preflight agent contracts must run PLAN low-cost AWS checks for PLAN.md changes"
    assert_log_contains "$contract_log" "test-plan-aws-lowcost" "preflight agent contracts must run PLAN low-cost AWS unit tests for PLAN.md changes"
    assert_log_contains "$contract_log" "lint-plan-leanness" "preflight agent contracts must run PLAN leanness checks for PLAN.md changes"
    assert_log_contains "$contract_log" "test-plan-leanness" "preflight agent contracts must run PLAN leanness unit tests for PLAN.md changes"
    assert_log_not_contains "$contract_log" "check-db-portability-policy" "preflight agent contracts should not run DB portability policy checks for PLAN.md changes"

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
    assert_log_contains "$contract_log" "check-design-system-contracts.mjs" "preflight agent contracts must run design-system contracts for Makefile wiring changes"
    assert_log_contains "$contract_log" "test-design-system-contracts" "preflight agent contracts must run design-system contract unit tests for Makefile wiring changes"
    assert_log_contains "$contract_log" "lint-plan-aws-lowcost" "preflight agent contracts must run PLAN low-cost AWS checks for Makefile wiring changes"
    assert_log_contains "$contract_log" "test-plan-aws-lowcost" "preflight agent contracts must run PLAN low-cost AWS unit tests for Makefile wiring changes"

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
    assert_log_contains "$contract_log" "lint-plan-aws-lowcost" "preflight agent contracts must run PLAN low-cost AWS checks for package.json wiring changes"
    assert_log_contains "$contract_log" "test-plan-aws-lowcost" "preflight agent contracts must run PLAN low-cost AWS unit tests for package.json wiring changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "// PLAN low-cost AWS checker edit" >> scripts/check-plan-aws-lowcost.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for PLAN low-cost AWS checker changes"
    assert_log_contains "$contract_log" "lint-plan-aws-lowcost" "preflight agent contracts must run PLAN low-cost AWS checks for checker changes"
    assert_log_contains "$contract_log" "test-plan-aws-lowcost" "preflight agent contracts must run PLAN low-cost AWS unit tests for checker changes"

    git reset --hard HEAD >/dev/null 2>&1

    mkdir -p internal/settings
    echo "package settings" > internal/settings/sample_registry.go
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for settings registry changes"
    assert_log_contains "$contract_log" "lint-settings-registry-mirror.sh" "preflight agent contracts must run the settings-registry mirror lint for internal/settings changes"
    assert_log_not_contains "$contract_log" "lint-postgres-contract-step-mirror.sh" "preflight agent contracts should not run the Postgres mirror lint for settings-only changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf internal/settings

    mkdir -p design-system
    cat > design-system/contract-source.jsx <<'EOF'
export const designSystemContract = true;
EOF
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for design-system source changes"
    assert_log_contains "$contract_log" "check-design-system-contracts.mjs" "preflight agent contracts must run design-system contracts for design-system source changes"
    assert_log_contains "$contract_log" "test-design-system-contracts" "preflight agent contracts must run design-system contract unit tests for design-system source changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf design-system

    echo "// design-system contract test edit" >> scripts/check-design-system-contracts.test.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for design-system contract unit-test changes"
    assert_log_contains "$contract_log" "check-design-system-contracts.mjs" "preflight agent contracts must run design-system contracts for design-system contract unit-test changes"
    assert_log_contains "$contract_log" "test-design-system-contracts" "preflight agent contracts must run design-system contract unit tests for design-system contract unit-test changes"

    git reset --hard HEAD >/dev/null 2>&1

    mkdir -p web/src
    echo "export const productionDesignSystemProbe = true;" > web/src/design-system-probe.ts
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for production source changes"
    assert_log_contains "$contract_log" "check-design-system-contracts.mjs" "preflight agent contracts must run design-system contracts for production source changes"
    assert_log_contains "$contract_log" "test-design-system-contracts" "preflight agent contracts must run design-system contract unit tests for production source changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf web/src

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

    echo "# ci update" >> .github/workflows/ci.yml
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for CI workflow changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for CI workflow changes"
    assert_log_contains "$contract_log" "lint-workflows" "preflight agent contracts must run workflow lint for CI workflow changes"
    assert_log_contains "$contract_log" "lint-plan-aws-lowcost" "preflight agent contracts must run PLAN low-cost AWS checks for CI workflow changes"
    assert_log_contains "$contract_log" "test-plan-aws-lowcost" "preflight agent contracts must run PLAN low-cost AWS unit tests for CI workflow changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# release update" >> .github/workflows/release.yml
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for release workflow changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for release workflow changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for release workflow changes"
    assert_log_contains "$contract_log" "lint-workflows" "preflight agent contracts must run workflow lint for release workflow changes"
    assert_log_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts must run release contracts for release workflow changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# verifier update" >> scripts/verify-windows-release-archives.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for archive verifier changes"
    assert_log_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts must run release contracts for archive verifier changes"

    git restore -- scripts/verify-windows-release-archives.sh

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

    # Type-changed entries (git diff-filter T) must dispatch like regular edits.
    cat > scripts/check-workflows-symlink-target.sh <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
    chmod +x scripts/check-workflows-symlink-target.sh
    rm -f scripts/check-workflows.sh
    ln -s ./check-workflows-symlink-target.sh scripts/check-workflows.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for workflow lint helper type changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for workflow helper type changes"
    assert_log_contains "$contract_log" "lint-workflows" "preflight agent contracts must run workflow lint for workflow helper type changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -f scripts/check-workflows-symlink-target.sh

    echo "// semantic guard update" >> scripts/check-ci-workflow-guards.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for CI workflow semantic guard changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for CI workflow semantic guard changes"
    assert_log_contains "$contract_log" "test-esm-entrypoint-contracts" "preflight agent contracts must run ESM entrypoint contracts for mjs script changes"
    assert_log_not_contains "$contract_log" "lint-workflows" "preflight agent contracts should not run workflow lint for CI workflow semantic guard-only changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for CI workflow semantic guard-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    for backend_script in scripts/list-backend-packages.sh scripts/run-backend-ci-tests.sh scripts/run-backend-ci-check.sh; do
        echo "# backend CI script update" >> "$backend_script"
        : > "$contract_log"
        run_preflight "preflight agent contracts must pass for $backend_script changes"
        assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for $backend_script changes"
        assert_log_not_contains "$contract_log" "lint-workflows" "preflight agent contracts should not run workflow YAML lint for $backend_script changes"
        git restore -- "$backend_script"
    done

    echo "// Expo SDK check update" >> scripts/check-expo-sdk-dependencies.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for Expo SDK check changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for Expo SDK check changes"
    assert_log_not_contains "$contract_log" "lint-workflows" "preflight agent contracts should not run workflow YAML lint for Expo SDK check changes"
    git restore -- scripts/check-expo-sdk-dependencies.mjs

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

    # The public-export contract script and the exclusion manifest are new
    # in the O5 PR, so these fixtures may run while they are untracked or
    # staged-only. Both save the exact pre-case bytes and restore them
    # without `git reset --hard`, which would delete staged-only files.
    public_export_contract_backup=""
    assign_preflight_agent_temp_file public_export_contract_backup \
        "public-export contract backup temp file must be creatable"
    cp scripts/public-export-contracts.test.sh "$public_export_contract_backup"
    echo "# public-export contract update" >> scripts/public-export-contracts.test.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for public-export contract changes"
    assert_log_contains "$contract_log" "public-export-contracts.test.sh" "preflight agent contracts must run public-export contracts for public-export contract changes"
    assert_log_contains "$contract_log" "public-export-contracts-unit.test.sh" "preflight agent contracts must run public-export behavior tests for public-export contract changes"
    git restore -- scripts/public-export-contracts.test.sh 2>/dev/null || true
    cp "$public_export_contract_backup" scripts/public-export-contracts.test.sh
    rm -f "$public_export_contract_backup"

    public_export_manifest_backup=""
    assign_preflight_agent_temp_file public_export_manifest_backup \
        "public-export manifest backup temp file must be creatable"
    cp public-export.manifest "$public_export_manifest_backup" 2>/dev/null || true
    echo "# exclusion manifest update" >> public-export.manifest
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for exclusion-manifest changes"
    assert_log_contains "$contract_log" "public-export-contracts.test.sh" "preflight agent contracts must run public-export contracts for manifest changes"
    assert_log_contains "$contract_log" "public-export-contracts-unit.test.sh" "preflight agent contracts must run public-export behavior tests for manifest changes"
    git restore -- public-export.manifest 2>/dev/null || true
    if [[ -s "$public_export_manifest_backup" ]]; then
        cp "$public_export_manifest_backup" public-export.manifest
    else
        rm -f public-export.manifest
    fi
    rm -f "$public_export_manifest_backup"

    echo "# release docker update" >> docker/Dockerfile
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for Docker release image changes"
    assert_log_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts must run release contracts for Docker release image changes"
    assert_log_contains "$contract_log" "docker-workspace-manifests.test.sh" "preflight agent contracts must run Docker workspace manifest contracts for Docker image changes"
    assert_log_contains "$contract_log" "go-mod-version.test.sh" "preflight agent contracts must run Go toolchain/runtime pin contracts for Docker image changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# supervisor docker update" >> docker/Dockerfile.supervisor
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for supervisor Docker image changes"
    assert_log_contains "$contract_log" "go-mod-version.test.sh" "preflight agent contracts must run Go toolchain/runtime pin contracts for supervisor Docker image changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# test issuer docker update" >> docker/Dockerfile.oidc-test-issuer
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for test OIDC issuer Docker image changes"
    assert_log_contains "$contract_log" "go-mod-version.test.sh" "preflight agent contracts must run Go toolchain/runtime pin contracts for test OIDC issuer Docker image changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# go toolchain contract update" >> scripts/go-mod-version.test.sh
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for Go toolchain contract changes"
    assert_log_contains "$contract_log" "go-mod-version.test.sh" "preflight agent contracts must run Go toolchain/runtime pin contracts for contract self-test changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "// go.mod toolchain update" >> go.mod
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for go.mod changes"
    assert_log_contains "$contract_log" "go-mod-version.test.sh" "preflight agent contracts must run Go toolchain/runtime pin contracts for go.mod changes"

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

    echo "# otel guidance edit" >> .llm/skills/otel-first-logging/SKILL.md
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

    echo "// mobile bundle check update" >> scripts/check-mobile-bundle.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for mobile bundle check changes"
    assert_log_contains "$contract_log" "check:mobile-bundle" "preflight agent contracts must run the mobile bundle check when the check changes"
    assert_log_contains "$contract_log" "test:mobile-bundle" "preflight agent contracts must run the mobile bundle check tests when the check changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -f scripts/check-mobile-bundle.mjs

    mkdir -p apps/mobile
    echo '{"expo":{"name":"lit-ledger"}}' > apps/mobile/app.json
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for Expo app config changes"
    assert_log_contains "$contract_log" "check:mobile-bundle" "preflight agent contracts must run the mobile bundle check when the Expo app config changes"

    git reset --hard HEAD >/dev/null 2>&1
    rm -rf apps

    echo "// devcontainer update" >> .devcontainer/devcontainer.json
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for .devcontainer changes"
    assert_log_contains "$contract_log" "test-devcontainer-contracts" "preflight agent contracts must run the full devcontainer contract target for .devcontainer changes"
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for .devcontainer-only changes"
    assert_log_not_contains "$contract_log" "dependabot-contracts.test.sh" "preflight agent contracts should not run dependabot contracts for .devcontainer-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    mkdir -p .codex
    printf '[mcp_servers.github]\n' > .codex/config.toml
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for Codex MCP config changes"
    assert_log_contains "$contract_log" "test-devcontainer-contracts" "preflight agent contracts must run devcontainer contracts for Codex MCP config changes"
    rm .codex/config.toml

    echo "# devcontainer Dockerfile update" >> .devcontainer/Dockerfile
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for .devcontainer Dockerfile changes"
    assert_log_contains "$contract_log" "test-devcontainer-contracts" "preflight agent contracts must run the full devcontainer contract target for .devcontainer Dockerfile changes"
    assert_log_contains "$contract_log" "go-mod-version.test.sh" "preflight agent contracts must run Go toolchain/runtime pin contracts for .devcontainer Dockerfile changes"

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

    echo "// jsonc helper update" >> scripts/lib/jsonc.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for JSONC helper changes"
    assert_log_contains "$contract_log" "test-devcontainer-contracts" "preflight agent contracts must run the full devcontainer contract target for JSONC helper changes"
    assert_log_contains "$contract_log" "test-esm-entrypoint-contracts" "preflight agent contracts must run ESM entrypoint contracts for JSONC helper changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "// jsonc parser tests update" >> scripts/lib/jsonc.test.mjs
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for JSONC parser test changes"
    assert_log_contains "$contract_log" "test-devcontainer-contracts" "preflight agent contracts must run the full devcontainer contract target for JSONC parser test changes"
    assert_log_contains "$contract_log" "test-esm-entrypoint-contracts" "preflight agent contracts must run ESM entrypoint contracts for JSONC parser test changes"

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
    echo "# launcher contract update" >> .llm/skills/dev-launcher-contracts/SKILL.md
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
popd >/dev/null

contract_finish
