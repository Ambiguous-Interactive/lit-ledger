#!/usr/bin/env bash
# =============================================================================
# Self-tests for the MCP secret-safety scripts:
#   - scripts/check-mcp-secrets.sh  (leak verifier)
#   - scripts/mcp/env-export.sh     (selective .env.local loader)
# Every assertion observes PRESENCE or exit codes; secret values used here are
# fixture-only strings, and no test prints a value.
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SECRETS_CHECK="$SCRIPT_DIR/check-mcp-secrets.sh"
ENV_EXPORT="$SCRIPT_DIR/mcp/env-export.sh"

PASS=0
FAIL=0

report() {
	local name="$1" result="$2"
	if [ "$result" = "pass" ]; then
		echo "PASS: $name"
		PASS=$((PASS + 1))
	else
		echo "FAIL: $name"
		FAIL=$((FAIL + 1))
	fi
}

fixture_repo() {
	local dir
	dir="$(mktemp -d "${TMPDIR:-/tmp}/lit-ledger-mcp-secrets-test.XXXXXX")"
	git -C "$dir" init --quiet
	git -C "$dir" config user.email test@example.com
	git -C "$dir" config user.name test
	printf 'hello world\n' >"$dir/tracked.txt"
	git -C "$dir" add tracked.txt
	git -C "$dir" commit --quiet -m init
	printf '%s\n' "$dir"
}

# --- check-mcp-secrets.sh ----------------------------------------------------

# The untracked .env.local itself never counts as a leak; a clean tracked tree
# exits 0 even though its own value sits in the env file.
dir="$(fixture_repo)"
printf 'token=%s\n' "abcdef1234567890LONGVALUE" >"$dir/.env.local"
if LIT_LEDGER_MCP_REPO_ROOT="$dir" LIT_LEDGER_MCP_ENV_FILE="$dir/.env.local" bash "$SECRETS_CHECK" >/dev/null 2>&1; then
	report "clean tracked tree exits 0" "pass"
else
	report "clean tracked tree exits 0" "fail"
fi

# A value copied into a TRACKED file must be caught, with only the variable
# NAME printed — the value itself must never appear in the output, and the
# exit status must be nonzero so the gate actually rejects the leak.
printf 'copied value: %s\n' "abcdef1234567890LONGVALUE" >"$dir/tracked.txt"
git -C "$dir" add tracked.txt
git -C "$dir" commit --quiet -m leak
leak_status=0
output="$(LIT_LEDGER_MCP_REPO_ROOT="$dir" LIT_LEDGER_MCP_ENV_FILE="$dir/.env.local" bash "$SECRETS_CHECK" 2>&1)" || leak_status=$?
if [ "$leak_status" -ne 0 ] \
	&& printf '%s' "$output" | grep -q 'SECRET LEAK: value of token' \
	&& ! printf '%s' "$output" | grep -q 'abcdef1234567890LONGVALUE'; then
	report "leak detected: nonzero exit, name only, value never printed" "pass"
else
	report "leak detected: nonzero exit, name only, value never printed" "fail"
fi
rm -rf "$dir"

# Values shorter than 12 characters are out of scope for the gate.
dir="$(fixture_repo)"
printf 'short=x\n' >"$dir/.env.local"
printf 'short=x\n' >"$dir/tracked.txt"
git -C "$dir" add tracked.txt
git -C "$dir" commit --quiet -m short
if LIT_LEDGER_MCP_REPO_ROOT="$dir" LIT_LEDGER_MCP_ENV_FILE="$dir/.env.local" bash "$SECRETS_CHECK" >/dev/null 2>&1; then
	report "values under 12 chars are skipped" "pass"
else
	report "values under 12 chars are skipped" "fail"
fi
rm -rf "$dir"

# A missing env file is a documented no-op.
if LIT_LEDGER_MCP_ENV_FILE="$SCRIPT_DIR/does-not-exist.env" bash "$SECRETS_CHECK" >/dev/null 2>&1; then
	report "missing .env.local is a no-op" "pass"
else
	report "missing .env.local is a no-op" "fail"
fi

# --- scripts/mcp/env-export.sh -----------------------------------------------

fixture_env="$(mktemp "${TMPDIR:-/tmp}/lit-ledger-mcp-env-test.XXXXXX")"
cat >"$fixture_env" <<'ENV'
GITHUB_PERSONAL_ACCESS_TOKEN="quoted gh value"
export Z_AI_API_KEY=exported-zai-value
Z_AI_MODE='single'
AWS_PROFILE=literal value
NOT_ON_ALLOWLIST=must-not-export
EMPTY_VALUE=
ENV

