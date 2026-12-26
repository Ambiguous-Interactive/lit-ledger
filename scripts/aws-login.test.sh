#!/usr/bin/env bash
# =============================================================================
# Self-tests for scripts/aws-login.sh — the AWS SSO login wrapper.
#
# Every test runs against a FAKE aws binary on PATH; nothing touches AWS and
# no credentials are involved. Assertions cover the selection logic (sso
# session vs profile vs none), the login vs --check modes, and the identity
# verification output.
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
AWS_LOGIN="$SCRIPT_DIR/aws-login.sh"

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

fixture_home() {
	local dir
	dir="$(mktemp -d "${TMPDIR:-/tmp}/lit-ledger-aws-login-test.XXXXXX")"
	# A fake aws that records its argv and answers sts get-caller-identity.
	mkdir -p "$dir/bin"
	cat >"$dir/bin/aws" <<'FAKE'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$FAKE_AWS_CALLS"
case "$*" in
*"sts get-caller-identity"*)
	printf '{"Account":"123456789012","Arn":"arn:aws:sts::123456789012:assumed-role/Test/who","UserId":"x"}\n'
	;;
esac
exit 0
FAKE
	chmod +x "$dir/bin/aws"
	# The wrapper resolves env-export.sh from the real repo; point its env file
	# at a fixture through the documented override.
	printf '%s\n' "$dir"
}

run_wrapper() {
	local dir="$1"
	shift
	env -i HOME="$dir" PATH="$dir/bin:/usr/bin:/bin" \
		LIT_LEDGER_MCP_ENV_FILE="$dir/.env.local" \
		FAKE_AWS_CALLS="$dir/calls.log" \
		bash "$AWS_LOGIN" "$@" 2>&1
}

# No profile selected -> actionable error, no login attempted.
dir="$(fixture_home)"
output="$(run_wrapper "$dir" || true)"
calls="$(cat "$dir/calls.log" 2>/dev/null || true)"
if printf '%s' "$output" | grep -q 'no AWS profile selected' \
	&& printf '%s' "$output" | grep -q '\.env\.local' \
	&& [ -z "$calls" ]; then
	report "no selection: actionable error without invoking aws" "pass"
else
	report "no selection: actionable error without invoking aws" "fail"
fi
rm -rf "$dir"

# AWS_SSO_SESSION wins over AWS_PROFILE and reaches `sso login` + sts.
dir="$(fixture_home)"
printf 'AWS_SSO_SESSION=work\nAWS_PROFILE=stale\nAWS_REGION=us-west-1\n' >"$dir/.env.local"
output="$(run_wrapper "$dir" || true)"
calls="$(cat "$dir/calls.log")"
if printf '%s' "$calls" | grep -q '^sso login --sso-session work$' \
	&& printf '%s' "$calls" | grep -q 'sts get-caller-identity.* --sso-session work$' \
	&& printf '%s' "$output" | grep -q 'account 123456789012' \
	&& ! printf '%s' "$calls" | grep -q 'stale'; then
	report "AWS_SSO_SESSION drives sso login and sts, overriding AWS_PROFILE" "pass"
else
	report "AWS_SSO_SESSION drives sso login and sts, overriding AWS_PROFILE" "fail"
fi
rm -rf "$dir"

# AWS_PROFILE alone uses --profile for both commands.
dir="$(fixture_home)"
printf 'AWS_PROFILE=lit-ledger\n' >"$dir/.env.local"
run_wrapper "$dir" >/dev/null
calls="$(cat "$dir/calls.log")"
if printf '%s' "$calls" | grep -q '^sso login --profile lit-ledger$' \
	&& printf '%s' "$calls" | grep -q 'get-caller-identity.* --profile lit-ledger$'; then
	report "AWS_PROFILE drives sso login and sts" "pass"
else
	report "AWS_PROFILE drives sso login and sts" "fail"
fi

# --check verifies identity without logging in.
dir="$(fixture_home)"
printf 'AWS_PROFILE=lit-ledger\n' >"$dir/.env.local"
output="$(run_wrapper "$dir" --check)"
calls="$(cat "$dir/calls.log")"
if printf '%s' "$output" | grep -q 'AWS identity verified' \
	&& ! printf '%s' "$calls" | grep -q 'sso login'; then
	report "--check verifies identity without login" "pass"
else
	report "--check verifies identity without login" "fail"
fi
rm -rf "$dir"

# A missing aws CLI fails with the repair hint.
dir="$(fixture_home)"
output="$(env -i HOME="$dir" PATH="/usr/bin:/bin" \
	LIT_LEDGER_MCP_ENV_FILE="$dir/.env.local" \
	bash "$AWS_LOGIN" 2>&1 || true)"
if printf '%s' "$output" | grep -q 'aws CLI not found'; then
	report "missing aws CLI fails with repair hint" "pass"
else
	report "missing aws CLI fails with repair hint" "fail"
fi
rm -rf "$dir"

echo "aws-login self-tests: ${PASS} passed, ${FAIL} failed"
if [ "$FAIL" -gt 0 ]; then
	exit 1
fi
