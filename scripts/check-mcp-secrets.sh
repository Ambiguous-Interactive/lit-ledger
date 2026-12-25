#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — MCP secret-leak verifier
# =============================================================================
# Proves that no value defined in the gitignored .env.local appears in any
# git-tracked file. Output carries variable NAMES and file PATHS only — the
# values themselves are never echoed, so this command is safe to run in a
# recorded session.
#
# Values are compared with fixed-string `git grep -F` against tracked files
# only; .env.local itself is untracked and therefore never matches. Values
# shorter than 12 characters are skipped (the gate targets credentials, and
# short values would false-positive on ordinary words). xtrace is explicitly
# disabled so `set -x` environments cannot leak a value through the shell's
# own logs.
# =============================================================================
set -euo pipefail
set +x

workspace_root="${LIT_LEDGER_MCP_REPO_ROOT:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"
env_file="${LIT_LEDGER_MCP_ENV_FILE:-${workspace_root}/.env.local}"

if [ ! -f "$env_file" ]; then
	echo "check-mcp-secrets: no .env.local present; nothing to verify."
	exit 0
fi

failures=0
names=0
scanned=0
line=''
while IFS= read -r line || [ -n "$line" ]; do
	line="${line%$'\r'}"
	case "$line" in
	'' | \#*) continue ;;
	esac
	line="${line#export }"
	case "$line" in
	*'='*) ;;
	*) continue ;;
	esac
	name="${line%%=*}"
	value="${line#*=}"
	case "$value" in
	\"*\") value="${value#\"}" && value="${value%\"}" ;;
	\'*\') value="${value#\'}" && value="${value%\'}" ;;
	esac
	names=$((names + 1))
	# Presence only: the variable name is printed, never the value.
	if [ "${#value}" -lt 12 ]; then
		continue
	fi
	scanned=$((scanned + 1))
	if git -C "$workspace_root" grep -I -q -F -- "$value" 2>/dev/null; then
		echo "SECRET LEAK: value of ${name} found in tracked file(s):"
		git -C "$workspace_root" grep -I -l -F -- "$value" 2>/dev/null | head -20
		failures=$((failures + 1))
	fi
done <"$env_file"

echo "check-mcp-secrets: ${names} .env.local entries seen, ${scanned} compared against tracked files; ${failures} leak(s)."
if [ "$failures" -gt 0 ]; then
	echo "Remove the leaked value(s) from the listed files, rotate the credential, then re-run."
	exit 1
fi
