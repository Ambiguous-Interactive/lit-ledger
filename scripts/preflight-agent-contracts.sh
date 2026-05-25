#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

readonly WORKFLOW_CONTRACT_SCRIPT="$REPO_ROOT/scripts/workflow-contracts.test.sh"
readonly RELEASE_CONTRACT_SCRIPT="$REPO_ROOT/scripts/release-contracts.test.sh"
readonly CHANGELOG_CONTRACT_SCRIPT="$REPO_ROOT/scripts/changelog-contracts.test.sh"
readonly HOOK_PREFLIGHT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/hook-preflight-contracts.test.sh"
readonly DEPENDABOT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/dependabot-contracts.test.sh"
readonly DEVCONTAINER_CONTRACT_SCRIPT="$REPO_ROOT/scripts/devcontainer-contracts.test.sh"
readonly DOCKER_WORKSPACE_MANIFESTS_CONTRACT_SCRIPT="$REPO_ROOT/scripts/docker-workspace-manifests.test.sh"
readonly CONTRACT_ASSERTIONS_LIB_SCRIPT="$REPO_ROOT/scripts/contract-assertions-lib.test.sh"
readonly SHELL_LINT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/shell-lint-contracts.test.sh"
readonly STAT_CARD_LINT_SELF_TEST_SCRIPT="$REPO_ROOT/scripts/lint-stat-card-link.test.sh"
readonly LLM_CONTEXT_TEST_REFS_SCRIPT="$REPO_ROOT/scripts/llm-context-test-refs.test.sh"
readonly DEV_DEPS_OTEL_REQUIRED_TEST_SCRIPT="$REPO_ROOT/scripts/dev-deps-otel-required.test.sh"
readonly RULESET_CONTRACT_SCRIPT="$REPO_ROOT/scripts/ruleset-contracts.test.sh"
readonly RULESET_STATUS_CHECKS_TEST_SCRIPT="$REPO_ROOT/scripts/ruleset-status-checks.test.sh"
readonly APPLY_RULESETS_TEST_SCRIPT="$REPO_ROOT/scripts/apply-rulesets.test.sh"

append_unique_path() {
    local candidate="$1"
    local existing

    for existing in "${changed_paths[@]}"; do
        if [[ "$existing" == "$candidate" ]]; then
            return 0
        fi
    done

    changed_paths+=("$candidate")
}

collect_changed_paths() {
    local path=""

    while IFS= read -r -d '' path; do
        append_unique_path "$path"
    done < <(git -C "$REPO_ROOT" diff --name-only -z --diff-filter=ACMRD)

    while IFS= read -r -d '' path; do
        append_unique_path "$path"
    done < <(git -C "$REPO_ROOT" diff --name-only -z --cached --diff-filter=ACMRD)

    while IFS= read -r -d '' path; do
        append_unique_path "$path"
    done < <(git -C "$REPO_ROOT" ls-files --others --exclude-standard -z)
}

