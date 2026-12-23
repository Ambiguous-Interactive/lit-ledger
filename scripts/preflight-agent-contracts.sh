#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly REPO_ROOT

readonly WORKFLOW_CONTRACT_SCRIPT="$REPO_ROOT/scripts/workflow-contracts.test.sh"
readonly ARTIFACT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/build-artifacts.test.sh"
readonly RELEASE_CONTRACT_SCRIPT="$REPO_ROOT/scripts/release-contracts.test.sh"
readonly CHANGELOG_CONTRACT_SCRIPT="$REPO_ROOT/scripts/changelog-contracts.test.sh"
readonly HOOK_PREFLIGHT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/hook-preflight-contracts.test.sh"
readonly DEPENDABOT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/dependabot-contracts.test.sh"
readonly DOCKER_WORKSPACE_MANIFESTS_CONTRACT_SCRIPT="$REPO_ROOT/scripts/docker-workspace-manifests.test.sh"
readonly GO_MOD_VERSION_CONTRACT_SCRIPT="$REPO_ROOT/scripts/go-mod-version.test.sh"
readonly CONTRACT_ASSERTIONS_LIB_SCRIPT="$REPO_ROOT/scripts/contract-assertions-lib.test.sh"
readonly SHELL_LINT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/shell-lint-contracts.test.sh"
readonly STAT_CARD_LINT_SELF_TEST_SCRIPT="$REPO_ROOT/scripts/lint-stat-card-link.test.sh"
readonly DESIGN_SYSTEM_CONTRACT_SCRIPT="$REPO_ROOT/scripts/check-design-system-contracts.mjs"
readonly LLM_CONTEXT_TEST_REFS_SCRIPT="$REPO_ROOT/scripts/llm-context-test-refs.test.sh"
readonly DEV_DEPS_OTEL_REQUIRED_TEST_SCRIPT="$REPO_ROOT/scripts/dev-deps-otel-required.test.sh"
readonly NPMRC_WORKSPACE_CONTRACT_SCRIPT="$REPO_ROOT/scripts/npmrc-workspace-contracts.test.sh"
readonly CLEAN_NODE_MODULES_CONTRACT_SCRIPT="$REPO_ROOT/scripts/clean-node-modules-contracts.test.sh"
readonly CLEAN_NODE_MODULES_BEHAVIOR_SCRIPT="$REPO_ROOT/scripts/clean-node-modules-behavior.test.sh"
readonly WORKSPACE_DEP_SPEC_CONTRACT_SCRIPT="$REPO_ROOT/scripts/workspace-dep-spec-contracts.test.sh"
readonly DEV_LAUNCHER_WORKSPACE_RESOLUTION_CONTRACT_SCRIPT="$REPO_ROOT/scripts/dev-launcher-workspace-resolution-contracts.test.sh"
readonly SETTINGS_REGISTRY_MIRROR_SCRIPT="$REPO_ROOT/scripts/lint-settings-registry-mirror.sh"
readonly POSTGRES_CONTRACT_STEP_MIRROR_SCRIPT="$REPO_ROOT/scripts/lint-postgres-contract-step-mirror.sh"
readonly DEP_IMAGE_TAGS_MIRROR_SCRIPT="$REPO_ROOT/scripts/lint-dep-image-tags-mirror.sh"
readonly RULESET_CONTRACT_SCRIPT="$REPO_ROOT/scripts/ruleset-contracts.test.sh"
readonly RULESET_STATUS_CHECKS_TEST_SCRIPT="$REPO_ROOT/scripts/ruleset-status-checks.test.sh"
readonly APPLY_RULESETS_TEST_SCRIPT="$REPO_ROOT/scripts/apply-rulesets.test.sh"
readonly PUBLISH_PUBLIC_REPO_TEST_SCRIPT="$REPO_ROOT/scripts/cutover/publish-public-repo.test.sh"
readonly EDITOR_SAFETY_CONTRACT_SCRIPT="$REPO_ROOT/scripts/editor-safety-contracts.test.sh"
readonly EXEC_BIT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/exec-bit-contracts.test.sh"
readonly EXEC_BIT_BEHAVIOR_SCRIPT="$REPO_ROOT/scripts/exec-bit-contracts-unit.test.sh"
readonly PUBLIC_EXPORT_CONTRACT_SCRIPT="$REPO_ROOT/scripts/public-export-contracts.test.sh"
readonly PUBLIC_EXPORT_BEHAVIOR_SCRIPT="$REPO_ROOT/scripts/public-export-contracts-unit.test.sh"
readonly PUBLIC_EXPORT_TREE_BEHAVIOR_SCRIPT="$REPO_ROOT/scripts/export-public-tree.test.sh"
readonly CI_SELECT_EXPORT_CONTEXT_TEST_SCRIPT="$REPO_ROOT/scripts/ci-select-export-context.test.sh"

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
    done < <(git -C "$REPO_ROOT" diff --name-only -z --diff-filter=ACMRDTU)

    while IFS= read -r -d '' path; do
        append_unique_path "$path"
    done < <(git -C "$REPO_ROOT" diff --name-only -z --cached --diff-filter=ACMRDTU)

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
        .github/workflows/*|.github/dependabot.yml|.yamllint|scripts/check-workflows.sh|scripts/workflow-contracts.test.sh|scripts/check-ci-workflow-guards.mjs|scripts/check-ci-workflow-guards.test.mjs|scripts/ci-platform-scope.mjs|scripts/ci-platform-scope.test.mjs|scripts/check-live-required-check.mjs|scripts/check-live-required-check.test.mjs|scripts/list-backend-packages.sh|scripts/run-backend-ci-tests.sh|scripts/run-backend-ci-check.sh|scripts/run-supervisor-compose-ci.sh|scripts/build-ci-artifact.sh|scripts/build-artifacts.test.sh|scripts/build-frontend-assets.sh|scripts/check-expo-sdk-dependencies.mjs)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_postgres_contract_step_path() {
    local path="$1"
    # The ci.yml Postgres-contract step regex is derived from the internal/db
    # test set, so re-verify the mirror when a workflow file OR any internal/db
    # test file changes, plus the generator command and its mirror lint. This
    # shift-left keeps default hooks guidance-only for this compiler-backed
    # mirror check.
    #
    # Scope note: discovery is TOP-LEVEL-ONLY (non-recursive os.ReadDir over
    # internal/db), so contract tests must live directly in internal/db. Exclude
    # nested subpackage test files first — bash `case` `*` spans `/`, so an
    # unqualified internal/db/*_test.go would otherwise match
    # internal/db/sub/x_test.go that discovery never reads.
    case "$path" in
        internal/db/*/*_test.go)
            return 1
            ;;
    esac
    case "$path" in
        .github/workflows/*|internal/db/*_test.go|cmd/generate-postgres-contract-step/*|scripts/lint-postgres-contract-step-mirror.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_settings_registry_mirror_path() {
    local path="$1"
    case "$path" in
        internal/settings/*|cmd/generate-settings-registry/*|web/src/lib/settings-registry.ts|scripts/lint-settings-registry-mirror.sh|scripts/mirror-contracts.json|scripts/mirror-contracts.test.sh|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_skills_index_mirror_path() {
    local path="$1"
    case "$path" in
        .llm/context.md|.llm/skills-index.md|.llm/skills/*|scripts/generate-skills-index.ps1|scripts/lint-llm-instructions.ps1|scripts/llm-index-normalization.ps1|scripts/mirror-contracts.json|scripts/mirror-contracts.test.sh|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_dep_image_tags_mirror_path() {
    local path="$1"
    case "$path" in
        cmd/supervisor/main.go|docker/Dockerfile.supervisor|docker/docker-compose.dev-deps.yml|docker/docker-compose.dependencies.yml|docker/docker-compose.yml|internal/supervisor/dockerdriver.go|internal/supervisor/dockerspecs.go|cmd/generate-dep-image-tags/*|scripts/lint-dep-image-tags-mirror.sh|scripts/mirror-contracts.json|scripts/mirror-contracts.test.sh|Makefile)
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
        .github/workflows/*|.github/dependabot.yml|.yamllint|scripts/check-workflows.sh|scripts/check-workflow-lint-deps.sh|scripts/check-workflow-lint-deps.ps1|Makefile)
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
        .github/workflows/release.yml|.goreleaser.yml|docker/Dockerfile|scripts/release-contracts.test.sh|scripts/verify-windows-release-archives.sh|scripts/check-changelog.sh)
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
        .githooks/pre-commit|.githooks/pre-push|scripts/hook-change-categories.sh|scripts/hook-preflight-contracts.test.sh|scripts/exec-bit-contracts.test.sh|Makefile)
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
        .codex/config.toml|.devcontainer/*|scripts/devcontainer-contracts.test.sh|scripts/lib/jsonc.mjs|scripts/lib/jsonc.test.mjs)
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

is_go_mod_version_contract_path() {
    local path="$1"
    case "$path" in
        go.mod|docker/Dockerfile|docker/Dockerfile.supervisor|docker/Dockerfile.oidc-test-issuer|.devcontainer/Dockerfile|scripts/go-mod-version.test.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_db_portability_policy_path() {
    local path="$1"
    # Bash `case` `*` spans `/`, so a single internal/db/migrations/*.sql
    # branch covers nested dialect directories such as
    # internal/db/migrations/postgres/*.sql.
    case "$path" in
        internal/db/migrations/*.sql)
            return 0
            ;;
        docs/adr/0003-database-portability-strategy.md|docs/db-portability/migration-rules.md|.llm/skills/platform-invariants/SKILL.md)
            return 0
            ;;
        Makefile|package.json)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_db_portability_policy_self_test_path() {
    local path="$1"
    case "$path" in
        scripts/check-db-portability-policy.sh|scripts/check-db-portability-policy.test.sh)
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
    # nested markdown files such as `.llm/skills/foo/SKILL.md`.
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

is_design_system_contract_path() {
    local path="$1"
    case "$path" in
        design-system/*|web/src/*|apps/*|packages/*|scripts/check-design-system-contracts.mjs|scripts/check-design-system-contracts.test.mjs|.llm/design-system.md|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_plan_contract_path() {
    local path="$1"
    case "$path" in
        PLAN.md|.github/workflows/ci.yml|Makefile|package.json)
            return 0
            ;;
        scripts/check-plan-aws-lowcost.mjs|scripts/check-plan-aws-lowcost.test.mjs)
            return 0
            ;;
        scripts/check-plan-leanness.mjs|scripts/check-plan-leanness.test.mjs)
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
        .llm/skills/dev-launcher-contracts/SKILL.md|.llm/skills/quick-launch-dev/SKILL.md|.llm/skills/quick-launch-dev-troubleshooting/SKILL.md|.llm/skills/dependency-autohost/SKILL.md|.llm/skills/otel-first-logging/SKILL.md)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_npmrc_workspace_contract_path() {
    local path="$1"
    case "$path" in
        .npmrc|*/.npmrc|scripts/npmrc-workspace-contracts.test.sh|Makefile)
            return 0
            ;;
        package.json|package-lock.json|web/package.json|packages/*/package.json|apps/*/package.json)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_clean_node_modules_contract_path() {
    local path="$1"
    # Re-run the clean-node-modules recovery-script contracts when either
    # the script pair, its self-tests (static contract + behavioral smoke),
    # the Makefile target, or the root package.json (which declares rimraf)
    # changes. The contract guards against `npx --no rimraf` drift and
    # missing native-rm fallback, so any of these inputs can invalidate the
    # invariant. The behavior test is the only one that catches a probe
    # regression like the rimraf `--version` form (rimraf 5.x removed it)
    # because the static contract is source-text only, so an edit to either
    # test path MUST trigger the dispatcher.
    case "$path" in
        scripts/clean-node-modules.sh|scripts/clean-node-modules.ps1|scripts/clean-node-modules-contracts.test.sh|scripts/clean-node-modules-behavior.test.sh|Makefile|package.json)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_workspace_dep_spec_contract_path() {
    local path="$1"
    # Re-run the workspace-dep-spec contracts when the contract test itself
    # changes OR when any workspace package.json changes (since each
    # `@lit-ledger/*` internal dep entry MUST stay specified as `"*"` --
    # see plan/it-looks-like-running-generic-metcalfe.md Layer 1). The root
    # package.json is included because the workspaces field determines
    # which manifests the contract walks; the lockfile is intentionally
    # NOT included because it is generated and reflects the manifest
    # state rather than driving it.
    case "$path" in
        scripts/workspace-dep-spec-contracts.test.sh)
            return 0
            ;;
        package.json|web/package.json|packages/*/package.json|apps/*/package.json)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_dev_launcher_workspace_resolution_contract_path() {
    local path="$1"
    # Re-run the dev-launcher workspace-resolution contracts whenever
    # either launcher (scripts/dev.sh, scripts/dev.ps1), the contract test
    # itself, the clean-node-modules recovery helpers (the heal path
    # delegates to them), or the LLM skill docs that pin the invariants
    # (.llm/skills/dev-launcher-contracts/SKILL.md,
    # .llm/skills/quick-launch-dev-troubleshooting/SKILL.md) change. This shifts
    # the Layer 2 invariant check left from pre-commit to preflight so
    # probe/heal/diagnostic drift surfaces before staging.
    case "$path" in
        scripts/dev.sh|scripts/dev.ps1|scripts/dev-launcher-workspace-resolution-contracts.test.sh)
            return 0
            ;;
        scripts/clean-node-modules.sh|scripts/clean-node-modules.ps1)
            return 0
            ;;
        .llm/skills/dev-launcher-contracts/SKILL.md|.llm/skills/quick-launch-dev-troubleshooting/SKILL.md)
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
        scripts/cutover/*)
            return 0
            ;;
        scripts/ruleset-contracts.test.sh|scripts/ruleset-status-checks.test.sh|scripts/check-live-required-check.mjs|scripts/check-live-required-check.test.mjs)
            return 0
            ;;
        scripts/lib/ruleset-status-checks.sh)
            return 0
            ;;
        .llm/skills/ci-single-gate/SKILL.md|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_editor_safety_contract_path() {
    local path="$1"
    case "$path" in
        .gitignore|.vscode/*|.claude/*.json|.cursor/*|.continue/*|.windsurf/*|.zed/*|scripts/editor-safety-contracts.test.sh|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_exec_bit_contract_path() {
    local path="$1"
    case "$path" in
        scripts/exec-bit-contracts.test.sh|scripts/exec-bit-contracts-unit.test.sh)
            return 0
            ;;
        scripts/stage-safe.sh|.githooks/pre-commit|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_public_export_contract_path() {
    local path="$1"
    case "$path" in
        scripts/public-export-contracts.test.sh|scripts/public-export-contracts-unit.test.sh)
            return 0
            ;;
        # The export builder and its behavior fixtures share the manifest
        # contract's path set: a change to either re-runs the export gates.
        scripts/export-public-tree.sh|scripts/export-public-tree.test.sh)
            return 0
            ;;
        # The CI context selector decides when the export-only guardrail
        # exceptions apply, so a change to it or its test re-runs them.
        scripts/ci-select-export-context.sh|scripts/ci-select-export-context.test.sh)
            return 0
            ;;
        # Ignore rules and git attributes change what the index tracks and
        # how files are classified, so they re-run the tracked-tree gates.
        public-export.manifest|scripts/large-file-allowlist.txt|.gitignore|.gitattributes|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_esm_entrypoint_contract_path() {
    local path="$1"
    case "$path" in
        *.mjs|Makefile)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_mobile_bundle_path() {
    local path="$1"
    case "$path" in
        apps/mobile/app.json|apps/mobile/package.json|apps/mobile/metro.config.js|apps/mobile/babel.config.js|package-lock.json)
            return 0
            ;;
        scripts/check-mobile-bundle.mjs|scripts/check-mobile-bundle.test.mjs)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

is_mobile_unused_exports_path() {
    local path="$1"
    case "$path" in
        apps/mobile/src/*.ts|apps/mobile/src/*.tsx)
            return 0
            ;;
        apps/mobile/app/*.ts|apps/mobile/app/*.tsx)
            return 0
            ;;
        apps/mobile/index.ts|apps/mobile/tsconfig.json)
            return 0
            ;;
        scripts/check-mobile-unused-exports.mjs|scripts/check-mobile-unused-exports.test.mjs)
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
        echo "missing contract script for $label: $script_path" >&2
        if [[ ${#changed_paths[@]} -gt 0 ]]; then
            echo "changed paths considered by preflight:" >&2
            local changed_path=""
            for changed_path in "${changed_paths[@]}"; do
                echo "  - $changed_path" >&2
            done
        fi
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

run_npm_script_if_needed() {
    local enabled="$1"
    local script_name="$2"
    local label="$3"

    if [[ "$enabled" != "true" ]]; then
        return 0
    fi

    echo "Running $label..."
    npm --prefix "$REPO_ROOT" run "$script_name"
}

run_node_script_if_needed() {
    local enabled="$1"
    local script_path="$2"
    local label="$3"

    if [[ "$enabled" != "true" ]]; then
        return 0
    fi

    if [[ ! -f "$script_path" ]]; then
        echo "missing node contract script for $label: $script_path" >&2
        if [[ ${#changed_paths[@]} -gt 0 ]]; then
            echo "changed paths considered by preflight:" >&2
            local changed_path=""
            for changed_path in "${changed_paths[@]}"; do
                echo "  - $changed_path" >&2
            done
        fi
        exit 1
    fi

    echo "Running $label..."
    node "$script_path"
}

repair_staged_exec_bits_if_needed() {
    if [[ "${LIT_LEDGER_SKIP_PREFLIGHT_EXEC_BIT_FIX:-0}" == "1" ]]; then
        return 0
    fi

    if git -C "$REPO_ROOT" diff --cached --quiet --diff-filter=ACMR; then
        return 0
    fi

    echo "Repairing staged shebang executable modes..."
    bash "$EXEC_BIT_CONTRACT_SCRIPT" --staged --fix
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
    local run_go_mod_version_contracts=false
    local run_db_portability_policy=false
    local run_db_portability_policy_self_test=false
    local run_contract_assertions_lib=false
    local run_shell_lint_contracts=false
    local run_llm_size_contracts=false
    local run_stat_card_lint_self_test=false
    local run_design_system_contracts=false
    local run_plan_contracts=false
    local run_llm_context_test_refs=false
    local run_dev_deps_otel_required_test=false
    local run_npmrc_workspace_contracts=false
    local run_clean_node_modules_contracts=false
    local run_workspace_dep_spec_contracts=false
    local run_dev_launcher_workspace_resolution_contracts=false
    local run_ruleset_contracts=false
    local run_editor_safety_contracts=false
    local run_exec_bit_contracts=false
    local run_public_export_contracts=false
    local run_esm_entrypoint_contracts=false
    local run_mobile_unused_exports=false
    local run_mobile_bundle=false
    local run_settings_registry_mirror=false
    local run_skills_index_mirror=false
    local run_postgres_contract_step_mirror=false
    local run_dep_image_tags_mirror=false
    local dispatch_any_enabled=false
    local dispatch_flag_name=""
    local dispatch_flag_names=()

    changed_paths=()
    collect_changed_paths
    repair_staged_exec_bits_if_needed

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
        if is_go_mod_version_contract_path "$changed_path"; then
            run_go_mod_version_contracts=true
        fi
        if is_db_portability_policy_path "$changed_path"; then
            run_db_portability_policy=true
        fi
        if is_db_portability_policy_self_test_path "$changed_path"; then
            run_db_portability_policy_self_test=true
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
        if is_design_system_contract_path "$changed_path"; then
            run_design_system_contracts=true
        fi
        if is_plan_contract_path "$changed_path"; then
            run_plan_contracts=true
        fi
        if is_llm_context_test_refs_path "$changed_path"; then
            run_llm_context_test_refs=true
        fi
        if is_dev_deps_launcher_contract_path "$changed_path"; then
            run_dev_deps_otel_required_test=true
        fi
        if is_npmrc_workspace_contract_path "$changed_path"; then
            run_npmrc_workspace_contracts=true
        fi
        if is_clean_node_modules_contract_path "$changed_path"; then
            run_clean_node_modules_contracts=true
        fi
        if is_workspace_dep_spec_contract_path "$changed_path"; then
            run_workspace_dep_spec_contracts=true
        fi
        if is_dev_launcher_workspace_resolution_contract_path "$changed_path"; then
            run_dev_launcher_workspace_resolution_contracts=true
        fi
        if is_ruleset_contract_path "$changed_path"; then
            run_ruleset_contracts=true
        fi
        if is_editor_safety_contract_path "$changed_path"; then
            run_editor_safety_contracts=true
        fi
        if is_exec_bit_contract_path "$changed_path"; then
            run_exec_bit_contracts=true
        fi
        if is_public_export_contract_path "$changed_path"; then
            run_public_export_contracts=true
        fi
        if is_esm_entrypoint_contract_path "$changed_path"; then
            run_esm_entrypoint_contracts=true
        fi
        if is_mobile_unused_exports_path "$changed_path"; then
            run_mobile_unused_exports=true
        fi
        if is_mobile_bundle_path "$changed_path"; then
            run_mobile_bundle=true
        fi
        if is_settings_registry_mirror_path "$changed_path"; then
            run_settings_registry_mirror=true
        fi
        if is_skills_index_mirror_path "$changed_path"; then
            run_skills_index_mirror=true
        fi
        if is_dep_image_tags_mirror_path "$changed_path"; then
            run_dep_image_tags_mirror=true
        fi
        if is_postgres_contract_step_path "$changed_path"; then
            run_postgres_contract_step_mirror=true
        fi
    done

    # Derive this dynamically from local run_* flags so adding a new dispatcher
    # doesn't require updating a long boolean chain.
    dispatch_flag_names=("${!run_@}")
    for dispatch_flag_name in "${dispatch_flag_names[@]}"; do
        if [[ "${!dispatch_flag_name}" == "true" ]]; then
            dispatch_any_enabled=true
            break
        fi
    done

    if [[ "$dispatch_any_enabled" == "false" ]]; then
        echo "No guardrail contract-sensitive file changes detected for preflight"
        return 0
    fi

    run_contract_if_needed "$run_changelog_contracts" "$CHANGELOG_CONTRACT_SCRIPT" "changelog contracts"
    run_contract_if_needed "$run_workflow_contracts" "$WORKFLOW_CONTRACT_SCRIPT" "workflow contracts"
    run_contract_if_needed "$run_workflow_contracts" "$ARTIFACT_CONTRACT_SCRIPT" "artifact build contracts"
    run_make_target_if_needed "$run_workflow_lint" "lint-workflows" "workflow YAML/action lint"
    run_contract_if_needed "$run_release_contracts" "$RELEASE_CONTRACT_SCRIPT" "release contracts"
    run_contract_if_needed "$run_hook_preflight_contracts" "$HOOK_PREFLIGHT_CONTRACT_SCRIPT" "hook preflight contracts"
    run_contract_if_needed "$run_dependabot_contracts" "$DEPENDABOT_CONTRACT_SCRIPT" "dependabot contracts"
    run_make_target_if_needed "$run_devcontainer_contracts" "test-devcontainer-contracts" "devcontainer contracts"
    run_contract_if_needed "$run_docker_workspace_manifest_contracts" "$DOCKER_WORKSPACE_MANIFESTS_CONTRACT_SCRIPT" "Docker workspace manifest contracts"
    run_contract_if_needed "$run_go_mod_version_contracts" "$GO_MOD_VERSION_CONTRACT_SCRIPT" "Go toolchain/runtime pin contract"
    run_make_target_if_needed "$run_db_portability_policy" "check-db-portability-policy" "DB portability policy check"
    run_make_target_if_needed "$run_db_portability_policy_self_test" "test-db-portability-policy" "DB portability policy self-test"
    run_contract_if_needed "$run_contract_assertions_lib" "$CONTRACT_ASSERTIONS_LIB_SCRIPT" "contract-assertions lib self-test"
    run_contract_if_needed "$run_shell_lint_contracts" "$SHELL_LINT_CONTRACT_SCRIPT" "shell lint contracts"
    run_contract_if_needed "$run_stat_card_lint_self_test" "$STAT_CARD_LINT_SELF_TEST_SCRIPT" "stat-card link belt-guard self-test"
    run_node_script_if_needed "$run_design_system_contracts" "$DESIGN_SYSTEM_CONTRACT_SCRIPT" "design-system contracts"
    run_make_target_if_needed "$run_design_system_contracts" "test-design-system-contracts" "design-system contract tests"
    run_make_target_if_needed "$run_plan_contracts" "lint-plan-aws-lowcost" "PLAN.md low-cost AWS contract"
    run_make_target_if_needed "$run_plan_contracts" "test-plan-aws-lowcost" "PLAN.md low-cost AWS contract tests"
    run_make_target_if_needed "$run_plan_contracts" "lint-plan-leanness" "PLAN.md leanness contract"
    run_make_target_if_needed "$run_plan_contracts" "test-plan-leanness" "PLAN.md leanness contract tests"
    run_contract_if_needed "$run_llm_context_test_refs" "$LLM_CONTEXT_TEST_REFS_SCRIPT" "llm-context _test.go reference contract"
    run_contract_if_needed "$run_dev_deps_otel_required_test" "$DEV_DEPS_OTEL_REQUIRED_TEST_SCRIPT" "dev-deps OTEL hard-prereq wrapper test"
    run_contract_if_needed "$run_npmrc_workspace_contracts" "$NPMRC_WORKSPACE_CONTRACT_SCRIPT" "npmrc workspace contracts"
    run_contract_if_needed "$run_clean_node_modules_contracts" "$CLEAN_NODE_MODULES_CONTRACT_SCRIPT" "clean-node-modules recovery script contracts"
    run_contract_if_needed "$run_clean_node_modules_contracts" "$CLEAN_NODE_MODULES_BEHAVIOR_SCRIPT" "clean-node-modules behavioral smoke"
    run_contract_if_needed "$run_workspace_dep_spec_contracts" "$WORKSPACE_DEP_SPEC_CONTRACT_SCRIPT" "workspace dep spec contracts"
    run_contract_if_needed "$run_dev_launcher_workspace_resolution_contracts" "$DEV_LAUNCHER_WORKSPACE_RESOLUTION_CONTRACT_SCRIPT" "dev launcher workspace resolution contracts"
    run_contract_if_needed "$run_ruleset_contracts" "$RULESET_CONTRACT_SCRIPT" "ruleset contracts"
    run_contract_if_needed "$run_ruleset_contracts" "$RULESET_STATUS_CHECKS_TEST_SCRIPT" "ruleset status-check parser tests"
    run_contract_if_needed "$run_ruleset_contracts" "$APPLY_RULESETS_TEST_SCRIPT" "apply-rulesets tests"
    run_contract_if_needed "$run_ruleset_contracts" "$PUBLISH_PUBLIC_REPO_TEST_SCRIPT" "publish-public-repo cutover tests"
    run_contract_if_needed "$run_editor_safety_contracts" "$EDITOR_SAFETY_CONTRACT_SCRIPT" "editor safety contracts"
    run_contract_if_needed "$run_exec_bit_contracts" "$EXEC_BIT_CONTRACT_SCRIPT" "exec-bit contracts"
    run_contract_if_needed "$run_exec_bit_contracts" "$EXEC_BIT_BEHAVIOR_SCRIPT" "exec-bit contract behavior"
    run_contract_if_needed "$run_public_export_contracts" "$PUBLIC_EXPORT_CONTRACT_SCRIPT" "public-export contracts"
    run_contract_if_needed "$run_public_export_contracts" "$PUBLIC_EXPORT_BEHAVIOR_SCRIPT" "public-export contract behavior"
    run_contract_if_needed "$run_public_export_contracts" "$PUBLIC_EXPORT_TREE_BEHAVIOR_SCRIPT" "public-export tree builder behavior"
    run_contract_if_needed "$run_public_export_contracts" "$CI_SELECT_EXPORT_CONTEXT_TEST_SCRIPT" "CI export-context selection tests"
    run_make_target_if_needed "$run_esm_entrypoint_contracts" "test-esm-entrypoint-contracts" "ESM entrypoint contracts"
    run_npm_script_if_needed "$run_mobile_unused_exports" "check:mobile-unused-exports" "mobile unused export check"
    run_npm_script_if_needed "$run_mobile_unused_exports" "test:mobile-unused-exports" "mobile unused export guard tests"
    run_npm_script_if_needed "$run_mobile_bundle" "check:mobile-bundle" "mobile bundle React check"
    run_npm_script_if_needed "$run_mobile_bundle" "test:mobile-bundle" "mobile bundle check tests"
    run_contract_if_needed "$run_settings_registry_mirror" "$SETTINGS_REGISTRY_MIRROR_SCRIPT" "settings-registry mirror lint"
    run_make_target_if_needed "$run_skills_index_mirror" "lint-llm-instructions" "skills-index mirror lint"
    run_contract_if_needed "$run_postgres_contract_step_mirror" "$POSTGRES_CONTRACT_STEP_MIRROR_SCRIPT" "Postgres contract-step mirror lint"
    run_contract_if_needed "$run_dep_image_tags_mirror" "$DEP_IMAGE_TAGS_MIRROR_SCRIPT" "dependency image-tags mirror lint"

    # Keep this direct invocation (outside run_make_target_if_needed) so the
    # lint remains coupled to .llm path matching semantics; fixture tests mirror
    # it via explicit lint-skill-sizes registration in
    # scripts/preflight-agent-contracts.test.sh::stub_preflight_make_targets.
    if [[ "$run_llm_size_contracts" == "true" ]]; then
        echo "Running LLM file size contracts..."
        make -C "$REPO_ROOT" lint-skill-sizes
    fi

    echo "Guardrail contract preflight passed"
}

main "$@"
