#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — AWS SSO login wrapper ("the login prompt")
# =============================================================================
# Temporary SSO credentials, no static keys:
#
#   npm run aws:login     run the AWS SSO device-code login (prints a URL +
#                         code for your browser) and verify the identity
#   npm run aws:identity  verify the cached credentials without logging in
#
# Configuration comes from the gitignored .env.local, loaded through
# scripts/mcp/env-export.sh (allowlisted names only):
#
#   AWS_PROFILE=<name>      REQUIRED for identity checks and for the
#                           aws_iac/aws_pricing MCP servers: a profile linked
#                           to the SSO session (`sso_session = <name>`) names
#                           the account and role, which the session alone
#                           never does.
#   AWS_SSO_SESSION=<name>  OPTIONAL login selector: `aws sso login
#                           --sso-session <name>` when your [sso-session]
#                           block is separate from the profile.
#
# The device-code flow is forced explicitly: the default authorization-code
# flow starts a loopback callback listener no external browser can reach in a
# container. ~/.aws is a persistent named volume, so the profile definitions
# and the SSO token cache survive container rebuilds; a re-login after token
# expiry (typically daily) is the only recurring step, and this script is
# that one command.
# =============================================================================
set -euo pipefail

workspace_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# shellcheck source=scripts/mcp/env-export.sh
source "${workspace_root}/scripts/mcp/env-export.sh"
lit_ledger_mcp_load_env

usage() {
	echo "usage: aws-login.sh [login|--check]" >&2
	echo "  login    run the SSO device-code login, then verify (default)" >&2
	echo "  --check  verify the cached identity without logging in" >&2
}

# The login command accepts either selector; the identity (STS) command only
# accepts a profile — an sso session stores the token, not the account/role.
login_selection=()
sts_selection=()
if [ -n "${AWS_SSO_SESSION:-}" ]; then
	login_selection=(--sso-session "$AWS_SSO_SESSION")
fi
if [ -n "${AWS_PROFILE:-}" ]; then
	sts_selection=(--profile "$AWS_PROFILE")
	if [ "${#login_selection[@]}" -eq 0 ]; then
		login_selection=(--profile "$AWS_PROFILE")
	fi
else
	echo "WARNING: AWS_PROFILE is unset — the aws_iac/aws_pricing MCP servers and" >&2
	echo "the identity check require a profile linked to the SSO session" >&2
	echo "(set AWS_PROFILE in .env.local; see .env.example)." >&2
fi
if [ "${#login_selection[@]}" -eq 0 ]; then
	echo "ERROR: no AWS profile selected." >&2
	echo "Set AWS_SSO_SESSION (login selector) or AWS_PROFILE (required for the MCP" >&2
	echo "servers) in .env.local; one-time setup: aws configure sso, which writes" >&2
	echo "\$HOME/.aws/config onto the persistent volume." >&2
	exit 2
fi

aws_login() {
	aws sso login --use-device-code "${login_selection[@]}"
}

aws_identity() {
	aws sts get-caller-identity --output json "${sts_selection[@]}"
}

main() {
	local mode="${1:-login}"
	case "$mode" in
	login | --check) ;;
	-h | --help)
		usage
		return 0
		;;
	*)
		usage
		return 2
		;;
	esac

	if ! command -v aws >/dev/null 2>&1; then
		echo "ERROR: aws CLI not found. Rebuild the devcontainer or run:" >&2
		echo "  bash .devcontainer/install-aws-cli.sh \"\$HOME/.local/aws-cli\" \"\$HOME/.local/bin\"" >&2
		return 1
	fi

	if [ "$mode" != "--check" ]; then
		echo ">> AWS SSO device-code login: open the printed URL and confirm the code."
		if ! aws_login; then
			echo "ERROR: SSO login failed." >&2
			return 1
		fi
	fi

	if [ "${#sts_selection[@]}" -eq 0 ]; then
		echo "ERROR: login done, but identity verification and the AWS MCP servers" >&2
		echo "need AWS_PROFILE in .env.local (a profile linked to the SSO session)." >&2
		return 1
	fi

	local identity
	if ! identity="$(aws_identity)"; then
		echo "ERROR: no usable AWS identity — the SSO token is missing or expired." >&2
		echo "Run: npm run aws:login" >&2
		return 1
	fi
	local account="<unknown>" arn="<unknown>"
	if command -v node >/dev/null 2>&1; then
		account="$(AWS_IDENTITY_JSON="$identity" node -e 'const d = JSON.parse(process.env.AWS_IDENTITY_JSON); console.log(d.Account)')"
		arn="$(AWS_IDENTITY_JSON="$identity" node -e 'const d = JSON.parse(process.env.AWS_IDENTITY_JSON); console.log(d.Arn)')"
	elif command -v python3 >/dev/null 2>&1; then
		account="$(AWS_IDENTITY_JSON="$identity" python3 -c 'import json, os; print(json.loads(os.environ["AWS_IDENTITY_JSON"])["Account"])')"
		arn="$(AWS_IDENTITY_JSON="$identity" python3 -c 'import json, os; print(json.loads(os.environ["AWS_IDENTITY_JSON"])["Arn"])')"
	fi
	echo ">> AWS identity verified: account ${account} (${arn})"
	echo ">> The aws_iac/aws_pricing MCP servers inherit this identity via AWS_PROFILE."
}

main "$@"
