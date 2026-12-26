#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — AWS SSO login wrapper ("the login prompt")
# =============================================================================
# Temporary SSO credentials, no static keys:
#
#   npm run aws:login     run the AWS SSO device-code login (opens/stages a URL
#                         for your browser) and verify the resulting identity
#   npm run aws:identity  verify the cached credentials without logging in
#
# Profile selection comes from the gitignored .env.local (loaded through
# scripts/mcp/env-export.sh, allowlisted names only):
#
#   AWS_SSO_SESSION=<name>  -> `aws sso login --sso-session <name>` (preferred;
#                              matches a [sso-session <name>] block that
#                              `aws configure sso` wrote to ~/.aws/config)
#   AWS_PROFILE=<name>      -> `aws sso login --profile <name>`
#
# ~/.aws is a persistent named volume, so the profile definitions and the SSO
# token cache survive container rebuilds; only a re-login after token expiry
# (typically daily) is needed, and this script is that one command.
# =============================================================================
set -euo pipefail

workspace_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# shellcheck source=scripts/mcp/env-export.sh
source "${workspace_root}/scripts/mcp/env-export.sh"
lit_ledger_mcp_load_env

usage() {
	echo "usage: aws-login.sh [--check]" >&2
	echo "  --check  verify the cached identity without logging in" >&2
}

aws_cli() {
	local command=$1
	shift
	local -a selection=()
	if [ -n "${AWS_SSO_SESSION:-}" ]; then
		selection=(--sso-session "$AWS_SSO_SESSION")
	elif [ -n "${AWS_PROFILE:-}" ]; then
		selection=(--profile "$AWS_PROFILE")
	else
		echo "ERROR: no AWS profile selected." >&2
		echo "Set AWS_SSO_SESSION or AWS_PROFILE in .env.local (see .env.example)." >&2
		echo "One-time setup: aws configure sso   # writes ~/.aws/config (persistent volume)" >&2
		return 2
	fi
	aws "$command" "$@" "${selection[@]}"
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
		echo ">> AWS SSO login (session expires; re-run npm run aws:login when it does)."
		if ! aws_cli sso login; then
			echo "ERROR: SSO login failed." >&2
			return 1
		fi
	fi

	local identity
	if ! identity="$(aws_cli sts get-caller-identity --output json)"; then
		echo "ERROR: no usable AWS identity — the SSO token is missing or expired." >&2
		echo "Run: npm run aws:login" >&2
		return 1
	fi
	if command -v node >/dev/null 2>&1; then
		ACCOUNT="$(AWS_IDENTITY_JSON="$identity" node -e 'const d = JSON.parse(process.env.AWS_IDENTITY_JSON); console.log(d.Account)')"
		ARN="$(AWS_IDENTITY_JSON="$identity" node -e 'const d = JSON.parse(process.env.AWS_IDENTITY_JSON); console.log(d.Arn)')"
	elif command -v python3 >/dev/null 2>&1; then
		ACCOUNT="$(AWS_IDENTITY_JSON="$identity" python3 -c 'import json, os; print(json.loads(os.environ["AWS_IDENTITY_JSON"])["Account"])')"
		ARN="$(AWS_IDENTITY_JSON="$identity" python3 -c 'import json, os; print(json.loads(os.environ["AWS_IDENTITY_JSON"])["Arn"])')"
	else
		ACCOUNT="<unknown>"
		ARN="<unknown>"
	fi
	echo ">> AWS identity verified: account ${ACCOUNT} (${ARN})"
	echo ">> The aws_iac/aws_pricing MCP servers inherit this identity via AWS_PROFILE."
}

main "$@"
