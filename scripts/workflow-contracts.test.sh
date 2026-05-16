#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly CI_WORKFLOW=".github/workflows/ci.yml"
readonly DEPENDABOT_WORKFLOW=".github/workflows/dependabot-auto-merge.yml"
readonly CHECK_WORKFLOWS_SCRIPT="scripts/check-workflows.sh"
readonly -a WORKFLOW_FILE_GLOBS=(
    '.github/workflows/*.yml'
    '.github/workflows/*.yaml'
)

contract_init "workflow contracts"

contract_assert_file_exists "$CI_WORKFLOW" "ci workflow file must exist"
contract_assert_file_exists "$DEPENDABOT_WORKFLOW" "dependabot workflow file must exist"
contract_assert_file_exists "$CHECK_WORKFLOWS_SCRIPT" "workflow lint script must exist"
if [[ "${WORKFLOW_FILE_GLOBS[*]}" != ".github/workflows/*.yml .github/workflows/*.yaml" ]]; then
    contract_record_failure \
        "workflow PIPESTATUS sweep must scan both .yml and .yaml workflow files" \
        "${BASH_SOURCE[0]}" \
        "workflow-pipestatus-sweep-globs" \
        ".github/workflows/*.yml .github/workflows/*.yaml"
fi
assert_pattern_in_file 'workflow_files=\(\.github/workflows/\*\.yml \.github/workflows/\*\.yaml\)' \
    "workflow lint must collect both .yml and .yaml workflow files for actionlint" \
    "$CHECK_WORKFLOWS_SCRIPT"
assert_pattern_in_file 'actionlint "\$\{workflow_files\[@\]\}"' \
    "workflow lint must run actionlint over the discovered workflow file list" \
    "$CHECK_WORKFLOWS_SCRIPT"
assert_pattern_in_file 'yamllint --strict -c \.yamllint \.github/workflows \.github/dependabot\.yml' \
    "workflow lint must fail on yamllint warnings instead of treating them as hook-time noise" \
    "$CHECK_WORKFLOWS_SCRIPT"

# Data-driven contract checks for CI workflow invariants.
while IFS='|' read -r pattern description; do
    assert_pattern_in_file "$pattern" "$description" "$CI_WORKFLOW"
