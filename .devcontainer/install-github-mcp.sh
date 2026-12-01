#!/usr/bin/env bash
set -euo pipefail

readonly version=2.1.0
case "$(dpkg --print-architecture)" in
	amd64)
		architecture=x86_64
		checksum=a442f9db287cea01008bcb55fe6bc0292270301046c3edbd1a8b22d6e4157b2b
		;;
	arm64)
		architecture=arm64
		checksum=34d5a268f65cd1e9b7107fa976f3571ccd575f9df00cec489fec79a039923a22
		;;
	*)
		echo 'GitHub MCP Server requires an amd64 or arm64 devcontainer.' >&2
		exit 1
		;;
esac

install_dir="${1:-/usr/local/bin}"
work_dir="$(mktemp -d)"
archive="$work_dir/github-mcp-server.tar.gz"
trap 'rm -f "$archive" "$work_dir/github-mcp-server"; rmdir "$work_dir"' EXIT

curl -fsSL --retry 3 --connect-timeout 10 --max-time 90 -o "$archive" \
	"https://github.com/github/github-mcp-server/releases/download/v${version}/github-mcp-server_Linux_${architecture}.tar.gz"
printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check
tar -xzf "$archive" -C "$work_dir" github-mcp-server
install -D -m 0755 "$work_dir/github-mcp-server" "$install_dir/github-mcp-server"
"$install_dir/github-mcp-server" --version
