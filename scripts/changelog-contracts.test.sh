#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly CHANGELOG_FILE="CHANGELOG.md"
readonly CI_WORKFLOW=".github/workflows/ci.yml"
readonly PACKAGE_JSON="package.json"
readonly STAGE_SAFE_SCRIPT="scripts/stage-safe.sh"
readonly PREFLIGHT_AGENT_CONTRACTS_SCRIPT="scripts/preflight-agent-contracts.sh"
readonly LLM_CONTEXT_FILE=".llm/context.md"
readonly CHANGELOG_POLICY_FILE=".llm/changelog-policy.md"
readonly MANDATORY_GATES_FILE=".llm/skills/mandatory-gates/SKILL.md"
readonly VALIDATE_SKILL_FILE=".llm/skills/validate-before-commit/SKILL.md"
readonly AGENTS_FILE="AGENTS.md"
readonly COPILOT_INSTRUCTIONS_FILE=".github/copilot-instructions.md"

contract_init "changelog contracts"

# fail() is retained for the stateful functional fixtures later in this file
# (temp git repos, stage-safe sandboxes, run_script_expect helper). Those run
# after contract_finish() surfaces any declarative-contract violations.
fail() {
    echo "$1" >&2
    exit 1
}

assign_changelog_temp_file() {
    local out_var="$1"
    local description="$2"
    if ! contract_assign_temp_file "$out_var" "$description" "$0" "tempfile"; then
        contract_finish
    fi
}

assign_changelog_temp_dir() {
    local out_var="$1"
    local description="$2"
    if ! contract_assign_temp_dir "$out_var" "$description" "$0" "tempdir"; then
        contract_finish
    fi
}

# run_script_expect runs "$@" — where the first arg is the expected rc
# ("pass" for 0, "fail" for non-zero) and the rest is the command — and
# captures combined output to an mktemp log. On expectation mismatch,
# the log is surfaced to stderr and the caller's $fail_msg is raised.
#
# This replaces the opaque `>/dev/null 2>&1 || fail "..."` pattern; on
# regression, a CI investigator sees the actual check-changelog / stage-safe
# output instead of a bare "must pass/fail" message.
#
# Args: <pass|fail> <fail_msg> <cmd...>
# Every exit path explicitly removes the tmpfile instead of using a
# RETURN trap, which bash scopes to the nearest function frame with
# `set -o functrace` and can otherwise leak into the caller's context.
run_script_expect() {
    local expectation="$1"
    local msg="$2"
    shift 2
    local log rc=0
    assign_changelog_temp_file log "changelog run_script_expect log temp file must be creatable"
    "$@" >"$log" 2>&1 || rc=$?
    case "$expectation" in
        pass)
            if [[ "$rc" -ne 0 ]]; then
                echo "--- command output (rc=$rc, expected pass) ---" >&2
                echo "    cmd: $*" >&2
                sed 's/^/    /' "$log" >&2
                echo "--- end ---" >&2
                rm -f "$log"
                fail "$msg"
            fi
            ;;
        fail)
            if [[ "$rc" -eq 0 ]]; then
                echo "--- command output (rc=0, expected non-zero) ---" >&2
                echo "    cmd: $*" >&2
                sed 's/^/    /' "$log" >&2
                echo "--- end ---" >&2
                rm -f "$log"
                fail "$msg"
            fi
            ;;
        *)
            rm -f "$log"
            fail "run_script_expect: bad expectation '$expectation'"
            ;;
    esac
    rm -f "$log"
}

contract_assert_file_exists "$CHANGELOG_FILE" "CHANGELOG.md must exist"
contract_assert_file_exists "$PACKAGE_JSON" "package.json must exist"
contract_assert_file_exists "$PREFLIGHT_AGENT_CONTRACTS_SCRIPT" "preflight-agent-contracts script must exist"
contract_assert_file_exists "$LLM_CONTEXT_FILE" ".llm/context.md must exist"
contract_assert_file_exists "$CHANGELOG_POLICY_FILE" ".llm/changelog-policy.md must exist"
contract_assert_file_exists "$MANDATORY_GATES_FILE" ".llm/skills/mandatory-gates/SKILL.md must exist"
contract_assert_file_exists "$VALIDATE_SKILL_FILE" ".llm/skills/validate-before-commit/SKILL.md must exist"
contract_assert_file_exists "$AGENTS_FILE" "AGENTS.md must exist"
contract_assert_file_exists "$COPILOT_INSTRUCTIONS_FILE" ".github/copilot-instructions.md must exist"

