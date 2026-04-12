#!/usr/bin/env bash
set -euo pipefail

readonly CHANGELOG_FILE="CHANGELOG.md"
readonly CI_WORKFLOW=".github/workflows/ci.yml"
readonly PACKAGE_JSON="package.json"
readonly STAGE_SAFE_SCRIPT="scripts/stage-safe.sh"
readonly LLM_CONTEXT_FILE=".llm/context.md"
readonly MANDATORY_GATES_FILE=".llm/skills/mandatory-gates.md"
readonly VALIDATE_SKILL_FILE=".llm/skills/validate-before-commit.md"
readonly AGENTS_FILE="AGENTS.md"
readonly COPILOT_INSTRUCTIONS_FILE=".github/copilot-instructions.md"

fail() {
    echo "$1" >&2
    exit 1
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

if ! grep -q 'check-changelog.sh --staged' .githooks/pre-commit; then
    echo "pre-commit must run staged changelog gate" >&2
    exit 1
fi

if ! grep -q 'Step 0d: Enforcing changelog policy for staged changes' .githooks/pre-commit; then
    echo "pre-commit must enforce changelog policy as early Step 0d gate" >&2
    exit 1
fi

if ! grep -Fq 'git add CHANGELOG.md && git commit' .githooks/pre-commit ||
    ! grep -Fq 'preflight:all-early' .githooks/pre-commit ||
    ! grep -Fq "before first 'git add'" .githooks/pre-commit ||
    ! grep -Fq 'npm run stage:safe -- <paths>' .githooks/pre-commit; then
    echo "pre-commit changelog failure message must include shift-left remediation guidance" >&2
    exit 1
fi

if ! grep -q 'check-changelog.sh' .githooks/pre-push; then
    echo "pre-push must run changelog gate" >&2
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

if ! grep -Fq 'preflight:all-early' "$STAGE_SAFE_SCRIPT" ||
    ! grep -Fq 'git add "$@"' "$STAGE_SAFE_SCRIPT"; then
    echo "$STAGE_SAFE_SCRIPT must run preflight:all-early before git add" >&2
    exit 1
fi

if [[ ! -f "$LLM_CONTEXT_FILE" ]]; then
    echo "missing $LLM_CONTEXT_FILE" >&2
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

if ! grep -Fq 'npm run preflight:changelog' "$VALIDATE_SKILL_FILE"; then
    echo "validate-before-commit skill must include preflight:changelog guidance" >&2
    exit 1
fi

if ! grep -Fq 'make changelog-check' "$VALIDATE_SKILL_FILE"; then
    echo "validate-before-commit skill must include make changelog-check guidance" >&2
    exit 1
fi

if ! grep -Fq 'npm run preflight:all-early' "$AGENTS_FILE" ||
    ! grep -Eq 'first staging action|before first' "$AGENTS_FILE" ||
    ! grep -Fq 'npm run stage:safe -- <paths>' "$AGENTS_FILE" ||
    ! grep -Fq 'npm run preflight:changelog' "$AGENTS_FILE" ||
    ! grep -Fq 'make changelog-check' "$AGENTS_FILE" ||
    ! grep -Fq 'CHANGELOG_DIFF_RANGE' "$AGENTS_FILE" ||
    ! grep -Fq 'make agent-workflow-checks' "$AGENTS_FILE"; then
    echo "AGENTS.md must include mandatory shift-left changelog workflow steps" >&2
    exit 1
fi

if ! grep -Fq 'npm run preflight:all-early' "$COPILOT_INSTRUCTIONS_FILE"; then
    echo "copilot-instructions must include preflight:all-early requirement" >&2
    exit 1
fi

if ! grep -Fq 'npm run stage:safe -- <paths>' "$COPILOT_INSTRUCTIONS_FILE"; then
    echo "copilot-instructions must include stage-safe guidance" >&2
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

    if bash scripts/check-changelog.sh --working-tree >/dev/null 2>&1; then
        fail "working-tree mode must fail when user-visible changes lack CHANGELOG update"
    fi

    git add internal/example.go
    if bash scripts/check-changelog.sh --staged >/dev/null 2>&1; then
        fail "staged mode must fail when staged user-visible changes lack CHANGELOG update"
    fi

    git reset --quiet
    rm -f internal/example.go

    cat > internal/example.go <<'EOF'
package internal

func Example() {}
EOF
    cat >> CHANGELOG.md <<'EOF'
- Added example behavior for changelog contract coverage.
EOF

    git add internal/example.go CHANGELOG.md
    bash scripts/check-changelog.sh --staged >/dev/null 2>&1 ||
        fail "staged mode must pass when staged user-visible changes include CHANGELOG update"

    git commit -m "user visible with changelog" >/dev/null 2>&1

    cat > internal/breaking.go <<'EOF'
package internal

func Breaking() {}
EOF
    git add internal/breaking.go
    git commit -m "user visible without changelog" >/dev/null 2>&1

    if CHANGELOG_DIFF_RANGE="HEAD~1...HEAD" bash scripts/check-changelog.sh >/dev/null 2>&1; then
        fail "auto mode with CHANGELOG_DIFF_RANGE must fail when range has user-visible changes without changelog update"
    fi

    if CHANGELOG_DIFF_RANGE="not-a-real-range" bash scripts/check-changelog.sh >/dev/null 2>&1; then
        fail "auto mode must fail when CHANGELOG_DIFF_RANGE is invalid"
    fi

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

    if CHANGELOG_DIFF_RANGE="HEAD~1...HEAD" bash scripts/check-changelog.sh >/dev/null 2>&1; then
        fail "auto mode must fail when range deletes user-visible files without changelog update"
    fi

    mkdir -p docs
    cat > docs/delete_me.md <<'EOF'
# Delete Me
EOF
    git add docs/delete_me.md
    git commit -m "docs baseline for deletion" >/dev/null 2>&1

    git rm -q docs/delete_me.md
    git commit -m "docs deletion without changelog" >/dev/null 2>&1

    if ! CHANGELOG_DIFF_RANGE="HEAD~1...HEAD" bash scripts/check-changelog.sh >/dev/null 2>&1; then
        fail "auto mode must pass when range deletes docs-only files"
    fi
)

# Functional behavior contract: verify stage-safe runs preflight before staging.
mkdir -p "$tmpdir_stage_safe/scripts" "$tmpdir_stage_safe/bin" "$tmpdir_stage_safe/internal"
cp scripts/stage-safe.sh "$tmpdir_stage_safe/scripts/stage-safe.sh"
chmod +x "$tmpdir_stage_safe/scripts/stage-safe.sh"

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
    cat > internal/example.go <<'EOF'
package internal

func Example() {}
EOF

    if PATH="$tmpdir_stage_safe/bin:$PATH" STAGE_SAFE_TEST_NPM_FAIL=1 bash scripts/stage-safe.sh -- internal/example.go >/dev/null 2>&1; then
        fail "stage-safe must fail when preflight command fails"
    fi

    if [[ -n "$(git diff --cached --name-only)" ]]; then
        fail "stage-safe must not stage files when preflight fails"
    fi

    if ! PATH="$tmpdir_stage_safe/bin:$PATH" STAGE_SAFE_TEST_NPM_FAIL=0 bash scripts/stage-safe.sh -- internal/example.go >/dev/null 2>&1; then
        fail "stage-safe must stage files when preflight succeeds"
    fi

    if ! git diff --cached --name-only | grep -qx 'internal/example.go'; then
        fail "stage-safe must stage requested files after successful preflight"
    fi
)

echo "changelog contracts passed"