done <<'EOF'
^[[:space:]]*lint-workflows:|ci workflow missing lint-workflows job
actionlint|ci workflow missing actionlint usage
go install github\.com/rhysd/actionlint/cmd/actionlint@v1\.7\.12|workflow lint job must install actionlint via pinned go install
yamllint|ci workflow missing yamllint usage
ubuntu-latest|ci workflow missing ubuntu-latest coverage
macos-latest|ci workflow missing macos-latest coverage
windows-latest|ci workflow missing windows-latest coverage
^[[:space:]]*run:[[:space:]]*/usr/bin/bash[[:space:]]+scripts/check-workflows\.sh[[:space:]]*$|workflow lint step must invoke scripts/check-workflows.sh via /usr/bin/bash
^[[:space:]]*name:[[:space:]]+Build Artifacts[[:space:]]*$|build job name must avoid unresolved matrix macro placeholders
scripts/list-backend-packages\.sh|ci workflow must use shared backend package listing helper
go-version-file:[[:space:]]*go\.mod|ci workflow must source Go version from go.mod via setup-go
go install github\.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2\.11\.4|ci workflow must install golangci-lint via pinned go install
golangci-lint run --timeout=5m|ci workflow must run golangci-lint in backend lint job
GOLANGCI_LINT_CACHE=.*\.cache/golangci-lint|ci workflow backend lint must pin golangci-lint cache path for deterministic runner behavior
go install honnef\.co/go/tools/cmd/staticcheck@v0\.7\.0|ci workflow must install staticcheck v0.7.0 for Go 1.26 support
XDG_CACHE_HOME=.*\.cache/staticcheck|ci workflow backend lint must pin staticcheck cache path for deterministic runner behavior
pipestatus=\("\$\{PIPESTATUS\[@\]\}"\)|ci workflow must snapshot PIPESTATUS in one statement before reading individual indices (covers staticcheck + npm ci sites)
staticcheck_rc=\$\{pipestatus\[0\]\}|staticcheck step must read its rc from the local pipestatus snapshot
tee_rc=\$\{pipestatus\[1\]\}|staticcheck/npm ci steps must read tee rc from the local pipestatus snapshot
npm_ci_rc=\$\{pipestatus\[0\]\}|frontend npm ci diagnostics step must read npm ci rc from the local pipestatus snapshot
^[[:space:]]*name:[[:space:]]+Test Backend \(\$\{\{ matrix\.os \}\}\)[[:space:]]*$|backend test job name must include matrix os interpolation
^[[:space:]]*name:[[:space:]]+Test Frontend \(\$\{\{ matrix\.os \}\}\)[[:space:]]*$|frontend test job name must include matrix os interpolation
Backend matrix diagnostics: matrix\.os=\$\{\{ matrix\.os \}\}|backend matrix tests must emit matrix diagnostics
lint-workflows\.result=\$\{\{ needs\.lint-workflows\.result \}\}|backend matrix diagnostics must include lint-workflows result
changelog-gate\.result=\$\{\{ needs\.changelog-gate\.result \}\}|backend matrix diagnostics must include changelog-gate result
Frontend matrix diagnostics: matrix\.os=\$\{\{ matrix\.os \}\}|frontend matrix tests must emit matrix diagnostics
needs\.lint-backend\.result|backend tests must gate on lint-backend result diagnostics
needs\.lint-frontend\.result|frontend tests must gate on lint-frontend result diagnostics
lint-backend was skipped; inspect lint-workflows/changelog-gate|backend matrix gate must explain skipped-lint upstream dependency failures
^[[:space:]]*echo "-[[:space:]]lint-workflows\.result=\$\{\{ needs\.lint-workflows\.result \}\}"[[:space:]]*$|backend gate summary must include lint-workflows result
^[[:space:]]*echo "-[[:space:]]changelog-gate\.result=\$\{\{ needs\.changelog-gate\.result \}\}"[[:space:]]*$|backend gate summary must include changelog-gate result
always\(\) && \(github\.event_name != 'pull_request'|matrix test jobs must use always() guard for consistent expansion diagnostics
^[[:space:]]*-[[:space:]]*name:[[:space:]]+Dependency major guard \(pre-install\)[[:space:]]*$|frontend lint job must declare an eslint major guard step (ordering enforced separately by the lint-frontend step-ordering scanner)
npm run guard:eslint-major --workspace web|frontend lint must execute eslint major guard command from the root workspace
web/peer-deps-report\.json|frontend lint artifact upload must include peer dependency diagnostics
web/eslint-stack-report\.json|frontend lint artifact upload must include eslint stack diagnostics
npm-ci-install\.log|frontend lint artifact upload must include npm ci install log diagnostics
npm-ci-install-diagnostics\.json|frontend lint artifact upload must include npm ci diagnostics json
npm ci failed \(see npm-ci-install\.log and npm-ci-install-diagnostics\.json\)|frontend npm ci failures must reference persisted diagnostics artifacts
^[[:space:]]*-[[:space:]]*target:[[:space:]]*linux-amd64[[:space:]]*$|build matrix must include linux-amd64 target
^[[:space:]]*-[[:space:]]*target:[[:space:]]*linux-arm64[[:space:]]*$|build matrix must include linux-arm64 target
^[[:space:]]*-[[:space:]]*target:[[:space:]]*darwin-amd64[[:space:]]*$|build matrix must include darwin-amd64 target
^[[:space:]]*-[[:space:]]*target:[[:space:]]*darwin-arm64[[:space:]]*$|build matrix must include darwin-arm64 target
^[[:space:]]*-[[:space:]]*target:[[:space:]]*windows-amd64[[:space:]]*$|build matrix must include windows-amd64 target
^[[:space:]]*id:[[:space:]]*build-backend[[:space:]]*$|build backend step must expose stable id for artifact path wiring
^[[:space:]]*CGO_ENABLED:[[:space:]]*"0"[[:space:]]*$|build backend must disable CGO for reliable cross-compilation
artifact_path=\$\{out\}.*\$\{GITHUB_OUTPUT\}|build backend step must publish artifact_path output
^[[:space:]]*name:[[:space:]]+lit-ledger-\$\{\{ matrix\.target \}\}[[:space:]]*$|artifact name must include matrix target interpolation
^[[:space:]]*path:[[:space:]]*\$\{\{ steps\.build-backend\.outputs\.artifact_path \}\}[[:space:]]*$|artifact upload must use explicit build output path
^  lint-frontend:[[:space:]]*$|ci workflow must use 2-space indent at top-level job keys (lint-frontend). Scope-aware awk scanners rely on literal '^  ' / '^    ' / '^      ' prefixes for awk-dialect portability; a reformat to 4-space indent would silently disable them.
EOF

assert_no_consecutive_pipestatus_reads \
    "ci workflow must snapshot PIPESTATUS in a single statement before reading indices (the first var=\${PIPESTATUS[N]} assignment otherwise resets PIPESTATUS to (0), silently breaking later reads)" \
    "$CI_WORKFLOW"

assert_absent_pattern_in_file 'download-actionlint\.bash' \
    "workflow must not use download-actionlint.bash installer script" "$CI_WORKFLOW"
assert_absent_pattern_in_file 'curl.*[|].*(bash|sh)' \
    "workflow must not pipe curl output to bash or sh" "$CI_WORKFLOW"
assert_absent_pattern_in_file 'curl.*(&&|;).*(bash|sh)' \
    "workflow must not chain curl downloads into shell execution" "$CI_WORKFLOW"
assert_absent_pattern_in_file '^[[:space:]]*PATH:[[:space:]]*\$\{\{[[:space:]]*env\.PATH[[:space:]]*\}\}:' \
    "workflow must not prepend undefined env.PATH when setting PATH" "$CI_WORKFLOW"

# Negative regression fence: the legacy shape
#     <name>=${PIPESTATUS[N]}
#     <name>=${PIPESTATUS[M]}
# is broken because the first assignment resets PIPESTATUS to (0) before
# the second read. The snapshot form `pipestatus=("${PIPESTATUS[@]}")`
# followed by reads from the local `pipestatus[N]` array is the only safe
# form. This absent-pattern check bans any direct read of an UPPERCASE
# PIPESTATUS index into a named scalar; reads from the lowercase
# `pipestatus[N]` snapshot are case-sensitively distinct and do NOT match.
# The optional leading declaration keyword (local/declare/export/readonly/
# typeset, with optional -X flags) is also covered — function-scoped bash
# produces the SAME bug via `local a_rc=${PIPESTATUS[0]}`. The optional
# `(\[[^]]+\])?` after the identifier covers indexed-array element
# assignment (`a[0]=${PIPESTATUS[0]}`), which exhibits the same bug —
# the array-element assignment is itself a statement that resets
# PIPESTATUS. Without this widening, the H-2 attack shape
# `a[0]=${PIPESTATUS[0]}` / `a[1]=${PIPESTATUS[1]}` would bypass the
# fence (the broader helper still catches it via cross-line consecutive
# reads, but the fence is documented as parallel defense-in-depth that
# must catch the same shape with a clearer error message).
#
# This fence is a defense-in-depth complement to the broader
# `assert_no_consecutive_pipestatus_reads` helper above — the helper
# catches the broad class of broken shapes (any line reading PIPESTATUS,
# in any context), while this fence pins the most common offending
# shape with a clearer one-line error message. KEEP both.
assert_absent_pattern_in_file '^[[:space:]]*((local|declare|export|readonly|typeset)([[:space:]]+-[A-Za-z]+)*[[:space:]]+)?[A-Za-z_][A-Za-z0-9_]*(\[[^]]+\])?=\$\{PIPESTATUS\[' \
    "ci workflow must not read PIPESTATUS indices directly into named scalars or array elements (snapshot first via pipestatus=(\"\${PIPESTATUS[@]}\"))" \
    "$CI_WORKFLOW"

# Workflow-files sweep: every tracked `.github/workflows/*.yml` or
# `.github/workflows/*.yaml` file
# (other than the CI workflow above, which already has a more descriptive
# assertion + absent-pattern fence pair) MUST also pass the
# broken-PIPESTATUS scan. None of the sibling workflows use PIPESTATUS
# today, but a new workflow that introduces a `run:` block with the
# broken consecutive-reads shape would otherwise regress silently
# without tripping any contract. This loop closes that gap.
while IFS= read -r -d '' _wf; do
    if [[ "$_wf" == "$CI_WORKFLOW" ]]; then
        continue
    fi
    assert_no_consecutive_pipestatus_reads \
        "workflow file must snapshot PIPESTATUS in one statement before reading indices: $_wf" \
        "$_wf"
    assert_absent_pattern_in_file '^[[:space:]]*((local|declare|export|readonly|typeset)([[:space:]]+-[A-Za-z]+)*[[:space:]]+)?[A-Za-z_][A-Za-z0-9_]*(\[[^]]+\])?=\$\{PIPESTATUS\[' \
        "workflow file must not read PIPESTATUS indices directly into named scalars or array elements: $_wf" \
        "$_wf"
done < <(git ls-files -z -- "${WORKFLOW_FILE_GLOBS[@]}")
unset _wf

extract_ci_job_block() {
    local job_name="$1"
    awk -v job_name="$job_name" '
        BEGIN { in_block=0 }
        $0 ~ "^  " job_name ":[[:space:]]*$" {
            in_block=1
            print
            next
        }
        in_block == 1 && $0 ~ /^  [A-Za-z0-9_-]+:[[:space:]]*$/ {
            exit
        }
        in_block == 1 {
            print
        }
    ' "$CI_WORKFLOW"
}

postgres_migrations_block="$(extract_ci_job_block "postgres-migrations")"
if [[ -z "$postgres_migrations_block" ]]; then
    contract_record_failure \
        "ci workflow must include a dedicated Postgres migration-up and repository contracts job" \
        "$CI_WORKFLOW" \
        "job-block" \
        "postgres-migrations"
else
    while IFS='|' read -r pattern description needle; do
        contract_check_pattern_in_block \
            "$postgres_migrations_block" \
            "$pattern" \
            "$description" \
            "$CI_WORKFLOW" \
            "$needle" || true
    done <<'EOF'
^  postgres-migrations:[[:space:]]*$|Postgres migration-up and repository contracts job must be scoped to the postgres-migrations job key|postgres-migrations:
^[[:space:]]*name:[[:space:]]+Postgres Migration-Up And Repository Contracts[[:space:]]*$|Postgres migration-up and repository contracts job must have a stable check name|name: Postgres Migration-Up And Repository Contracts
always\(\) && \(github\.event_name != 'pull_request'|Postgres migration-up and repository contracts job must use always() so prerequisite diagnostics run when needs fail|always() && (...)
^[[:space:]]*-[[:space:]]*lint-workflows[[:space:]]*$|Postgres migration-up and repository contracts job must depend on workflow lint|lint-workflows
^[[:space:]]*-[[:space:]]*changelog-gate[[:space:]]*$|Postgres migration-up and repository contracts job must depend on changelog gate|changelog-gate
^[[:space:]]*-[[:space:]]*lint-backend[[:space:]]*$|Postgres migration-up and repository contracts job must depend on backend lint|lint-backend
^[[:space:]]*services:[[:space:]]*$|Postgres migration-up and repository contracts job must define a service container|services:
^[[:space:]]*postgres:[[:space:]]*$|Postgres migration-up and repository contracts job must define the postgres service|postgres:
^[[:space:]]*image:[[:space:]]*postgres:17-alpine[[:space:]]*$|Postgres migration-up and repository contracts job must use an explicit Postgres service image tag|image: postgres:17-alpine
pg_isready -U lit_ledger -d lit_ledger_test|Postgres migration-up and repository contracts job must health-check the test database|pg_isready -U lit_ledger -d lit_ledger_test
job\.services\.postgres\.ports\['5432'\]|Postgres migration-up and repository contracts job must use the dynamically allocated service port|job.services.postgres.ports['5432']
EOF
    postgres_contract_step_name="Run Postgres migration-up and repository contracts"
    postgres_contract_expected_body="$(cat <<'EOF'
host_port="${{ job.services.postgres.ports['5432'] }}"
export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
repository_contracts='^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$'
go test -tags fts5 ./internal/db \
  -run "$repository_contracts" \
  -count=1
EOF
)"
    postgres_contract_expected_job_if="\${{ always() && (github.event_name != 'pull_request' || github.event.action != 'edited' || github.event.changes.base != null) }}"

    # Keep the scanner in one reusable program so production checks and
    # adversarial fixtures exercise identical parsing.
    # shellcheck disable=SC2016
    postgres_contract_awk='
                function trim(s) {
                    sub(/^[[:space:]]+/, "", s)
                    sub(/[[:space:]]+$/, "", s)
                    return s
                }
                function leading_spaces(s,    n) {
                    n = 0
                    while (substr(s, n + 1, 1) == " ") n++
                    return n
                }
                function collect_run_body_line(line) {
                    body[++body_count] = line
                }
                function collect_job_if_value(value) {
                    value = trim(value)
                    if (value == "") {
                        return
                    }
                    if (job_if_value == "") {
                        job_if_value = value
                    } else {
                        job_if_value = job_if_value " " value
                    }
                }
                function clear_body(    i) {
                    for (i in body) {
                        delete body[i]
                    }
                    body_count = 0
                }
                function unquote_yaml_key(key,    inner) {
                    key = trim(key)
                    if (substr(key, 1, 1) == "\"" && substr(key, length(key), 1) == "\"") {
                        inner = substr(key, 2, length(key) - 2)
                        if (index(inner, "\\") > 0) {
                            saw_escaped_double_quoted_key = 1
                        }
                        return inner
                    }
                    if (substr(key, 1, 1) == "\047" && substr(key, length(key), 1) == "\047") {
                        return substr(key, 2, length(key) - 2)
                    }
                    return key
                }
                function yaml_key_from_mapping(line, from_dash,    key_line, colon) {
                    key_line = trim(line)
                    if (from_dash == 1) {
                        sub(/^-[[:space:]]*/, "", key_line)
                    }
                    colon = index(key_line, ":")
                    if (colon == 0) {
                        return ""
                    }
                    return unquote_yaml_key(substr(key_line, 1, colon - 1))
                }
                function yaml_mapping_value(line, from_dash,    key_line, colon) {
                    key_line = trim(line)
                    if (from_dash == 1) {
                        sub(/^-[[:space:]]*/, "", key_line)
                    }
                    colon = index(key_line, ":")
                    if (colon == 0) {
                        return ""
                    }
                    return trim(substr(key_line, colon + 1))
                }
                function has_explicit_mapping_key_syntax(line,    key_line) {
                    key_line = trim(line)
                    sub(/^-[[:space:]]*/, "", key_line)
                    return key_line ~ /^\?([[:space:]]+|$)/
                }
                function has_unclosed_inline_flow_map(value,    i, depth, ch) {
                    depth = 0
                    for (i = 1; i <= length(value); i++) {
                        ch = substr(value, i, 1)
                        if (ch == "{") {
                            depth++
                        } else if (ch == "}") {
                            depth--
                        }
                    }
                    return depth > 0
                }
                function is_flow_map_child_value(line) {
                    return trim(line) ~ /^\{/
                }
                function has_yaml_alias_or_anchor_value(value) {
                    return value != "" && (index(value, "*") > 0 || index(value, "&") > 0)
                }
                function has_yaml_merge_key(line, from_dash) {
                    return yaml_key_from_mapping(line, from_dash) == "<<"
                }
                function update_job_defaults_scope(line,    key, value) {
                    if (trimmed != "") {
                        if (in_job_defaults_run == 1 && leading_spaces(line) <= job_defaults_run_indent) {
                            in_job_defaults_run = 0
                        }
                        if (in_job_defaults == 1 && leading_spaces(line) <= job_defaults_indent) {
                            in_job_defaults = 0
                            in_job_defaults_run = 0
                        }
                    }

                    if (job_key_indent >= 0 &&
                        leading_spaces(line) == job_key_indent &&
                        yaml_key_from_mapping(line, 0) == "defaults") {
                        value = yaml_mapping_value(line, 0)
                        if (has_yaml_alias_or_anchor_value(value)) {
                            saw_alias_or_anchor_defaults_value = 1
                        }
                        if (value != "" && index(value, "\\") > 0) {
                            saw_escaped_inline_defaults_value = 1
                        }
                        if (has_unclosed_inline_flow_map(value)) {
                            saw_multiline_inline_defaults_value = 1
                        }
                        if (index(value, "run") > 0 && index(value, "working-directory") > 0) {
                            saw_job_defaults_run_working_directory = 1
                        }
                        in_job_defaults = 1
                        in_job_defaults_run = 0
                        job_defaults_indent = leading_spaces(line)
                        return
                    }

                    if (in_job_defaults == 1 &&
                        leading_spaces(line) == job_defaults_indent + 2 &&
                        has_yaml_merge_key(line, 0)) {
                        saw_defaults_merge_key = 1
                        return
                    }

                    if (in_job_defaults == 1 &&
                        leading_spaces(line) == job_defaults_indent + 2 &&
                        (is_flow_map_child_value(line) || substr(trimmed, 1, 1) == "*" || substr(trimmed, 1, 1) == "&")) {
                        if (is_flow_map_child_value(line)) {
                            saw_flow_map_child_defaults_value = 1
                        } else {
                            saw_alias_or_anchor_defaults_value = 1
                        }
                        return
                    }

                    if (in_job_defaults == 1 &&
                        leading_spaces(line) == job_defaults_indent + 2 &&
                        yaml_key_from_mapping(line, 0) == "run") {
                        value = yaml_mapping_value(line, 0)
                        if (has_yaml_alias_or_anchor_value(value)) {
                            saw_alias_or_anchor_defaults_value = 1
                        }
                        if (value != "" && index(value, "\\") > 0) {
                            saw_escaped_inline_defaults_value = 1
                        }
                        if (has_unclosed_inline_flow_map(value)) {
                            saw_multiline_inline_defaults_value = 1
                        }
                        if (index(value, "working-directory") > 0) {
                            saw_job_defaults_run_working_directory = 1
                        }
                        in_job_defaults_run = 1
                        job_defaults_run_indent = leading_spaces(line)
                        return
                    }

                    if (in_job_defaults_run == 1 &&
                        leading_spaces(line) == job_defaults_run_indent + 2) {
                        key = yaml_key_from_mapping(line, 0)
                        if (key == "<<") {
                            saw_defaults_merge_key = 1
                            return
                        }
                        if (is_flow_map_child_value(line)) {
                            saw_flow_map_child_defaults_value = 1
                            return
                        }
                        if (substr(trimmed, 1, 1) == "*" || substr(trimmed, 1, 1) == "&") {
                            saw_alias_or_anchor_defaults_value = 1
                            return
                        }
                        if (key == "working-directory") {
                            saw_job_defaults_run_working_directory = 1
                        }
                    }
                }
                function reset_current_step() {
                    current_saw_target_name = 0
                    current_saw_step_env = 0
                    current_saw_step_if = 0
                    current_saw_step_continue_on_error = 0
                    current_saw_step_shell_bash = 0
                    current_saw_step_working_directory = 0
                    current_saw_step_merge_key = 0
                    current_run_key_count = 0
                    current_saw_exact_run_literal = 0
                    clear_body()
                }
                function remember_target_step(    i) {
                    step_count++
                    saw_step_env = current_saw_step_env
                    saw_step_if = current_saw_step_if
                    saw_step_continue_on_error = current_saw_step_continue_on_error
                    saw_step_shell_bash = current_saw_step_shell_bash
                    saw_step_working_directory = current_saw_step_working_directory
                    saw_step_merge_key = current_saw_step_merge_key
                    run_key_count = current_run_key_count
                    saw_exact_run_literal = current_saw_exact_run_literal
                    target_body_count = body_count
                    for (i = 1; i <= body_count; i++) {
                        target_body[i] = body[i]
                    }
                }
                function finish_step() {
                    if (in_step == 1 && current_saw_target_name == 1) {
                        remember_target_step()
                    }
                    in_step = 0
                    in_run = 0
                    reset_current_step()
                }
                function parse_top_level_step_key(line, from_dash,    key, value) {
                    key = yaml_key_from_mapping(line, from_dash)
                    if (key == "name") {
                        value = yaml_mapping_value(line, from_dash)
                        if ((substr(value, 1, 1) == "\"" && substr(value, length(value), 1) == "\"") ||
                            (substr(value, 1, 1) == "\047" && substr(value, length(value), 1) == "\047")) {
                            value = substr(value, 2, length(value) - 2)
                        }
                        if (value == step_name) {
                            current_saw_target_name = 1
                        }
                    }
                    if (key == "if") {
                        current_saw_step_if = 1
                    }
                    if (key == "env") {
                        current_saw_step_env = 1
                    }
                    if (key == "continue-on-error") {
                        current_saw_step_continue_on_error = 1
                    }
                    if (key == "shell" && yaml_mapping_value(line, from_dash) == "bash") {
                        current_saw_step_shell_bash = 1
                    }
                    if (key == "working-directory") {
                        current_saw_step_working_directory = 1
                    }
                    if (key == "<<") {
                        current_saw_step_merge_key = 1
                    }
                    if (key == "run") {
                        current_run_key_count++
                        if (yaml_mapping_value(line, from_dash) == "|") {
                            current_saw_exact_run_literal = 1
                            in_run = 1
                            run_indent = leading_spaces(line)
                        }
                    }
                }
                function start_step(line) {
                    finish_step()
                    in_step = 1
                    step_indent = leading_spaces(line)
                    if (step_list_indent < 0) {
                        step_list_indent = step_indent
                    }
                    parse_top_level_step_key(line, 1)
                }
                function emit_normalized_body(    i, min_indent, last_nonblank, spaces, line) {
                    min_indent = -1
                    last_nonblank = 0
                    for (i = 1; i <= target_body_count; i++) {
                        if (trim(target_body[i]) == "") {
                            continue
                        }
                        spaces = leading_spaces(target_body[i])
                        if (min_indent < 0 || spaces < min_indent) {
                            min_indent = spaces
                        }
                        last_nonblank = i
                    }
                    print "STATUS:OK"
                    if (last_nonblank == 0) {
                        return
                    }
                    for (i = 1; i <= last_nonblank; i++) {
                        line = target_body[i]
                        if (length(line) >= min_indent) {
                            line = substr(line, min_indent + 1)
                        } else {
                            line = ""
                        }
                        print line
                    }
                }
                BEGIN {
                    step_name = ENVIRON["POSTGRES_CONTRACT_STEP_NAME"]
                    in_steps = 0
                    in_step = 0
                    in_run = 0
                    step_count = 0
                    saw_step_env = 0
                    saw_step_if = 0
                    saw_step_continue_on_error = 0
                    saw_step_shell_bash = 0
                    saw_step_working_directory = 0
                    saw_step_merge_key = 0
                    run_key_count = 0
                    saw_exact_run_literal = 0
                    run_indent = 0
                    step_indent = 0
                    step_list_indent = -1
                    steps_indent = 0
                    job_key_indent = -1
                    saw_job_continue_on_error = 0
                    saw_job_env = 0
                    saw_job_merge_key = 0
                    job_if_count = 0
                    job_if_value = ""
                    in_job_if = 0
                    job_if_indent = 0
                    saw_job_defaults_run_working_directory = 0
                    in_job_defaults = 0
                    in_job_defaults_run = 0
                    job_defaults_indent = 0
                    job_defaults_run_indent = 0
                    saw_explicit_mapping_key = 0
                    saw_escaped_double_quoted_key = 0
                    saw_escaped_inline_defaults_value = 0
                    saw_multiline_inline_defaults_value = 0
                    saw_flow_map_child_defaults_value = 0
                    saw_alias_or_anchor_defaults_value = 0
                    saw_defaults_merge_key = 0
                    body_count = 0
                    target_body_count = 0
                    reset_current_step()
                }
                {
                    sub(/\r$/, "", $0)
                    line = $0
                    trimmed = trim(line)
                    if (NR == 1) {
                        job_key_indent = leading_spaces(line) + 2
                    }

                    if (has_explicit_mapping_key_syntax(line)) {
                        saw_explicit_mapping_key = 1
                    }

                    if (in_job_if == 1) {
                        if (trimmed != "" && leading_spaces(line) <= job_if_indent) {
                            in_job_if = 0
                        } else {
                            collect_job_if_value(line)
                            next
                        }
                    }

                    update_job_defaults_scope(line)

                    if (in_run == 1) {
                        if (trimmed != "" && leading_spaces(line) <= run_indent) {
                            in_run = 0
                        } else {
                            collect_run_body_line(line)
                            next
                        }
                    }

                    if (in_steps == 0 &&
                        yaml_key_from_mapping(line, 0) == "steps" &&
                        yaml_mapping_value(line, 0) == "") {
                        in_steps = 1
                        steps_indent = leading_spaces(line)
                        next
                    }

                    if (in_steps == 1 && trimmed != "" && leading_spaces(line) <= steps_indent) {
                        finish_step()
                        in_steps = 0
                    }

                    if (job_key_indent >= 0 &&
                        leading_spaces(line) == job_key_indent &&
                        has_yaml_merge_key(line, 0)) {
                        saw_job_merge_key = 1
                    }

                    if (job_key_indent >= 0 &&
                        leading_spaces(line) == job_key_indent &&
                        yaml_key_from_mapping(line, 0) == "continue-on-error") {
                        saw_job_continue_on_error = 1
                    }

                    if (job_key_indent >= 0 &&
                        leading_spaces(line) == job_key_indent &&
                        yaml_key_from_mapping(line, 0) == "env") {
                        saw_job_env = 1
                    }

                    if (job_key_indent >= 0 &&
                        leading_spaces(line) == job_key_indent &&
                        yaml_key_from_mapping(line, 0) == "if") {
                        job_if_count++
                        value = yaml_mapping_value(line, 0)
                        if (value == "") {
                            in_job_if = 1
                            job_if_indent = leading_spaces(line)
                        } else {
                            collect_job_if_value(value)
                        }
                    }

                    if (in_steps != 1) {
                        next
                    }

                    if ((step_list_indent < 0 || leading_spaces(line) == step_list_indent) &&
                        (trimmed == "-" || (substr(trimmed, 1, 1) == "-" && yaml_key_from_mapping(line, 1) != ""))) {
                        start_step(line)
                        next
                    }

                    if (in_step == 1 &&
                        leading_spaces(line) == step_indent + 2 &&
                        yaml_key_from_mapping(line, 0) != "") {
                        parse_top_level_step_key(line, 0)
                        next
                    }
                }
                END {
                    finish_step()
                    if (saw_explicit_mapping_key == 1) {
                        print "STATUS:HAS_EXPLICIT_MAPPING_KEY"
                    } else if (saw_escaped_double_quoted_key == 1) {
                        print "STATUS:HAS_ESCAPED_DOUBLE_QUOTED_KEY"
                    } else if (saw_escaped_inline_defaults_value == 1) {
                        print "STATUS:HAS_ESCAPED_INLINE_DEFAULTS_VALUE"
                    } else if (saw_multiline_inline_defaults_value == 1) {
                        print "STATUS:HAS_MULTILINE_INLINE_DEFAULTS_VALUE"
                    } else if (saw_flow_map_child_defaults_value == 1) {
                        print "STATUS:HAS_FLOW_MAP_CHILD_DEFAULTS_VALUE"
                    } else if (saw_defaults_merge_key == 1) {
                        print "STATUS:HAS_DEFAULTS_MERGE_KEY"
                    } else if (saw_alias_or_anchor_defaults_value == 1) {
                        print "STATUS:HAS_ALIAS_OR_ANCHOR_DEFAULTS_VALUE"
                    } else if (job_if_count == 0) {
                        print "STATUS:MISSING_JOB_IF"
                    } else if (job_if_count > 1) {
                        print "STATUS:DUPLICATE_JOB_IF"
                    } else if (job_if_value != ENVIRON["POSTGRES_CONTRACT_EXPECTED_JOB_IF"]) {
                        print "STATUS:HAS_INVALID_JOB_IF"
                    } else if (step_count == 0) {
                        print "STATUS:MISSING_STEP"
                    } else if (step_count > 1) {
                        print "STATUS:DUPLICATE_STEP"
                    } else if (saw_job_continue_on_error == 1) {
                        print "STATUS:HAS_JOB_CONTINUE_ON_ERROR"
                    } else if (saw_job_merge_key == 1) {
                        print "STATUS:HAS_JOB_MERGE_KEY"
                    } else if (saw_job_env == 1) {
                        print "STATUS:HAS_JOB_ENV"
                    } else if (saw_job_defaults_run_working_directory == 1) {
                        print "STATUS:HAS_JOB_DEFAULTS_RUN_WORKING_DIRECTORY"
                    } else if (saw_step_env == 1) {
                        print "STATUS:HAS_STEP_ENV"
                    } else if (saw_step_if == 1) {
                        print "STATUS:HAS_STEP_IF"
                    } else if (saw_step_continue_on_error == 1) {
                        print "STATUS:HAS_STEP_CONTINUE_ON_ERROR"
                    } else if (saw_step_working_directory == 1) {
                        print "STATUS:HAS_STEP_WORKING_DIRECTORY"
                    } else if (saw_step_merge_key == 1) {
                        print "STATUS:HAS_STEP_MERGE_KEY"
                    } else if (saw_step_shell_bash == 0) {
                        print "STATUS:MISSING_STEP_SHELL_BASH"
                    } else if (run_key_count != 1 || saw_exact_run_literal == 0) {
                        print "STATUS:MISSING_EXACT_RUN_LITERAL"
                    } else {
                        emit_normalized_body()
                    }
                }
'
    scan_postgres_contract_block() {
        local block="$1"
        POSTGRES_CONTRACT_EXPECTED_JOB_IF="$postgres_contract_expected_job_if" \
            POSTGRES_CONTRACT_STEP_NAME="$postgres_contract_step_name" \
            awk "$postgres_contract_awk" <<< "$block"
    }

    # Workflow-scope defaults/env are outside the extracted job block, but
    # they can still change the named step execution context. Keep env focused
    # on execution-shaping names so unrelated workflow-level constants remain
    # available to other jobs.
    # shellcheck disable=SC2016
    postgres_contract_workflow_defaults_awk='
                function trim(s) {
                    sub(/^[[:space:]]+/, "", s)
                    sub(/[[:space:]]+$/, "", s)
                    return s
                }
                function leading_spaces(s,    n) {
                    n = 0
                    while (substr(s, n + 1, 1) == " ") n++
                    return n
                }
                function unquote_yaml_key(key,    inner) {
                    key = trim(key)
                    if (substr(key, 1, 1) == "\"" && substr(key, length(key), 1) == "\"") {
                        inner = substr(key, 2, length(key) - 2)
                        if (index(inner, "\\") > 0) {
                            saw_escaped_double_quoted_key = 1
                        }
                        return inner
                    }
                    if (substr(key, 1, 1) == "\047" && substr(key, length(key), 1) == "\047") {
                        return substr(key, 2, length(key) - 2)
                    }
                    return key
                }
                function yaml_key_from_mapping(line,    key_line, colon) {
                    key_line = trim(line)
                    colon = index(key_line, ":")
                    if (colon == 0) {
                        return ""
                    }
                    return unquote_yaml_key(substr(key_line, 1, colon - 1))
                }
                function yaml_mapping_value(line,    key_line, colon) {
                    key_line = trim(line)
                    colon = index(key_line, ":")
                    if (colon == 0) {
                        return ""
                    }
                    return trim(substr(key_line, colon + 1))
                }
                function has_explicit_mapping_key_syntax(line,    key_line) {
                    key_line = trim(line)
                    return key_line ~ /^\?([[:space:]]+|$)/
                }
                function has_unclosed_inline_flow_map(value,    i, depth, ch) {
                    depth = 0
                    for (i = 1; i <= length(value); i++) {
                        ch = substr(value, i, 1)
                        if (ch == "{") {
                            depth++
                        } else if (ch == "}") {
                            depth--
                        }
                    }
                    return depth > 0
                }
                function is_flow_map_child_value(line) {
                    return trim(line) ~ /^\{/
                }
                function has_yaml_alias_or_anchor_value(value) {
                    return value != "" && (index(value, "*") > 0 || index(value, "&") > 0)
                }
                function has_yaml_merge_key(line) {
                    return yaml_key_from_mapping(line) == "<<"
                }
                function is_execution_shaping_env_key(key) {
                    return key == "BASH_ENV" ||
                        key == "PATH" ||
                        key == "GOFLAGS" ||
                        key == "GOTOOLCHAIN" ||
                        key == "GOROOT" ||
                        key == "SHELL"
                }
                function has_inline_env_key(value, key) {
                    return value ~ "(^|[^A-Za-z0-9_])" key "[[:space:]]*:" ||
                        value ~ "(^|[^A-Za-z0-9_])\"" key "\"[[:space:]]*:" ||
                        value ~ "(^|[^A-Za-z0-9_])\047" key "\047[[:space:]]*:"
                }
                function has_execution_shaping_env_key(value) {
                    return has_inline_env_key(value, "BASH_ENV") ||
                        has_inline_env_key(value, "PATH") ||
                        has_inline_env_key(value, "GOFLAGS") ||
                        has_inline_env_key(value, "GOTOOLCHAIN") ||
                        has_inline_env_key(value, "GOROOT") ||
                        has_inline_env_key(value, "SHELL")
                }
                function update_workflow_env_scope(line,    key, value) {
                    if (trimmed != "" &&
                        in_workflow_env == 1 &&
                        leading_spaces(line) <= workflow_env_indent) {
                        in_workflow_env = 0
                    }

                    if (leading_spaces(line) == 0 &&
                        yaml_key_from_mapping(line) == "env") {
                        value = yaml_mapping_value(line)
                        if (has_yaml_alias_or_anchor_value(value)) {
                            saw_workflow_env_alias_or_anchor_value = 1
                        }
                        if (value != "" && index(value, "\\") > 0) {
                            saw_workflow_env_escaped_inline_value = 1
                        }
                        if (has_unclosed_inline_flow_map(value)) {
                            saw_workflow_env_multiline_inline_value = 1
                        }
                        if (has_execution_shaping_env_key(value)) {
                            saw_workflow_env_execution_shaping = 1
                        }
                        in_workflow_env = 1
                        workflow_env_indent = leading_spaces(line)
                        return
                    }

                    if (in_workflow_env == 1 &&
                        leading_spaces(line) == workflow_env_indent + 2) {
                        key = yaml_key_from_mapping(line)
                        if (key == "<<") {
                            saw_workflow_env_merge_key = 1
                            return
                        }
                        if (is_flow_map_child_value(line)) {
                            saw_workflow_env_flow_map_child_value = 1
                            return
                        }
                        if (substr(trimmed, 1, 1) == "*" || substr(trimmed, 1, 1) == "&") {
                            saw_workflow_env_alias_or_anchor_value = 1
                            return
                        }
                        if (is_execution_shaping_env_key(key)) {
                            saw_workflow_env_execution_shaping = 1
                        }
                    }
                }
                function update_workflow_defaults_scope(line,    key, value) {
                    if (trimmed != "") {
                        if (in_workflow_defaults_run == 1 && leading_spaces(line) <= workflow_defaults_run_indent) {
                            in_workflow_defaults_run = 0
                        }
                        if (in_workflow_defaults == 1 && leading_spaces(line) <= workflow_defaults_indent) {
                            in_workflow_defaults = 0
                            in_workflow_defaults_run = 0
                        }
                    }

                    if (leading_spaces(line) == 0 &&
                        yaml_key_from_mapping(line) == "defaults") {
                        value = yaml_mapping_value(line)
                        if (has_yaml_alias_or_anchor_value(value)) {
                            saw_alias_or_anchor_defaults_value = 1
                        }
                        if (value != "" && index(value, "\\") > 0) {
                            saw_escaped_inline_defaults_value = 1
                        }
                        if (has_unclosed_inline_flow_map(value)) {
                            saw_multiline_inline_defaults_value = 1
                        }
                        if (index(value, "run") > 0 && index(value, "working-directory") > 0) {
                            saw_workflow_defaults_run_working_directory = 1
                        }
                        in_workflow_defaults = 1
                        in_workflow_defaults_run = 0
                        workflow_defaults_indent = leading_spaces(line)
                        return
                    }

                    if (in_workflow_defaults == 1 &&
                        leading_spaces(line) == workflow_defaults_indent + 2 &&
                        has_yaml_merge_key(line)) {
                        saw_workflow_defaults_merge_key = 1
                        return
                    }

                    if (in_workflow_defaults == 1 &&
                        leading_spaces(line) == workflow_defaults_indent + 2 &&
                        (is_flow_map_child_value(line) || substr(trimmed, 1, 1) == "*" || substr(trimmed, 1, 1) == "&")) {
                        if (is_flow_map_child_value(line)) {
                            saw_flow_map_child_defaults_value = 1
                        } else {
                            saw_alias_or_anchor_defaults_value = 1
                        }
                        return
                    }

                    if (in_workflow_defaults == 1 &&
                        leading_spaces(line) == workflow_defaults_indent + 2 &&
                        yaml_key_from_mapping(line) == "run") {
                        value = yaml_mapping_value(line)
                        if (has_yaml_alias_or_anchor_value(value)) {
                            saw_alias_or_anchor_defaults_value = 1
                        }
                        if (value != "" && index(value, "\\") > 0) {
                            saw_escaped_inline_defaults_value = 1
                        }
                        if (has_unclosed_inline_flow_map(value)) {
                            saw_multiline_inline_defaults_value = 1
                        }
                        if (index(value, "working-directory") > 0) {
                            saw_workflow_defaults_run_working_directory = 1
                        }
                        in_workflow_defaults_run = 1
                        workflow_defaults_run_indent = leading_spaces(line)
                        return
                    }

                    if (in_workflow_defaults_run == 1 &&
                        leading_spaces(line) == workflow_defaults_run_indent + 2) {
                        key = yaml_key_from_mapping(line)
                        if (key == "<<") {
                            saw_workflow_defaults_merge_key = 1
                            return
                        }
                        if (is_flow_map_child_value(line)) {
                            saw_flow_map_child_defaults_value = 1
                            return
                        }
                        if (substr(trimmed, 1, 1) == "*" || substr(trimmed, 1, 1) == "&") {
                            saw_alias_or_anchor_defaults_value = 1
                            return
                        }
                        if (key == "working-directory") {
                            saw_workflow_defaults_run_working_directory = 1
                        }
                    }
                }
                BEGIN {
                    in_workflow_env = 0
                    workflow_env_indent = 0
                    in_workflow_defaults = 0
                    in_workflow_defaults_run = 0
                    workflow_defaults_indent = 0
                    workflow_defaults_run_indent = 0
                    saw_workflow_defaults_run_working_directory = 0
                    saw_explicit_mapping_key = 0
                    saw_escaped_double_quoted_key = 0
                    saw_escaped_inline_defaults_value = 0
                    saw_multiline_inline_defaults_value = 0
                    saw_flow_map_child_defaults_value = 0
                    saw_alias_or_anchor_defaults_value = 0
                    saw_workflow_defaults_merge_key = 0
                    saw_workflow_env_execution_shaping = 0
                    saw_workflow_env_merge_key = 0
                    saw_workflow_env_alias_or_anchor_value = 0
                    saw_workflow_env_escaped_inline_value = 0
                    saw_workflow_env_multiline_inline_value = 0
                    saw_workflow_env_flow_map_child_value = 0
                }
                {
                    sub(/\r$/, "", $0)
                    line = $0
                    trimmed = trim(line)
                    if (has_explicit_mapping_key_syntax(line)) {
                        saw_explicit_mapping_key = 1
                    }
                    update_workflow_env_scope(line)
                    update_workflow_defaults_scope(line)
                }
                END {
                    if (saw_explicit_mapping_key == 1) {
                        print "STATUS:HAS_WORKFLOW_DEFAULTS_EXPLICIT_MAPPING_KEY"
                    } else if (saw_escaped_double_quoted_key == 1) {
                        print "STATUS:HAS_WORKFLOW_DEFAULTS_ESCAPED_DOUBLE_QUOTED_KEY"
                    } else if (saw_escaped_inline_defaults_value == 1) {
                        print "STATUS:HAS_WORKFLOW_DEFAULTS_ESCAPED_INLINE_VALUE"
                    } else if (saw_multiline_inline_defaults_value == 1) {
                        print "STATUS:HAS_WORKFLOW_DEFAULTS_MULTILINE_INLINE_VALUE"
                    } else if (saw_flow_map_child_defaults_value == 1) {
                        print "STATUS:HAS_WORKFLOW_DEFAULTS_FLOW_MAP_CHILD_VALUE"
                    } else if (saw_workflow_defaults_merge_key == 1) {
                        print "STATUS:HAS_WORKFLOW_DEFAULTS_MERGE_KEY"
                    } else if (saw_alias_or_anchor_defaults_value == 1) {
                        print "STATUS:HAS_WORKFLOW_DEFAULTS_ALIAS_OR_ANCHOR_VALUE"
                    } else if (saw_workflow_env_escaped_inline_value == 1) {
                        print "STATUS:HAS_WORKFLOW_ENV_ESCAPED_INLINE_VALUE"
                    } else if (saw_workflow_env_multiline_inline_value == 1) {
                        print "STATUS:HAS_WORKFLOW_ENV_MULTILINE_INLINE_VALUE"
                    } else if (saw_workflow_env_flow_map_child_value == 1) {
                        print "STATUS:HAS_WORKFLOW_ENV_FLOW_MAP_CHILD_VALUE"
                    } else if (saw_workflow_env_merge_key == 1) {
                        print "STATUS:HAS_WORKFLOW_ENV_MERGE_KEY"
                    } else if (saw_workflow_env_alias_or_anchor_value == 1) {
                        print "STATUS:HAS_WORKFLOW_ENV_ALIAS_OR_ANCHOR_VALUE"
                    } else if (saw_workflow_env_execution_shaping == 1) {
                        print "STATUS:HAS_WORKFLOW_ENV_EXECUTION_SHAPING"
                    } else if (saw_workflow_defaults_run_working_directory == 1) {
                        print "STATUS:HAS_WORKFLOW_DEFAULTS_RUN_WORKING_DIRECTORY"
                    } else {
                        print "STATUS:OK"
                    }
                }
'
    scan_postgres_contract_workflow_defaults() {
        local workflow="$1"
        awk "$postgres_contract_workflow_defaults_awk" <<< "$workflow"
    }

    postgres_contract_step_scan="$(scan_postgres_contract_block "$postgres_migrations_block")"
    postgres_contract_step_status="${postgres_contract_step_scan%%$'\n'*}"
    postgres_contract_actual_body=""
    if [[ "$postgres_contract_step_scan" != "$postgres_contract_step_status" ]]; then
        postgres_contract_actual_body="${postgres_contract_step_scan#*$'\n'}"
    fi

    case "$postgres_contract_step_status" in
        STATUS:MISSING_STEP)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must include the named execution step" \
                "$CI_WORKFLOW" \
                "postgres-contract-step" \
                "name: $postgres_contract_step_name"
            ;;
        STATUS:DUPLICATE_STEP)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must include exactly one named execution step" \
                "$CI_WORKFLOW" \
                "postgres-contract-step" \
                "name: $postgres_contract_step_name"
            ;;
        STATUS:HAS_JOB_CONTINUE_ON_ERROR)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must not have job-level continue-on-error" \
                "$CI_WORKFLOW" \
                "postgres-contract-job-continue-on-error" \
                "postgres-migrations"
            ;;
        STATUS:HAS_JOB_MERGE_KEY)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must not use YAML merge keys; merged mappings can hide protected job keys" \
                "$CI_WORKFLOW" \
                "postgres-contract-job-merge-key" \
                "<<"
            ;;
        STATUS:HAS_JOB_ENV)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must not set job-level env; environment inheritance can alter the protected shell and Go execution" \
                "$CI_WORKFLOW" \
                "postgres-contract-job-env" \
                "postgres-migrations.env"
            ;;
        STATUS:HAS_JOB_DEFAULTS_RUN_WORKING_DIRECTORY)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must not set defaults.run.working-directory; the protected step must not inherit a non-root working directory" \
                "$CI_WORKFLOW" \
                "postgres-contract-job-defaults-run-working-directory" \
                "defaults.run.working-directory"
            ;;
        STATUS:MISSING_JOB_IF)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must declare the required job-level if guard" \
                "$CI_WORKFLOW" \
                "postgres-contract-job-if" \
                "$postgres_contract_expected_job_if"
            ;;
        STATUS:DUPLICATE_JOB_IF)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must declare exactly one job-level if guard" \
                "$CI_WORKFLOW" \
                "postgres-contract-job-if" \
                "$postgres_contract_expected_job_if"
            ;;
        STATUS:HAS_INVALID_JOB_IF)
            contract_record_failure \
                "Postgres migration-up and repository contracts job-level if guard must exactly preserve the required expression" \
                "$CI_WORKFLOW" \
                "postgres-contract-job-if" \
                "$postgres_contract_expected_job_if"
            ;;
        STATUS:HAS_STEP_ENV)
            contract_record_failure \
                "Postgres migration-up and repository contracts step must not set step-level env; environment overrides can alter the protected shell and Go execution" \
                "$CI_WORKFLOW" \
                "postgres-contract-step-env" \
                "name: $postgres_contract_step_name"
            ;;
        STATUS:HAS_STEP_IF)
            contract_record_failure \
                "Postgres migration-up and repository contracts step must not have a step-level if guard" \
                "$CI_WORKFLOW" \
                "postgres-contract-step-if" \
                "name: $postgres_contract_step_name"
            ;;
        STATUS:HAS_STEP_CONTINUE_ON_ERROR)
            contract_record_failure \
                "Postgres migration-up and repository contracts step must not have step-level continue-on-error" \
                "$CI_WORKFLOW" \
                "postgres-contract-step-continue-on-error" \
                "name: $postgres_contract_step_name"
            ;;
        STATUS:HAS_STEP_WORKING_DIRECTORY)
            contract_record_failure \
                "Postgres migration-up and repository contracts step must not set working-directory; the exact go test command must run from the repository root" \
                "$CI_WORKFLOW" \
                "postgres-contract-step-working-directory" \
                "name: $postgres_contract_step_name"
            ;;
        STATUS:HAS_STEP_MERGE_KEY)
            contract_record_failure \
                "Postgres migration-up and repository contracts step must not use YAML merge keys; merged mappings can hide protected step keys" \
                "$CI_WORKFLOW" \
                "postgres-contract-step-merge-key" \
                "name: $postgres_contract_step_name"
            ;;
        STATUS:MISSING_STEP_SHELL_BASH)
            contract_record_failure \
                "Postgres migration-up and repository contracts step must pin shell: bash" \
                "$CI_WORKFLOW" \
                "postgres-contract-step-shell" \
                "shell: bash"
            ;;
        STATUS:MISSING_EXACT_RUN_LITERAL)
            contract_record_failure \
                "Postgres migration-up and repository contracts step must use exactly one run: | block" \
                "$CI_WORKFLOW" \
                "postgres-contract-step-run-body" \
                "run: |"
            ;;
        STATUS:HAS_EXPLICIT_MAPPING_KEY)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must not use YAML explicit mapping key syntax" \
                "$CI_WORKFLOW" \
                "postgres-contract-explicit-mapping-key" \
                "postgres-migrations"
            ;;
        STATUS:HAS_ESCAPED_DOUBLE_QUOTED_KEY)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must not use YAML double-quoted mapping keys with backslash escapes" \
                "$CI_WORKFLOW" \
                "postgres-contract-escaped-double-quoted-key" \
                "postgres-migrations"
            ;;
        STATUS:HAS_ESCAPED_INLINE_DEFAULTS_VALUE)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must not use backslash escapes inside inline defaults/run mapping values" \
                "$CI_WORKFLOW" \
                "postgres-contract-escaped-inline-defaults-value" \
                "defaults.run"
            ;;
        STATUS:HAS_MULTILINE_INLINE_DEFAULTS_VALUE)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must not use multiline inline defaults/run flow-map values" \
                "$CI_WORKFLOW" \
                "postgres-contract-multiline-inline-defaults-value" \
                "defaults.run"
            ;;
        STATUS:HAS_FLOW_MAP_CHILD_DEFAULTS_VALUE)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must not use flow-map child values under defaults/defaults.run" \
                "$CI_WORKFLOW" \
                "postgres-contract-flow-map-child-defaults-value" \
                "defaults.run"
            ;;
        STATUS:HAS_DEFAULTS_MERGE_KEY)
            contract_record_failure \
                "Postgres migration-up and repository contracts job defaults must not use YAML merge keys; merged mappings can hide defaults.run.working-directory" \
                "$CI_WORKFLOW" \
                "postgres-contract-defaults-merge-key" \
                "defaults.run"
            ;;
        STATUS:HAS_ALIAS_OR_ANCHOR_DEFAULTS_VALUE)
            contract_record_failure \
                "Postgres migration-up and repository contracts job must not use YAML aliases or anchors in defaults/defaults.run values" \
                "$CI_WORKFLOW" \
                "postgres-contract-alias-or-anchor-defaults-value" \
                "defaults.run"
            ;;
        STATUS:OK)
            if [[ "$postgres_contract_actual_body" != "$postgres_contract_expected_body" ]]; then
                contract_record_failure \
                    "Postgres migration-up and repository contracts step run body must exactly match the required protected command sequence" \
                    "$CI_WORKFLOW" \
                    "postgres-contract-step-run-body" \
                    "$postgres_contract_expected_body"
            fi
            ;;
        *)
            contract_record_failure \
                "Postgres migration-up and repository contracts step scanner returned an unexpected status" \
                "$CI_WORKFLOW" \
                "postgres-contract-step-scan-status" \
                "$postgres_contract_step_status"
            ;;
    esac

    postgres_contract_workflow_defaults_scan="$(scan_postgres_contract_workflow_defaults "$(cat "$CI_WORKFLOW")")"
    case "$postgres_contract_workflow_defaults_scan" in
        STATUS:OK)
            ;;
        STATUS:HAS_WORKFLOW_DEFAULTS_RUN_WORKING_DIRECTORY)
            contract_record_failure \
                "CI workflow must not set workflow-level defaults.run.working-directory while the Postgres migration-up and repository contracts step relies on repository-root execution" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-defaults-run-working-directory" \
                "defaults.run.working-directory"
            ;;
        STATUS:HAS_WORKFLOW_DEFAULTS_EXPLICIT_MAPPING_KEY)
            contract_record_failure \
                "CI workflow defaults.run block must not use YAML explicit mapping key syntax" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-defaults-explicit-mapping-key" \
                "defaults.run"
            ;;
        STATUS:HAS_WORKFLOW_DEFAULTS_ESCAPED_DOUBLE_QUOTED_KEY)
            contract_record_failure \
                "CI workflow defaults.run block must not use YAML double-quoted mapping keys with backslash escapes" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-defaults-escaped-double-quoted-key" \
                "defaults.run"
            ;;
        STATUS:HAS_WORKFLOW_DEFAULTS_ESCAPED_INLINE_VALUE)
            contract_record_failure \
                "CI workflow defaults.run block must not use backslash escapes inside inline defaults/run mapping values" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-defaults-escaped-inline-value" \
                "defaults.run"
            ;;
        STATUS:HAS_WORKFLOW_DEFAULTS_MULTILINE_INLINE_VALUE)
            contract_record_failure \
                "CI workflow defaults.run block must not use multiline inline defaults/run flow-map values" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-defaults-multiline-inline-value" \
                "defaults.run"
            ;;
        STATUS:HAS_WORKFLOW_DEFAULTS_FLOW_MAP_CHILD_VALUE)
            contract_record_failure \
                "CI workflow defaults.run block must not use flow-map child values under defaults/defaults.run" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-defaults-flow-map-child-value" \
                "defaults.run"
            ;;
        STATUS:HAS_WORKFLOW_DEFAULTS_MERGE_KEY)
            contract_record_failure \
                "CI workflow defaults.run block must not use YAML merge keys; merged mappings can hide defaults.run.working-directory" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-defaults-merge-key" \
                "defaults.run"
            ;;
        STATUS:HAS_WORKFLOW_DEFAULTS_ALIAS_OR_ANCHOR_VALUE)
            contract_record_failure \
                "CI workflow defaults.run block must not use YAML aliases or anchors in defaults/defaults.run values" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-defaults-alias-or-anchor-value" \
                "defaults.run"
            ;;
        STATUS:HAS_WORKFLOW_ENV_EXECUTION_SHAPING)
            contract_record_failure \
                "CI workflow must not set workflow-level execution-shaping env for the protected Postgres contract step" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-env-execution-shaping" \
                "BASH_ENV/PATH/GOFLAGS/GOTOOLCHAIN/GOROOT/SHELL"
            ;;
        STATUS:HAS_WORKFLOW_ENV_ESCAPED_INLINE_VALUE)
            contract_record_failure \
                "CI workflow env block must not use backslash escapes inside inline env mapping values" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-env-escaped-inline-value" \
                "env"
            ;;
        STATUS:HAS_WORKFLOW_ENV_MULTILINE_INLINE_VALUE)
            contract_record_failure \
                "CI workflow env block must not use multiline inline env flow-map values" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-env-multiline-inline-value" \
                "env"
            ;;
        STATUS:HAS_WORKFLOW_ENV_FLOW_MAP_CHILD_VALUE)
            contract_record_failure \
                "CI workflow env block must not use flow-map child values" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-env-flow-map-child-value" \
                "env"
            ;;
        STATUS:HAS_WORKFLOW_ENV_MERGE_KEY)
            contract_record_failure \
                "CI workflow env block must not use YAML merge keys; merged mappings can hide execution-shaping env" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-env-merge-key" \
                "env"
            ;;
        STATUS:HAS_WORKFLOW_ENV_ALIAS_OR_ANCHOR_VALUE)
            contract_record_failure \
                "CI workflow env block must not use YAML aliases or anchors; aliases can hide execution-shaping env" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-env-alias-or-anchor-value" \
                "env"
            ;;
        *)
            contract_record_failure \
                "Postgres contract workflow-defaults scanner returned an unexpected status" \
                "$CI_WORKFLOW" \
                "postgres-contract-workflow-defaults-scan-status" \
                "$postgres_contract_workflow_defaults_scan"
            ;;
    esac

    postgres_contract_scanner_selftest() {
        local fixture="$1"
        local expected_status="$2"
        local fixture_name="$3"
        local fixture_with_job_if
        local probe_output
        local probe_status
        fixture_with_job_if="$fixture"
        if [[ "$fixture_with_job_if" != *$'\n    if:'* ]]; then
            fixture_with_job_if="${fixture_with_job_if/$'  postgres-migrations:\n'/"  postgres-migrations:
    if:
      $postgres_contract_expected_job_if
"}"
        fi
        probe_output="$(scan_postgres_contract_block "$fixture_with_job_if")"
        probe_status="${probe_output%%$'\n'*}"
        if [[ "$probe_status" != "$expected_status" ]]; then
            contract_record_failure \
                "Postgres contract scanner self-test (${fixture_name}): expected ${expected_status}" \
                "$CI_WORKFLOW" \
                "postgres-contract-scanner-self-test" \
                "got: ${probe_output:-<empty>}"
        fi
    }

    postgres_contract_workflow_defaults_selftest() {
        local fixture="$1"
        local expected_status="$2"
        local fixture_name="$3"
        local probe_output
        probe_output="$(scan_postgres_contract_workflow_defaults "$fixture")"
        if [[ "$probe_output" != "$expected_status" ]]; then
            contract_record_failure \
                "Postgres contract workflow-defaults scanner self-test (${fixture_name}): expected ${expected_status}" \
                "$CI_WORKFLOW" \
                "postgres-contract-scanner-self-test" \
                "got: ${probe_output:-<empty>}"
        fi
    }

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    if: ${{ false }}
    env:
      REQUIRED_IF_DECOY: "${{ always() && (github.event_name != 'pull_request' || github.event.action != 'edited' || github.event.changes.base != null) }}"
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_INVALID_JOB_IF" "disabled job-level if with decoy required text"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    if: ${{ always() && github.event_name != 'pull_request' }}
    runs-on: ubuntu-latest
    steps:
      - name: Decoy required job guard text
        run: echo "${{ always() && (github.event_name != 'pull_request' || github.event.action != 'edited' || github.event.changes.base != null) }}"
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_INVALID_JOB_IF" "narrowed job-level if with decoy required text in another step"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    'continue-on-error': false
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_JOB_CONTINUE_ON_ERROR" "quoted job-level continue-on-error"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    <<: { continue-on-error: true }
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_JOB_MERGE_KEY" "job-level merge key inline map"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    <<: *postgres_contract_job_defaults
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_JOB_MERGE_KEY" "job-level merge key alias"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    env:
      BASH_ENV: .github/postgres-contract-bashenv
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_JOB_ENV" "job-level env can alter protected step execution"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        "if": ${{ always() }}
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_STEP_IF" "quoted step-level if"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        "i\x66": ${{ always() }}
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_ESCAPED_DOUBLE_QUOTED_KEY" "escaped double-quoted step-level if"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        'continue-on-error': false
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_STEP_CONTINUE_ON_ERROR" "quoted step-level continue-on-error"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        env:
          GOFLAGS: -run TestDecoy
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_STEP_ENV" "step-level env can alter protected step execution"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    "continue\x2don-error": false
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_ESCAPED_DOUBLE_QUOTED_KEY" "escaped double-quoted job-level continue-on-error"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        ? continue-on-error
        : false
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_EXPLICIT_MAPPING_KEY" "explicit step-level continue-on-error"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        ? if
        : ${{ always() }}
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_EXPLICIT_MAPPING_KEY" "explicit step-level if"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        ?
          if
        : ${{ always() }}
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_EXPLICIT_MAPPING_KEY" "bare explicit step-level if"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    ?
      continue-on-error
    : false
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_EXPLICIT_MAPPING_KEY" "bare explicit job-level continue-on-error"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:MISSING_STEP_SHELL_BASH" "missing step shell"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        working-directory: internal/db
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_STEP_WORKING_DIRECTORY" "step working-directory"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        <<: { working-directory: internal/db }
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_STEP_MERGE_KEY" "target step merge key inline map"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        <<: *postgres_contract_step_defaults
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_STEP_MERGE_KEY" "target step merge key alias"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    defaults:
      run:
        working-directory: internal/db
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_JOB_DEFAULTS_RUN_WORKING_DIRECTORY" "job-level defaults.run.working-directory"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    defaults:
      run:
        <<: { working-directory: internal/db }
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_DEFAULTS_MERGE_KEY" "job-level defaults.run merge key inline map"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    defaults:
      run:
        <<: *postgres_contract_run_defaults
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_DEFAULTS_MERGE_KEY" "job-level defaults.run merge key alias"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    defaults: { run: { "working\x2ddirectory": internal/db } }
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_ESCAPED_INLINE_DEFAULTS_VALUE" "job-level inline defaults flow-map escaped working-directory"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    defaults: { run: {
      working-directory: internal/db
    } }
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_MULTILINE_INLINE_DEFAULTS_VALUE" "job-level multiline inline defaults flow-map working-directory"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    defaults:
      run: { "working\x2ddirectory": internal/db }
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_ESCAPED_INLINE_DEFAULTS_VALUE" "job-level defaults.run flow-map escaped working-directory"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    defaults:
      { run: { working-directory: internal/db } }
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_FLOW_MAP_CHILD_DEFAULTS_VALUE" "job-level defaults flow-map child working-directory"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    defaults:
      run:
        { working-directory: internal/db }
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_FLOW_MAP_CHILD_DEFAULTS_VALUE" "job-level defaults.run flow-map child working-directory"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    defaults: *postgres_contract_defaults
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_ALIAS_OR_ANCHOR_DEFAULTS_VALUE" "job-level defaults alias"

    postgres_contract_scanner_selftest "$(cat <<'YAML'
  postgres-migrations:
    runs-on: ubuntu-latest
    defaults:
      run: *postgres_contract_run_defaults
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_ALIAS_OR_ANCHOR_DEFAULTS_VALUE" "job-level defaults.run alias"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
env:
  PATH: .github/postgres-contract-bin:${{ env.PATH }}
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_ENV_EXECUTION_SHAPING" "workflow-level execution-shaping env"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
defaults:
  run:
    working-directory: internal/db
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_RUN_WORKING_DIRECTORY" "workflow-level defaults.run.working-directory"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
defaults:
  run:
    <<: { working-directory: internal/db }
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_MERGE_KEY" "workflow-level defaults.run merge key inline map"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
defaults:
  run:
    <<: *postgres_contract_run_defaults
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_MERGE_KEY" "workflow-level defaults.run merge key alias"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
defaults: { run: { "working\x2ddirectory": internal/db } }
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_ESCAPED_INLINE_VALUE" "workflow-level inline defaults flow-map escaped working-directory"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
defaults: { run: {
  working-directory: internal/db
} }
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_MULTILINE_INLINE_VALUE" "workflow-level multiline inline defaults flow-map working-directory"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
defaults:
  { run: { working-directory: internal/db } }
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_FLOW_MAP_CHILD_VALUE" "workflow-level defaults flow-map child working-directory"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
defaults:
  run:
    { working-directory: internal/db }
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_FLOW_MAP_CHILD_VALUE" "workflow-level defaults.run flow-map child working-directory"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
defaults: *postgres_contract_defaults
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_ALIAS_OR_ANCHOR_VALUE" "workflow-level defaults alias"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
defaults:
  run: *postgres_contract_run_defaults
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_ALIAS_OR_ANCHOR_VALUE" "workflow-level defaults.run alias"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
"defau\x6cts": { run: { working-directory: internal/db } }
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_ESCAPED_DOUBLE_QUOTED_KEY" "escaped workflow-level defaults key"

    postgres_contract_workflow_defaults_selftest "$(cat <<'YAML'
