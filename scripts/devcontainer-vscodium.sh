#!/usr/bin/env bash
set -euo pipefail

if [[ "$(uname -s)" != "Darwin" ]]; then
	echo "This launcher is intended for macOS with VSCodium." >&2
	exit 1
fi

for required_command in codium devpod docker; do
	if ! command -v "$required_command" >/dev/null 2>&1; then
		echo "Missing required command: $required_command" >&2
		exit 1
	fi
done

readonly REMOTE_SSH_EXTENSION="jeanp413.open-remote-ssh"
if ! codium --list-extensions 2>/dev/null | awk -v required="$REMOTE_SSH_EXTENSION" '$0 == required { found = 1 } END { exit !found }'; then
	echo "Missing VSCodium extension: $REMOTE_SSH_EXTENSION" >&2
	echo "Install it with: codium --install-extension $REMOTE_SSH_EXTENSION" >&2
	exit 1
fi

if ! docker info >/dev/null 2>&1; then
	echo "Docker Desktop is not running or the current user cannot access Docker." >&2
	exit 1
fi

if ! devpod provider list --output plain 2>/dev/null | awk '$1 == "docker" { found = 1 } END { exit !found }'; then
	echo "DevPod's Docker provider is not configured. Run: devpod provider add docker" >&2
	exit 1
fi

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
workspace_id="${DEVPOD_WORKSPACE_ID:-lit-ledger}"

if [[ ! "$workspace_id" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]]; then
	echo "DEVPOD_WORKSPACE_ID contains unsupported characters: $workspace_id" >&2
	exit 1
fi

exec devpod up "$repo_root" \
	--id "$workspace_id" \
	--provider docker \
	--ide codium \
	"$@"
