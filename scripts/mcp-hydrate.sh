#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — MCP hydration (managed agent configs + shell env hook)
# =============================================================================
# Called by .devcontainer/post-start.sh on every container start and by
# `npm run mcp:configure` by hand. Two responsibilities:
#
#   1. Keep the machine-local ~/.bashrc hook installed: an interactive shell
#      selectively exports the MCP-relevant .env.local variables (by name, see
#      scripts/mcp/env-export.sh), so harness-launched MCP servers resolve
#      ${VAR} / {env:VAR} / env_vars references at runtime.
#   2. Regenerate the managed client configs (.mcp.json, .codex/config.toml,
#      opencode.json) from scripts/mcp/servers.mjs. The configs carry env-var
#      NAMES only — this script never reads .env.local and never writes a
#      secret anywhere.
#
# Idempotent: re-running converges to the same state. Set
# LIT_LEDGER_MCP_SKIP_CONFIGURE=1 to skip (honored by post-start).
# =============================================================================
set -euo pipefail

workspace_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
bashrc="${LIT_LEDGER_MCP_BASHRC:-${HOME}/.bashrc}"
hook_begin="# >>> lit-ledger mcp env hook >>>"
hook_end="# <<< lit-ledger mcp env hook <<<"
hook_body="${hook_begin}
# Managed by scripts/mcp-hydrate.sh — do not edit by hand.
# Interactive shells export the MCP credential/selector variables from the
# gitignored .env.local by NAME; values are never printed. Run manually:
#   source \"${workspace_root}/scripts/mcp/env-export.sh\" && lit_ledger_mcp_load_env
case \$- in
*i*)
	if [ -f \"${workspace_root}/scripts/mcp/env-export.sh\" ]; then
		source \"${workspace_root}/scripts/mcp/env-export.sh\"
		lit_ledger_mcp_load_env
	fi
	;;
esac
${hook_end}"

is_truthy() {
	# Falsey is only empty, 0, or false (case-insensitive).
	local value="${1:-}"
	[ -n "$value" ] || return 1
	case "$(printf '%s' "$value" | tr '[:upper:]' '[:lower:]')" in
	0 | false) return 1 ;;
	esac
	return 0
}

install_bashrc_hook() {
	if [ -f "$bashrc" ] && grep -qF "$hook_begin" "$bashrc"; then
		# Refresh the managed region in place; leave everything else alone.
		local temporary
		temporary="$(mktemp "${bashrc}.mcp.XXXXXX")"
		awk -v begin="$hook_begin" -v end="$hook_end" -v replacement="$hook_body" '
			$0 == begin { in_region = 1; printf "%s\n", replacement; next }
			$0 == end { in_region = 0; next }
			in_region == 0 { print }
		' "$bashrc" >"$temporary"
		mv "$temporary" "$bashrc"
	else
		if [ -f "$bashrc" ] && [ -s "$bashrc" ]; then
			printf '\n%s\n' "$hook_body" >>"$bashrc"
		else
			printf '%s\n' "$hook_body" >>"$bashrc"
		fi
	fi
}

main() {
	# Load the machine-local MCP env (selectors, credentials, the skip flag)
	# into this shell BEFORE anything else, so .env.local opt-outs work even in
	# the non-interactive post-start run. The loader exports allowlisted names
	# only and never prints values.
	# shellcheck source=scripts/mcp/env-export.sh
	source "${workspace_root}/scripts/mcp/env-export.sh"
	lit_ledger_mcp_load_env

	if is_truthy "${LIT_LEDGER_MCP_SKIP_CONFIGURE:-}"; then
		echo ">> MCP hydration skipped (LIT_LEDGER_MCP_SKIP_CONFIGURE is set)."
		return 0
	fi

	install_bashrc_hook
	echo ">> MCP shell env hook installed in ${bashrc} (interactive shells only)."

	node "${workspace_root}/scripts/mcp/configure.mjs" configure
	echo ">> MCP client configs are current. Inspect with: npm run mcp:list"
}

main "$@"