name: CI
? defaults
: { run: { working-directory: internal/db } }
jobs:
  postgres-migrations:
    runs-on: ubuntu-latest
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          go test -tags fts5 ./internal/db \
            -run '^(TestPostgresMigrationUpWithDSN|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract|TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestDeviceRegistrationRepositoryContract|TestNotificationRepositoryContract|TestBookFormatRepositoryContract|TestRecommendationRepositoryContract|TestLoanRepositoryContract|TestEditionsRepositoryContract|TestSourceConfigRepositoryContract|TestUserRatingRepositoryContract|TestUserReviewRepositoryContract|TestReadingStatusRepositoryContract|TestPersonalRecommendationRepositoryContract|TestRecommendationCacheRepositoryContract)$' \
            -count=1
YAML
)" "STATUS:HAS_WORKFLOW_DEFAULTS_EXPLICIT_MAPPING_KEY" "explicit workflow-level defaults key"
fi

build_job_block="$(extract_ci_job_block "build")"
if [[ -z "$build_job_block" ]]; then
    contract_record_failure \
        "ci workflow must include the build job" \
        "$CI_WORKFLOW" \
        "job-block" \
        "build"
else
    contract_check_pattern_in_block \
        "$build_job_block" \
        '^[[:space:]]*-[[:space:]]*postgres-migrations[[:space:]]*$' \
        "build job must depend on Postgres migration-up and repository contracts coverage" \
        "$CI_WORKFLOW" \
        "postgres-migrations" || true
