#!/usr/bin/env bash
# =============================================================================
# Self-tests for scripts/aws-login.sh — the AWS SSO login wrapper.
#
# Every test runs against a FAKE aws binary on PATH; nothing touches AWS and
# no credentials are involved. Assertions cover the corrected semantics:
#   - the login uses the forced device-code flow (--use-device-code),
#   - AWS_SSO_SESSION is a login-only selector; identity (STS) always
#     resolves through AWS_PROFILE — the name the MCP servers receive,
#   - a session without a profile logs in but refuses the identity check
#     with an actionable error.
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

# Session + profile: login selects the sso-session (device code forced),
# identity resolves through the PROFILE the MCP servers share.
dir="$(fixture_home)"
printf 'AWS_SSO_SESSION=work\nAWS_PROFILE=lit-ledger\nAWS_REGION=us-west-1\n' >"$dir/.env.local"
output="$(run_wrapper "$dir" || true)"
calls="$(cat "$dir/calls.log")"
if printf '%s' "$calls" | grep -q '^sso login --use-device-code --sso-session work$' \
	&& printf '%s' "$calls" | grep -q 'sts get-caller-identity --output json --profile lit-ledger$' \
	&& printf '%s' "$output" | grep -q 'account 123456789012' \
	&& ! printf '%s' "$calls" | grep -q -- '--sso-session.*sts'; then
	report "session selects login; profile drives identity" "pass"
else
	report "session selects login; profile drives identity" "fail"
fi
rm -rf "$dir"

# Profile alone drives both, still with the forced device code.
dir="$(fixture_home)"
printf 'AWS_PROFILE=lit-ledger\n' >"$dir/.env.local"
run_wrapper "$dir" >/dev/null
calls="$(cat "$dir/calls.log")"
if printf '%s' "$calls" | grep -q '^sso login --use-device-code --profile lit-ledger$' \
	&& printf '%s' "$calls" | grep -q 'get-caller-identity --output json --profile lit-ledger$'; then
	report "profile alone drives login and identity" "pass"
else
	report "profile alone drives login and identity" "fail"
fi

# A session without a profile logs in but refuses identity with the actionable
# error naming AWS_PROFILE — mirrors what the MCP servers actually consume.
dir="$(fixture_home)"
printf 'AWS_SSO_SESSION=work\n' >"$dir/.env.local"
sts_status=0
output="$(run_wrapper "$dir")" || sts_status=$?
calls="$(cat "$dir/calls.log")"
if printf '%s' "$calls" | grep -q '^sso login --use-device-code --sso-session work$' \
	&& ! printf '%s' "$calls" | grep -q 'get-caller-identity' \
	&& printf '%s' "$output" | grep -q 'need AWS_PROFILE' \
	&& [ "$sts_status" -ne 0 ]; then
	report "session-only: logs in, refuses identity, names AWS_PROFILE" "pass"
else
	report "session-only: logs in, refuses identity, names AWS_PROFILE" "fail"
fi
rm -rf "$dir"

# No selection at all: actionable error before anything runs.
dir="$(fixture_home)"
output="$(run_wrapper "$dir" || true)"
calls="$(cat "$dir/calls.log" 2>/dev/null || true)"
if printf '%s' "$output" | grep -q 'no AWS profile selected' \
	&& printf '%s' "$output" | grep -q 'aws:setup' \
	&& [ -z "$calls" ]; then
	report "no selection: actionable error without invoking aws" "pass"
else
	report "no selection: actionable error without invoking aws" "fail"
fi
rm -rf "$dir"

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

# setup drives the one-time profile creation through the device-code flow,
# naming the configured profile, then verifies the fresh identity.
dir="$(fixture_home)"
printf 'AWS_PROFILE=lit-ledger\n' >"$dir/.env.local"
output="$(run_wrapper "$dir" setup)"
calls="$(cat "$dir/calls.log")"
if printf '%s' "$calls" | grep -q '^configure sso --use-device-code --profile lit-ledger$' \
	&& printf '%s' "$output" | grep -q 'AWS identity verified'; then
	report "setup creates the profile via device code, then verifies" "pass"
else
	report "setup creates the profile via device code, then verifies" "fail"
fi
rm -rf "$dir"

# setup without a configured profile still uses device code but leaves the
# identity check refusing, naming AWS_PROFILE as the missing piece.
dir="$(fixture_home)"
sts_status=0
output="$(run_wrapper "$dir" setup)" || sts_status=$?
calls="$(cat "$dir/calls.log")"
if printf '%s' "$calls" | grep -q '^configure sso --use-device-code$' \
	&& printf '%s' "$output" | grep -q 'need AWS_PROFILE' \
	&& [ "$sts_status" -ne 0 ]; then
	report "setup without AWS_PROFILE: device code only, identity refuses" "pass"
else
	report "setup without AWS_PROFILE: device code only, identity refuses" "fail"
fi
rm -rf "$dir"

# A missing aws CLI fails with the repair hint even on hosts that ship a real
# /usr/bin/aws: the PATH is isolated to utilities the wrapper needs.
dir="$(fixture_home)"
iso="$dir/iso"
mkdir -p "$iso"
ln -s "$(command -v dirname)" "$iso/dirname"
ln -s "$(command -v bash)" "$iso/bash"
# A selected profile lets the wrapper reach main()'s CLI availability check,
# which is the behavior under test.
printf 'AWS_PROFILE=lit-ledger\n' >"$dir/.env.local"
output="$(env -i HOME="$dir" PATH="$iso" \
	LIT_LEDGER_MCP_ENV_FILE="$dir/.env.local" \
	bash "$AWS_LOGIN" 2>&1 || true)"
if printf '%s' "$output" | grep -q 'aws CLI not found'; then
	report "missing aws CLI fails with repair hint (isolated PATH)" "pass"
else
	report "missing aws CLI fails with repair hint (isolated PATH)" "fail"
fi
rm -rf "$dir"

echo "aws-login self-tests: ${PASS} passed, ${FAIL} failed"
if [ "$FAIL" -gt 0 ]; then
	exit 1
fi