if [[ ! -x scripts/check-changelog.sh ]]; then
    contract_record_failure \
        "scripts/check-changelog.sh must exist and be executable" \
        "scripts/check-changelog.sh" \
        "status" \
        "missing-or-not-executable"
fi
if [[ ! -x "$STAGE_SAFE_SCRIPT" ]]; then
    contract_record_failure \
        "$STAGE_SAFE_SCRIPT must exist and be executable" \
        "$STAGE_SAFE_SCRIPT" \
        "status" \
        "missing-or-not-executable"
fi

assert_pattern_in_file '^## \[Unreleased\]' "CHANGELOG.md must include [Unreleased] section" "$CHANGELOG_FILE"

assert_fixed_string_in_file 'changelog_has_release_section' "check-changelog script must use fixed-string release section detection helper" scripts/check-changelog.sh
# shellcheck disable=SC2016 # Looking for a literal $RELEASE_TAG string in script source.
assert_absent_fixed_string_in_file 'grep -q "^## \[$RELEASE_TAG\]"' "check-changelog must not treat release tags as unescaped regex patterns" scripts/check-changelog.sh
assert_fixed_string_in_file 'CHANGELOG_DIFF_RANGE' "check-changelog script must support CHANGELOG_DIFF_RANGE override" scripts/check-changelog.sh
assert_fixed_string_in_file '--working-tree' "check-changelog script must support --working-tree mode for early preflight" scripts/check-changelog.sh
assert_fixed_string_in_file 'updates are unstaged while user-visible files are staged' "check-changelog staged-mode errors must disambiguate unstaged updates vs missing index state (unstaged)" scripts/check-changelog.sh
assert_fixed_string_in_file 'present in the git index for staged-mode changelog checks' "check-changelog staged-mode errors must disambiguate unstaged updates vs missing index state (index)" scripts/check-changelog.sh
assert_fixed_string_in_file 'changelog gate diagnostics:' "check-changelog failures must include mode/count diagnostics" scripts/check-changelog.sh
assert_fixed_string_in_file "'@{u}'" "check-changelog script must compare against upstream branch in auto mode" scripts/check-changelog.sh
assert_fixed_string_in_file '.github/workflows/release.yml' "check-changelog script must classify release/deployment artifacts (release workflow) as user-visible" scripts/check-changelog.sh
assert_fixed_string_in_file '.goreleaser.yml' "check-changelog script must classify release/deployment artifacts (goreleaser config) as user-visible" scripts/check-changelog.sh
assert_fixed_string_in_file 'docker/*' "check-changelog script must classify release/deployment artifacts (docker assets) as user-visible" scripts/check-changelog.sh

assert_fixed_string_in_file 'check-changelog.sh' "ci workflow must run changelog gate" "$CI_WORKFLOW"

assert_fixed_string_in_file 'preflight:all-early' "$STAGE_SAFE_SCRIPT must run preflight:all-early before git add (preflight hook)" "$STAGE_SAFE_SCRIPT"
assert_fixed_string_in_file 'LIT_LEDGER_SKIP_PREFLIGHT_EXEC_BIT_FIX=1 npm run preflight:all-early' "$STAGE_SAFE_SCRIPT must skip duplicate preflight exec-bit repair before git add" "$STAGE_SAFE_SCRIPT"
assert_fixed_string_in_file 'git add "$@"' "$STAGE_SAFE_SCRIPT must run preflight:all-early before git add (git add call)" "$STAGE_SAFE_SCRIPT"
assert_fixed_string_in_file 'exec-bit-contracts.test.sh" --staged --fix' "$STAGE_SAFE_SCRIPT must repair staged shebang executable modes after git add" "$STAGE_SAFE_SCRIPT"
assert_fixed_string_in_file 'check-changelog.sh' "$STAGE_SAFE_SCRIPT must align staged CHANGELOG state before completion (check-changelog)" "$STAGE_SAFE_SCRIPT"
assert_fixed_string_in_file 'Detected unstaged CHANGELOG.md update; staging it automatically' "$STAGE_SAFE_SCRIPT must align staged CHANGELOG state before completion (diagnostic)" "$STAGE_SAFE_SCRIPT"