fi

# The staticcheck step uses PIPESTATUS and must run under bash. A global
# grep for `shell: bash` is insufficient because many unrelated steps
# legitimately use bash; this scanner binds the requirement to the specific
# `Run staticcheck` step.
if [[ -f "$CI_WORKFLOW" ]]; then
    staticcheck_shell_bash_missing="$(awk '
        BEGIN { in_step=0; seen_shell=0 }
        { sub(/\r$/, "", $0) }
        /^[[:space:]]*-[[:space:]]*name:[[:space:]]+Run staticcheck[[:space:]]*$/ {
            in_step=1
            next
        }
        in_step == 1 && /^[[:space:]]*-[[:space:]]*name:/ {
            in_step=0
        }
        in_step == 1 && /^[[:space:]]*shell:[[:space:]]*bash[[:space:]]*$/ {
            seen_shell=1
        }
        END {
            if (seen_shell == 0) {
                print "MISSING:staticcheck-shell-bash"
            }
        }
    ' "$CI_WORKFLOW")"
    if [[ "$staticcheck_shell_bash_missing" == "MISSING:staticcheck-shell-bash" ]]; then
        contract_record_failure \
            "Run staticcheck step must pin shell: bash (PIPESTATUS is bash-specific)" \
            "$CI_WORKFLOW" \
            "staticcheck-step-shell" \
            "name: Run staticcheck"
    fi