observe() {
	# The inner script is evaluated by the inner bash, so its
	# $-references must stay literal in this shell.
	# shellcheck disable=SC2016
	observe_script='
		source "$LIT_LEDGER_MCP_ENV_EXPORT"
		lit_ledger_mcp_load_env
		for name in GITHUB_PERSONAL_ACCESS_TOKEN Z_AI_API_KEY Z_AI_MODE AWS_PROFILE NOT_ON_ALLOWLIST EMPTY_VALUE; do
			eval "value=\${$name-__UNSET__}"
			case "$value" in
			__UNSET__) echo "$name=UNSET" ;;
			"") echo "$name=EMPTY" ;;
			*) echo "$name=SET:$value" ;;
			esac
		done
	'
	env -i HOME="$HOME" PATH="$PATH" \
		LIT_LEDGER_MCP_ENV_FILE="$fixture_env" \
		LIT_LEDGER_MCP_ENV_EXPORT="$ENV_EXPORT" \
		bash -c "$observe_script"
}

observations="$(observe)"
assert_observed() {
	local name="$1" expected="$2"
	if printf '%s\n' "$observations" | grep -q "^${name}=${expected}\$"; then
		report "env-export: ${name}" "pass"
	else
		report "env-export: ${name} (wanted ${expected})" "fail"
	fi
}

assert_observed "GITHUB_PERSONAL_ACCESS_TOKEN" 'SET:quoted gh value'
assert_observed "Z_AI_API_KEY" 'SET:exported-zai-value'
assert_observed "Z_AI_MODE" 'SET:single'
assert_observed "AWS_PROFILE" 'SET:literal value'
assert_observed "NOT_ON_ALLOWLIST" 'UNSET'
assert_observed "EMPTY_VALUE" 'UNSET'

# An already-exported variable wins over the file; Z_AI_MODE defaults to ZAI
# only when nothing else set it.
	# The inner script is evaluated by the inner bash, so its
	# $-references must stay literal in this shell.
	# shellcheck disable=SC2016
	priority_script='
		source "$LIT_LEDGER_MCP_ENV_EXPORT"
		lit_ledger_mcp_load_env
		printf "%s" "${Z_AI_MODE:-UNSET}"
	'
	priority="$(env -i HOME="$HOME" PATH="$PATH" \
		LIT_LEDGER_MCP_ENV_FILE="$fixture_env" \
		LIT_LEDGER_MCP_ENV_EXPORT="$ENV_EXPORT" \
		Z_AI_MODE=ZHIPU \
		bash -c "$priority_script")"
if [ "$priority" = "ZHIPU" ]; then
	report "env-export: existing environment wins" "pass"
else
	report "env-export: existing environment wins (got $priority)" "fail"
fi

	# The inner script is evaluated by the inner bash, so its
	# $-references must stay literal in this shell.
	# shellcheck disable=SC2016
	default_script='
		source "$LIT_LEDGER_MCP_ENV_EXPORT"
		lit_ledger_mcp_load_env
		printf "%s" "${Z_AI_MODE:-UNSET}"
	'
	default_mode="$(env -i HOME="$HOME" PATH="$PATH" \
		LIT_LEDGER_MCP_ENV_FILE="$SCRIPT_DIR/does-not-exist.env" \
		LIT_LEDGER_MCP_ENV_EXPORT="$ENV_EXPORT" \
		bash -c "$default_script")"
if [ "$default_mode" = "ZAI" ]; then
	report "env-export: Z_AI_MODE defaults to ZAI" "pass"
else
	report "env-export: Z_AI_MODE defaults to ZAI (got $default_mode)" "fail"
fi
rm -f "$fixture_env"

# --- scripts/mcp-hydrate.sh (env-aware skip gate) ----------------------------

# The hydrator loads the allowlisted env file before the skip check, so
# LIT_LEDGER_MCP_SKIP_CONFIGURE=1 in .env.local must skip hydration (and the
# bashrc hook install) in a non-interactive post-start run.
dir="$(fixture_repo)"
skip_bashrc="$dir/bashrc"
printf 'LIT_LEDGER_MCP_SKIP_CONFIGURE=1\n' >"$dir/.env.local"
output="$(LIT_LEDGER_MCP_REPO_ROOT="$dir" LIT_LEDGER_MCP_ENV_FILE="$dir/.env.local" \
	LIT_LEDGER_MCP_BASHRC="$skip_bashrc" bash "$SCRIPT_DIR/mcp-hydrate.sh" 2>&1 || true)"
if printf '%s' "$output" | grep -q 'MCP hydration skipped' && [ ! -e "$skip_bashrc" ]; then
	report "hydrate: .env.local skip flag is honored before hook install" "pass"
else
	report "hydrate: .env.local skip flag is honored before hook install" "fail"
fi
rm -rf "$dir"

echo "mcp-secrets self-tests: ${PASS} passed, ${FAIL} failed"
if [ "$FAIL" -gt 0 ]; then
	exit 1
fi
