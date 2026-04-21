#!/usr/bin/env bash
set -euo pipefail

readonly CHANGELOG_FILE="CHANGELOG.md"
readonly CI_WORKFLOW=".github/workflows/ci.yml"
readonly PACKAGE_JSON="package.json"
readonly STAGE_SAFE_SCRIPT="scripts/stage-safe.sh"
readonly PREFLIGHT_AGENT_CONTRACTS_SCRIPT="scripts/preflight-agent-contracts.sh"
readonly LLM_CONTEXT_FILE=".llm/context.md"
readonly CHANGELOG_POLICY_FILE=".llm/changelog-policy.md"
readonly MANDATORY_GATES_FILE=".llm/skills/mandatory-gates.md"
readonly VALIDATE_SKILL_FILE=".llm/skills/validate-before-commit.md"
readonly AGENTS_FILE="AGENTS.md"
readonly COPILOT_INSTRUCTIONS_FILE=".github/copilot-instructions.md"

fail() {
    echo "$1" >&2
    exit 1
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
    log="$(mktemp)"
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

[[ -f "$CHANGELOG_FILE" ]] || fail "missing CHANGELOG.md"

grep -q '^## \[Unreleased\]' "$CHANGELOG_FILE" || fail "CHANGELOG.md must include [Unreleased] section"

[[ -x scripts/check-changelog.sh ]] || fail "scripts/check-changelog.sh must exist and be executable"

if ! grep -q 'changelog_has_release_section' scripts/check-changelog.sh; then
    echo "check-changelog script must use fixed-string release section detection helper" >&2
    exit 1
fi

# shellcheck disable=SC2016 # Looking for a literal $RELEASE_TAG string in script source.
if grep -Fq 'grep -q "^## \[$RELEASE_TAG\]"' scripts/check-changelog.sh; then
    echo "check-changelog must not treat release tags as unescaped regex patterns" >&2
    exit 1
fi

if ! grep -Fq 'CHANGELOG_DIFF_RANGE' scripts/check-changelog.sh; then
    echo "check-changelog script must support CHANGELOG_DIFF_RANGE override" >&2
    exit 1
fi

if ! grep -Fq -- '--working-tree' scripts/check-changelog.sh; then
    echo "check-changelog script must support --working-tree mode for early preflight" >&2
    exit 1
fi

if ! grep -Fq 'updates are unstaged while user-visible files are staged' scripts/check-changelog.sh ||
    ! grep -Fq 'present in the git index for staged-mode changelog checks' scripts/check-changelog.sh; then
    echo "check-changelog staged-mode errors must disambiguate unstaged updates vs missing index state" >&2
    exit 1
fi

if ! grep -Fq "'@{u}'" scripts/check-changelog.sh; then
    echo "check-changelog script must compare against upstream branch in auto mode" >&2
    exit 1
fi

if ! grep -Fq '.github/workflows/release.yml' scripts/check-changelog.sh ||
    ! grep -Fq '.goreleaser.yml' scripts/check-changelog.sh ||
    ! grep -Fq 'docker/*' scripts/check-changelog.sh; then
    echo "check-changelog script must classify release/deployment artifacts as user-visible" >&2
    exit 1
fi

if ! grep -q 'check-changelog.sh' "$CI_WORKFLOW"; then
    echo "ci workflow must run changelog gate" >&2
    exit 1
fi

if [[ ! -f "$PACKAGE_JSON" ]]; then
    echo "missing package.json" >&2
    exit 1
fi

if [[ ! -x "$STAGE_SAFE_SCRIPT" ]]; then
    echo "missing executable $STAGE_SAFE_SCRIPT" >&2
    exit 1
fi

if [[ ! -f "$PREFLIGHT_AGENT_CONTRACTS_SCRIPT" ]]; then
    echo "missing $PREFLIGHT_AGENT_CONTRACTS_SCRIPT" >&2
    exit 1
fi

if ! grep -Fq 'preflight:all-early' "$STAGE_SAFE_SCRIPT" ||
    ! grep -Fq 'git add "$@"' "$STAGE_SAFE_SCRIPT"; then
    echo "$STAGE_SAFE_SCRIPT must run preflight:all-early before git add" >&2
    exit 1
fi

if ! grep -Fq 'check-changelog.sh' "$STAGE_SAFE_SCRIPT" ||
    ! grep -Fq 'Detected unstaged CHANGELOG.md update; staging it automatically' "$STAGE_SAFE_SCRIPT"; then
    echo "$STAGE_SAFE_SCRIPT must align staged CHANGELOG state before completion" >&2
    exit 1
fi

if [[ ! -f "$LLM_CONTEXT_FILE" ]]; then
    echo "missing $LLM_CONTEXT_FILE" >&2
    exit 1
fi

if [[ ! -f "$CHANGELOG_POLICY_FILE" ]]; then
    echo "missing $CHANGELOG_POLICY_FILE" >&2
    exit 1
fi

if [[ ! -f "$MANDATORY_GATES_FILE" ]]; then
    echo "missing $MANDATORY_GATES_FILE" >&2
    exit 1
fi

if [[ ! -f "$VALIDATE_SKILL_FILE" ]]; then
    echo "missing $VALIDATE_SKILL_FILE" >&2
    exit 1
fi

if [[ ! -f "$AGENTS_FILE" ]]; then
    echo "missing $AGENTS_FILE" >&2
    exit 1
fi

if [[ ! -f "$COPILOT_INSTRUCTIONS_FILE" ]]; then
    echo "missing $COPILOT_INSTRUCTIONS_FILE" >&2
    exit 1
fi

if ! grep -q '"preflight:changelog"' "$PACKAGE_JSON"; then
    echo "package.json must expose preflight:changelog script" >&2
    exit 1
fi

if ! grep -q '"preflight:all-early"' "$PACKAGE_JSON"; then
    echo "package.json must expose preflight:all-early script" >&2
    exit 1
fi

if ! grep -q '"preflight:agent-contracts"' "$PACKAGE_JSON"; then
    echo "package.json must expose preflight:agent-contracts script" >&2
    exit 1
fi

if ! grep -q '"preflight:shell-lint"' "$PACKAGE_JSON"; then
    echo "package.json must expose preflight:shell-lint script" >&2
    exit 1
fi

if ! grep -Eq '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:shell-lint' "$PACKAGE_JSON"; then
    echo "package.json preflight:all-early must include preflight:shell-lint" >&2
    exit 1
fi

if ! grep -Eq '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:agent-contracts' "$PACKAGE_JSON"; then
    echo "package.json preflight:all-early must include preflight:agent-contracts" >&2
    exit 1
fi

if ! grep -q '"stage:safe"' "$PACKAGE_JSON"; then
    echo "package.json must expose stage:safe script" >&2
    exit 1
fi

if ! grep -Fq 'npm run preflight:changelog' "$LLM_CONTEXT_FILE"; then
    echo ".llm/context.md must require early changelog preflight" >&2
    exit 1
fi

if ! grep -Fq 'npm run preflight:all-early' "$LLM_CONTEXT_FILE"; then
    echo ".llm/context.md must require preflight:all-early before staging" >&2
    exit 1
fi

if ! grep -Fq 'npm run stage:safe -- <paths>' "$LLM_CONTEXT_FILE"; then
    echo ".llm/context.md must include stage:safe guidance" >&2
    exit 1
fi

if ! grep -Fq 'Required first staging action for agents' "$LLM_CONTEXT_FILE"; then
    echo ".llm/context.md must require stage-safe as first staging action for agents" >&2
    exit 1
fi

if ! grep -Fq 'before first' "$LLM_CONTEXT_FILE" ||
    ! grep -Fq 'git add' "$LLM_CONTEXT_FILE"; then
    echo ".llm/context.md must explicitly require shift-left timing before first git add" >&2
    exit 1
fi

if ! grep -Fq 'make changelog-check' "$LLM_CONTEXT_FILE"; then
    echo ".llm/context.md must require changelog completion gate" >&2
    exit 1
fi

if ! grep -Fq 'CHANGELOG_DIFF_RANGE' "$LLM_CONTEXT_FILE"; then
    echo ".llm/context.md must document CHANGELOG_DIFF_RANGE override guidance" >&2
    exit 1
fi

if ! grep -Fq 'mandatory-gates.md' "$LLM_CONTEXT_FILE"; then
    echo ".llm/context.md must reference mandatory-gates as authoritative checklist" >&2
    exit 1
fi

if ! grep -Fq 'npm run preflight:all-early' "$MANDATORY_GATES_FILE"; then
    echo "mandatory-gates skill must include early preflight:all-early guidance" >&2
    exit 1
fi

if ! grep -Fq 'npm run stage:safe -- <paths>' "$MANDATORY_GATES_FILE"; then
    echo "mandatory-gates skill must include stage:safe guidance" >&2
    exit 1
fi

# shellcheck disable=SC2016 # Matching literal markdown with backticks in docs.
if grep -Fq 'Prefer `npm run stage:safe -- <paths>` for first staging action' "$MANDATORY_GATES_FILE"; then
    echo "mandatory-gates skill must not frame stage-safe as optional before first staging action" >&2
    exit 1
fi

if ! grep -Fq 'Required first staging action for agents' "$MANDATORY_GATES_FILE"; then
    echo "mandatory-gates skill must require stage-safe as first staging action for agents" >&2
    exit 1
fi

if ! grep -Fq 'npm run preflight:changelog' "$MANDATORY_GATES_FILE"; then
    echo "mandatory-gates skill must include preflight:changelog guidance" >&2
    exit 1
fi

if ! grep -Fq 'make changelog-check' "$MANDATORY_GATES_FILE"; then
    echo "mandatory-gates skill must include changelog-check gate" >&2
    exit 1
fi

if ! grep -Fq 'npm run preflight:all-early' "$VALIDATE_SKILL_FILE"; then
    echo "validate-before-commit skill must include preflight:all-early guidance" >&2
    exit 1
fi

if ! grep -Fq 'npm run stage:safe -- <paths>' "$VALIDATE_SKILL_FILE"; then
    echo "validate-before-commit skill must include stage:safe guidance" >&2
    exit 1
fi

if ! grep -Fq 'Required first staging action for agents' "$VALIDATE_SKILL_FILE" ||
    grep -Fq 'Preferred staging automation:' "$VALIDATE_SKILL_FILE"; then
    echo "validate-before-commit skill must require stage-safe as first staging action for agents" >&2
    exit 1
fi

if ! grep -Fq 'npm run preflight:changelog' "$VALIDATE_SKILL_FILE"; then
    echo "validate-before-commit skill must include preflight:changelog guidance" >&2
    exit 1
fi

if ! grep -Fq 'make changelog-check' "$VALIDATE_SKILL_FILE"; then
    echo "validate-before-commit skill must include make changelog-check guidance" >&2
    exit 1
fi

if ! grep -Fq 'Required first staging action for agents' "$CHANGELOG_POLICY_FILE"; then
    echo "changelog policy must require stage-safe as first staging action for agents" >&2
    exit 1
fi

# Functional behavior contract: verify changelog gate modes in an isolated repo.
tmpdir="$(mktemp -d)"
tmpdir_stage_safe="$(mktemp -d)"
trap 'rm -rf "$tmpdir" "$tmpdir_stage_safe"' EXIT

mkdir -p "$tmpdir/scripts"
cp scripts/check-changelog.sh "$tmpdir/scripts/check-changelog.sh"
chmod +x "$tmpdir/scripts/check-changelog.sh"

cat >"$tmpdir/CHANGELOG.md" <<'EOF'
# Changelog

## [Unreleased]

- Initial test baseline.
EOF

(
    set -euo pipefail
    cd "$tmpdir"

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
)

# Functional behavior contract: verify stage-safe runs preflight before staging
# and aligns staged changelog state.
mkdir -p "$tmpdir_stage_safe/scripts" "$tmpdir_stage_safe/bin" "$tmpdir_stage_safe/internal"
cp scripts/stage-safe.sh "$tmpdir_stage_safe/scripts/stage-safe.sh"
cp scripts/check-changelog.sh "$tmpdir_stage_safe/scripts/check-changelog.sh"
chmod +x "$tmpdir_stage_safe/scripts/stage-safe.sh"
chmod +x "$tmpdir_stage_safe/scripts/check-changelog.sh"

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

(
    set -euo pipefail
    cd "$tmpdir_stage_safe"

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
)

echo "changelog contracts passed"
