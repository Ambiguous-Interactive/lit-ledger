#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — Dev Container: Post-Start (every container launch)
# =============================================================================
set -euo pipefail

workspace_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ai_config_root="${LIT_LEDGER_AI_CONFIG_DIR:-${HOME}/.config/lit-ledger}"
ai_cli_create_marker="${ai_config_root}/.ai-clis-on-create-complete"

# A successful on-create already performed a strict online @latest install. Its
# first post-start only verifies that result; subsequent starts use a bounded
# online refresh and keep a verified installed version when the registry is
# temporarily unavailable.
if [[ -f "$ai_cli_create_marker" ]]; then
	rm -f "$ai_cli_create_marker"
	if ! bash "${workspace_root}/.devcontainer/on-create.sh" --ai-clis-only --verify-only; then
		echo ">> Initial AI CLI verification failed; attempting a bounded online repair..."
		bash "${workspace_root}/.devcontainer/on-create.sh" --ai-clis-only --allow-offline-fallback
	fi
else
	bash "${workspace_root}/.devcontainer/on-create.sh" --ai-clis-only --allow-offline-fallback
fi

echo ">> post-start.sh complete."
