#!/usr/bin/env bash

# Shared hook dispatch helpers. Keep this file Bash 3.2-compatible: no
# associative arrays, mapfile/readarray, or namerefs.

hook_path_exists_in_array() {
    local needle="$1"
    shift

    local existing
    for existing in "$@"; do
        if [[ "$existing" == "$needle" ]]; then
            return 0
        fi
    done
    return 1
}

hook_append_unique() {
    local out_var="$1"
    local candidate="$2"
    local current=()
    local existing

    eval "current=(\"\${${out_var}[@]+\"\${${out_var}[@]}\"}\")"
    for existing in "${current[@]+"${current[@]}"}"; do
        if [[ "$existing" == "$candidate" ]]; then
            return 0
        fi
    done
    eval "$out_var+=(\"\$candidate\")"
}

hook_is_workflow_path() {
    case "$1" in
        .github/workflows/*|.github/dependabot.yml|.yamllint|scripts/check-workflows.sh|scripts/check-workflow-lint-deps.sh|scripts/check-workflow-lint-deps.ps1|scripts/check-ci-workflow-guards.mjs|scripts/check-ci-workflow-guards.test.mjs|scripts/check-live-required-check.mjs|scripts/check-live-required-check.test.mjs|Makefile|scripts/tools/tool-dispatch.sh|scripts/tools/tool-dispatch.ps1|scripts/tools/registry.json)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

hook_is_llm_path() {
    case "$1" in
        .llm/*|scripts/lint-llm-instructions.ps1|scripts/lint-skill-sizes.ps1|scripts/generate-skills-index.ps1|scripts/llm-index-normalization.ps1|scripts/run-pwsh.sh)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

hook_is_dev_reliability_path() {
    case "$1" in
        scripts/*.sh|.devcontainer/*|scripts/dev.ps1|scripts/dev.ps1.test.ps1|web/vite.config.ts|.githooks/pre-commit|.githooks/pre-push|Makefile|package.json|.github/workflows/ci.yml)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

# classify_hook_files classifies changed files for hook orchestration.
# Usage:
#   local dev_changed llm_changed workflow_changed
#   classify_hook_files dev_changed llm_changed workflow_changed "${files[@]}"
#   if $workflow_changed; then ...; fi
classify_hook_files() {
    if [[ $# -lt 3 ]]; then
        echo "classify_hook_files requires three output variable names" >&2
        return 1
    fi

    local out_dev_var="$1"
    local out_llm_var="$2"
    local out_workflow_var="$3"
    shift 3

    local changed_dev=false
    local changed_llm=false
    local changed_workflow=false

    local f
    for f in "$@"; do
        if hook_is_workflow_path "$f"; then
            changed_workflow=true
        fi
        if hook_is_llm_path "$f"; then
            changed_llm=true
        fi
        if hook_is_dev_reliability_path "$f"; then
            changed_dev=true
        fi
    done

    printf -v "$out_dev_var" '%s' "$changed_dev"
    printf -v "$out_llm_var" '%s' "$changed_llm"
    printf -v "$out_workflow_var" '%s' "$changed_workflow"
}

hook_is_backend_go_path() {
    case "$1" in
        internal/*.go|cmd/*.go)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

hook_is_any_go_path() {
    case "$1" in
        *.go)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

hook_is_frontend_source_path() {
    case "$1" in
        web/src/*.ts|web/src/*.tsx)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

hook_is_prettier_path() {
    case "$1" in
        .llm/skills-index.md)
            return 1
            ;;
        *.md|*.json|*.yaml|*.yml)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

hook_is_shell_path() {
    case "$1" in
        *.sh|.githooks/pre-commit|.githooks/pre-push)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

hook_is_go_vet_broad_trigger() {
    case "$1" in
        go.mod|go.sum|Makefile|.golangci.yml|.github/workflows/ci.yml|scripts/check-go-format.sh|scripts/check-go-imports.sh|scripts/list-backend-packages.sh|.githooks/pre-commit|.githooks/pre-push)
            return 0
            ;;
        *)
            return 1
            ;;
    esac
}

hook_should_run_private_dir_permissions() {
    local f
    for f in "$@"; do
        if hook_is_backend_go_path "$f" || [[ "$f" == "scripts/private-dir-permissions.test.sh" ]]; then
            return 0
        fi
    done
    return 1
}

hook_should_run_webhook_auth_order() {
    local f
    for f in "$@"; do
        case "$f" in
            internal/api/*|scripts/webhook-auth-order.test.sh|internal/*webhook*|internal/*auth*|internal/*middleware*)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_byte_size_units() {
    local f
    for f in "$@"; do
        if hook_is_backend_go_path "$f"; then
            return 0
        fi
        case "$f" in
            scripts/byte-size-units.test.sh|scripts/byte-size-units-lib.test.sh)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_docker_compose() {
    local f
    for f in "$@"; do
        case "$f" in
            docker/Dockerfile|docker/docker-compose*.yml|scripts/docker-compose.test.sh|scripts/docker-workspace-manifests.test.sh|scripts/check-dep-images.sh|scripts/lint-deps-yaml-services.sh|scripts/lint-runtime-gid-shared.sh)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_api_logger_usage() {
    local f
    for f in "$@"; do
        case "$f" in
            internal/api/*|scripts/api-logger-usage.test.sh)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_api_response_write_errors() {
    local f
    for f in "$@"; do
        case "$f" in
            internal/api/*|scripts/api-response-write-errors.test.sh)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_error_format_pointer() {
    local f
    for f in "$@"; do
        if hook_is_backend_go_path "$f"; then
            return 0
        fi
        case "$f" in
            scripts/error-format-pointer-contract.test.sh|internal/**/*pointer*_test.go|internal/**/*error*format*_test.go)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_go_format_scope() {
    local f
    for f in "$@"; do
        case "$f" in
            Makefile|.github/workflows/ci.yml|scripts/check-go-format.sh|scripts/check-go-imports.sh|scripts/go-format-scope.test.sh)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_db_driver_registration() {
    local f
    for f in "$@"; do
        if hook_is_any_go_path "$f"; then
            return 0
        fi
        case "$f" in
            go.mod|go.sum|scripts/sqlite-driver-registration-contract.test.sh|scripts/pgx-driver-registration-contract.test.sh|internal/api/driver_registration_contract_test.go)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_actionlint_install_contracts() {
    local f
    for f in "$@"; do
        case "$f" in
            Makefile|scripts/check-workflows.sh|scripts/check-workflow-lint-deps.sh|scripts/check-workflow-lint-deps.ps1|.devcontainer/*.sh|.github/workflows/*.yml|.github/workflows/*.yaml|scripts/actionlint-install-contracts.test.sh)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_path_inputs() {
    local f
    for f in "$@"; do
        case "$f" in
            web/src/*.tsx|web/src/*.ts|scripts/lint-path-inputs.sh|scripts/lint-path-inputs.test.sh|web/eslint.config.js|web/eslint-rules/*)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_source_coverage() {
    local f
    for f in "$@"; do
        case "$f" in
            internal/sources/*|internal/db/migrations/012_book_source.sql|internal/api/books.go|internal/api/sources.go|internal/calibre/mapper.go|internal/services/calibre_sync_service.go|internal/services/import_service.go|internal/services/ingest_service.go|web/src/components/BookCard.tsx|web/src/pages/BookDetail.tsx|web/src/components/FilterPanel.tsx|web/src/pages/Dashboard.tsx|web/src/pages/Library.tsx|web/src/components/SourceBadge.tsx|scripts/lint-source-coverage.sh|scripts/lint-source-coverage.test.sh|web/eslint.config.js|web/eslint-rules/index.js|web/eslint-rules/require-source-badge.js|.llm/skills/media-source-coverage/SKILL.md)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_settings_registry_mirror() {
    local f
    for f in "$@"; do
        case "$f" in
            internal/settings/*|cmd/generate-settings-registry/*|web/src/lib/settings-registry.ts|scripts/lint-settings-registry-mirror.sh)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_postgres_contract_step() {
    local f
    for f in "$@"; do
        # The canonical Postgres contract set changes when a workflow file is
        # touched (the generated regex lives in ci.yml) OR when any internal/db
        # test file is added/removed/edited (adding/removing a
        # runRepositoryContract caller or the //ci:postgres-contract marker
        # shifts the derived set). The generator command, its mirror lint, and
        # the marker-bearing migrate_test.go are also triggers so a change to
        # the generation path re-verifies through explicit mirror gates.
        #
        # Scope note: discovery is TOP-LEVEL-ONLY — the generator uses a
        # non-recursive os.ReadDir over internal/db, so contract tests MUST
        # live directly in internal/db, not a subpackage. Because bash `case`
        # `*` spans `/`, an unqualified `internal/db/*_test.go` would also fire
        # for nested paths like internal/db/sub/x_test.go that discovery never
        # reads. Exclude nested test files first so the trigger matches exactly
        # the files discovery actually consumes (no harmless over-trigger).
        case "$f" in
            internal/db/*/*_test.go)
                continue
                ;;
        esac
        case "$f" in
            .github/workflows/*.yml|.github/workflows/*.yaml|internal/db/*_test.go|cmd/generate-postgres-contract-step/*|scripts/lint-postgres-contract-step-mirror.sh)
                return 0
                ;;
        esac
    done
    return 1
}

hook_should_run_runtime_gid_shared() {
    local f
    for f in "$@"; do
        case "$f" in
            docker/Dockerfile|docker/Dockerfile.supervisor|docker/docker-compose.yml|scripts/lint-runtime-gid-shared.sh)
                return 0
                ;;
        esac
    done
    return 1
}

hook_collect_null_diff_output() {
    if [[ $# -lt 2 ]]; then
        echo "hook_collect_null_diff_output requires output file-array var and command" >&2
        return 1
    fi

    local out_files_var="$1"
    shift

    local tmp rc f
    rc=0
    tmp="$(mktemp "${TMPDIR:-/tmp}/lit-ledger-hook-diff.XXXXXX")" || return 1
    "$@" >"$tmp" || rc=$?
    if [[ "$rc" -ne 0 ]]; then
        rm -f "$tmp"
        return "$rc"
    fi

    while IFS= read -r -d '' f; do
        [[ -n "$f" ]] && hook_append_unique "$out_files_var" "$f"
    done <"$tmp"
    rm -f "$tmp"
}

hook_collect_pre_push_changed_files() {
    if [[ $# -ne 2 ]]; then
        echo "hook_collect_pre_push_changed_files requires output file-array var and unknown-var" >&2
        return 1
    fi

    local out_files_var="$1"
    local out_unknown_var="$2"
    local unknown=false
    local zero_sha="0000000000000000000000000000000000000000"
    local remote_default_ref=""

    if remote_default_ref="$(git symbolic-ref --quiet refs/remotes/origin/HEAD 2>/dev/null)"; then
        :
    elif git rev-parse --verify refs/remotes/origin/main >/dev/null 2>&1; then
        remote_default_ref="refs/remotes/origin/main"
    elif git rev-parse --verify refs/remotes/origin/master >/dev/null 2>&1; then
        remote_default_ref="refs/remotes/origin/master"
    else
        remote_default_ref=""
    fi

    local local_ref local_sha _remote_ref remote_sha diff_range base f commit rev_list_output
    while read -r local_ref local_sha _remote_ref remote_sha; do
        [[ -z "${local_ref:-}" ]] && continue
        if [[ "$local_sha" == "$zero_sha" ]]; then
            continue
        fi

        diff_range=""
        if [[ -n "${remote_sha:-}" && "$remote_sha" != "$zero_sha" ]] && git cat-file -e "$remote_sha^{commit}" >/dev/null 2>&1; then
            diff_range="$remote_sha..$local_sha"
        elif [[ -n "$remote_default_ref" ]] && base="$(git merge-base "$local_sha" "$remote_default_ref" 2>/dev/null)"; then
            diff_range="$base..$local_sha"
        else
            rev_list_output="$(git rev-list "$local_sha" --not --remotes 2>/dev/null || true)"
            if [[ -n "$rev_list_output" ]]; then
                while IFS= read -r commit; do
                    [[ -z "$commit" ]] && continue
                    if ! hook_collect_null_diff_output "$out_files_var" git diff-tree --root --no-commit-id --name-only -z -r "$commit"; then
                        unknown=true
                    fi
                done <<< "$rev_list_output"
                continue
            fi
            unknown=true
            continue
        fi

        if ! hook_collect_null_diff_output "$out_files_var" git diff --name-only -z --diff-filter=ACMRD "$diff_range"; then
            unknown=true
        fi
    done

    printf -v "$out_unknown_var" '%s' "$unknown"
}