fi

# Both matrix gate steps (`Verify lint prerequisite`) use bash-specific
# syntax (`[[ ... ]]` and grouped redirection). Pin shell: bash for each
# instance so failure-path diagnostics stay portable on windows-latest.
if [[ -f "$CI_WORKFLOW" ]]; then
    lint_gate_shell_status="$(awk '
        BEGIN { in_step=0; seen_shell=0; saw_step=0; missing_shell=0 }
        { sub(/\r$/, "", $0) }
        /^[[:space:]]*-[[:space:]]*name:[[:space:]]+Verify lint prerequisite[[:space:]]*$/ {
            if (in_step == 1 && seen_shell == 0) {
                missing_shell=1
            }
            in_step=1
            seen_shell=0
            saw_step=1
            next
        }
        in_step == 1 && /^[[:space:]]*-[[:space:]]*name:/ {
            if (seen_shell == 0) {
                missing_shell=1
            }
            in_step=0
            next
        }
        in_step == 1 && /^[[:space:]]*shell:[[:space:]]*bash[[:space:]]*$/ {
            seen_shell=1
        }
        END {
            if (in_step == 1 && seen_shell == 0) {
                missing_shell=1
            }
            if (saw_step == 0) {
                print "MISSING:verify-lint-step"
            } else if (missing_shell == 1) {
                print "MISSING:verify-lint-shell-bash"
            }
        }
    ' "$CI_WORKFLOW")"

    case "$lint_gate_shell_status" in
        MISSING:verify-lint-step)
            contract_record_failure \
                "CI workflow must define Verify lint prerequisite guard steps" \
                "$CI_WORKFLOW" \
                "verify-lint-step" \
                "name: Verify lint prerequisite"
            ;;
        MISSING:verify-lint-shell-bash)
            contract_record_failure \
                "Verify lint prerequisite steps must pin shell: bash for cross-platform guard reliability" \
                "$CI_WORKFLOW" \
                "verify-lint-step-shell" \
                "shell: bash"
            ;;
    esac
fi

# The lint-frontend npm ci diagnostics step relies on bash-specific
# PIPESTATUS; lock shell: bash to avoid cross-shell regressions.
if [[ -f "$CI_WORKFLOW" ]]; then
    frontend_install_shell_status="$(awk '
        BEGIN { in_step=0; seen_shell=0; saw_target=0; saw_marker=0; missing_shell=0 }
        { sub(/\r$/, "", $0) }
        /^[[:space:]]*-[[:space:]]*name:[[:space:]]+Install dependencies[[:space:]]*$/ {
            if (in_step == 1 && saw_marker == 1 && seen_shell == 0) {
                missing_shell=1
            }
            in_step=1
            seen_shell=0
            saw_marker=0
            next
        }
        in_step == 1 && /^[[:space:]]*-[[:space:]]*name:/ {
            if (saw_marker == 1 && seen_shell == 0) {
                missing_shell=1
            }
            in_step=0
            next
        }
        in_step == 1 && /npm-ci-install\.log/ {
            saw_target=1
            saw_marker=1
        }
        in_step == 1 && /^[[:space:]]*shell:[[:space:]]*bash[[:space:]]*$/ {
            seen_shell=1
        }
        END {
            if (in_step == 1 && saw_marker == 1 && seen_shell == 0) {
                missing_shell=1
            }
            if (saw_target == 0) {
                print "MISSING:frontend-install-step"
            } else if (missing_shell == 1) {
                print "MISSING:frontend-install-shell-bash"
            }
        }
    ' "$CI_WORKFLOW")"

    case "$frontend_install_shell_status" in
        MISSING:frontend-install-step)
            contract_record_failure \
                "CI workflow must define lint-frontend npm ci diagnostics step" \
                "$CI_WORKFLOW" \
                "frontend-install-step" \
                "npm-ci-install.log"
            ;;
        MISSING:frontend-install-shell-bash)
            contract_record_failure \
                "lint-frontend npm ci diagnostics step must pin shell: bash for PIPESTATUS reliability" \
                "$CI_WORKFLOW" \
                "frontend-install-step-shell" \
                "shell: bash"
            ;;
    esac
fi

# Step-ordering scanner: the `Dependency major guard (pre-install)` step in
# the lint-frontend job MUST appear strictly BEFORE the `Install dependencies`
# step. Otherwise the eslint major-bump probe runs against the post-install
# node_modules tree instead of the lockfile, which silently defeats the
# guard. This scanner is a cross-line check that cannot be expressed as a
# single regex; pin the lint-frontend job by anchoring on the literal
# 2-space-indented job key (`^  lint-frontend:`) — see the rationale for
# the 2-space-indent fence above (POSIX awk interval ERE with character
# classes is non-portable across gawk/mawk/bwk).
if [[ -f "$CI_WORKFLOW" ]]; then
    guard_order_output="$(awk '
        BEGIN { in_job = 0; guard_line = 0; install_line = 0 }
        { sub(/\r$/, "", $0) }
        /^[A-Za-z]/ { in_job = 0; next }
        /^  [A-Za-z]/ {
            if ($0 ~ /^  lint-frontend:[[:space:]]*$/) {
                in_job = 1
            } else {
                in_job = 0
            }
            next
        }
        in_job == 1 && /^      -[[:space:]]*name:[[:space:]]+Dependency major guard \(pre-install\)[[:space:]]*$/ {
            if (guard_line == 0) { guard_line = NR }
        }
        in_job == 1 && /^      -[[:space:]]*name:[[:space:]]+Install dependencies[[:space:]]*$/ {
            if (install_line == 0) { install_line = NR }
        }
        END {
            if (guard_line == 0)   { print "MISSING:guard" }
            if (install_line == 0) { print "MISSING:install" }
            if (guard_line > 0 && install_line > 0 && guard_line > install_line) {
                printf "OUT_OF_ORDER:%d:%d\n", guard_line, install_line
            }
        }
    ' "$CI_WORKFLOW")"
    if [[ -n "$guard_order_output" ]]; then
        while IFS= read -r line; do
            case "$line" in
                MISSING:guard)
                    contract_record_failure \
                        "lint-frontend job must include a 'Dependency major guard (pre-install)' step" \
                        "$CI_WORKFLOW" \
                        "step-ordering" \
                        "name: Dependency major guard (pre-install) inside lint-frontend job"
                    ;;
                MISSING:install)
                    contract_record_failure \
                        "lint-frontend job must include an 'Install dependencies' step" \
                        "$CI_WORKFLOW" \
                        "step-ordering" \
                        "name: Install dependencies inside lint-frontend job"
                    ;;
                OUT_OF_ORDER:*)
                    contract_record_failure \
                        "lint-frontend 'Dependency major guard (pre-install)' step must appear strictly BEFORE 'Install dependencies' (npm ci) so the eslint major-bump probe runs against the lockfile, not the post-install tree" \
                        "$CI_WORKFLOW" \
                        "step-ordering" \
                        "$line"
                    ;;
            esac
        done <<< "$guard_order_output"
    fi
fi

