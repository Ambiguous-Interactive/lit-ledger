#!/usr/bin/env bash
set -euo pipefail

readonly PREFLIGHT_SCRIPT="scripts/preflight-agent-contracts.sh"
readonly PACKAGE_JSON="package.json"
readonly MAKEFILE="Makefile"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assert_contains() {
    local file="$1"
    local pattern="$2"
    local message="$3"
    if ! grep -Eq "$pattern" "$file"; then
        fail "$message"
    fi
}

assert_not_contains() {
    local file="$1"
    local pattern="$2"
    local message="$3"
    if grep -Eq "$pattern" "$file"; then
        fail "$message"
    fi
}

[[ -f "$PREFLIGHT_SCRIPT" ]] || fail "missing $PREFLIGHT_SCRIPT"
[[ -f "$PACKAGE_JSON" ]] || fail "missing $PACKAGE_JSON"
[[ -f "$MAKEFILE" ]] || fail "missing $MAKEFILE"

assert_contains "$PREFLIGHT_SCRIPT" 'git -C "[$]REPO_ROOT" diff --name-only -z --diff-filter=ACMR' "preflight agent contracts must inspect unstaged tracked files"
assert_contains "$PREFLIGHT_SCRIPT" 'git -C "[$]REPO_ROOT" diff --name-only -z --cached --diff-filter=ACMR' "preflight agent contracts must inspect staged files"
assert_contains "$PREFLIGHT_SCRIPT" 'git -C "[$]REPO_ROOT" ls-files --others --exclude-standard -z' "preflight agent contracts must inspect untracked files"
assert_not_contains "$PREFLIGHT_SCRIPT" '\bmapfile\b' "preflight agent contracts must avoid mapfile for Bash 3.2 compatibility"
assert_contains "$PREFLIGHT_SCRIPT" 'scripts/changelog-contracts\.test\.sh' "preflight agent contracts must be able to run changelog contracts"
assert_contains "$PREFLIGHT_SCRIPT" 'scripts/workflow-contracts\.test\.sh' "preflight agent contracts must be able to run workflow contracts"
assert_contains "$PREFLIGHT_SCRIPT" 'scripts/release-contracts\.test\.sh' "preflight agent contracts must be able to run release contracts"
assert_contains "$PREFLIGHT_SCRIPT" 'scripts/hook-preflight-contracts\.test\.sh' "preflight agent contracts must be able to run hook preflight contracts"
assert_contains "$PREFLIGHT_SCRIPT" 'lint-skill-sizes' "preflight agent contracts must be able to run LLM file size checks"
assert_contains "$PREFLIGHT_SCRIPT" '\.llm/\*\.md' "preflight agent contracts must recognize .llm/*.md as LLM size contract paths"
assert_not_contains "$PREFLIGHT_SCRIPT" '\.llm/\*\.md[[:space:]]*\|[[:space:]]*\.llm/skills/\*\.md' "preflight agent contracts must avoid overlapping .llm case branches that trigger SC2221/SC2222"

assert_contains "$PACKAGE_JSON" '"preflight:agent-contracts"' "package.json must expose preflight:agent-contracts"
assert_contains "$PACKAGE_JSON" '"preflight:all-early"[[:space:]]*:[[:space:]]*"[^"]*preflight:agent-contracts' "preflight:all-early must include preflight:agent-contracts"

assert_contains "$MAKEFILE" '^check-agent-contracts-early:' "Makefile must define check-agent-contracts-early target"
assert_contains "$MAKEFILE" '^check-agent-shell-guardrails-early:' "Makefile must define check-agent-shell-guardrails-early target"
assert_contains "$MAKEFILE" '^check-agent-workflow-preflights:.*check-agent-contracts-early' "check-agent-workflow-preflights must include check-agent-contracts-early"
assert_contains "$MAKEFILE" '^check-agent-workflow-preflights:.*check-agent-shell-guardrails-early' "check-agent-workflow-preflights must include check-agent-shell-guardrails-early"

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
    TMP_CONTRACT_LOG="$contract_log" bash scripts/preflight-agent-contracts.sh \
        >"$log" 2>&1 || rc=$?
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

tmp_repo="$(mktemp -d "$PWD/.tmp-preflight-agent-contracts-XXXXXX")"
contract_log="$(mktemp "$PWD/.tmp-preflight-agent-contracts-log-XXXXXX")"
trap 'rm -rf "$tmp_repo"; rm -f "$contract_log"' EXIT INT TERM

mkdir -p "$tmp_repo/scripts" "$tmp_repo/.llm" "$tmp_repo/.githooks" "$tmp_repo/.github/workflows"
cp "$PREFLIGHT_SCRIPT" "$tmp_repo/scripts/preflight-agent-contracts.sh"
chmod +x "$tmp_repo/scripts/preflight-agent-contracts.sh"

stub_contract_script "$tmp_repo/scripts/changelog-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/workflow-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/release-contracts.test.sh"
stub_contract_script "$tmp_repo/scripts/hook-preflight-contracts.test.sh"

cat > "$tmp_repo/Makefile" <<'MKEOF'
.PHONY: lint-skill-sizes
lint-skill-sizes:
	@echo "lint-skill-sizes" >> $${TMP_CONTRACT_LOG}
MKEOF

cat > "$tmp_repo/.llm/context.md" <<'EOF'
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
cat > "$tmp_repo/.github/workflows/release.yml" <<'EOF'
name: Release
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
    assert_log_not_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts should not run workflow contracts for .llm-only changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for .llm-only changes"
    assert_log_not_contains "$contract_log" "hook-preflight-contracts.test.sh" "preflight agent contracts should not run hook preflight contracts for .llm-only changes"

    git reset --hard HEAD >/dev/null 2>&1

    mkdir -p .llm/skills
    echo "# skill" > .llm/skills/test-skill.md
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for .llm/skills changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for .llm/skills changes"
    assert_log_contains "$contract_log" "lint-skill-sizes" "preflight agent contracts must run LLM file size checks for .llm/skills changes"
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
    run_preflight "preflight agent contracts must pass for ci workflow changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for ci workflow changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for ci workflow changes"
    assert_log_not_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts should not run release contracts for ci-only workflow changes"
    assert_log_not_contains "$contract_log" "lint-skill-sizes" "preflight agent contracts should not run LLM file size checks for ci-only workflow changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# release update" >> .github/workflows/release.yml
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for release workflow changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for release workflow changes"
    assert_log_contains "$contract_log" "workflow-contracts.test.sh" "preflight agent contracts must run workflow contracts for release workflow changes"
    assert_log_contains "$contract_log" "release-contracts.test.sh" "preflight agent contracts must run release contracts for release workflow changes"

    git reset --hard HEAD >/dev/null 2>&1

    echo "# hook update" >> .githooks/pre-commit
    : > "$contract_log"
    run_preflight "preflight agent contracts must pass for hook changes"
    assert_log_contains "$contract_log" "changelog-contracts.test.sh" "preflight agent contracts must run changelog contracts for hook changes"
    assert_log_contains "$contract_log" "hook-preflight-contracts.test.sh" "preflight agent contracts must run hook preflight contracts for hook changes"
)

echo "preflight agent contracts passed"