is_changelog_contract_path() {
    local path="$1"
    # Keep .llm/* broad so instruction/index drift still revalidates changelog guardrails.
    case "$path" in
        .github/workflows/ci.yml|.github/workflows/release.yml|.githooks/pre-commit|.githooks/pre-push|scripts/check-changelog.sh|scripts/stage-safe.sh|scripts/changelog-contracts.test.sh|.llm/*|package.json|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_workflow_contract_path() {
    local path="$1"
    case "$path" in
        .github/workflows/*|.github/dependabot.yml|.yamllint|scripts/check-workflows.sh|scripts/workflow-contracts.test.sh|scripts/check-ci-workflow-guards.mjs|scripts/check-ci-workflow-guards.test.mjs|scripts/check-live-required-check.mjs|scripts/check-live-required-check.test.mjs)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_workflow_lint_path() {
    local path="$1"
    case "$path" in
        .github/workflows/*|.github/dependabot.yml|.yamllint|scripts/check-workflows.sh|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_release_contract_path() {
    local path="$1"
    # check-changelog.sh intentionally appears in both changelog/release matchers.
    case "$path" in
        .github/workflows/release.yml|.goreleaser.yml|docker/Dockerfile|scripts/release-contracts.test.sh|scripts/check-changelog.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_hook_preflight_contract_path() {
    local path="$1"
    case "$path" in
        .githooks/pre-commit|.githooks/pre-push|scripts/hook-change-categories.sh|scripts/hook-preflight-contracts.test.sh|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_dependabot_contract_path() {
    local path="$1"
    case "$path" in
        .github/dependabot.yml|web/package.json|package.json|scripts/dependabot-contracts.test.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_devcontainer_contract_path() {
    local path="$1"
    case "$path" in
        .devcontainer/*|scripts/devcontainer-contracts.test.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_docker_workspace_manifest_contract_path() {
    local path="$1"
    case "$path" in
        docker/Dockerfile|package.json|package-lock.json|scripts/docker-workspace-manifests.test.sh)
            return 0
            ;;
        web/package.json|packages/*/package.json|apps/*/package.json)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_shell_lint_contract_path() {
    local path="$1"
    # Any change to shell-lint guardrails or their wiring should re-run
    # shell-lint contracts before staging so parser/wiring regressions
    # surface during preflight instead of at hook-time.
    #
    # Additionally, any change to a tracked `scripts/*.sh` or
    # `.devcontainer/*.sh` file triggers the shell-lint contract suite —
    # the suite now scans every tracked `scripts/*.sh`,
    # `.githooks/pre-commit`, `.githooks/pre-push`, and `.devcontainer/*.sh`
    # for the broken-PIPESTATUS shape (via
    # `assert_no_consecutive_pipestatus_reads`), and `make lint-dev-scripts`
    # which it invokes already shellcheck-lints every shell file
    # repo-wide, so widening the trigger is consistent and catches the
    # broken-PIPESTATUS shape at preflight time instead of only at CI.
    case "$path" in
        scripts/lint-shell-files.sh|scripts/preflight-shell-lint.sh|scripts/shell-lint-contracts.test.sh|scripts/hook-change-categories.test.sh|.githooks/pre-commit|.githooks/pre-push|Makefile|package.json)
            return 0
            ;;
        scripts/*.sh)
            return 0
            ;;
        .devcontainer/*.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_contract_assertions_lib_path() {
    local path="$1"
    # Any change to the contract-assertions library or its self-test must
    # re-run the lib self-test so a regression in grep-error fail-closed
    # behavior (or in the awk guard detector) surfaces before staging.
    case "$path" in
        scripts/lib/contract-assertions.sh|scripts/contract-assertions-lib.test.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_llm_size_contract_path() {
    local path="$1"
    # In bash `case`, `*` can match `/`, so `.llm/*.md` already covers
    # nested markdown files such as `.llm/skills/foo.md`.
    # Keep a single branch to avoid SC2221/SC2222 overlap regressions.
    case "$path" in
        .llm/*.md)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_llm_context_test_refs_path() {
    local path="$1"
    # Any change to .llm/context.md (which pins specific Go contract-test
    # filenames into its rule list) or to a repo *_test.go file must
    # re-run the cross-reference check so a rename that breaks the doc
    # pointer surfaces before staging.
    case "$path" in
        .llm/context.md|scripts/llm-context-test-refs.test.sh)
            return 0
            ;;
        *_test.go)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_stat_card_lint_path() {
    local path="$1"
    # Phase 5 clickability rails: when the stat-card belt-guard, its
    # self-test, the ESLint rule, the shared density-caps constant, the
    # detail-page-requires-backlink rule, or any of the new Vitest /
    # Playwright contracts change, re-run the belt-guard self-test so a
    # regression in the grep patterns / exemption logic surfaces before
    # staging. The ESLint rules and Vitest/Playwright files are exercised
    # by the normal `npm run lint` / `vitest run` / `playwright test`
    # invocations; this preflight is narrowly scoped to the shell belt.
    case "$path" in
        scripts/lint-stat-card-link.sh|scripts/lint-stat-card-link.test.sh)
            return 0
            ;;
        web/eslint-rules/stat-card-must-link.js|web/eslint-rules/detail-page-requires-backlink.js)
            return 0
            ;;
        web/eslint-rules/dashboard-density-cap.js|web/eslint-rules/dashboard-density-caps.js)
            return 0
            ;;
        web/src/__tests__/stat-card-link-contract.test.tsx|web/src/__tests__/route-reachability.test.tsx)
            return 0
            ;;
        web/src/__tests__/dashboard-density.test.tsx|web/src/__tests__/dashboard-states-navigable.test.tsx)
            return 0
            ;;
        web/e2e/dashboard-clickability.spec.ts|web/e2e/book-to-contact-one-click.spec.ts)
            return 0
            ;;
        web/e2e/detail-page-backlink.spec.ts|web/e2e/a11y-regression.spec.ts)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_dev_deps_launcher_contract_path() {
    local path="$1"
    # Dev-deps launcher changes have several mocked-docker test paths. Run the
    # focused OTEL hard-prereq wrapper test during early agent preflight so
    # stale launcher shims surface before the full pre-commit reliability gate.
    case "$path" in
        scripts/dev.sh|scripts/dev.test.sh|scripts/dev-deps-up.sh|scripts/dev-deps.test.sh|scripts/dev-deps-otel-required.test.sh)
            return 0
            ;;
        scripts/lib/dev-deps-runtime.sh|scripts/lib/otel-bundled-env.sh)
            return 0
            ;;
        scripts/dep-state-init.sh|scripts/dep-state-init.test.sh|scripts/dev-deps-doctor.sh)
            return 0
            ;;
        docker/docker-compose.yml|docker/docker-compose.dev-deps.yml|docker/docker-compose.dependencies.yml)
            return 0
            ;;
        .llm/skills/dev-launcher-contracts.md|.llm/skills/quick-launch-dev.md|.llm/skills/quick-launch-dev-troubleshooting.md|.llm/skills/dependency-autohost.md|.llm/skills/otel-first-logging.md)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_ruleset_contract_path() {
    local path="$1"
    case "$path" in
        .github/rulesets/*.json|.github/workflows/ci.yml)
            return 0
            ;;
        scripts/apply-rulesets.sh|scripts/apply-rulesets.test.sh)
            return 0
            ;;
        scripts/ruleset-contracts.test.sh|scripts/ruleset-status-checks.test.sh|scripts/check-live-required-check.mjs|scripts/check-live-required-check.test.mjs)
            return 0
            ;;
        scripts/lib/ruleset-status-checks.sh)
            return 0
            ;;
        .llm/skills/ci-single-gate.md|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

run_contract_if_needed() {
    local enabled="$1"
    local script_path="$2"
    local label="$3"

    if [[ "$enabled" != "true" ]]; then
        return 0
    fi

    if [[ ! -f "$script_path" ]]; then
        echo "missing $script_path" >&2
        exit 1
    fi

    echo "Running $label..."
    bash "$script_path"
}

run_make_target_if_needed() {
    local enabled="$1"
    local target="$2"
    local label="$3"

    if [[ "$enabled" != "true" ]]; then
        return 0
    fi

    echo "Running $label..."
    make -C "$REPO_ROOT" "$target"
}

main() {
    local changed_path=""
    local run_changelog_contracts=false
    local run_workflow_contracts=false
    local run_workflow_lint=false
    local run_release_contracts=false
    local run_hook_preflight_contracts=false
    local run_dependabot_contracts=false
    local run_devcontainer_contracts=false
    local run_docker_workspace_manifest_contracts=false
    local run_contract_assertions_lib=false
    local run_shell_lint_contracts=false
    local run_llm_size_contracts=false
    local run_stat_card_lint_self_test=false
    local run_llm_context_test_refs=false
    local run_dev_deps_otel_required_test=false
    local run_ruleset_contracts=false

    changed_paths=()
    collect_changed_paths

    if [[ ${#changed_paths[@]} -eq 0 ]]; then
        echo "No changed files detected for preflight guardrail contract checks"
        return 0
    fi

    for changed_path in "${changed_paths[@]}"; do
        if is_changelog_contract_path "$changed_path"; then
            run_changelog_contracts=true
        fi
        if is_workflow_contract_path "$changed_path"; then
            run_workflow_contracts=true
        fi
        if is_workflow_lint_path "$changed_path"; then
            run_workflow_lint=true
        fi
        if is_release_contract_path "$changed_path"; then
            run_release_contracts=true
        fi
        if is_hook_preflight_contract_path "$changed_path"; then
            run_hook_preflight_contracts=true
        fi
        if is_dependabot_contract_path "$changed_path"; then
            run_dependabot_contracts=true
        fi
        if is_devcontainer_contract_path "$changed_path"; then
            run_devcontainer_contracts=true
        fi
        if is_docker_workspace_manifest_contract_path "$changed_path"; then
            run_docker_workspace_manifest_contracts=true
        fi
        if is_contract_assertions_lib_path "$changed_path"; then
            run_contract_assertions_lib=true
        fi
        if is_shell_lint_contract_path "$changed_path"; then
            run_shell_lint_contracts=true
        fi
        if is_llm_size_contract_path "$changed_path"; then
            run_llm_size_contracts=true
        fi
        if is_stat_card_lint_path "$changed_path"; then
            run_stat_card_lint_self_test=true
        fi
        if is_llm_context_test_refs_path "$changed_path"; then
            run_llm_context_test_refs=true
        fi
        if is_dev_deps_launcher_contract_path "$changed_path"; then
            run_dev_deps_otel_required_test=true
        fi
        if is_ruleset_contract_path "$changed_path"; then
            run_ruleset_contracts=true
        fi
    done

    if [[ "$run_changelog_contracts" == false && "$run_workflow_contracts" == false && "$run_workflow_lint" == false && "$run_release_contracts" == false && "$run_hook_preflight_contracts" == false && "$run_dependabot_contracts" == false && "$run_devcontainer_contracts" == false && "$run_docker_workspace_manifest_contracts" == false && "$run_contract_assertions_lib" == false && "$run_shell_lint_contracts" == false && "$run_llm_size_contracts" == false && "$run_stat_card_lint_self_test" == false && "$run_llm_context_test_refs" == false && "$run_dev_deps_otel_required_test" == false && "$run_ruleset_contracts" == false ]]; then
        echo "No guardrail contract-sensitive file changes detected for preflight"
        return 0
    fi

    run_contract_if_needed "$run_changelog_contracts" "$CHANGELOG_CONTRACT_SCRIPT" "changelog contracts"
    run_contract_if_needed "$run_workflow_contracts" "$WORKFLOW_CONTRACT_SCRIPT" "workflow contracts"
    run_make_target_if_needed "$run_workflow_lint" "lint-workflows" "workflow YAML/action lint"
    run_contract_if_needed "$run_release_contracts" "$RELEASE_CONTRACT_SCRIPT" "release contracts"
    run_contract_if_needed "$run_hook_preflight_contracts" "$HOOK_PREFLIGHT_CONTRACT_SCRIPT" "hook preflight contracts"
    run_contract_if_needed "$run_dependabot_contracts" "$DEPENDABOT_CONTRACT_SCRIPT" "dependabot contracts"
    run_contract_if_needed "$run_devcontainer_contracts" "$DEVCONTAINER_CONTRACT_SCRIPT" "devcontainer contracts"
    run_contract_if_needed "$run_docker_workspace_manifest_contracts" "$DOCKER_WORKSPACE_MANIFESTS_CONTRACT_SCRIPT" "Docker workspace manifest contracts"
    run_contract_if_needed "$run_contract_assertions_lib" "$CONTRACT_ASSERTIONS_LIB_SCRIPT" "contract-assertions lib self-test"
    run_contract_if_needed "$run_shell_lint_contracts" "$SHELL_LINT_CONTRACT_SCRIPT" "shell lint contracts"
    run_contract_if_needed "$run_stat_card_lint_self_test" "$STAT_CARD_LINT_SELF_TEST_SCRIPT" "stat-card link belt-guard self-test"
    run_contract_if_needed "$run_llm_context_test_refs" "$LLM_CONTEXT_TEST_REFS_SCRIPT" "llm-context _test.go reference contract"
    run_contract_if_needed "$run_dev_deps_otel_required_test" "$DEV_DEPS_OTEL_REQUIRED_TEST_SCRIPT" "dev-deps OTEL hard-prereq wrapper test"
    run_contract_if_needed "$run_ruleset_contracts" "$RULESET_CONTRACT_SCRIPT" "ruleset contracts"
    run_contract_if_needed "$run_ruleset_contracts" "$RULESET_STATUS_CHECKS_TEST_SCRIPT" "ruleset status-check parser tests"
    run_contract_if_needed "$run_ruleset_contracts" "$APPLY_RULESETS_TEST_SCRIPT" "apply-rulesets tests"

    if [[ "$run_llm_size_contracts" == "true" ]]; then
        echo "Running LLM file size contracts..."
        make -C "$REPO_ROOT" lint-skill-sizes
    fi

    echo "Guardrail contract preflight passed"
}

main "$@"