# Guard-disabled scanner: catches the `if: false` (or `if: ${{ false }}`,
# `if: never()`) bypass at BOTH the JOB level (`jobs.lint-frontend.if:`,
# which disables the entire job) AND the STEP level (the
# `Dependency major guard (pre-install)` step's `if:`, which disables
# only that step). Either form silently defeats the eslint major-bump
# guard.
#
# The disabled-expression matcher is tolerant of GitHub-Actions-accepted
# spelling variations: leading/trailing whitespace, outer single or
# double quotes, collapsed/expanded internal whitespace inside `${{ }}`,
# and case (`FALSE` / `False`). Arbitrary expression-language guards
# (e.g. `if: github.actor == 'nobody'`) are pathological and explicitly
# out of scope — see the `assert_no_consecutive_pipestatus_reads`
# docstring "Known out-of-scope shapes" section in
# `scripts/lib/contract-assertions.sh` for the broader rationale on
# bounded coverage.
#
# Awk function `is_disabled_if_expr(expr)` normalizes the expression
# (strip outer whitespace/quotes, collapse internal whitespace,
# lower-case) and matches against the canonical disabled-literal set:
# `false`, `never()`, `${{false}}`, `${{never()}}`. The set is small by
# design — GitHub Actions evaluates `if:` as expression-language with a
# large surface, but only this canonical set is the textbook
# disabled-step idiom.
#
# Multi-line `if:` form: GitHub Actions accepts
#     if:
#       ${{ expression }}
# (the `if:` value is on a subsequent deeper-indented line). The scanner
# recognises both forms via an explicit accumulator state machine: when
# it sees a bare `^    if:[[:space:]]*$` (job-level) or `^      if:
# [[:space:]]*$` (step-level), it enters multi-line-collection mode,
# accumulates subsequent deeper-indented non-comment lines until the
# indent returns to ≤ the `if:` indent, then evaluates the accumulated
# value through the same `is_disabled_if_expr` normaliser. Without this
# fix, `if:\n  ${{ false }}` on the lint-frontend job (the form already
# used by the workflow file at lines 37, 74, 89, 247, 365, 462, 516,
# 541, 600, 629) would silently bypass the guard.
# The guard-disabled awk scanner is captured in a single variable so the
# regression-probe block below can re-run the IDENTICAL program against
# in-memory YAML fixtures without risk of drift between production and
# self-test implementations. Single-quoted so awk metacharacters (`$0`,
# `${{ }}`, `$i`, regex backslashes, `gsub` argument literals, etc.)
# reach awk unmolested.
# shellcheck disable=SC2016
guard_disabled_awk='
        function is_disabled_if_expr(expr,    e) {
            e = expr
            # Strip leading/trailing whitespace and outer quotes.
            sub(/^[[:space:]]+/, "", e)
            sub(/[[:space:]]+$/, "", e)
            if (substr(e, 1, 1) == "\"" && substr(e, length(e), 1) == "\"") {
                e = substr(e, 2, length(e) - 2)
            } else if (substr(e, 1, 1) == "\047" && substr(e, length(e), 1) == "\047") {
                e = substr(e, 2, length(e) - 2)
            }
            # Collapse ALL whitespace (internal too) and lower-case.
            gsub(/[[:space:]]+/, "", e)
            e = tolower(e)
            if (e == "false")          return 1
            if (e == "never()")        return 1
            if (e == "${{false}}")     return 1
            if (e == "${{never()}}")   return 1
            return 0
        }
        function leading_spaces(s,    n) {
            n = 0
            while (substr(s, n + 1, 1) == " ") n++
            return n
        }
        function flush_ml_if(    kind, lbl) {
            if (in_ml_if == 0) return
            if (is_disabled_if_expr(ml_if_value)) {
                # Job-level if: at 4-space indent; step-level inside
                # the guard step at 6+ space indent.
                if (ml_if_indent == 4) {
                    kind = "JOB_DISABLED"
                } else {
                    kind = "GUARD_DISABLED"
                }
                lbl = ml_if_value
                # Trim for readability in the emitted record.
                sub(/^[[:space:]]+/, "", lbl)
                sub(/[[:space:]]+$/, "", lbl)
                printf "%s:%d:%s\n", kind, ml_if_start_line, lbl
            }
            in_ml_if = 0
            ml_if_value = ""
            ml_if_indent = 0
            ml_if_start_line = 0
        }
        BEGIN {
            in_job = 0; in_guard_step = 0
            in_ml_if = 0; ml_if_indent = 0; ml_if_value = ""; ml_if_start_line = 0
        }
        { sub(/\r$/, "", $0) }
        # Build a comment-stripped working copy of the current line for
        # if-recognition ONLY. Per YAML spec, `#` only starts a comment
        # when preceded by whitespace (or at start of line), so the
        # `[[:space:]]+#.*$` regex correctly leaves literal-value forms
        # like `if:#nocomment` (value is the literal string `#nocomment`)
        # untouched. State updates (indent counting, multi-line value
        # accumulation, line-number tracking) still use the original $0
        # so leading-whitespace counts remain accurate. This closes the
        # trailing-comment-on-bare-`if:` bypass: `if: # comment` strips
        # to `if:` and engages the multi-line collector; `if: ${{ false }} # comment`
        # strips to `if: ${{ false }}` and is normalised to a disabled literal.
        { line_nc = $0; sub(/[[:space:]]+#.*$/, "", line_nc) }
        # While accumulating a multi-line if: value, BEFORE any of the
        # state-resetting top-level patterns fire, decide whether the
        # current line is part of the if: value (deeper-indented,
        # non-blank, non-comment) or signals end-of-value (≤ if: indent
        # or blank). On end-of-value, flush and then re-process THIS
        # line through the normal state machine (do NOT `next`).
        in_ml_if == 1 {
            if ($0 ~ /^[[:space:]]*$/ || $0 ~ /^[[:space:]]*#/) {
                # Blank / comment: do not contribute and do not terminate.
                next
            }
            cur_indent = leading_spaces($0)
            if (cur_indent > ml_if_indent) {
                trimmed = line_nc
                sub(/^[[:space:]]+/, "", trimmed)
                sub(/[[:space:]]+$/, "", trimmed)
                if (trimmed == "") {
                    # Line was nothing but a trailing comment after the
                    # leading whitespace — skip (do not contribute, do
                    # not terminate).
                    next
                }
                if (ml_if_value == "") {
                    ml_if_value = trimmed
                } else {
                    ml_if_value = ml_if_value " " trimmed
                }
                next
            }
            # Indent has returned to ≤ if: indent — flush and re-process.
            flush_ml_if()
            # Fall through to the regular state machine for this line.
        }
        /^[A-Za-z]/ { in_job = 0; in_guard_step = 0; next }
        /^  [A-Za-z]/ {
            if ($0 ~ /^  lint-frontend:[[:space:]]*$/) {
                in_job = 1
            } else {
                in_job = 0
            }
            in_guard_step = 0
            next
        }
        # JOB-level `if:` inside `jobs.lint-frontend:` — 4-space indent.
        # Same-line value form: `    if: <expr>`. Match against the
        # comment-stripped working copy so trailing `# comment` does not
        # poison the captured expr.
        in_job == 1 && line_nc ~ /^    if:[[:space:]]+[^[:space:]]/ {
            expr = line_nc
            sub(/^[[:space:]]*if:[[:space:]]+/, "", expr)
            sub(/[[:space:]]+$/, "", expr)
            if (is_disabled_if_expr(expr)) {
                printf "JOB_DISABLED:%d:%s\n", NR, expr
            }
            next
        }
        # JOB-level `if:` multi-line form: bare `    if:` (no same-line
        # value, optional trailing whitespace). After comment-strip this
        # also matches `    if: # comment` shapes.
        in_job == 1 && line_nc ~ /^    if:[[:space:]]*$/ {
            in_ml_if = 1
            ml_if_indent = 4
            ml_if_value = ""
            ml_if_start_line = NR
            next
        }
        in_job == 1 && /^      -[[:space:]]*name:/ {
            if ($0 ~ /^      -[[:space:]]*name:[[:space:]]+Dependency major guard \(pre-install\)[[:space:]]*$/) {
                in_guard_step = 1
            } else {
                in_guard_step = 0
            }
            next
        }
        # STEP-level `if:` inside the guard step — same-line value form.
        # YAML step blocks indent step keys at 8 spaces (under `- name:`
        # at 6 spaces with a leading dash), but tolerate any indent >= 6.
        # Match against the comment-stripped working copy.
        in_guard_step == 1 && line_nc ~ /^[[:space:]]+if:[[:space:]]+[^[:space:]]/ {
            expr = line_nc
            sub(/^[[:space:]]*if:[[:space:]]+/, "", expr)
            sub(/[[:space:]]+$/, "", expr)
            if (is_disabled_if_expr(expr)) {
                printf "GUARD_DISABLED:%d:%s\n", NR, expr
            }
            next
        }
        # STEP-level `if:` multi-line form inside the guard step. After
        # comment-strip this also matches `      if: # comment` shapes.
        in_guard_step == 1 && line_nc ~ /^[[:space:]]+if:[[:space:]]*$/ {
            in_ml_if = 1
            ml_if_indent = leading_spaces($0)
            ml_if_value = ""
            ml_if_start_line = NR
            next
        }
        END {
            # End-of-file flush: a trailing multi-line if: value would
            # otherwise be silently dropped.
            flush_ml_if()
        }
'

if [[ -f "$CI_WORKFLOW" ]]; then
    guard_disabled_output="$(awk "$guard_disabled_awk" "$CI_WORKFLOW")"
    if [[ -n "$guard_disabled_output" ]]; then
        while IFS= read -r line; do
            case "$line" in
                JOB_DISABLED:*)
                    contract_record_failure \
                        "lint-frontend job must not be gated off — its job-level \`if:\` resolves to false/never, disabling the entire dependency major guard" \
                        "$CI_WORKFLOW" \
                        "guard-disabled" \
                        "$line"
                    ;;
                GUARD_DISABLED:*)
                    contract_record_failure \
                        "lint-frontend 'Dependency major guard (pre-install)' step must not be gated off — its \`if:\` condition resolves to false/never, defeating the guard at CI time" \
                        "$CI_WORKFLOW" \
                        "guard-disabled" \
                        "$line"
                    ;;
            esac
        done <<< "$guard_disabled_output"
    fi
fi

# Scanner self-test: regression probes for the trailing-comment-on-`if:`
# bypass class. Re-runs the IDENTICAL `$guard_disabled_awk` program (no
# duplication, no drift) against in-memory YAML fixtures and asserts that
# each disabled-shape variant is detected. Probes cover:
#
#   1. Job-level bare-`if:` with trailing inline comment, value on next
#      line: `if: # comment` / `  ${{ false }}` — must produce
#      JOB_DISABLED.
#   2. Step-level bare-`if:` with trailing inline comment, value on next
#      line — must produce GUARD_DISABLED.
#   3. Same-line value with trailing inline comment: `if: ${{ false }}
#      # comment` at step level — must produce GUARD_DISABLED.
#   4. Negative: `if:#nocomment` (no whitespace before `#`, per YAML the
#      value is the literal string `#nocomment`, NOT a comment) must
#      NOT match the disabled-canonical set — expect no output.
#   5. Preserved baseline: original bare-`if:` + multi-line `${{ false }}`
#      (no trailing comment) still produces JOB_DISABLED. Original
#      same-line `if: false` still produces JOB_DISABLED.
#
# These probes are necessary because the production scanner runs against
# the real `.github/workflows/ci.yml`, which deliberately does NOT
# contain these bypass shapes — so the production run alone cannot
# exercise the detection paths. Without these probes, a future
# refactor could silently regress the trailing-comment handling and
# the suite would remain green.
guard_disabled_selftest() {
    local fixture="$1"
    local expect_pattern="$2"
    local fixture_name="$3"
    local tmp_yaml
    tmp_yaml="$(mktemp)"
    printf '%s' "$fixture" >"$tmp_yaml"
    local probe_output
    probe_output="$(awk "$guard_disabled_awk" "$tmp_yaml")"
    rm -f "$tmp_yaml"
    if [[ "$expect_pattern" == "NONE" ]]; then
        if [[ -n "$probe_output" ]]; then
            contract_record_failure \
                "guard-disabled scanner self-test (${fixture_name}): expected NO match for non-disabled literal shape, but scanner produced output" \
                "$CI_WORKFLOW" \
                "scanner-self-test" \
                "$probe_output"
        fi
    else
        if [[ "$probe_output" != *"$expect_pattern"* ]]; then
            contract_record_failure \
                "guard-disabled scanner self-test (${fixture_name}): expected pattern '${expect_pattern}' not found in scanner output" \
                "$CI_WORKFLOW" \
                "scanner-self-test" \
                "got: ${probe_output:-<empty>}"
        fi
    fi
}

# Probe 1: job-level bare-`if:` + trailing inline comment, value next line.
guard_disabled_selftest "$(cat <<'YAML'
on: [push]
jobs:
  lint-frontend:
    if: # comment placeholder
      ${{ false }}
    runs-on: ubuntu-latest
    steps:
      - name: Dependency major guard (pre-install)
        run: npm run guard:eslint-major --workspace web
      - name: Install dependencies
        run: npm ci
YAML
)" "JOB_DISABLED" "job-level bare-if + trailing comment"

# Probe 2: step-level bare-`if:` + trailing inline comment, value next line.
guard_disabled_selftest "$(cat <<'YAML'
on: [push]
jobs:
  lint-frontend:
    runs-on: ubuntu-latest
    steps:
      - name: Dependency major guard (pre-install)
        if: # comment placeholder
          ${{ false }}
        run: npm run guard:eslint-major --workspace web
      - name: Install dependencies
        run: npm ci
YAML
)" "GUARD_DISABLED" "step-level bare-if + trailing comment"

# Probe 3: step-level same-line value + trailing inline comment.
guard_disabled_selftest "$(cat <<'YAML'
on: [push]
jobs:
  lint-frontend:
    runs-on: ubuntu-latest
    steps:
      - name: Dependency major guard (pre-install)
        if: ${{ false }} # comment placeholder
        run: npm run guard:eslint-major --workspace web
      - name: Install dependencies
        run: npm ci
YAML
)" "GUARD_DISABLED" "step-level same-line value + trailing comment"

# Probe 4: NEGATIVE — `if:#nocomment` is a literal string value per
# YAML spec (no whitespace before `#`), NOT a comment. Must not match.
guard_disabled_selftest "$(cat <<'YAML'
on: [push]
jobs:
  lint-frontend:
    if:#nocomment
    runs-on: ubuntu-latest
    steps:
      - name: Dependency major guard (pre-install)
        run: npm run guard:eslint-major --workspace web
      - name: Install dependencies
        run: npm ci
YAML
)" "NONE" "no-space if:#nocomment (literal-string value)"

# Probe 5a: PRESERVED baseline — original bare-`if:` + next-line value
# (no trailing comment) is still detected.
guard_disabled_selftest "$(cat <<'YAML'
on: [push]
jobs:
  lint-frontend:
    if:
      ${{ false }}
    runs-on: ubuntu-latest
    steps:
      - name: Dependency major guard (pre-install)
        run: npm run guard:eslint-major --workspace web
      - name: Install dependencies
        run: npm ci
YAML
)" "JOB_DISABLED" "preserved: bare-if + next-line value (no comment)"

# Probe 5b: PRESERVED baseline — original same-line `if: false` is still detected.
guard_disabled_selftest "$(cat <<'YAML'
on: [push]
jobs:
  lint-frontend:
    if: false
    runs-on: ubuntu-latest
    steps:
      - name: Dependency major guard (pre-install)
        run: npm run guard:eslint-major --workspace web
      - name: Install dependencies
        run: npm ci
YAML
)" "JOB_DISABLED" "preserved: same-line if: false"

# Awk-based cross-line check for continuation-line curl-to-shell installs; this
# one cannot be expressed as a single grep pattern, so it runs as an inline
# guard and records a structured failure on match.
if [[ -f "$CI_WORKFLOW" ]] && awk '
    { sub(/\r$/, "", $0) }
    prev_curl_cont && (/\|[[:space:]]*(bash|sh)([[:space:]]|$)/ || /(&&|;)[[:space:]]*(bash|sh)([[:space:]]|$)/) { found=1 }
    { prev_curl_cont = ($0 ~ /curl/ && $0 ~ /\\[[:space:]]*$/) }
    END { exit found ? 0 : 1 }
' "$CI_WORKFLOW"; then
    contract_record_failure \
        "workflow must not continue curl-to-shell installs on a following line" \
        "$CI_WORKFLOW" \
        "pattern" \
        "(awk multi-line curl-continuation + | bash/sh check)"
fi