assert_pattern_in_file '"preflight:changelog"' "package.json must expose preflight:changelog script" "$PACKAGE_JSON"
assert_pattern_in_file '"preflight:all-early"' "package.json must expose preflight:all-early script" "$PACKAGE_JSON"
assert_pattern_in_file '"preflight:agent-contracts"' "package.json must expose preflight:agent-contracts script" "$PACKAGE_JSON"
assert_pattern_in_file '"preflight:shell-lint"' "package.json must expose preflight:shell-lint script" "$PACKAGE_JSON"
assert_pattern_in_file '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:agent-workflow' "package.json preflight:all-early must include agent workflow preflights" "$PACKAGE_JSON"
assert_absent_pattern_in_file '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:agent-contracts' "package.json preflight:all-early must not duplicate agent contracts outside preflight:agent-workflow" "$PACKAGE_JSON"
assert_absent_pattern_in_file '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:shell-lint' "package.json preflight:all-early must not duplicate shell lint outside preflight:agent-workflow" "$PACKAGE_JSON"
assert_pattern_in_file '"stage:safe"' "package.json must expose stage:safe script" "$PACKAGE_JSON"

assert_fixed_string_in_file 'npm run preflight:changelog' ".llm/context.md must require early changelog preflight" "$LLM_CONTEXT_FILE"
assert_fixed_string_in_file 'npm run preflight:all-early' ".llm/context.md must require preflight:all-early before staging" "$LLM_CONTEXT_FILE"
assert_fixed_string_in_file 'npm run stage:safe -- <paths>' ".llm/context.md must include stage:safe guidance" "$LLM_CONTEXT_FILE"
assert_fixed_string_in_file 'Required first staging action for agents' ".llm/context.md must require stage-safe as first staging action for agents" "$LLM_CONTEXT_FILE"
assert_fixed_string_in_file 'before first' ".llm/context.md must explicitly require shift-left timing (before first)" "$LLM_CONTEXT_FILE"
assert_fixed_string_in_file 'git add' ".llm/context.md must explicitly require shift-left timing (git add)" "$LLM_CONTEXT_FILE"
assert_fixed_string_in_file 'make changelog-check' ".llm/context.md must require changelog completion gate" "$LLM_CONTEXT_FILE"
assert_fixed_string_in_file 'CHANGELOG_DIFF_RANGE' ".llm/context.md must document CHANGELOG_DIFF_RANGE override guidance" "$LLM_CONTEXT_FILE"
assert_fixed_string_in_file 'mandatory-gates/SKILL.md' ".llm/context.md must reference mandatory-gates as authoritative checklist" "$LLM_CONTEXT_FILE"

assert_fixed_string_in_file 'npm run preflight:all-early' "mandatory-gates skill must include early preflight:all-early guidance" "$MANDATORY_GATES_FILE"
assert_fixed_string_in_file 'npm run stage:safe -- <paths>' "mandatory-gates skill must include stage:safe guidance" "$MANDATORY_GATES_FILE"
# shellcheck disable=SC2016 # Matching literal markdown with backticks in docs.
assert_absent_fixed_string_in_file 'Prefer `npm run stage:safe -- <paths>` for first staging action' "mandatory-gates skill must not frame stage-safe as optional before first staging action" "$MANDATORY_GATES_FILE"
assert_fixed_string_in_file 'Required first staging action for agents' "mandatory-gates skill must require stage-safe as first staging action for agents" "$MANDATORY_GATES_FILE"
assert_fixed_string_in_file 'npm run preflight:changelog' "mandatory-gates skill must include preflight:changelog guidance" "$MANDATORY_GATES_FILE"
assert_fixed_string_in_file 'make changelog-check' "mandatory-gates skill must include changelog-check gate" "$MANDATORY_GATES_FILE"

assert_fixed_string_in_file 'npm run preflight:all-early' "validate-before-commit skill must include preflight:all-early guidance" "$VALIDATE_SKILL_FILE"
assert_fixed_string_in_file 'npm run stage:safe -- <paths>' "validate-before-commit skill must include stage:safe guidance" "$VALIDATE_SKILL_FILE"
assert_fixed_string_in_file 'Required first staging action for agents' "validate-before-commit skill must require stage-safe as first staging action for agents (required)" "$VALIDATE_SKILL_FILE"
assert_absent_fixed_string_in_file 'Preferred staging automation:' "validate-before-commit skill must require stage-safe as first staging action for agents (no preferred framing)" "$VALIDATE_SKILL_FILE"
assert_fixed_string_in_file 'npm run preflight:changelog' "validate-before-commit skill must include preflight:changelog guidance" "$VALIDATE_SKILL_FILE"
assert_fixed_string_in_file 'make changelog-check' "validate-before-commit skill must include make changelog-check guidance" "$VALIDATE_SKILL_FILE"

