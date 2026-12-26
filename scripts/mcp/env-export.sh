#!/usr/bin/env bash
# shellcheck shell=bash
# =============================================================================
# Lit Ledger — MCP env loader (sourced, never executed for output)
# =============================================================================
# Selectively exports the MCP-relevant variables from the gitignored
# .env.local into the current shell so harness-launched MCP servers can
# resolve them by name (Codex env_vars, Claude ${VAR}, OpenCode {env:VAR}).
#
# Safety contract, enforced by scripts/check-mcp-secrets.sh and review:
#   - values are parsed, never printed, logged, or traced;
#   - ONLY names on the allowlist below are exported — arbitrary shell code
#     in .env.local is never evaluated (no `source`, no eval);
#   - an already-set environment variable wins, so host-forwarded values
#     are never shadowed by the file.
# =============================================================================

lit_ledger_mcp_env_file="${LIT_LEDGER_MCP_ENV_FILE:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." 2>/dev/null && pwd)/.env.local}"

lit_ledger_mcp_load_env() {
	# Distinguish "the operator exported it" from "we defaulted it": an
	# environment value always wins, the file wins over our default, and the
	# default applies only when both are silent. @z_ai/mcp-server itself
	# defaults to ZHIPU, which would reject a Z.AI key.
	local mode_from_environment=0
	if [ -n "${Z_AI_MODE:-}" ]; then
		mode_from_environment=1
	fi
	[ -f "$lit_ledger_mcp_env_file" ] || {
		if [ "$mode_from_environment" -eq 0 ]; then
			export Z_AI_MODE=ZAI
		fi
		return 0
	}
	local line name value
	while IFS= read -r line || [ -n "$line" ]; do
		line="${line%$'\r'}"
		case "$line" in
		'' | \#*) continue ;;
		esac
		line="${line#export }"
		case "$line" in
		GITHUB_PERSONAL_ACCESS_TOKEN=* | Z_AI_API_KEY=* | Z_AI_MODE=* | AWS_PROFILE=* | AWS_SSO_SESSION=* | AWS_REGION=* | AWS_DEFAULT_REGION=* | AWS_ACCESS_KEY_ID=* | AWS_SECRET_ACCESS_KEY=* | AWS_SESSION_TOKEN=* | GITHUB_MCP_SERVERS=* | DEV_MCP_SERVERS=* | ZAI_MCP_SERVERS=* | AWS_MCP_SERVERS=* | LIT_LEDGER_MCP_SKIP_CONFIGURE=*)
			name="${line%%=*}"
			value="${line#*=}"
			# Strip one matched pair of surrounding quotes; everything else
			# is taken literally. Empty values are skipped so a placeholder
			# like `AWS_PROFILE=` can never shadow an inherited credential.
			case "$value" in
			\"*\") value="${value#\"}" && value="${value%\"}" ;;
			\'*\') value="${value#\'}" && value="${value%\'}" ;;
			'') continue ;;
			esac
			if [ -z "${!name:-}" ]; then
				export "$name=$value"
			fi
			;;
		esac
	done <"$lit_ledger_mcp_env_file"
	if [ "$mode_from_environment" -eq 0 ] && [ -z "${Z_AI_MODE:-}" ]; then
		export Z_AI_MODE=ZAI
	fi
	return 0
}