# Dependabot auto-merge workflow: the design is workflow_run-triggered and
# one-shot. There is no polling, no grace window, and no timeout constant —
# CI has already finished by the time this workflow fires, so we evaluate the
# combined check-runs + statuses state once and fail closed on any pending,
# failing, or zero-check condition. The assertions below lock that behavior
# in so a regression to the previous polling design requires an explicit
# test update.
while IFS='|' read -r pattern description; do
    assert_pattern_in_file "$pattern" "$description" "$DEPENDABOT_WORKFLOW"
done <<'EOF'
^[[:space:]]*checks:[[:space:]]*read[[:space:]]*$|dependabot workflow must grant checks: read permission
^[[:space:]]*statuses:[[:space:]]*read[[:space:]]*$|dependabot workflow must grant statuses: read permission
^[[:space:]]*workflow_run:[[:space:]]*$|dependabot workflow must be triggered by workflow_run for one-shot gating
^[[:space:]]*workflows:[[:space:]]*\["CI"\][[:space:]]*$|dependabot workflow_run trigger must listen to the CI workflow
^[[:space:]]*types:[[:space:]]*\[completed\][[:space:]]*$|dependabot workflow_run trigger must fire on completed CI runs
github\.event\.workflow_run\.conclusion == 'success'|enable-auto-merge job must gate on successful completed CI run
^[[:space:]]*-[[:space:]]*name:[[:space:]]+Evaluate overall check state once|dependabot workflow must evaluate overall check state in a single one-shot step
CURRENT_JOB_NAME|dependabot workflow must exclude its own running check from CI gating via CURRENT_JOB_NAME
CURRENT_WORKFLOW_NAME|dependabot workflow must scope status filtering to the current workflow via CURRENT_WORKFLOW_NAME
gh api[[:space:]].*"/repos/\$REPO/commits/\$HEAD_SHA/check-runs|dependabot workflow must query the commit check-runs REST endpoint
gh api[[:space:]].*"/repos/\$REPO/commits/\$HEAD_SHA/statuses|dependabot workflow must query the commit statuses REST endpoint
gh api[[:space:]]+--paginate[[:space:]]+"/repos/\$REPO/commits/\$HEAD_SHA/check-runs|dependabot workflow must paginate the check-runs query
gh api[[:space:]]+--paginate[[:space:]]+"/repos/\$REPO/commits/\$HEAD_SHA/statuses|dependabot workflow must paginate the statuses query
/repos/\$REPO/commits/\$HEAD_SHA/check-runs\?[^"]*per_page=100|dependabot workflow must request per_page=100 on the check-runs query
/repos/\$REPO/commits/\$HEAD_SHA/statuses\?[^"]*per_page=100|dependabot workflow must request per_page=100 on the statuses query
/repos/\$REPO/commits/\$HEAD_SHA/check-runs\?[^"]*filter=latest|dependabot workflow must request filter=latest on the check-runs query
group_by\(\.context // ""\)|dependabot workflow must deduplicate status contexts to latest result
sort_by\(\(\.context // ""\), \(\.updated_at // ""\), \(\.id // 0\)\)|dependabot workflow must sort statuses by context before group_by deduplication
No checks were reported for this commit; refusing to enable auto-merge|dependabot workflow must fail when zero checks are reported
One or more checks failed|dependabot workflow must fail when any check has a failing conclusion
One or more checks are still pending|dependabot workflow must fail when any check is still pending at evaluation time
^[[:space:]]*if[[:space:]]+gh pr merge --auto --squash[[:space:]]+"\$PR_URL"|dependabot workflow must enable squash auto-merge via active gh pr merge invocation
github\.actor == 'dependabot\[bot\]'|block-semver-major job must gate on github.actor == dependabot[bot] to reject non-dependabot triggers
github\.event\.pull_request\.user\.login == 'dependabot\[bot\]'|block-semver-major job must gate on PR author login == dependabot[bot] to defend against actor spoofing
github\.event\.pull_request\.head\.repo\.full_name == github\.repository|block-semver-major job must reject forked-head PRs by matching head repo full_name to github.repository
github\.event\.pull_request\.base\.ref == 'main'|block-semver-major job must restrict automerge handling to PRs targeting main
github\.event\.pull_request\.draft == false|block-semver-major job must refuse to act on draft PRs
contains\(github\.event\.pull_request\.labels\.\*\.name, 'automerge'\)|block-semver-major job must require the automerge label before acting on a PR
!contains\(github\.event\.pull_request\.labels\.\*\.name, 'automerge-blocked'\)|block-semver-major job must refuse to act when automerge-blocked label is present
steps\.dependabot-metadata\.outputs\.update-type == 'version-update:semver-major'|semver-major updates must be flagged by conditional add-label step keyed on dependabot-metadata update-type
github\.event_name == 'workflow_run'|enable-auto-merge job must gate on workflow_run event to ensure one-shot design
github\.event\.workflow_run\.event == 'pull_request'|enable-auto-merge job must only fire when the triggering CI run was itself a pull_request run
^[[:space:]]*-[[:space:]]*name:[[:space:]]+Resolve PR from completed CI run|Resolve PR step must exist by name so the PR-resolution gates stay anchored
for candidate_pr in "\$\{pr_numbers\[@\]\}"; do|Resolve PR step must iterate every candidate PR associated with the triggering CI run
\[ "\$candidate_head_sha" = "\$RUN_HEAD_SHA" \]|Resolve PR step must select the candidate PR whose head SHA matches the triggering run head SHA
\[ "\$pr_user" != "dependabot\[bot\]" \]|Resolve PR step must reject PRs whose author login is not dependabot[bot]
\[ "\$head_repo" != "\$REPO" \]|Resolve PR step must reject PRs whose head repo does not match the target repository (fork guard)
\[ "\$base_ref" != "main" \]|Resolve PR step must reject PRs that do not target main
\[ "\$is_draft" = "true" \]|Resolve PR step must reject draft PRs
\*",automerge,"\*|Resolve PR step must require the automerge label on the resolved PR via CSV bracket match
\*",automerge-blocked,"\*|Resolve PR step must reject PRs carrying the automerge-blocked label via CSV bracket match
\[ "\$head_sha" != "\$RUN_HEAD_SHA" \]|Resolve PR step must re-confirm the PR head SHA matches the triggering run head SHA before emitting outputs
gh api "/repos/\$REPO/pulls/\$PR_NUMBER" --jq '\.head\.sha'|Enable auto-merge step must re-read current PR head SHA to close the TOCTOU window before merging
if \[ "\$current_head_sha" != "\$EXPECTED_HEAD_SHA" \]|Enable auto-merge step must compare re-read head SHA to the stashed expected SHA and abort on mismatch
for attempt in 1 2 3; do|Enable auto-merge step must retry gh pr merge exactly three times before giving up
Failed to enable auto-merge after 3 attempts|Enable auto-merge step must emit an exhausted-retry diagnostic after all attempts fail
^concurrency:[[:space:]]*$|dependabot workflow must declare a top-level concurrency stanza to serialize automerge activity per PR
^[[:space:]]*cancel-in-progress:[[:space:]]*false[[:space:]]*$|concurrency stanza must set cancel-in-progress: false so in-flight merges are never silently cancelled
EOF

# Negative assertions — these confirm we have not regressed into removed
# approaches (GraphQL check queries, merge-commit auto-merge, or the
# polling loop that the one-shot design replaced).
assert_absent_pattern_in_file 'gh pr checks' \
    "dependabot workflow must avoid gh pr checks GraphQL query path" "$DEPENDABOT_WORKFLOW"
assert_absent_pattern_in_file 'gh api graphql' \
    "dependabot workflow must not use GraphQL API checks" "$DEPENDABOT_WORKFLOW"
assert_absent_pattern_in_file 'gh pr merge --auto --merge' \
    "dependabot workflow must not use merge commit mode for auto-merge" "$DEPENDABOT_WORKFLOW"
assert_absent_pattern_in_file 'check_timeout_seconds' \
    "dependabot workflow must not reintroduce polling timeout constant" "$DEPENDABOT_WORKFLOW"
assert_absent_pattern_in_file 'zero_check_grace_seconds' \
    "dependabot workflow must not reintroduce zero-check grace window" "$DEPENDABOT_WORKFLOW"
assert_absent_pattern_in_file 'Waiting for checks to appear' \
    "dependabot workflow must not poll waiting for checks to appear" "$DEPENDABOT_WORKFLOW"
assert_absent_pattern_in_file 'Timed out waiting for checks' \
    "dependabot workflow must not contain polling timeout diagnostics" "$DEPENDABOT_WORKFLOW"
assert_absent_pattern_in_file '^[[:space:]]*sleep[[:space:]]+[0-9]+[[:space:]]*$' \
    "dependabot workflow must not sleep-poll while waiting for CI completion" "$DEPENDABOT_WORKFLOW"
assert_absent_pattern_in_file "conclusion[[:space:]]*!=[[:space:]]*'failure'" \
    "enable-auto-merge gate must not relax to != 'failure' (fail-open regression)" "$DEPENDABOT_WORKFLOW"
assert_absent_pattern_in_file "\\|\\|[[:space:]]*github\\.event\\.workflow_run\\.conclusion[[:space:]]*==[[:space:]]*'failure'" \
    "enable-auto-merge gate must not OR in a 'failure' conclusion branch" "$DEPENDABOT_WORKFLOW"
assert_absent_pattern_in_file '^[[:space:]]*cancel-in-progress:[[:space:]]*true[[:space:]]*$' \
    "concurrency stanza must not cancel in-progress runs (flipping to true silently drops pending merges)" "$DEPENDABOT_WORKFLOW"

# 2-space-indent regression fence. The three awk scanners that follow
# (workflow_run stanza, enable-auto-merge `if:`, multi-line-if inside
# run blocks) rely on literal `^  ` and `^    ` prefixes to scope
# their matches because POSIX awk interval ERE (`[[:space:]]{2}`) is
# not portable across gawk / mawk / bwk. That indentation assumption
# is load-bearing: a reformat to 4-space indent (Prettier YAML plugin,
# auto-formatter, manual edit) would silently cause those scanners
# to match nothing, re-opening the very fail-open holes they close.
# Lock 2-space indent in explicitly. Require BOTH canonical top-level-
# key shapes — `workflow_run:` under `on:` AND `enable-auto-merge:`
# under `jobs:` — to sit at the 2-space prefix.
#
# Rationale for requiring BOTH (not just one): the scanners below each
# key off different stanzas (the `on.workflow_run:` branches scanner
# anchors on `^  workflow_run:`; the enable-auto-merge `if:` scanner
# anchors on `^  enable-auto-merge:`; the multi-line-if fence walks
# `run: |` bodies nested under `^    `). A partial reformat — e.g.
# the `enable-auto-merge` job alone reindented to 4 spaces while
# `workflow_run` stays at 2 — would silently disable a subset of the
# scanners while the others still matched, so a one-key fence would
# pass while scanner coverage quietly rotted. Asserting BOTH keys
# individually detects partial drift the moment it lands.
assert_pattern_in_file '^  workflow_run:[[:space:]]*$' \
    "dependabot workflow must use 2-space indent at top-level keys (workflow_run). Scope-aware awk scanners below rely on literal '^  ' / '^    ' prefixes for awk-dialect portability; a reformat to 4-space indent would silently disable them." \
    "$DEPENDABOT_WORKFLOW"
assert_pattern_in_file '^  enable-auto-merge:[[:space:]]*$' \
    "dependabot workflow must use 2-space indent at top-level keys (enable-auto-merge job). Scope-aware awk scanners below rely on literal '^  ' / '^    ' prefixes for awk-dialect portability; a reformat to 4-space indent would silently disable them." \
    "$DEPENDABOT_WORKFLOW"

# Non-Dependabot branch filter: the `workflow_run` trigger MUST include a
# `branches: ['dependabot/**']` glob so GitHub silently skips CI
# completions for any non-Dependabot PR before ever dispatching this
# workflow. Without this filter, every CI completion on a human PR would
# create a failing "enable-auto-merge" workflow run (exits 1 at the
# "Resolve PR from completed CI run" step on the non-Dependabot author
# guard).
#
# Whole-file fixed-string / regex matches are insufficient here: the
# literal `'dependabot/**'` glob string and the `branches:` key could
# appear elsewhere (for example in a `pull_request_target` trigger,
# documentation comment, or step-level conditional) without the
# `workflow_run:` trigger actually carrying them. An inline awk scanner
# (modeled after the `concurrency:` block scanner below) scopes the
# check to lines inside the `on.workflow_run:` stanza only. Block
# entry: after `on:`, any `workflow_run:` key sets in_block=1. Exit:
# either a sibling top-level event (column-0 letter) or an `on:` peer
# (2-space-indented alphabetic key such as `pull_request_target:`)
# terminates the stanza.
if [[ -f "$DEPENDABOT_WORKFLOW" ]]; then
    # Awk POSIX character class + bounded quantifier (`[[:space:]]{2}`)
    # is NOT portable across awk dialects — POSIX awk's ERE support for
    # interval expressions with POSIX classes is patchy. Use literal
    # two-space prefixes here to match every awk we target (gawk, mawk,
    # bwk).
    workflow_run_scope_output="$(awk '
        BEGIN { in_on = 0; in_wr = 0; seen_branches_key = 0; seen_dependabot_glob = 0 }
        { sub(/\r$/, "", $0) }
        /^[[:space:]]*(#|$)/ { next }
        # Top-level key transitions close any open block.
        /^[A-Za-z]/ {
            in_on = 0
            in_wr = 0
            if ($0 ~ /^on:[[:space:]]*$/) { in_on = 1 }
            next
        }
        # Inside `on:`, a 2-space-indented `workflow_run:` enters the
        # stanza; any other 2-space-indented event key exits it.
        in_on == 1 && /^  [A-Za-z]/ {
            if ($0 ~ /^  workflow_run:[[:space:]]*$/) {
                in_wr = 1
            } else {
                in_wr = 0
            }
            next
        }
        in_wr == 1 {
            if ($0 ~ /^[[:space:]]+branches:[[:space:]]*$/) { seen_branches_key = 1 }
            # Match the dependabot recursive glob as a substring check —
            # both quoted forms (`"..."` and `'...'`) pass, and any other
            # surrounding YAML punctuation is tolerated.
            if (index($0, "dependabot/**") > 0) { seen_dependabot_glob = 1 }
        }
        END {
            if (!seen_branches_key)    { print "MISSING:branches-key" }
            if (!seen_dependabot_glob) { print "MISSING:dependabot-glob" }
        }
    ' "$DEPENDABOT_WORKFLOW")"
    if [[ -n "$workflow_run_scope_output" ]]; then
        while IFS= read -r line; do
            case "$line" in
                MISSING:branches-key)
                    contract_record_failure \
                        "workflow_run stanza must declare a branches filter to skip non-Dependabot CI completions before job dispatch" \
                        "$DEPENDABOT_WORKFLOW" \
                        "workflow_run-block-missing" \
                        "branches: key inside on.workflow_run:"
                    ;;
                MISSING:dependabot-glob)
                    contract_record_failure \
                        "workflow_run branches filter must use the recursive 'dependabot/**' glob so nested Dependabot branches (dependabot/npm_and_yarn/...) are included" \
                        "$DEPENDABOT_WORKFLOW" \
                        "workflow_run-block-missing" \
                        "'dependabot/**' glob inside on.workflow_run:"
                    ;;
            esac
        done <<< "$workflow_run_scope_output"
    fi
fi

# Defense-in-depth: the enable-auto-merge job-level `if` must also gate
# on `startsWith(github.event.workflow_run.head_branch, 'dependabot/')`.
# This is redundant with the on.workflow_run.branches filter above, but
# if the branches filter is ever misconfigured or bypassed the job will
# skip cleanly via GitHub's native skip mechanism rather than running
# the steps and emitting a failing run.
#
# A whole-file fixed-string match is insufficient: the expression could
# be added to an unrelated job's `if:` or a comment, so the scanner
# below restricts the check to lines inside the `enable-auto-merge:`
# job's `if:` expression. The `if:` expression spans until either a
# sibling key of the `if:` (4-space-indented alphabetic) or a sibling
# job (2-space-indented alphabetic) closes it.
if [[ -f "$DEPENDABOT_WORKFLOW" ]]; then
    # As above, prefer literal 2/4-space prefixes over `[[:space:]]{N}`
    # for awk-dialect portability.
    if_scope_output="$(awk '
        BEGIN { in_jobs = 0; in_target_job = 0; in_if = 0; seen = 0 }
        { sub(/\r$/, "", $0) }
        /^[[:space:]]*(#|$)/ { next }
        /^[A-Za-z]/ {
            in_jobs = 0; in_target_job = 0; in_if = 0
            if ($0 ~ /^jobs:[[:space:]]*$/) { in_jobs = 1 }
            next
        }
        in_jobs == 1 && /^  [A-Za-z]/ {
            # Any 2-space-indented key is a job; reset in_target/in_if.
            in_if = 0
            if ($0 ~ /^  enable-auto-merge:[[:space:]]*$/) {
                in_target_job = 1
            } else {
                in_target_job = 0
            }
            next
        }
        in_target_job == 1 && /^    [A-Za-z]/ {
            # 4-space-indented key inside the target job. `if:` starts
            # the conditional block; any other key closes it.
            if ($0 ~ /^    if:[[:space:]]/ || $0 ~ /^    if:[[:space:]]*$/) {
                in_if = 1
            } else {
                in_if = 0
            }
            # The `if:` line itself is still part of the expression on
            # the `if: >-` / single-line form; fall through so the
            # substring check runs on the same record.
        }
        in_if == 1 {
            if (index($0, "startsWith(github.event.workflow_run.head_branch, \047dependabot/\047)") > 0) {
                seen = 1
            }
        }
        END {
            if (!seen) { print "MISSING:startsWith" }
        }
    ' "$DEPENDABOT_WORKFLOW")"
    if [[ -n "$if_scope_output" ]]; then
        while IFS= read -r line; do
            case "$line" in
                MISSING:startsWith)
                    contract_record_failure \
                        "enable-auto-merge job if-guard must include startsWith(workflow_run.head_branch, 'dependabot/') for defense-in-depth branch gating" \
                        "$DEPENDABOT_WORKFLOW" \
                        "enable-auto-merge-if-missing" \
                        "startsWith(github.event.workflow_run.head_branch, 'dependabot/')"
                    ;;
            esac
        done <<< "$if_scope_output"
    fi
fi

# Multi-line `if/then` regression fence. The assert_guard_has_nonzero_exit
# awk detector only recognises the single-line shape `if <cmd>; then`
# (the shape every guard in this workflow currently uses). If a future
# edit introduces `if <cmd>` on one line with `then` on the next line
# inside a `run: |` block, the body-has-exit scanner would silently
# stop matching and a drift in that block would pass unnoticed. Fail
# closed against that shape by scanning `run: |` blocks explicitly:
# any line that starts with `if ` and does NOT also contain `; then`
# on the same line is recorded as a `multi-line-if` violation.
#
# Block entry: a line ending in `run: |` (or `run: |-`) at any indent
# sets in_run=1 and records the indent depth. Exit: any non-empty,
# non-comment line with indent <= the run-block indent closes it.
if [[ -f "$DEPENDABOT_WORKFLOW" ]]; then
    multi_line_if_output="$(awk '
        function leading_spaces(s,  n, c) {
            # Normalize tabs to 2 spaces before counting so a tab-indented
            # line (YAML indentation is normally spaces, but some editors
            # auto-convert) does not return 0 and silently close the
            # surrounding run block. Without this, the multi-line-if
            # scanner stops detecting violations the moment any tab
            # appears in the leading whitespace.
            gsub(/\t/, "  ", s)
            n = 0
            while (n < length(s)) {
                c = substr(s, n + 1, 1)
                if (c != " ") break
                n++
            }
            return n
        }
        BEGIN { in_run = 0; run_indent = 0 }
        { sub(/\r$/, "", $0) }
        {
            # Track exit from run block first, using the raw line.
            if (in_run == 1) {
                if ($0 !~ /^[[:space:]]*(#|$)/) {
                    indent = leading_spaces($0)
                    if (indent <= run_indent) {
                        in_run = 0
                    }
                }
            }
        }
        in_run == 1 && /^[[:space:]]*if[[:space:]]/ {
            # A valid single-line shape has both `; then` (or `;then`)
            # on the same line. Anything else is a multi-line shape.
            if ($0 !~ /;[[:space:]]*then([[:space:]]|$)/) {
                printf "L%d:%s\n", NR, $0
            }
        }
        {
            # Detect run: | block openers AFTER the multi-line-if check
            # so the `run: |` line itself is never flagged (it is not
            # an `if` line anyway).
            if ($0 ~ /^[[:space:]]*run:[[:space:]]*\|-?[[:space:]]*$/) {
                run_indent = leading_spaces($0)
                in_run = 1
            }
        }
    ' "$DEPENDABOT_WORKFLOW")"
    if [[ -n "$multi_line_if_output" ]]; then
        while IFS= read -r line; do
            contract_record_failure \
                "run: | block must not use multi-line if/then shape — assert_guard_has_nonzero_exit only detects the single-line 'if <cmd>; then' form" \
                "$DEPENDABOT_WORKFLOW" \
                "multi-line-if" \
                "${line#L}"
        done <<< "$multi_line_if_output"
    fi
fi

# Regression guard: a previous revision lacked both the branches filter
# and the startsWith guard. The author/label/fork guards inside the
# "Resolve PR from completed CI run" step must REMAIN as exit 1 so that
# if a non-Dependabot PR ever slips past both branch filters (e.g. a
# human manually names their branch `dependabot/foo`), the workflow
# still fails closed rather than enabling auto-merge. The
# `assert_guard_has_nonzero_exit` assertions above already enforce that
# invariant; this comment is a reminder that weakening any of those
# guards to warnings would reintroduce the bypass class.

# Guard-body contracts: the `if [ ... ]; then` anchors above only lock in the
# conditional expression. A one-line deletion of `exit 1` inside the
# corresponding then-block would silently convert the reject into a log
# statement — that would be a catastrophic auto-merge bypass. Each assertion
# below requires the matching guard body to contain a non-zero exit before
# the next `fi`. The regex patterns literally match shell variable references
# in the workflow source (e.g. `$pr_user`), so we disable SC2016 for this
# block — the `$` is meant to be passed through to awk as a literal.
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$pr_count" -lt 1 \]' \
    "multi-PR loop must exit non-zero when zero PRs are associated with the triggering CI run" \
    "$DEPENDABOT_WORKFLOW"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit 'if \[ -z "\$pr_number" \]' \
    "Resolve PR must exit non-zero when no candidate PR head SHA matches the triggering run" \
    "$DEPENDABOT_WORKFLOW"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$pr_user" != "dependabot\[bot\]" \]' \
    "Resolve PR must reject non-dependabot authors via exit 1 in actor-guard body" \
    "$DEPENDABOT_WORKFLOW"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$head_repo" != "\$REPO" \]' \
    "Resolve PR must reject forked-head PRs via exit 1 in fork-guard body" \
    "$DEPENDABOT_WORKFLOW"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$base_ref" != "main" \]' \
    "Resolve PR must reject non-main base refs via exit 1 in base-ref-guard body" \
    "$DEPENDABOT_WORKFLOW"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$is_draft" = "true" \]' \
    "Resolve PR must reject draft PRs via exit 1 in draft-guard body" \
    "$DEPENDABOT_WORKFLOW"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[\[ ",\$labels_csv," != \*",automerge,"\* \]\]' \
    "Resolve PR must reject PRs missing automerge label via exit 1 in label-required-guard body" \
    "$DEPENDABOT_WORKFLOW"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[\[ ",\$labels_csv," == \*",automerge-blocked,"\* \]\]' \
    "Resolve PR must reject PRs carrying automerge-blocked label via exit 1 in label-block-guard body" \
    "$DEPENDABOT_WORKFLOW"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$head_sha" != "\$RUN_HEAD_SHA" \]' \
    "Resolve PR final SHA re-match must exit 1 when PR head SHA drifts from the triggering run" \
    "$DEPENDABOT_WORKFLOW"
# shellcheck disable=SC2016
assert_guard_has_nonzero_exit '\[ "\$current_head_sha" != "\$EXPECTED_HEAD_SHA" \]' \
    "TOCTOU re-check must abort on PR head SHA drift via exit 1 in pre-merge re-read guard body" \
    "$DEPENDABOT_WORKFLOW"

# Final exhausted-retry fallback: the diagnostic-only assertion above does not
# catch a one-line deletion of the trailing `exit 1`. A missing exit here
# would make the step exit 0 after three failed merge attempts, silently
# reporting success. Require the exit on the line immediately following the
# diagnostic echo.
assert_line_followed_by_pattern 'Failed to enable auto-merge after 3 attempts' \
    'exit[[:space:]]+[1-9][0-9]*' \
    "Enable auto-merge must exit non-zero after the exhausted-retry diagnostic, not fall through to step success" \
    "$DEPENDABOT_WORKFLOW" 2

# jq-pipeline gates. These patterns contain a literal `|` which is the
# here-doc IFS separator above, so they are asserted as fixed strings here.
# shellcheck disable=SC2016 # Matching literal jq variable references ($current_job, $current_context_prefix) in workflow source.
assert_fixed_string_in_file '(.name // "") != $current_job' \
    "Evaluate check state jq filter must actually apply \$current_job variable to exclude the running job from check-runs" \
    "$DEPENDABOT_WORKFLOW"
# shellcheck disable=SC2016 # Matching literal jq variable reference ($current_context_prefix) in workflow source.
assert_fixed_string_in_file 'startswith($current_context_prefix)) | not' \
    "Evaluate check state jq filter must actually apply \$current_context_prefix to exclude self-workflow statuses" \
    "$DEPENDABOT_WORKFLOW"

# Concurrency group fallback chain. The original form
# `github.event.pull_request.number || github.event.workflow_run.id` raced
# concurrent CI re-runs for the same PR into distinct groups because
# `workflow_run.id` is per-run, not per-PR. The fix is a PR-number-based
# fallback chain that serializes per-PR across both `pull_request_target`
# and `workflow_run` triggers, terminating on `github.run_id` to avoid the
# empty-string group collision documented in actions/runner#2463.
#
# These tokens (especially `github.event.pull_request.number` and
# `github.run_id`) appear elsewhere in the workflow — e.g. in step-level
# echo lines — so a whole-file fixed-string check would not prove the
# tokens are actually inside the `concurrency:` block. Instead, scan the
# block itself and record a structured failure per missing token. The
# block-terminator predicate skips blank/comment lines and only treats
# alphabetic zero-indent lines as the next top-level YAML key so a
# regressing canary-era fallback hidden after a comment cannot slip
# through.
if [[ -f "$DEPENDABOT_WORKFLOW" ]]; then
    concurrency_scope_output="$(awk '
        BEGIN { in_block = 0; seen_pr_number = 0; seen_wr_pr_number = 0; seen_wr_head_branch = 0; seen_run_id = 0 }
        { sub(/\r$/, "", $0) }
        /^[[:space:]]*(#|$)/ { next }
        in_block == 1 && /^[A-Za-z]/ { in_block = 0 }
        /^concurrency:[[:space:]]*$/ { in_block = 1; next }
        in_block == 1 {
            if (index($0, "github.event.pull_request.number") > 0) { seen_pr_number = 1 }
            if (index($0, "github.event.workflow_run.pull_requests[0].number") > 0) { seen_wr_pr_number = 1 }
            if (index($0, "github.event.workflow_run.head_branch") > 0) { seen_wr_head_branch = 1 }
            if (index($0, "github.run_id") > 0) { seen_run_id = 1 }
        }
        END {
            if (!seen_pr_number)     { print "MISSING:pull_request.number" }
            if (!seen_wr_pr_number)  { print "MISSING:workflow_run.pull_requests[0].number" }
            if (!seen_wr_head_branch){ print "MISSING:workflow_run.head_branch" }
            if (!seen_run_id)        { print "MISSING:run_id" }
        }
    ' "$DEPENDABOT_WORKFLOW")"
    if [[ -n "$concurrency_scope_output" ]]; then
        while IFS= read -r line; do
            case "$line" in
                MISSING:pull_request.number)
                    contract_record_failure \
                        "concurrency group must use github.event.pull_request.number as the primary PR-number source" \
                        "$DEPENDABOT_WORKFLOW" \
                        "concurrency-block-missing" \
                        "github.event.pull_request.number"
                    ;;
                MISSING:workflow_run.pull_requests*)
                    contract_record_failure \
                        "concurrency group must fall back to github.event.workflow_run.pull_requests[0].number for workflow_run triggers" \
                        "$DEPENDABOT_WORKFLOW" \
                        "concurrency-block-missing" \
                        "github.event.workflow_run.pull_requests[0].number"
                    ;;
                MISSING:workflow_run.head_branch)
                    contract_record_failure \
                        "concurrency group must fall back to github.event.workflow_run.head_branch when PR number is unavailable" \
                        "$DEPENDABOT_WORKFLOW" \
                        "concurrency-block-missing" \
                        "github.event.workflow_run.head_branch"
                    ;;
                MISSING:run_id)
                    contract_record_failure \
                        "concurrency group must terminate on github.run_id to avoid empty-string group collisions" \
                        "$DEPENDABOT_WORKFLOW" \
                        "concurrency-block-missing" \
                        "github.run_id"
                    ;;
            esac
        done <<< "$concurrency_scope_output"
    fi
fi

# Regression guard: the old `github.event.workflow_run.id` fallback is used
# elsewhere in the workflow (e.g. `RUN_ID: ${{ github.event.workflow_run.id }}`
# env bindings on step-level gh api calls) so a naive absent-literal check
# would falsely fire. Constrain the check to the concurrency block by
# running awk only over the group expression lines. Skip blank/comment
# lines and only treat alphabetic zero-indent lines as top-level YAML
# block terminators so comments inside the block cannot be used to hide
# a regressing canary-era fallback.
if [[ -f "$DEPENDABOT_WORKFLOW" ]] && awk '
    BEGIN { found = 0; in_block = 0 }
    { sub(/\r$/, "", $0) }
    /^[[:space:]]*(#|$)/ { next }
    /^concurrency:[[:space:]]*$/ { in_block = 1; next }
    in_block == 1 {
        if (/^[A-Za-z]/) { in_block = 0; next }
        if ($0 ~ /github\.event\.workflow_run\.id/) { found = 1 }
    }
    END { exit found ? 0 : 1 }
' "$DEPENDABOT_WORKFLOW"; then
    contract_record_failure \
        "concurrency group must not reference the per-run github.event.workflow_run.id (regression to pre-fix form that raced concurrent CI re-runs)" \
        "$DEPENDABOT_WORKFLOW" \
        "absent-pattern" \
        "github.event.workflow_run.id inside concurrency block"
fi

contract_finish
