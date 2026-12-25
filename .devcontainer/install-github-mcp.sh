#!/usr/bin/env bash
set -euo pipefail

readonly version=2.4.2
case "$(dpkg --print-architecture)" in
	amd64)
		architecture=x86_64
		checksum=47a084424b711175ab45c596722d8c1c0bbbde0d23002c02702d7fdf1c67da9c
		;;
	arm64)
		architecture=arm64
		checksum=612118fc5c876ff6fdfee377584f482bdb95f352a502fa5821a72a3ade4b7908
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