assert_fixed_string_in_file 'Required first staging action for agents' "changelog policy must require stage-safe as first staging action for agents" "$CHANGELOG_POLICY_FILE"

# Surface declarative contract violations before running the expensive
# functional fixtures below (temp git repos, stage-safe sandboxes).
if (( ${#CONTRACT_FAILURES[@]} > 0 )); then
    contract_finish
fi

# Functional behavior contract: verify changelog gate modes in an isolated repo.
tmpdir=""
tmpdir_stage_safe=""
tmpdir_single_commit=""
assign_changelog_temp_dir tmpdir "changelog behavior fixture temp dir must be creatable"
assign_changelog_temp_dir tmpdir_stage_safe "stage-safe changelog fixture temp dir must be creatable"
trap 'rm -rf "${tmpdir:-}" "${tmpdir_stage_safe:-}" "${tmpdir_single_commit:-}"' EXIT

mkdir -p "$tmpdir/scripts"
cp scripts/check-changelog.sh "$tmpdir/scripts/check-changelog.sh"
chmod +x "$tmpdir/scripts/check-changelog.sh"

cat >"$tmpdir/CHANGELOG.md" <<'EOF'
# Changelog

## [Unreleased]

- Initial test baseline.
EOF

pushd "$tmpdir" >/dev/null

    git init --initial-branch=main >/dev/null 2>&1
    git config user.email "contracts@example.com"
    git config user.name "Contracts Test"

    git add CHANGELOG.md scripts/check-changelog.sh
    git commit -m "baseline" >/dev/null 2>&1

    mkdir -p internal
    cat > internal/example.go <<'EOF'
package internal

func Example() {}
EOF

    run_script_expect fail \
        "working-tree mode must fail when user-visible changes lack CHANGELOG update" \
        bash scripts/check-changelog.sh --working-tree

    git add internal/example.go
    run_script_expect fail \
        "staged mode must fail when staged user-visible changes lack CHANGELOG update" \
        bash scripts/check-changelog.sh --staged

    git reset --quiet
    rm -f internal/example.go

    cat > internal/example.go <<'EOF'
package internal

func Example() {}
EOF
    cat >> CHANGELOG.md <<'EOF'
- Added example behavior for changelog contract coverage.
EOF

    git add internal/example.go
    run_script_expect pass \
        "working-tree mode must pass when changelog update exists only in working tree" \
        bash scripts/check-changelog.sh --working-tree

    # This test captures stdout+stderr to grep for a specific error message;
    # it cannot use run_script_expect (which surfaces the log but doesn't
    # return it). Inline the capture.
    if staged_unstaged_output="$(bash scripts/check-changelog.sh --staged 2>&1)"; then
        fail "staged mode must fail when CHANGELOG.md update is unstaged"
    fi

    if [[ "$staged_unstaged_output" != *"updates are unstaged"* ]]; then
        fail "staged mode must explain unstaged CHANGELOG updates"
    fi

    if [[ "$staged_unstaged_output" != *"changelog gate diagnostics:"* ]]; then
        fail "staged mode must include changelog gate diagnostics"
    fi

    git add CHANGELOG.md
    run_script_expect pass \
        "staged mode must pass when staged user-visible changes include CHANGELOG update" \
        bash scripts/check-changelog.sh --staged

    git commit -m "user visible with changelog" >/dev/null 2>&1

    cat > internal/breaking.go <<'EOF'
package internal

func Breaking() {}
EOF
    git add internal/breaking.go
    git commit -m "user visible without changelog" >/dev/null 2>&1

    run_script_expect fail \
        "auto mode with CHANGELOG_DIFF_RANGE must fail when range has user-visible changes without changelog update" \
        env CHANGELOG_DIFF_RANGE="HEAD~1...HEAD" bash scripts/check-changelog.sh

    run_script_expect fail \
        "auto mode must fail when CHANGELOG_DIFF_RANGE is invalid" \
        env CHANGELOG_DIFF_RANGE="not-a-real-range" bash scripts/check-changelog.sh

    cat > internal/delete_me.go <<'EOF'
package internal

func DeleteMe() {}
EOF
    cat >> CHANGELOG.md <<'EOF'
- Added delete-me behavior for changelog delete coverage.
EOF
    git add internal/delete_me.go CHANGELOG.md
    git commit -m "user visible baseline for deletion" >/dev/null 2>&1

    git rm -q internal/delete_me.go
    git commit -m "user visible deletion without changelog" >/dev/null 2>&1

    run_script_expect fail \
        "auto mode must fail when range deletes user-visible files without changelog update" \
        env CHANGELOG_DIFF_RANGE="HEAD~1...HEAD" bash scripts/check-changelog.sh

    mkdir -p docs
    cat > docs/delete_me.md <<'EOF'
# Delete Me
EOF
    git add docs/delete_me.md
    git commit -m "docs baseline for deletion" >/dev/null 2>&1

    git rm -q docs/delete_me.md
    git commit -m "docs deletion without changelog" >/dev/null 2>&1

    run_script_expect pass \
        "auto mode must pass when range deletes docs-only files" \
        env CHANGELOG_DIFF_RANGE="HEAD~1...HEAD" bash scripts/check-changelog.sh
popd >/dev/null

# Functional behavior contract: a fresh single-commit export repository
# (ADR 0011) has no changelog range to compare, so auto mode reports the
# skip and passes instead of failing the export gate suite (O6a, #373).
# A repo with any remote-tracking ref still resolves a range above, so
# shallow CI checkouts never reach this path.
assign_changelog_temp_dir tmpdir_single_commit "single-commit changelog fixture temp dir must be creatable"
mkdir -p "$tmpdir_single_commit/scripts"
cp scripts/check-changelog.sh "$tmpdir_single_commit/scripts/check-changelog.sh"
chmod +x "$tmpdir_single_commit/scripts/check-changelog.sh"

cat >"$tmpdir_single_commit/CHANGELOG.md" <<'EOF'
# Changelog

## [Unreleased]

- Fresh export baseline.
EOF

pushd "$tmpdir_single_commit" >/dev/null

    git init --initial-branch=main >/dev/null 2>&1
    git config user.email "contracts@example.com"
    git config user.name "Contracts Test"

    git add CHANGELOG.md scripts/check-changelog.sh
    git commit -m "fresh export" >/dev/null 2>&1

    # Without the export provenance file the single-commit skip must NOT
    # fire: the range error keeps applying to ordinary repositories.
    run_script_expect fail \
        "auto mode must still fail in a single-commit repository without export provenance" \
        bash scripts/check-changelog.sh

    # A provenance file that does not carry the export schema must not
    # unlock the skip either.
    printf '{}\n' >.public-export.json
    run_script_expect fail \
        "auto mode must still fail when the provenance file lacks the export schema" \
        bash scripts/check-changelog.sh

    # An incomplete provenance file (schema but no export fields) is not
    # export provenance either.
    printf '{"schema":1}\n' >.public-export.json
    run_script_expect fail \
        "auto mode must still fail when the provenance file lacks the export fields" \
        bash scripts/check-changelog.sh

    printf '{\n  "schema": 1,\n  "sourceCommit": "0123456789abcdef0123456789abcdef01234567",\n  "fileCount": 1\n}\n' >.public-export.json

    # Even well-formed provenance does not unlock the skip without the
    # export gate runner's signal (the export script sets it; an
    # ordinary repository does not carry it).
    if ! single_output="$(env LIT_LEDGER_PUBLIC_EXPORT=1 bash scripts/check-changelog.sh 2>&1)"; then
        echo "--- unexpected single-commit failure output ---" >&2
        while IFS= read -r single_line; do
            printf '    %s\n' "$single_line" >&2
        done <<<"$single_output"
        fail "auto mode must pass in a single-commit export repository with the gate-runner signal"
    fi

    if [[ "$single_output" != *"single-commit repository"* ]]; then
        fail "auto mode must explain the single-commit skip"
    fi

    run_script_expect fail \
        "auto mode must still fail with well-formed provenance but no gate-runner signal" \
        env -u LIT_LEDGER_PUBLIC_EXPORT bash scripts/check-changelog.sh

    # Two commits restore a real range: HEAD~1...HEAD now has no
    # user-visible files (only the gate script itself changed), so auto
    # mode resolves the range and passes through the normal path.
    cat >> CHANGELOG.md <<'EOF'
- Second baseline entry.
EOF
    git add CHANGELOG.md
    git commit -m "second commit" >/dev/null 2>&1

    run_script_expect pass \
        "auto mode must resolve HEAD~1...HEAD once a second commit exists" \
        bash scripts/check-changelog.sh
popd >/dev/null

# Functional behavior contract: verify stage-safe runs preflight before staging
# and aligns staged changelog state.
mkdir -p "$tmpdir_stage_safe/scripts" "$tmpdir_stage_safe/bin" "$tmpdir_stage_safe/internal"
cp scripts/stage-safe.sh "$tmpdir_stage_safe/scripts/stage-safe.sh"
cp scripts/check-changelog.sh "$tmpdir_stage_safe/scripts/check-changelog.sh"
cp scripts/exec-bit-contracts.test.sh "$tmpdir_stage_safe/scripts/exec-bit-contracts.test.sh"
mkdir -p "$tmpdir_stage_safe/scripts/lib"
cp scripts/lib/contract-assertions.sh "$tmpdir_stage_safe/scripts/lib/contract-assertions.sh"
chmod +x "$tmpdir_stage_safe/scripts/stage-safe.sh"
chmod +x "$tmpdir_stage_safe/scripts/check-changelog.sh"
chmod +x "$tmpdir_stage_safe/scripts/exec-bit-contracts.test.sh"

cat >"$tmpdir_stage_safe/bin/npm" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" != "run" || "${2:-}" != "preflight:all-early" ]]; then
    echo "stage-safe must run: npm run preflight:all-early" >&2
    exit 64
fi

if [[ "${STAGE_SAFE_TEST_NPM_FAIL:-0}" == "1" ]]; then
    exit 1
fi

exit 0
EOF
chmod +x "$tmpdir_stage_safe/bin/npm"

pushd "$tmpdir_stage_safe" >/dev/null

    git init --initial-branch=main >/dev/null 2>&1
    git config user.email "contracts@example.com"
    git config user.name "Contracts Test"

    cat > CHANGELOG.md <<'EOF'
# Changelog

## [Unreleased]

- Initial stage-safe baseline.
EOF

    git add CHANGELOG.md scripts/check-changelog.sh scripts/stage-safe.sh
    git commit -m "baseline" >/dev/null 2>&1

    cat > internal/example.go <<'EOF'
package internal

func Example() {}
EOF
    cat >> CHANGELOG.md <<'EOF'
- Added example behavior staged by stage-safe.
EOF

    run_script_expect fail \
        "stage-safe must fail when preflight command fails" \
        env PATH="$tmpdir_stage_safe/bin:$PATH" STAGE_SAFE_TEST_NPM_FAIL=1 \
            bash scripts/stage-safe.sh -- internal/example.go

    if [[ -n "$(git diff --cached --name-only)" ]]; then
        fail "stage-safe must not stage files when preflight fails"
    fi

    run_script_expect pass \
        "stage-safe must stage files when preflight succeeds" \
        env PATH="$tmpdir_stage_safe/bin:$PATH" STAGE_SAFE_TEST_NPM_FAIL=0 \
            bash scripts/stage-safe.sh -- internal/example.go

    if ! git diff --cached --name-only | grep -qx 'internal/example.go'; then
        fail "stage-safe must stage requested files after successful preflight"
    fi

    if ! git diff --cached --name-only | grep -qx 'CHANGELOG.md'; then
        fail "stage-safe must stage unstaged CHANGELOG updates when required"
    fi

    git reset --hard HEAD >/dev/null 2>&1
    mkdir -p internal
    cat > internal/missing_changelog.go <<'EOF'
package internal

func MissingChangelog() {}
EOF

    run_script_expect fail \
        "stage-safe must fail when staged files still violate changelog gate" \
        env PATH="$tmpdir_stage_safe/bin:$PATH" STAGE_SAFE_TEST_NPM_FAIL=0 \
            bash scripts/stage-safe.sh -- internal/missing_changelog.go

    git reset --hard HEAD >/dev/null 2>&1
    mkdir -p scripts/generated
    cat > scripts/generated/not-executable.sh <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
    cat >> CHANGELOG.md <<'EOF'
- Added executable-mode failure fixture.
EOF

    git config core.filemode false
    run_script_expect pass \
        "stage-safe must repair staged shebang executable mode when git filemode detection is disabled" \
        env PATH="$tmpdir_stage_safe/bin:$PATH" STAGE_SAFE_TEST_NPM_FAIL=0 \
            bash scripts/stage-safe.sh -- scripts/generated/not-executable.sh

    fixed_mode="$(git ls-files --stage -- scripts/generated/not-executable.sh | awk 'NR == 1 {print $1}')"
    if [[ "$fixed_mode" != "100755" ]]; then
        fail "stage-safe must stage shebang scripts with git mode 100755, got ${fixed_mode:-missing}"
    fi
popd >/dev/null

contract_finish
